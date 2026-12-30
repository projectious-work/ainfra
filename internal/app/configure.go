package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/projectious-work/ainfra/internal/ansible"
	"github.com/projectious-work/ainfra/internal/config"
	"github.com/projectious-work/ainfra/internal/credential"
	"github.com/projectious-work/ainfra/internal/inventory"
	lockfile "github.com/projectious-work/ainfra/internal/lock"
	"github.com/projectious-work/ainfra/internal/output"
	"github.com/projectious-work/ainfra/internal/project"
	"github.com/projectious-work/ainfra/internal/reconcile"
	runstate "github.com/projectious-work/ainfra/internal/run"
	"github.com/projectious-work/ainfra/internal/security"
	"github.com/projectious-work/ainfra/internal/template"
)

// ConfigureRequest selects a retained applied run and optional verification.
type ConfigureRequest struct {
	ArtifactRequest
	Check bool
}

// ConfigureFailure retains attributed terminal evidence for a failed runner.
type ConfigureFailure struct {
	Result output.Execution
	Cause  error
}

func (failure *ConfigureFailure) Error() string { return failure.Cause.Error() }
func (failure *ConfigureFailure) Unwrap() error { return failure.Cause }

// Configure runs the declared native playbook against generated inventory.
func Configure(ctx context.Context, request ConfigureRequest, options PlanHostOptions) (output.Execution, error) {
	deployment, contract, err := resolveArtifactApplicability(request.ArtifactRequest, options)
	if err != nil {
		return output.Execution{}, err
	}
	if contract.Ansible == nil || contract.Inventory == "none" {
		return output.Execution{}, errors.New("ansible configuration is not applicable to this infrastructure-only template")
	}
	if err := requireListedConfigure(deployment, request.ConfigPath, options); err != nil {
		return output.Execution{}, err
	}
	resolved, unlock, err := resolveLockedArtifactContext(ctx, request.ArtifactRequest, options)
	if err != nil {
		return output.Execution{}, err
	}
	defer func() { _ = unlock() }()
	return configureResolved(ctx, resolved, request.RunID, request.Check, options, nil)
}

func configureForDeployment(ctx context.Context, deployment project.Deployment,
	settings config.Settings, runID string, check bool, options PlanHostOptions,
	beforeExecute func() error,
) (output.Execution, error) {
	lock, err := lockfile.Read(filepath.Join(deployment.Target.Root, lockfile.Filename))
	if err != nil {
		return output.Execution{}, fmt.Errorf("read template lock: %w", err)
	}
	cachePath := filepath.Join(settings.Paths.Cache, "templates", "sha256",
		strings.TrimPrefix(lock.Template.Digest, "sha256:"))
	contract, err := template.LoadMaterialized(cachePath)
	if err != nil {
		return output.Execution{}, fmt.Errorf("load locked template: %w", err)
	}
	if contract.Ansible == nil || contract.Inventory == "none" {
		return output.Execution{}, errors.New("ansible configuration is not applicable to this infrastructure-only template")
	}
	unlock, err := (reconcile.FileLocker{}).Lock(deployment.Target.Root, project.ManifestName)
	if err != nil {
		return output.Execution{}, fmt.Errorf("acquire deployment operation lock: %w", err)
	}
	resolved, err := resolveArtifactContextForDeployment(ctx, deployment, settings, runID, options)
	if err != nil {
		_ = unlock()
		return output.Execution{}, fmt.Errorf("reverify run under operation lock: %w", err)
	}
	defer func() { _ = unlock() }()
	return configureResolved(ctx, resolved, runID, check, options, beforeExecute)
}

func configureResolved(ctx context.Context, resolved artifactContext, runID string,
	check bool, options PlanHostOptions, beforeExecute func() error,
) (output.Execution, error) {
	outputContents, err := readPrivateArtifact(resolved.reviewed.Root, "output.json", 16<<20)
	if err != nil {
		return output.Execution{}, fmt.Errorf("read validated output: %w", err)
	}
	standard, err := inventory.Parse(outputContents)
	if err != nil {
		return output.Execution{}, fmt.Errorf("revalidate retained output: %w", err)
	}
	if _, err := readPrivateArtifact(resolved.reviewed.Root, "inventory.yaml", 16<<20); err != nil {
		return output.Execution{}, fmt.Errorf("read generated inventory: %w", err)
	}
	expectedHosts := make([]string, 0, len(standard.Hosts))
	for name := range standard.Hosts {
		expectedHosts = append(expectedHosts, name)
	}
	sort.Strings(expectedHosts)
	runnerPath := resolved.settings.Executables.AnsibleRunner
	if runnerPath == "" {
		runnerPath, err = exec.LookPath("ansible-runner")
	}
	if err != nil {
		return output.Execution{}, fmt.Errorf("discover Ansible Runner executable: %w", err)
	}
	executable, err := security.ResolveExecutable(runnerPath)
	if err != nil {
		return output.Execution{}, fmt.Errorf("validate Ansible Runner executable: %w", err)
	}
	environment, err := buildAnsibleEnvironment(options.ParentEnvironment,
		resolved.reviewed.Root, resolved.deployment, standard)
	if err != nil {
		return output.Execution{}, fmt.Errorf("build Ansible environment: %w", err)
	}
	adapter := ansible.Adapter{Executable: executable, Environment: environment, Run: engineRunner.Run}
	version, err := adapter.Version(ctx, resolved.reviewed.Root)
	if err != nil {
		return output.Execution{}, fmt.Errorf("read Ansible Runner version: %w", err)
	}
	operation := "configure"
	if check {
		operation = "configure-check"
	}
	now := time.Now
	if options.Now != nil {
		now = options.Now
	}
	if err := runstate.RequireNotStarted(resolved.reviewed, operation); err != nil {
		return output.Execution{}, err
	}
	run := configureRun{resolved: resolved, adapter: adapter, runnerVersion: version, runID: runID,
		operation: operation, check: check, expectedHosts: expectedHosts, now: now, beforeExecute: beforeExecute}
	if options.deploy != nil {
		// Both stages of a deployment share one lease. The pipeline closes it.
		if options.deploy.configure == nil {
			if options.deploy.configure, err = resolved.acquire(ctx, credential.PhaseConfigure); err != nil {
				return output.Execution{}, err
			}
		}
		return run.execute(ctx, options.deploy.configure)
	}
	lease, err := resolved.acquire(ctx, credential.PhaseConfigure)
	if err != nil {
		return output.Execution{}, err
	}
	result, err := run.execute(ctx, lease)
	if cleanupErr := lease.Close(); cleanupErr != nil {
		if result.RunID == "" {
			return result, errors.Join(err, cleanupErr)
		}
		return result, &ConfigureFailure{Result: result, Cause: errors.Join(err, cleanupErr)}
	}
	return result, err
}

// configureRun is one prepared execution of Ansible Runner.
type configureRun struct {
	resolved                        artifactContext
	adapter                         ansible.Adapter
	runnerVersion, runID, operation string
	check                           bool
	expectedHosts                   []string
	now                             func() time.Time
	beforeExecute                   func() error
}

func (run configureRun) execute(ctx context.Context, lease *credential.Lease) (output.Execution, error) {
	resolved, operation, adapter, now := run.resolved, run.operation, run.adapter, run.now
	var err error
	if adapter.Environment, err = adapter.Environment.With(lease.Environment()); err != nil {
		return output.Execution{}, err
	}
	if run.beforeExecute != nil {
		if err := run.beforeExecute(); err != nil {
			return output.Execution{}, err
		}
	}
	privateData := filepath.Join("ansible-runner", operation)
	artifactDir := filepath.Join(privateData, "artifacts")
	for _, relative := range []string{privateData, artifactDir} {
		if err := os.MkdirAll(filepath.Join(resolved.reviewed.Root, relative), 0o700); err != nil {
			return output.Execution{}, fmt.Errorf("create Ansible Runner directory: %w", err)
		}
	}
	if err := writeRunnerVersion(resolved.reviewed.Root, privateData, run.runnerVersion); err != nil {
		return output.Execution{}, fmt.Errorf("retain Ansible Runner version: %w", err)
	}
	resolved.reviewed.Engine = &runstate.ToolIdentity{Name: "ansible-runner",
		Version: run.runnerVersion, ExecutableDigest: adapter.Executable.Digest()}
	if err := runstate.BeginOperation(resolved.reviewed, operation, now()); err != nil {
		return output.Execution{}, err
	}
	projectDir := filepath.Join("workspace", filepath.FromSlash(resolved.contract.Ansible.Directory))
	variableFiles := make([]string, len(resolved.deployment.Inputs.AnsibleVariableFiles))
	for index, path := range resolved.deployment.Inputs.AnsibleVariableFiles {
		variableFiles[index] = filepath.Join("inputs", filepath.FromSlash(path))
	}
	outcome, runErr := adapter.Configure(lease.Context(ctx), resolved.reviewed.Root, privateData,
		projectDir, "inventory.yaml", resolved.contract.Ansible.Playbook, artifactDir,
		variableFiles, run.check)
	if runErr == nil && run.check {
		runErr = ansible.VerifyConverged(outcome.Stats, run.expectedHosts)
	}
	lost := lease.Lost()
	if lost != nil {
		runErr = lost
	}
	state, status, executionOutcome := "succeeded", "succeeded", "succeeded"
	if runErr != nil {
		state, status, executionOutcome = "failed", "failed", "failed"
	}
	if lost != nil || errors.Is(runErr, context.Canceled) || outcome.Result.Cancelled || outcome.Result.Signalled {
		state, status, executionOutcome = "cancelled", "interrupted", "interrupted"
	}
	exitCode := outcome.Result.ExitCode
	var reportedExit *int
	if outcome.Result.Started && !outcome.Result.Signalled {
		reportedExit = &exitCode
	}
	result := output.Execution{Deployment: output.Deployment{Name: resolved.deployment.Metadata.Name,
		Root: resolved.deployment.Target.Root}, RunID: run.runID, Operation: operation,
		ExecutionOutcome: executionOutcome,
		EngineReports: []output.EngineReport{{Engine: "ansible-runner", Status: status,
			ExitCode: reportedExit, Protocol: output.Protocol{Name: "ansible-runner-events", Version: run.runnerVersion}}},
		Evidence: []output.Evidence{{Kind: "runner-artifacts", Engine: "ansible-runner",
			Path: filepath.ToSlash(artifactDir), Sensitive: true}},
		Recovery: output.Recovery{AutomaticRetryAllowed: false,
			InspectionRequired: executionOutcome == "interrupted", NextCommands: []string{}}}
	if eventErr := runstate.AppendOperationEvent(resolved.reviewed, operation, state, now(), reportedExit); eventErr != nil {
		result.ExecutionOutcome = "interrupted"
		result.EngineReports[0].Status = "interrupted"
		result.Recovery.InspectionRequired = true
		return result, &ConfigureFailure{Result: result, Cause: fmt.Errorf("record Ansible outcome: %w", eventErr)}
	}
	if runErr != nil {
		return result, &ConfigureFailure{Result: result, Cause: runErr}
	}
	return result, nil
}

func writeRunnerVersion(root, privateData, version string) error {
	file, err := security.CreatePrivateFile(root, filepath.Join(privateData, "version"))
	if err != nil {
		return err
	}
	_, writeErr := file.WriteString(version + "\n")
	return errors.Join(writeErr, file.Sync(), file.Close())
}

func buildAnsibleEnvironment(parent []string, reviewedRoot string, deployment project.Deployment, standard inventory.StandardOutput) (security.Environment, error) {
	ssh := false
	for _, host := range standard.Hosts {
		ssh = ssh || host.Connection.Type == "ssh"
	}
	explicit := map[string]string{"ANSIBLE_HOST_KEY_CHECKING": "True"}
	if ssh {
		if deployment.SSH.KnownHosts == "" {
			return security.Environment{}, errors.New("SSH inventory requires an independently populated known_hosts file")
		}
		knownHosts := filepath.Join(reviewedRoot, "inputs", filepath.FromSlash(deployment.SSH.KnownHosts))
		info, err := os.Stat(knownHosts)
		if err != nil || info.Size() == 0 {
			return security.Environment{}, errors.New("SSH inventory requires a populated bound known_hosts file")
		}
		explicit["ANSIBLE_SSH_ARGS"] = "-o StrictHostKeyChecking=yes -o UserKnownHostsFile=" + strconv.Quote(knownHosts)
	}
	return security.BuildEnvironment(parent,
		[]string{"HOME", "PATH", "LANG", "LC_ALL", "SSL_CERT_DIR", "SSL_CERT_FILE"}, explicit)
}
