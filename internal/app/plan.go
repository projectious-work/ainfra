package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/projectious-work/ainfra/internal/config"
	"github.com/projectious-work/ainfra/internal/credential"
	lockfile "github.com/projectious-work/ainfra/internal/lock"
	"github.com/projectious-work/ainfra/internal/output"
	"github.com/projectious-work/ainfra/internal/policy"
	"github.com/projectious-work/ainfra/internal/project"
	runstate "github.com/projectious-work/ainfra/internal/run"
	"github.com/projectious-work/ainfra/internal/security"
	"github.com/projectious-work/ainfra/internal/template"
	"github.com/projectious-work/ainfra/internal/tofu"
)

// ErrEmptyDestroyPlan refuses a destroy plan that would delete nothing. The
// usual cause is a backend that does not resolve to the state written by apply,
// so executing the plan would report success while resources keep running.
var ErrEmptyDestroyPlan = errors.New("destroy plan deletes no resources: " +
	"check that the OpenTofu backend resolves to the state written by apply, " +
	"and verify at the provider that no resources remain")

// PlanOptions supplies already trusted policy outputs for saved planning.
type PlanOptions struct {
	Prepare       runstate.Options
	Template      template.Contract
	Adapter       tofu.Adapter
	EngineVersion string
	CreatedAt     time.Time
	Destroy       bool
	// Credentials is nil for a caller that uses no credential slots.
	Credentials *credential.Broker
	// Policy decides about the plan before it is published.
	Policy policyGate
}

// CreateApplyPlan prepares immutable inputs, invokes OpenTofu, sanitizes its
// structural summary, and publishes the reviewed plan record. It never applies.
func CreateApplyPlan(ctx context.Context, options PlanOptions) (runstate.PlanRecord, error) {
	prepared, err := runstate.Prepare(options.Prepare)
	if err != nil {
		return runstate.PlanRecord{}, err
	}
	published := false
	defer func() {
		if !published {
			_ = runstate.Discard(prepared)
		}
	}()
	engineDirectory := filepath.Join("workspace", filepath.FromSlash(options.Template.Tofu.Directory))
	backend, variables, err := snapshotArguments(prepared, options.Prepare.Deployment, engineDirectory)
	if err != nil {
		return runstate.PlanRecord{}, err
	}
	broker := options.Credentials
	if broker == nil {
		if broker, err = credential.New(nil, nil, nil, credential.Host{}); err != nil {
			return runstate.PlanRecord{}, err
		}
	}
	needed := credential.PlanPhases(options.Destroy, options.Template.Inventory != "none")
	if err := broker.Require(ctx, needed); err != nil {
		return runstate.PlanRecord{}, err
	}
	planning := []string{credential.PhaseInit, credential.PhasePlan}
	checked, err := broker.Check(ctx, needed, planning)
	if err != nil {
		return runstate.PlanRecord{}, err
	}
	initialized, _, err := planningPhase(ctx, broker, options.Adapter, credential.PhaseInit,
		func(ctx context.Context, adapter tofu.Adapter) error {
			if _, err := adapter.Init(ctx, prepared.Root, engineDirectory, backend); err != nil {
				return fmt.Errorf("initialize OpenTofu: %w", err)
			}
			return nil
		})
	if err != nil {
		return runstate.PlanRecord{}, err
	}
	planPath, err := filepath.Rel(filepath.Join(prepared.Root, engineDirectory), filepath.Join(prepared.Root, "plan.tfplan"))
	if err != nil {
		return runstate.PlanRecord{}, err
	}
	var summary tofu.Summary
	var changes []tofu.ResourceChange
	planned, completed, cleanupErr := planningPhase(ctx, broker, options.Adapter, credential.PhasePlan,
		func(ctx context.Context, adapter tofu.Adapter) error {
			if _, err := adapter.Plan(ctx, prepared.Root, engineDirectory, planPath, variables, options.Destroy); err != nil {
				return fmt.Errorf("create saved OpenTofu plan: %w", err)
			}
			var err error
			if summary, changes, _, err = adapter.ShowChanges(ctx, prepared.Root, engineDirectory, planPath); err != nil {
				return fmt.Errorf("summarize saved OpenTofu plan: %w", err)
			}
			if options.Destroy && summary.Delete == 0 {
				return ErrEmptyDestroyPlan
			}
			return nil
		})
	if !completed {
		return runstate.PlanRecord{}, cleanupErr
	}
	intent := "apply"
	if options.Destroy {
		intent = "destroy"
	}
	var bindings *[]credential.Binding
	if broker.Active() {
		merged, err := credential.Merge(checked, initialized, planned)
		if err != nil {
			return runstate.PlanRecord{}, errors.Join(err, cleanupErr)
		}
		bindings = &merged
	}
	draft, err := runstate.NewPlanRecord(prepared, options.Prepare.Deployment.Metadata.Name,
		options.EngineVersion, intent, bindings)
	if err != nil {
		return runstate.PlanRecord{}, errors.Join(err, cleanupErr)
	}
	if err := options.Policy.decide(ctx, policy.GatePlan, prepared.Root, draft, options.Template,
		func() (tofu.Summary, []tofu.ResourceChange, error) { return summary, changes, nil }); err != nil {
		return runstate.PlanRecord{}, errors.Join(err, cleanupErr)
	}
	record, err := runstate.PublishPlanCredentials(prepared, options.Prepare.Deployment.Metadata.Name,
		options.EngineVersion, intent, options.CreatedAt, summary, bindings)
	if err != nil {
		return runstate.PlanRecord{}, errors.Join(err, cleanupErr)
	}
	published = true
	// A failed cleanup after the last engine does not invalidate the plan.
	return record, cleanupErr
}

// planningPhase runs the engines of one planning phase with its credentials.
// The second result reports whether the engines completed; an error can then
// still describe a failed cleanup.
func planningPhase(ctx context.Context, broker *credential.Broker, adapter tofu.Adapter, phase string,
	run func(context.Context, tofu.Adapter) error,
) ([]credential.Binding, bool, error) {
	lease, err := broker.Acquire(ctx, phase)
	if err != nil {
		return nil, false, err
	}
	adapter.Environment, err = adapter.Environment.With(lease.Environment())
	if err == nil {
		err = run(lease.Context(ctx), adapter)
	}
	if lost := lease.Lost(); lost != nil {
		err = credential.PlanningLost(lost)
	}
	return lease.Bindings, err == nil, errors.Join(err, lease.Close())
}

// PlanRequest selects a deployment and trusted configuration for planning.
type PlanRequest struct {
	Target, ProjectPath, ConfigPath string
	Destroy                         bool
}

// PlanHostOptions supplies host facts while keeping Plan testable.
type PlanHostOptions struct {
	WorkingDirectory, CacheDirectory, RunDirectory string
	HomeDirectory, XDGConfigHome, GOOS             string
	Environment                                    map[string]string
	ParentEnvironment                              []string
	Now                                            func() time.Time
	Random                                         func([]byte) (int, error)
	Redactor                                       *security.Redactor
	// AinfraVersion is the version of the running program. Without it, stages
	// leave no evidence about their tools.
	AinfraVersion string
	deploy        *deployStages
	// approvedPlan is the digest that an MCP approval binds.
	approvedPlan string
}

// Plan resolves trusted inputs and creates a saved, never-applied plan.
func Plan(ctx context.Context, request PlanRequest, options PlanHostOptions) (output.Plan, error) {
	environmentPath := options.Environment["AINFRA_PROJECT"]
	if request.Target != "" && (request.ProjectPath != "" || environmentPath != "") {
		return output.Plan{}, errors.New("deployment TARGET conflicts with another project selection")
	}
	deployment, err := project.Load(project.ResolveOptions{WorkingDirectory: options.WorkingDirectory,
		ExplicitPath: request.Target, ProjectPath: request.ProjectPath, EnvironmentPath: environmentPath})
	if err != nil {
		return output.Plan{}, fmt.Errorf("load deployment contract: %w", err)
	}
	settings, err := resolvePlanConfiguration(request, deployment.Target.Root, options)
	if err != nil {
		return output.Plan{}, fmt.Errorf("resolve plan configuration: %w", err)
	}
	return planForDeployment(ctx, deployment, settings, request.Destroy, options)
}

func planForDeployment(ctx context.Context, deployment project.Deployment,
	settings config.Settings, destroy bool, options PlanHostOptions,
) (output.Plan, error) {
	lock, err := lockfile.Read(filepath.Join(deployment.Target.Root, lockfile.Filename))
	if err != nil {
		return output.Plan{}, fmt.Errorf("read template lock: %w", err)
	}
	if !destroy {
		if err := requireListed(deployment, settings, lock.Template.Digest, options.Now); err != nil {
			return output.Plan{}, err
		}
	}
	cachePath := filepath.Join(settings.Paths.Cache, "templates", "sha256",
		strings.TrimPrefix(lock.Template.Digest, "sha256:"))
	contract, err := template.LoadMaterialized(cachePath)
	if err != nil {
		return output.Plan{}, fmt.Errorf("load locked template: %w", err)
	}
	tofuPath := settings.Executables.Tofu
	if tofuPath == "" {
		tofuPath, err = exec.LookPath("tofu")
		if err != nil {
			return output.Plan{}, fmt.Errorf("discover OpenTofu executable: %w", err)
		}
	}
	executable, err := security.ResolveExecutable(tofuPath)
	if err != nil {
		return output.Plan{}, fmt.Errorf("validate OpenTofu executable: %w", err)
	}
	adapter, version, err := tofuAdapter(ctx, executable, deployment.Target.Root, options)
	if err != nil {
		return output.Plan{}, err
	}
	broker, err := credentialBroker(deployment, contract, settings, options)
	if err != nil {
		return output.Plan{}, err
	}
	adapter.Environment, err = engineEnvironment(options.ParentEnvironment, broker)
	if err != nil {
		return output.Plan{}, fmt.Errorf("build OpenTofu environment: %w", err)
	}
	now := time.Now
	if options.Now != nil {
		now = options.Now
	}
	random := rand.Read
	if options.Random != nil {
		random = options.Random
	}
	id, err := newRunID(now(), random)
	if err != nil {
		return output.Plan{}, fmt.Errorf("create run ID: %w", err)
	}
	record, err := CreateApplyPlan(ctx, PlanOptions{Prepare: runstate.Options{ID: id,
		RunsRoot: settings.Paths.Runs, CacheRoot: settings.Paths.Cache,
		Deployment: deployment, Lock: lock, Executable: executable}, Template: contract,
		Adapter: adapter, EngineVersion: version, CreatedAt: now(), Destroy: destroy, Credentials: broker,
		Policy: newPolicyGate(deployment, settings, options)})
	cleanupErr := err
	if err != nil && (record.RunID == "" || !credential.CleanupOnly(err)) {
		return output.Plan{}, err
	}
	intent := "apply"
	if destroy {
		intent = "destroy"
	}
	nextCommand := "ainfra apply "
	if destroy {
		nextCommand = "ainfra destroy "
	}
	successExitCode := 0
	result := output.Plan{Deployment: output.Deployment{Name: deployment.Metadata.Name, Root: deployment.Target.Root},
		RunID: record.RunID, Intent: intent, PlanDigest: record.Plan.Digest,
		TemplateDigest: record.Template.Digest, InputDigest: planInputDigest(record),
		EngineReport: output.EngineReport{Engine: "opentofu", Status: "succeeded", ExitCode: &successExitCode,
			Protocol: output.Protocol{Name: "opentofu-json-ui", Version: "1.2"}},
		Evidence:     []output.Evidence{{Kind: "plan-summary", Path: "plan.json", Sensitive: false}},
		NextCommands: []string{nextCommand + deployment.Metadata.Name + " --plan " + record.RunID}}
	if cleanupErr != nil {
		return result, &PlanFailure{Result: result, Cause: cleanupErr}
	}
	return result, nil
}

// tofuAdapter binds the executable and reads its version. The version query
// receives no credential.
func tofuAdapter(ctx context.Context, executable security.Executable, root string,
	options PlanHostOptions,
) (tofu.Adapter, string, error) {
	environment, err := buildTofuBaseEnvironment(options.ParentEnvironment)
	if err != nil {
		return tofu.Adapter{}, "", fmt.Errorf("build OpenTofu environment: %w", err)
	}
	adapter := tofu.Adapter{Executable: executable, Environment: environment, Run: engineRunner.Run}
	version, err := adapter.Version(ctx, root)
	if err != nil {
		return tofu.Adapter{}, "", fmt.Errorf("read OpenTofu version: %w", err)
	}
	return adapter, version, nil
}

func planInputDigest(record runstate.PlanRecord) string {
	contents, _ := json.Marshal(struct {
		Deployment runstate.NamedBinding   `json:"deployment"`
		Inputs     []runstate.InputBinding `json:"inputs"`
	}{record.Deployment, record.Inputs})
	digest := sha256.Sum256(contents)
	return "sha256:" + hex.EncodeToString(digest[:])
}

func resolvePlanConfiguration(request PlanRequest, root string, options PlanHostOptions) (config.Settings, error) {
	explicit := request.ConfigPath
	if explicit == "" {
		explicit = options.Environment["AINFRA_CONFIG"]
	}
	if explicit != "" && !filepath.IsAbs(explicit) {
		explicit = filepath.Join(options.WorkingDirectory, explicit)
	}
	files, err := config.Files(config.LocationOptions{GOOS: options.GOOS, HomeDirectory: options.HomeDirectory,
		XDGConfigHome: options.XDGConfigHome, DeploymentRoot: root, ExplicitPath: explicit})
	if err != nil {
		return config.Settings{}, err
	}
	effective, err := config.Resolve(config.ResolveOptions{Defaults: config.Defaults(options.CacheDirectory,
		options.RunDirectory), Files: files, Environment: options.Environment})
	if err != nil {
		return config.Settings{}, err
	}
	return effective.Settings, effective.Settings.Policy.Failure
}

func newRunID(now time.Time, read func([]byte) (int, error)) (string, error) {
	bytes := make([]byte, 16)
	if n, err := read(bytes); err != nil || n != len(bytes) {
		return "", errors.New("read complete random run identifier")
	}
	return now.UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(bytes), nil
}

// HostPlanOptions reads the closed host facts needed by local planning.
func HostPlanOptions() (PlanHostOptions, error) {
	working, err := os.Getwd()
	if err != nil {
		return PlanHostOptions{}, err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return PlanHostOptions{}, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return PlanHostOptions{}, err
	}
	return PlanHostOptions{WorkingDirectory: working, CacheDirectory: filepath.Join(cache, "ainfra"),
		RunDirectory: filepath.Join(home, ".local", "state", "ainfra", "runs"), HomeDirectory: home,
		XDGConfigHome: os.Getenv("XDG_CONFIG_HOME"), GOOS: runtime.GOOS,
		Environment: supportedEnvironment(), ParentEnvironment: os.Environ()}, nil
}

func snapshotArguments(prepared runstate.Prepared, deployment project.Deployment, engineDirectory string) ([]string, []string, error) {
	lookup := make(map[string]string, len(prepared.NativeInputs))
	for _, binding := range prepared.NativeInputs {
		lookup[binding.Path] = binding.SnapshotPath
	}
	convert := func(values []string) ([]string, error) {
		arguments := make([]string, len(values))
		for index, value := range values {
			snapshot, ok := lookup[filepath.ToSlash(value)]
			if !ok {
				return nil, fmt.Errorf("native input snapshot missing for %q", value)
			}
			relative, err := filepath.Rel(filepath.Join(prepared.Root, engineDirectory), filepath.Join(prepared.Root, filepath.FromSlash(snapshot)))
			if err != nil {
				return nil, err
			}
			arguments[index] = relative
		}
		return arguments, nil
	}
	backend, err := convert(deployment.Inputs.TofuBackendConfigFiles)
	if err != nil {
		return nil, nil, err
	}
	variables, err := convert(deployment.Inputs.TofuVariableFiles)
	return backend, variables, err
}
