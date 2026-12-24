package app

import (
	"errors"
	"time"

	runstate "github.com/projectious-work/ainfra/internal/run"
	"github.com/projectious-work/ainfra/internal/tofu"
)

// Operation states. Unresolved means that no conclusive outcome was recorded:
// the operation still runs, or it was interrupted.
const (
	MCPOperationPlanned    = "planned"
	MCPOperationSucceeded  = "succeeded"
	MCPOperationFailed     = "failed"
	MCPOperationUnresolved = "unresolved"
)

// MCPOperation is the durable state of one reviewed operation. It depends only
// on retained evidence, never on the MCP session that started it.
type MCPOperation struct {
	OperationID        string                 `json:"operationId"`
	Intent             string                 `json:"intent"`
	State              string                 `json:"state"`
	PlanDigest         string                 `json:"planDigest"`
	CreatedAt          string                 `json:"createdAt,omitempty"`
	Stages             []MCPOperationStage    `json:"stages"`
	Approvals          []MCPOperationApproval `json:"approvals"`
	InspectionRequired bool                   `json:"inspectionRequired"`
}

// MCPOperationStage is one recorded lifecycle event.
type MCPOperationStage struct {
	Stage      string `json:"stage"`
	State      string `json:"state"`
	OccurredAt string `json:"occurredAt"`
}

// MCPOperationApproval attributes one consumed approval.
type MCPOperationApproval struct {
	Operation       string `json:"operation"`
	AuthorizationID string `json:"authorizationId"`
	Caller          string `json:"caller"`
	Issuer          string `json:"issuer"`
	RecordedAt      string `json:"recordedAt"`
	CorrelationID   string `json:"correlationId,omitempty"`
}

// MCPPlanExplanation states the facts of one saved plan. It is derived and
// never replaces the plan or its review.
type MCPPlanExplanation struct {
	Source         MCPPlanSource `json:"source"`
	State          string        `json:"state"`
	Effect         string        `json:"effect"`
	Changes        tofu.Summary  `json:"changes"`
	TemplateSource string        `json:"templateSource"`
	TemplateDigest string        `json:"templateDigest"`
	Inputs         []string      `json:"inputs"`
	Authoritative  bool          `json:"authoritative"`
	Limits         []string      `json:"limits"`
}

// MCPPlanSource identifies the saved plan that an explanation describes.
type MCPPlanSource struct {
	RunID      string `json:"runId"`
	Intent     string `json:"intent"`
	PlanDigest string `json:"planDigest"`
}

var planExplanationLimits = []string{
	"Counts only: resource addresses, attributes, and values are omitted because they can contain secrets.",
	"An approver must review the saved plan itself. This explanation authorizes nothing.",
	"The provider may have changed since planning.",
}

// InspectOperation returns the retained state of a run ID, or of the plan ID of
// an authoring, template, or reconciliation change.
func (session MCPServeSession) InspectOperation(operationID string) (MCPOperation, error) {
	if !validAuthorizationID(operationID) {
		return MCPOperation{}, errors.New("operation ID is invalid")
	}
	local, err := runstate.LocalOperations(session.runsRoot, session.Project.Root, operationID)
	if err != nil {
		return MCPOperation{}, err
	}
	if len(local) > 0 {
		return localOperation(operationID, local), nil
	}
	if !session.DeploymentBound() {
		return MCPOperation{}, errors.New("no approved operation has this ID")
	}
	saved, err := runstate.LoadSavedPlan(session.runsRoot, operationID, session.Project.Name)
	if err != nil {
		return MCPOperation{}, err
	}
	operation := MCPOperation{OperationID: operationID, Intent: saved.Record.Intent,
		PlanDigest: saved.Record.Plan.Digest, CreatedAt: saved.Run.CreatedAt,
		State: savedPlanState(saved), InspectionRequired: runstate.Unresolved(saved.Events),
		Stages:    make([]MCPOperationStage, len(saved.Events)),
		Approvals: make([]MCPOperationApproval, len(saved.Authorizations))}
	for index, event := range saved.Events {
		operation.Stages[index] = MCPOperationStage{Stage: event.Operation, State: event.State, OccurredAt: event.OccurredAt}
	}
	for index, record := range saved.Authorizations {
		operation.Approvals[index] = operationApproval(record)
	}
	return operation, nil
}

func localOperation(operationID string, attempts []runstate.LocalOperation) MCPOperation {
	operation := MCPOperation{OperationID: operationID, Intent: attempts[0].Operation,
		PlanDigest: attempts[0].PlanDigest, State: MCPOperationFailed,
		Stages: []MCPOperationStage{}, Approvals: make([]MCPOperationApproval, len(attempts))}
	for index, attempt := range attempts {
		operation.Approvals[index] = operationApproval(attempt.AuthorizationRecord)
		switch {
		case attempt.Outcome == "":
			operation.State, operation.InspectionRequired = MCPOperationUnresolved, true
		case attempt.Outcome == MCPOperationSucceeded && !operation.InspectionRequired:
			operation.State = MCPOperationSucceeded
		}
	}
	return operation
}

func operationApproval(record runstate.AuthorizationRecord) MCPOperationApproval {
	return MCPOperationApproval{Operation: record.Operation, AuthorizationID: record.AuthorizationID,
		Caller: record.Caller, Issuer: record.Issuer, RecordedAt: record.RecordedAt,
		CorrelationID: record.CorrelationID}
}

func savedPlanState(saved runstate.SavedPlan) string {
	switch {
	case len(saved.Events) == 0 && len(saved.Authorizations) == 0:
		return MCPOperationPlanned
	case len(saved.Events) == 0:
		// Approved, but the engine never started.
		return MCPOperationFailed
	case runstate.Unresolved(saved.Events):
		return MCPOperationUnresolved
	default:
		return saved.Events[len(saved.Events)-1].State
	}
}

// ExplainPlan returns the sanitized facts of one saved plan.
func (session MCPServeSession) ExplainPlan(runID string) (MCPPlanExplanation, error) {
	saved, err := runstate.LoadSavedPlan(session.runsRoot, runID, session.Project.Name)
	if err != nil {
		return MCPPlanExplanation{}, err
	}
	explanation := MCPPlanExplanation{Source: MCPPlanSource{RunID: runID, Intent: saved.Record.Intent,
		PlanDigest: saved.Record.Plan.Digest}, State: savedPlanState(saved), Changes: saved.Summary,
		Effect: planEffect(saved.Summary), TemplateSource: saved.Record.Template.Source,
		TemplateDigest: saved.Record.Template.Digest, Inputs: make([]string, len(saved.Record.Inputs)),
		Limits: planExplanationLimits}
	for index, input := range saved.Record.Inputs {
		explanation.Inputs[index] = input.Path
	}
	return explanation, nil
}

func planEffect(summary tofu.Summary) string {
	switch {
	case summary.Delete+summary.Replace > 0:
		return "destructive"
	case summary.Create+summary.Update > 0:
		return "changes"
	default:
		return "none"
	}
}

// beginLocalOperation durably consumes an approval for a mutation that has no
// saved run.
func (session MCPServeSession) beginLocalOperation(request MCPExecutionRequest, operation, planDigest string,
	authorization MCPAuthorization,
) (func(error) error, error) {
	if session.runsRoot == "" {
		return nil, errors.New("MCP authorization replay guard is unavailable")
	}
	now := session.now
	if now == nil {
		now = time.Now
	}
	record := runstate.NewAuthorizationRecord(authorization.AuthorizationID, operation, request.PlanID,
		planDigest, authorization.Caller, authorization.Issuer, authorization.ExpiresAt, now())
	record.CorrelationID = request.CorrelationID
	return runstate.BeginLocalOperation(session.runsRoot,
		runstate.LocalOperation{AuthorizationRecord: record, ProjectRoot: session.Project.Root})
}
