package app

import (
	"context"
	"errors"

	"github.com/projectious-work/ainfra/internal/config"
	"github.com/projectious-work/ainfra/internal/credential"
	childexec "github.com/projectious-work/ainfra/internal/exec"
	"github.com/projectious-work/ainfra/internal/output"
	"github.com/projectious-work/ainfra/internal/project"
	runstate "github.com/projectious-work/ainfra/internal/run"
	"github.com/projectious-work/ainfra/internal/security"
	"github.com/projectious-work/ainfra/internal/source"
	"github.com/projectious-work/ainfra/internal/template"
)

// engineRunner gives an interrupted engine time to finish running requests.
var engineRunner = childexec.Runner{CancellationGrace: credential.InterruptGrace}

// PlanFailure retains a published plan whose credentials could not be removed.
type PlanFailure struct {
	Result output.Plan
	Cause  error
}

func (failure *PlanFailure) Error() string { return failure.Cause.Error() }
func (failure *PlanFailure) Unwrap() error { return failure.Cause }

// ArtifactFailure retains a published artifact whose credentials could not be
// removed.
type ArtifactFailure struct {
	Result output.Artifact
	Cause  error
}

func (failure *ArtifactFailure) Error() string { return failure.Cause.Error() }
func (failure *ArtifactFailure) Unwrap() error { return failure.Cause }

// deployStages is the state that the stages of one deployment share.
type deployStages struct {
	// configure stays open from the configure stage to the check stage.
	configure *credential.Lease
}

// checkCredentialConfiguration refuses profiles from an untrusted place and
// invalid profiles, also when no slot uses them.
func checkCredentialConfiguration(deployment project.Deployment, credentials config.Credentials) error {
	untrusted := []string{deployment.Target.Root}
	reference, err := source.Parse(deployment.Template.Source, deployment.Template.Ref)
	if err == nil && reference.Kind == source.KindLocal {
		if resolved, resolveErr := source.ResolveLocal(reference, deployment.Target.Root); resolveErr == nil {
			untrusted = append(untrusted, resolved.Path)
		}
	}
	for _, path := range credentials.Files {
		if err := credential.CheckProfileSource(path, untrusted...); err != nil {
			return err
		}
	}
	return credentials.Failure
}

func credentialBroker(deployment project.Deployment, contract template.Contract,
	settings config.Settings, options PlanHostOptions,
) (*credential.Broker, error) {
	if err := checkCredentialConfiguration(deployment, settings.Credentials); err != nil {
		return nil, err
	}
	return credential.New(contract.Credentials, deployment.CredentialBindings,
		settings.Credentials.Profiles, credential.Host{Parent: options.ParentEnvironment,
			SOPSPath: settings.Executables.SOPS, RunsRoot: settings.Paths.Runs,
			DeploymentRoot: deployment.Target.Root, Redactor: options.Redactor})
}

// engineEnvironment keeps the environment of ainfra@v1 for a template without
// slots. With slots, OpenTofu receives only declared credentials.
func engineEnvironment(parent []string, broker *credential.Broker) (security.Environment, error) {
	if broker.Active() {
		return buildTofuBaseEnvironment(parent)
	}
	return buildTofuEnvironment(parent)
}

// acquireReviewed obtains the credentials of a phase, compares them with the
// reviewed plan, and checks the credentials of later phases without using them.
func acquireReviewed(ctx context.Context, broker *credential.Broker, record runstate.PlanRecord,
	phase string, later []string,
) (*credential.Lease, error) {
	if err := broker.Compare(record.Credentials, nil); err != nil {
		return nil, err
	}
	if err := broker.Require(ctx, append([]string{phase}, later...)); err != nil {
		return nil, err
	}
	checked, err := broker.Check(ctx, later, []string{phase})
	if err != nil {
		return nil, err
	}
	if err := broker.Compare(record.Credentials, checked); err != nil {
		return nil, err
	}
	lease, err := broker.Acquire(ctx, phase)
	if err != nil {
		return nil, err
	}
	if err := broker.Compare(record.Credentials, lease.Bindings); err != nil {
		return nil, errors.Join(err, lease.Close())
	}
	return lease, nil
}

// laterDeployPhases returns the phases that follow apply in a deployment.
func laterDeployPhases(contract template.Contract) []string {
	if contract.Inventory == "none" {
		return nil
	}
	return []string{credential.PhaseOutput, credential.PhaseConfigure}
}
