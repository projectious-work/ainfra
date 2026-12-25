package app

import (
	"context"
	"errors"

	"github.com/projectious-work/ainfra/internal/catalog"
	"github.com/projectious-work/ainfra/internal/config"
	"github.com/projectious-work/ainfra/internal/credential"
	"github.com/projectious-work/ainfra/internal/diagnostic"
	"github.com/projectious-work/ainfra/internal/doctor"
	"github.com/projectious-work/ainfra/internal/document"
	childexec "github.com/projectious-work/ainfra/internal/exec"
	"github.com/projectious-work/ainfra/internal/output"
	"github.com/projectious-work/ainfra/internal/policy"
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
	if err := checkCredentialSources(deployment, credentials); err != nil {
		return err
	}
	return credentials.Failure
}

// untrustedRoots returns the directories that a project controls.
func untrustedRoots(deployment project.Deployment) []string {
	untrusted := []string{deployment.Target.Root}
	reference, err := source.Parse(deployment.Template.Source, deployment.Template.Ref)
	if err == nil && reference.Kind == source.KindLocal {
		if resolved, resolveErr := source.ResolveLocal(reference, deployment.Target.Root); resolveErr == nil {
			untrusted = append(untrusted, resolved.Path)
		}
	}
	return untrusted
}

func checkCredentialSources(deployment project.Deployment, credentials config.Credentials) error {
	untrusted := untrustedRoots(deployment)
	for _, path := range credentials.Files {
		if err := credential.CheckProfileSource(path, untrusted...); err != nil {
			return err
		}
	}
	return nil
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

// refusal is one failure of an export with exactly one stable diagnostic.
type refusal interface {
	error
	DiagnosticCode() string
	ExitCode() int
	Next() string
}

// FailureDiagnostics lists what an operation has to report. Every credential
// failure keeps its own code; base describes the remaining causes. It returns
// the highest exit code of the credential failures and whether base applies.
func FailureDiagnostics(err error, base diagnostic.Diagnostic) ([]diagnostic.Diagnostic, int, bool) {
	var refused refusal
	if errors.As(err, &refused) {
		base.Code, base.Message, base.NextAction = refused.DiagnosticCode(), refused.Error(), refused.Next()
		return []diagnostic.Diagnostic{base}, refused.ExitCode(), false
	}
	var listed *catalog.Failure
	if errors.As(err, &listed) {
		base.Code, base.Message, base.NextAction = listed.Code, listed.Message, listed.Next()
		return []diagnostic.Diagnostic{base}, listed.ExitCode(), false
	}
	if located, others := document.Errors(err); len(located) > 0 {
		return positionedDiagnostics(located, others, base)
	}
	failures, other := credential.Failures(err)
	if refusals := policy.Failures(err); len(refusals) > 0 {
		return policyDiagnostics(refusals, failures, base.Component)
	}
	diagnostics := make([]diagnostic.Diagnostic, 0, len(failures)+1)
	if other || len(failures) == 0 {
		diagnostics = append(diagnostics, base)
	}
	exit := 0
	for _, failure := range failures {
		diagnostics = append(diagnostics, diagnostic.Diagnostic{Code: failure.Code,
			Severity: diagnostic.SeverityError, Message: failure.Message,
			Component: base.Component, NextAction: failure.Next})
		exit = max(exit, failure.ExitCode())
	}
	return diagnostics, exit, len(diagnostics) > len(failures)
}

// positionedDiagnostics reports every problem of a refused file at its place,
// and then the causes that have none.
func positionedDiagnostics(located []*document.Error, others []error, base diagnostic.Diagnostic) (
	[]diagnostic.Diagnostic, int, bool,
) {
	diagnostics := make([]diagnostic.Diagnostic, 0, len(located))
	exit, baseApplies := 0, false
	for _, problem := range located {
		value := base
		value.Path, value.Line, value.Column = problem.Path, problem.Line, problem.Column
		value.Message = problem.Cause.Error()
		if failures, _ := credential.Failures(problem); len(failures) > 0 {
			value.Code, value.NextAction = failures[0].Code, failures[0].Next
			exit = max(exit, failures[0].ExitCode())
		} else {
			baseApplies = true
		}
		diagnostics = append(diagnostics, value)
	}
	for _, other := range others {
		base.Message = other.Error()
		values, otherExit, otherApplies := FailureDiagnostics(other, base)
		diagnostics = append(diagnostics, values...)
		exit, baseApplies = max(exit, otherExit), baseApplies || otherApplies
	}
	return diagnostics, exit, baseApplies
}

// credentialInspection holds the facts for the credential checks of doctor.
type credentialInspection struct {
	settings config.Settings
	// projectProfiles reports profiles in the configuration of the project.
	projectProfiles bool
	parent          []string
}

func (inspection credentialInspection) facts(ctx context.Context, deployment project.Deployment,
	template credentialTemplate,
) []doctor.DeploymentFact {
	credentials := inspection.settings.Credentials
	sourceFailure := checkCredentialSources(deployment, credentials)
	if inspection.projectProfiles {
		sourceFailure = credential.ErrProjectProfiles()
	}
	findings := credential.Inspect(ctx, credential.Inspection{Locked: template.locked,
		Slots: template.slots, SlotsFailure: template.failure, Bindings: deployment.CredentialBindings,
		Profiles: credentials.Profiles, ProfilesFailure: credentials.Failure, SourceFailure: sourceFailure,
		Configured: len(credentials.Files) > 0 || inspection.projectProfiles,
		SOPSPath:   inspection.settings.Executables.SOPS, Parent: inspection.parent})
	facts := make([]doctor.DeploymentFact, len(findings))
	for index, finding := range findings {
		facts[index] = doctor.DeploymentFact{ID: finding.Check, Code: finding.Code,
			Component: "credentials", Status: finding.Status, Message: finding.Message,
			NextAction: finding.Next}
	}
	return facts
}

// credentialTemplate is what doctor knows about the slots of the template.
type credentialTemplate struct {
	locked  bool
	slots   []credential.Slot
	failure error
}

// lockedCredentialTemplate reads the slots only from a template that every
// earlier check accepted.
func lockedCredentialTemplate(facts []doctor.DeploymentFact) credentialTemplate {
	for _, fact := range facts {
		if fact.ID != "template.digest" || fact.Status != "pass" {
			continue
		}
		contract, err := template.LoadMaterialized(fact.Path)
		if err != nil {
			if credential.Has(err, credential.CodeContract) {
				return credentialTemplate{failure: err}
			}
			return credentialTemplate{}
		}
		return credentialTemplate{locked: true, slots: contract.Credentials}
	}
	return credentialTemplate{}
}
