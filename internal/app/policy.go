package app

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/projectious-work/ainfra/internal/config"
	"github.com/projectious-work/ainfra/internal/credential"
	"github.com/projectious-work/ainfra/internal/diagnostic"
	"github.com/projectious-work/ainfra/internal/policy"
	"github.com/projectious-work/ainfra/internal/project"
	runstate "github.com/projectious-work/ainfra/internal/run"
	"github.com/projectious-work/ainfra/internal/template"
	"github.com/projectious-work/ainfra/internal/tofu"
)

// policyGate asks the checks of the operator. Its zero value has no checks.
type policyGate struct{ gate policy.Gate }

func newPolicyGate(deployment project.Deployment, settings config.Settings, options PlanHostOptions) policyGate {
	return policyGate{gate: policy.Gate{Checks: settings.Policy, UntrustedRoots: untrustedRoots(deployment),
		Parent: options.ParentEnvironment, Redactor: options.Redactor, Now: options.Now}}
}

// decide returns nil only when every check of the gate allowed the plan. It
// reads the changes only when a check needs them.
func (value policyGate) decide(ctx context.Context, gate, root string, record runstate.PlanRecord,
	contract template.Contract, changes func() (tofu.Summary, []tofu.ResourceChange, error),
) error {
	if value.gate.Checks.Failure != nil {
		return value.gate.Checks.Failure
	}
	if len(value.gate.Checks.At(gate)) == 0 {
		return nil
	}
	summary, resources, err := changes()
	if err != nil {
		return &policy.Failure{Code: policy.CodeFailed,
			Message: fmt.Sprintf("the saved plan cannot be read for the policy checks: %s", err)}
	}
	input := policy.Input{Gate: gate, Intent: record.Intent, RunID: record.RunID,
		Deployment: policy.Deployment(record.Deployment),
		Template: policy.Template{Name: contract.Name, Version: contract.Version, Source: record.Template.Source,
			Commit: record.Template.Commit, Digest: record.Template.Digest},
		Inputs: make([]policy.InputFile, len(record.Inputs)), Engine: policy.Engine(record.Engine),
		Plan:            policy.Plan{Digest: record.Plan.Digest, Summary: summary, Resources: resources},
		CredentialSlots: make([]string, len(contract.Credentials))}
	// The path of a local template belongs to the computer of the operator.
	if strings.HasPrefix(input.Template.Source, "local:") {
		input.Template.Source = "local:"
	}
	for index, file := range record.Inputs {
		input.Inputs[index] = policy.InputFile(file)
	}
	for index, slot := range contract.Credentials {
		input.CredentialSlots[index] = slot.Name
	}
	slices.Sort(input.CredentialSlots)
	value.gate.RunRoot = root
	return value.gate.Evaluate(ctx, input)
}

// decideReviewed reads the changes again from the verified saved plan. The
// adapter has no credentials of the operation.
func (value policyGate) decideReviewed(ctx context.Context, gate string, reviewed runstate.Reviewed,
	contract template.Contract, adapter tofu.Adapter,
) error {
	return value.decide(ctx, gate, reviewed.Root, reviewed.Record, contract,
		func() (tofu.Summary, []tofu.ResourceChange, error) {
			directory := filepath.Join("workspace", filepath.FromSlash(contract.Tofu.Directory))
			planPath, err := filepath.Rel(filepath.Join(reviewed.Root, directory),
				filepath.Join(reviewed.Root, reviewed.Record.Plan.Path))
			if err != nil {
				return tofu.Summary{}, nil, err
			}
			summary, resources, _, err := adapter.ShowChanges(ctx, reviewed.Root, directory, planPath)
			return summary, resources, err
		})
}

// policyDiagnostics reports every refusal of a policy check, and credential
// failures that happened while the operation was stopped.
func policyDiagnostics(refusals []*policy.Failure, failures []*credential.Failure, component string) (
	[]diagnostic.Diagnostic, int, bool,
) {
	diagnostics := make([]diagnostic.Diagnostic, 0, len(refusals)+len(failures))
	exit := 0
	for _, refusal := range refusals {
		diagnostics = append(diagnostics, diagnostic.Diagnostic{Code: refusal.Code,
			Severity: diagnostic.SeverityError, Message: refusal.Message, Component: "policy",
			NextAction: refusal.Next()})
		exit = max(exit, refusal.ExitCode())
	}
	for _, failure := range failures {
		diagnostics = append(diagnostics, diagnostic.Diagnostic{Code: failure.Code,
			Severity: diagnostic.SeverityError, Message: failure.Message, Component: component,
			NextAction: failure.Next})
		exit = max(exit, failure.ExitCode())
	}
	return diagnostics, exit, false
}
