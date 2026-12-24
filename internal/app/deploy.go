package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/projectious-work/ainfra/internal/config"
	"github.com/projectious-work/ainfra/internal/credential"
	"github.com/projectious-work/ainfra/internal/output"
	"github.com/projectious-work/ainfra/internal/project"
	runstate "github.com/projectious-work/ainfra/internal/run"
	"github.com/projectious-work/ainfra/internal/template"
)

// DeployRequest selects one exact reviewed plan for the complete applicable
// deployment pipeline.
type DeployRequest struct{ ApplyRequest }

// DeployFailure retains completed-stage evidence when a later stage fails.
type DeployFailure struct {
	Result output.Execution
	Cause  error
}

func (failure *DeployFailure) Error() string { return failure.Cause.Error() }
func (failure *DeployFailure) Unwrap() error { return failure.Cause }

// Deploy applies, collects output, generates inventory, configures, and then
// independently verifies configuration convergence.
func Deploy(ctx context.Context, request DeployRequest, options PlanHostOptions) (output.Execution, error) {
	deployment, settings, err := selectReviewedDeployment(request.ApplyRequest, options)
	if err != nil {
		return output.Execution{}, err
	}
	return deployForDeploymentWithHook(ctx, deployment, settings, request.PlanID, options, nil)
}

func deployForDeploymentWithHook(ctx context.Context, deployment project.Deployment,
	settings config.Settings, planID string, options PlanHostOptions,
	beforeExecute func() error,
) (output.Execution, error) {
	options.deploy = &deployStages{}
	applied, applyErr := applyForDeploymentWithHook(ctx, deployment, settings, planID, options, beforeExecute)
	var failure *ApplyFailure
	if applyErr != nil && !errors.As(applyErr, &failure) {
		return applied, applyErr
	}
	result := output.Execution{Deployment: applied.Deployment, RunID: applied.RunID,
		Operation: "deploy", ExecutionOutcome: applied.ExecutionOutcome,
		EngineReports: slices.Clone(applied.EngineReports), Evidence: slices.Clone(applied.Evidence),
		Recovery: applied.Recovery}
	if applyErr != nil && !credential.CleanupOnly(applyErr) {
		return result, &DeployFailure{Result: result, Cause: applyErr}
	}
	contract, err := loadTemplateContractForDeployment(deployment, settings)
	if err != nil {
		return failedDeploy(result, errors.Join(err, applyErr))
	}
	pipeline := deployPipeline{
		collect: func() (output.Artifact, error) {
			return collectOutputForDeployment(ctx, deployment, settings, planID, options, beforeExecute)
		},
		generate: func() (output.Artifact, error) {
			return generateInventoryForDeployment(ctx, deployment, settings, planID, options, beforeExecute)
		},
		configure: func(check bool) (output.Execution, error) {
			return configureForDeployment(ctx, deployment, settings, planID, check, options, beforeExecute)
		},
		release: func() error { return options.deploy.configure.Close() },
		recordFailure: func(operation string) error {
			now := time.Now
			if options.Now != nil {
				now = options.Now
			}
			return runstate.RecordStageFailure(filepath.Join(settings.Paths.Runs, planID), operation, now())
		},
	}
	return pipeline.run(result, contract, applyErr)
}

// deployPipeline holds the stages that follow a successful apply.
type deployPipeline struct {
	collect, generate func() (output.Artifact, error)
	configure         func(check bool) (output.Execution, error)
	release           func() error
	recordFailure     func(operation string) error
}

// run executes the stages in order. A failed removal of credentials after one
// stage stops the next one. cleanupErr is such a failure after apply.
func (pipeline deployPipeline) run(result output.Execution, contract template.Contract, cleanupErr error) (output.Execution, error) {
	if contract.Inventory == "none" {
		result.Stages = notApplicableDeployStages("template declares inventory mode none")
		if cleanupErr != nil {
			return result, &DeployFailure{Result: result, Cause: cleanupErr}
		}
		return result, nil
	}
	artifactStage := func(operation string, collect func() (output.Artifact, error)) (error, error) {
		artifact, err := collect()
		if err != nil && !credential.CleanupOnly(err) {
			return fmt.Errorf("%s: %w", operation, err), nil
		}
		result.Evidence = append(result.Evidence, *artifact.Artifact)
		return nil, err
	}
	configureStage := func(operation string, check bool) (error, error) {
		configured, err := pipeline.configure(check)
		if err != nil {
			return fmt.Errorf("%s: %w", operation, err), nil
		}
		result.EngineReports = append(result.EngineReports, configured.EngineReports...)
		result.Evidence = append(result.Evidence, configured.Evidence...)
		return nil, nil
	}
	stages := []struct {
		operation string
		run       func(operation string) (failure, cleanup error)
	}{
		{"output", func(operation string) (error, error) { return artifactStage(operation, pipeline.collect) }},
		{"inventory", func(operation string) (error, error) { return artifactStage(operation, pipeline.generate) }},
		{"configure", func(operation string) (error, error) { return configureStage(operation, false) }},
		{"configure-check", func(operation string) (error, error) { return configureStage(operation, true) }},
	}
	for _, stage := range stages {
		failure := cleanupErr
		if failure == nil {
			failure, cleanupErr = stage.run(stage.operation)
		}
		if failure != nil {
			result.Stages = append(result.Stages, output.StageReport{Operation: stage.operation,
				Applicability: "applicable", Status: "failed"})
			return failedDeploy(result, errors.Join(failure, pipeline.recordFailure(stage.operation), pipeline.release()))
		}
		result.Stages = append(result.Stages, output.StageReport{Operation: stage.operation,
			Applicability: "applicable", Status: "succeeded"})
	}
	if err := pipeline.release(); err != nil {
		return result, &DeployFailure{Result: result, Cause: err}
	}
	return result, nil
}

func notApplicableDeployStages(reason string) []output.StageReport {
	stages := make([]output.StageReport, 0, 4)
	for _, operation := range []string{"output", "inventory", "configure", "configure-check"} {
		stages = append(stages, output.StageReport{Operation: operation,
			Applicability: "not-applicable", Status: "not-applicable", Reason: reason})
	}
	return stages
}

func failedDeploy(result output.Execution, err error) (output.Execution, error) {
	result.ExecutionOutcome = "failed"
	var configure *ConfigureFailure
	if credential.Has(err, credential.CodeLost) ||
		errors.As(err, &configure) && configure.Result.ExecutionOutcome == "interrupted" {
		result.ExecutionOutcome = "interrupted"
	}
	result.Recovery.InspectionRequired = true
	return result, &DeployFailure{Result: result, Cause: err}
}
