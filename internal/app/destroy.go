package app

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/projectious-work/ainfra/internal/config"
	"github.com/projectious-work/ainfra/internal/credential"
	lockfile "github.com/projectious-work/ainfra/internal/lock"
	"github.com/projectious-work/ainfra/internal/output"
	"github.com/projectious-work/ainfra/internal/policy"
	"github.com/projectious-work/ainfra/internal/project"
	"github.com/projectious-work/ainfra/internal/reconcile"
	runstate "github.com/projectious-work/ainfra/internal/run"
	"github.com/projectious-work/ainfra/internal/security"
	"github.com/projectious-work/ainfra/internal/template"
)

// DestroyRequest selects one exact reviewed destroy plan.
type DestroyRequest = ApplyRequest

// DestroyFailure retains a terminal result for a failed or interrupted child.
type DestroyFailure struct {
	Result output.Execution
	Cause  error
}

func (failure *DestroyFailure) Error() string { return failure.Cause.Error() }
func (failure *DestroyFailure) Unwrap() error { return failure.Cause }

// Destroy reverifies and executes only the exact reviewed destroy plan.
func Destroy(ctx context.Context, request DestroyRequest, options PlanHostOptions) (output.Execution, error) {
	if request.PlanID == "" {
		return output.Execution{}, errors.New("--plan requires an exact reviewed destroy plan ID")
	}
	environmentPath := options.Environment["AINFRA_PROJECT"]
	if request.Target != "" && (request.ProjectPath != "" || environmentPath != "") {
		return output.Execution{}, errors.New("deployment TARGET conflicts with another project selection")
	}
	deployment, err := project.Load(project.ResolveOptions{WorkingDirectory: options.WorkingDirectory,
		ExplicitPath: request.Target, ProjectPath: request.ProjectPath, EnvironmentPath: environmentPath})
	if err != nil {
		return output.Execution{}, fmt.Errorf("load deployment contract: %w", err)
	}
	settings, err := resolvePlanConfiguration(PlanRequest{ConfigPath: request.ConfigPath},
		deployment.Target.Root, options)
	if err != nil {
		return output.Execution{}, fmt.Errorf("resolve destroy configuration: %w", err)
	}
	return destroyForDeployment(ctx, deployment, settings, request.PlanID, options)
}

func destroyForDeployment(ctx context.Context, deployment project.Deployment,
	settings config.Settings, planID string, options PlanHostOptions,
) (output.Execution, error) {
	return destroyForDeploymentWithHook(ctx, deployment, settings, planID, options, nil)
}

func destroyForDeploymentWithHook(ctx context.Context, deployment project.Deployment,
	settings config.Settings, planID string, options PlanHostOptions,
	beforeExecute func() error,
) (output.Execution, error) {
	tofuPath := settings.Executables.Tofu
	var err error
	if tofuPath == "" {
		tofuPath, err = exec.LookPath("tofu")
		if err != nil {
			return output.Execution{}, fmt.Errorf("discover OpenTofu executable: %w", err)
		}
	}
	executable, err := security.ResolveExecutable(tofuPath)
	if err != nil {
		return output.Execution{}, fmt.Errorf("validate OpenTofu executable: %w", err)
	}
	adapter, version, err := tofuAdapter(ctx, executable, deployment.Target.Root, options)
	if err != nil {
		return output.Execution{}, err
	}
	unlock, err := (reconcile.FileLocker{}).Lock(deployment.Target.Root, project.ManifestName)
	if err != nil {
		return output.Execution{}, fmt.Errorf("acquire deployment operation lock: %w", err)
	}
	defer func() { _ = unlock() }()
	deployment, err = project.Load(project.ResolveOptions{ProjectPath: deployment.Target.Root})
	if err != nil {
		return output.Execution{}, fmt.Errorf("reload deployment under operation lock: %w", err)
	}
	lock, err := lockfile.Read(filepath.Join(deployment.Target.Root, lockfile.Filename))
	if err != nil {
		return output.Execution{}, fmt.Errorf("read template lock: %w", err)
	}
	ainfra, err := runningProgram(options.AinfraVersion)
	if err != nil {
		return output.Execution{}, err
	}
	reviewed, err := runstate.LoadReviewedIntent(runstate.ReviewOptions{ID: planID,
		RunsRoot: settings.Paths.Runs, CacheRoot: settings.Paths.Cache,
		Deployment: deployment, Lock: lock, Executable: executable, EngineVersion: version,
		Ainfra: ainfra, PlanDigest: options.approvedPlan}, "destroy")
	if err != nil {
		return output.Execution{}, fmt.Errorf("reverify reviewed destroy plan: %w", err)
	}
	cachePath := filepath.Join(settings.Paths.Cache, "templates", "sha256",
		reviewed.Record.Template.Digest[len("sha256:"):])
	contract, err := template.LoadMaterialized(cachePath)
	if err != nil {
		return output.Execution{}, fmt.Errorf("load reviewed template contract: %w", err)
	}
	broker, err := credentialBroker(deployment, contract, settings, options)
	if err != nil {
		return output.Execution{}, err
	}
	adapter.Environment, err = engineEnvironment(options.ParentEnvironment, broker)
	if err != nil {
		return output.Execution{}, fmt.Errorf("build OpenTofu environment: %w", err)
	}
	if err := runstate.RequireNotStarted(reviewed, "destroy"); err != nil {
		return output.Execution{}, err
	}
	if err := newPolicyGate(deployment, settings, options).decideReviewed(ctx, policy.GateDestroy,
		reviewed, contract, adapter); err != nil {
		return output.Execution{}, err
	}
	lease, err := acquireReviewed(ctx, broker, reviewed.Record, credential.PhaseDestroy, nil)
	if err != nil {
		return output.Execution{}, err
	}
	if beforeExecute != nil {
		if err := beforeExecute(); err != nil {
			return output.Execution{}, errors.Join(
				fmt.Errorf("authorize reviewed destroy execution: %w", err), lease.Close())
		}
	}
	return ExecuteReviewedDestroy(ctx, ApplyExecutionOptions{Reviewed: reviewed,
		Deployment: deployment, Template: contract, Adapter: adapter, Lease: lease, Now: options.Now})
}

// ExecuteReviewedDestroy applies the saved destroy plan without generating a
// new plan or reading OpenTofu state.
func ExecuteReviewedDestroy(ctx context.Context, options ApplyExecutionOptions) (output.Execution, error) {
	now := time.Now
	if options.Now != nil {
		now = options.Now
	}
	reviewed, deployment := options.Reviewed, options.Deployment
	directory := filepath.Join("workspace", filepath.FromSlash(options.Template.Tofu.Directory))
	planPath, err := filepath.Rel(filepath.Join(reviewed.Root, directory),
		filepath.Join(reviewed.Root, reviewed.Record.Plan.Path))
	if err != nil {
		return output.Execution{}, errors.Join(err, options.Lease.Close())
	}
	adapter := options.Adapter
	adapter.Environment, err = adapter.Environment.With(options.Lease.Environment())
	if err != nil {
		return output.Execution{}, errors.Join(err, options.Lease.Close())
	}
	evidenceIO, closeEvidence, err := openTofuEvidence(reviewed.Root)
	if err != nil {
		return output.Execution{}, errors.Join(
			fmt.Errorf("create private OpenTofu evidence: %w", err), options.Lease.Close())
	}
	if err := runstate.AppendDestroyEvent(reviewed, "started", now(), nil); err != nil {
		_ = closeEvidence()
		return output.Execution{}, errors.Join(
			fmt.Errorf("record destroy start: %w", err), options.Lease.Close())
	}
	adapter.EvidenceIO = evidenceIO
	outcome, destroyErr := adapter.Apply(options.Lease.Context(ctx), reviewed.Root, directory, planPath)
	destroyErr = errors.Join(destroyErr, closeEvidence())
	lost := options.Lease.Lost()
	if lost != nil {
		destroyErr = lost
	}
	state, executionOutcome, status := "succeeded", "succeeded", "succeeded"
	if destroyErr != nil {
		state, executionOutcome, status = "failed", "failed", "failed"
		if lost != nil || errors.Is(destroyErr, context.Canceled) || outcome.Result.Cancelled || outcome.Result.Signalled {
			state, executionOutcome, status = "cancelled", "interrupted", "interrupted"
		}
	}
	exitCode := outcome.Result.ExitCode
	var reportedExit *int
	if outcome.Result.Started && !outcome.Result.Signalled {
		reportedExit = &exitCode
	}
	result := output.Execution{Deployment: output.Deployment{Name: deployment.Metadata.Name,
		Root: deployment.Target.Root}, RunID: reviewed.Record.RunID, Operation: "destroy",
		ExecutionOutcome: executionOutcome,
		EngineReports: []output.EngineReport{{Engine: "opentofu", Status: status,
			ExitCode: reportedExit, Protocol: output.Protocol{Name: "opentofu-json-ui", Version: "1.2"}}},
		Evidence: []output.Evidence{{Kind: "run-events", Path: "events.jsonl", Sensitive: false},
			{Kind: "raw-engine-stream", Engine: "opentofu", Path: "opentofu.stdout", Sensitive: true},
			{Kind: "raw-engine-stream", Engine: "opentofu", Path: "opentofu.stderr", Sensitive: true}},
		Recovery: output.Recovery{AutomaticRetryAllowed: false,
			InspectionRequired: executionOutcome == "interrupted", NextCommands: []string{}}}
	if eventErr := runstate.AppendDestroyEvent(reviewed, state, now(), reportedExit); eventErr != nil {
		result.ExecutionOutcome = "interrupted"
		result.EngineReports[0].Status = "interrupted"
		result.Recovery.InspectionRequired = true
		result.Recovery.NextCommands = []string{"ainfra doctor run " + deployment.Metadata.Name}
		return result, &DestroyFailure{Result: result,
			Cause: errors.Join(fmt.Errorf("record destroy outcome after execution: %w", eventErr), options.Lease.Close())}
	}
	if executionOutcome == "interrupted" {
		if eventErr := runstate.AppendDestroyEvent(reviewed, "inspection-required", now(), reportedExit); eventErr != nil {
			result.Recovery.NextCommands = []string{"ainfra doctor run " + deployment.Metadata.Name}
			return result, &DestroyFailure{Result: result,
				Cause: errors.Join(fmt.Errorf("record destroy inspection requirement: %w", eventErr), options.Lease.Close())}
		}
		result.Recovery.NextCommands = []string{"ainfra doctor run " + deployment.Metadata.Name}
	}
	cleanupErr := options.Lease.Close()
	if err := errors.Join(destroyErr, cleanupErr); err != nil {
		return result, &DestroyFailure{Result: result, Cause: err}
	}
	return result, nil
}
