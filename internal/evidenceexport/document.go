package evidenceexport

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/projectious-work/ainfra/internal/handover"
	runstate "github.com/projectious-work/ainfra/internal/run"
	"github.com/projectious-work/ainfra/internal/source"
	"github.com/projectious-work/ainfra/internal/tofu"
)

// Files of an export directory.
const (
	EvidenceFile = "evidence.json"
	EnvelopeFile = "evidence.dsse.json"
)

// Selections of runs.
const (
	SelectionAll      = "all"
	SelectionSelected = "selected"
)

// Outcomes of a run.
const (
	OutcomePlanned   = "planned"
	OutcomeSucceeded = "succeeded"
	OutcomeFailed    = "failed"
	OutcomeUnknown   = "unknown"
)

const (
	statementType = "https://in-toto.io/Statement/v1"
	predicateType = "https://schemas.projectious.work/ainfra/operational-evidence/v1"
)

// Statement is evidence.json, an in-toto Statement v1.
type Statement struct {
	Type          string             `json:"_type"`
	Subject       []handover.Subject `json:"subject"`
	PredicateType string             `json:"predicateType"`
	Predicate     Predicate          `json:"predicate"`
}

// Predicate describes the recorded runs of one deployment.
type Predicate struct {
	Deployment     string          `json:"deployment"`
	ExportedAt     string          `json:"exportedAt"`
	Exporter       handover.Tool   `json:"exporter"`
	Selection      string          `json:"selection"`
	Runs           []Run           `json:"runs"`
	UnreadableRuns []UnreadableRun `json:"unreadableRuns"`
}

// UnreadableRun is a run that ainfra found but cannot describe.
type UnreadableRun struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// Run is the sanitized description of one run.
type Run struct {
	ID               string            `json:"id"`
	Intent           string            `json:"intent"`
	PlannedAt        string            `json:"plannedAt"`
	Outcome          string            `json:"outcome"`
	DeploymentDigest string            `json:"deploymentDigest"`
	Template         handover.Template `json:"template"`
	Inputs           []handover.Input  `json:"inputs"`
	Plan             Plan              `json:"plan"`
	Approvals        []Approval        `json:"approvals"`
	Stages           []Stage           `json:"stages"`
	Evidence         handover.Evidence `json:"evidence"`
}

// Plan identifies the saved plan without its content.
type Plan struct {
	Digest       string        `json:"digest"`
	RecordDigest string        `json:"recordDigest"`
	Unchanged    bool          `json:"unchanged"`
	Engine       handover.Tool `json:"engine"`
	Changes      tofu.Summary  `json:"changes"`
}

// Approval is one recorded approval. It names who asked and who approved.
type Approval struct {
	ID         string `json:"id"`
	Operation  string `json:"operation"`
	Caller     string `json:"caller"`
	Issuer     string `json:"issuer"`
	RecordedAt string `json:"recordedAt"`
	ExpiresAt  string `json:"expiresAt"`
}

// Stage is one execution of a stage. A missing member was not recorded.
type Stage struct {
	Operation  string         `json:"operation"`
	State      string         `json:"state"`
	StartedAt  string         `json:"startedAt,omitempty"`
	FinishedAt string         `json:"finishedAt,omitempty"`
	ExitCode   *int           `json:"exitCode,omitempty"`
	Ainfra     *handover.Tool `json:"ainfra,omitempty"`
	Engine     *handover.Tool `json:"engine,omitempty"`
}

// Attest creates the statement for the given facts. Runs must be sorted.
func Attest(predicate Predicate) Statement {
	statement := Statement{Type: statementType, PredicateType: predicateType, Predicate: predicate,
		Subject: make([]handover.Subject, len(predicate.Runs))}
	for index, run := range predicate.Runs {
		statement.Subject[index] = run.subject()
	}
	return statement
}

func (run Run) subject() handover.Subject {
	return handover.Subject{Name: "runs/" + run.ID + "/" + runstate.EvidenceManifest,
		Digest: handover.SubjectDigest{SHA256: strings.TrimPrefix(run.Evidence.Digest, "sha256:")}}
}

// Describe selects the publishable facts of one run. Every free text passes
// the redaction, so that a record cannot carry a secret out of the storage.
// The first reason why a run cannot be described counts.
func Describe(recorded runstate.Recorded) (Run, error) {
	run, err := describeRecord(recorded)
	if err != nil || run.validateRecord() != nil {
		return Run{}, &runstate.UnreadableError{Reason: runstate.UnreadableRecord}
	}
	for index, stage := range recorded.Stages {
		run.Stages[index] = Stage{Operation: stage.Operation, State: stage.State,
			StartedAt: timestamp(stage.StartedAt), FinishedAt: timestamp(stage.FinishedAt),
			ExitCode: stage.ExitCode, Ainfra: tool(stage.Ainfra), Engine: tool(stage.Engine)}
	}
	run.Outcome = outcome(run.Stages)
	if recorded.StagesError != nil || run.validateStages() != nil {
		return Run{}, &runstate.UnreadableError{Reason: runstate.UnreadableEvents}
	}
	if recorded.EvidenceError != nil {
		return Run{}, &runstate.UnreadableError{Reason: runstate.UnreadableEvidence}
	}
	return run, nil
}

func describeRecord(recorded runstate.Recorded) (Run, error) {
	record := recorded.Record
	template, err := source.Public(record.Template.Source)
	if err != nil {
		return Run{}, err
	}
	run := Run{ID: record.RunID, Intent: record.Intent, PlannedAt: handover.Timestamp(recorded.PlannedAt),
		DeploymentDigest: record.Deployment.Digest,
		Template: handover.Template{Source: redactSource(template), Commit: record.Template.Commit,
			Digest: record.Template.Digest},
		Inputs: make([]handover.Input, len(record.Inputs)),
		Plan: Plan{Digest: record.Plan.Digest, RecordDigest: recorded.RecordDigest,
			Unchanged: recorded.PlanUnchanged, Changes: recorded.Summary,
			Engine: handover.Tool{Name: record.Engine.Name, Version: redact(record.Engine.Version),
				ExecutableDigest: record.Engine.ExecutableDigest}},
		Approvals: make([]Approval, len(recorded.Authorizations)),
		Stages:    make([]Stage, len(recorded.Stages)),
		Evidence:  handover.Evidence{Files: recorded.EvidenceFiles, Digest: recorded.EvidenceDigest}}
	for index, input := range record.Inputs {
		run.Inputs[index] = handover.Input{Path: redactPath(input.Path), Digest: input.Digest}
	}
	for index, approval := range recorded.Authorizations {
		recordedAt, recordedErr := time.Parse(time.RFC3339Nano, approval.RecordedAt)
		expiresAt, expiresErr := time.Parse(time.RFC3339Nano, approval.ExpiresAt)
		if recordedErr != nil || expiresErr != nil {
			return Run{}, fmt.Errorf("the times of an approval are invalid")
		}
		run.Approvals[index] = Approval{ID: redact(approval.AuthorizationID), Operation: approval.Operation,
			Caller: redact(approval.Caller), Issuer: redact(approval.Issuer),
			RecordedAt: handover.Timestamp(recordedAt), ExpiresAt: handover.Timestamp(expiresAt)}
	}
	return run, nil
}

func timestamp(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return handover.Timestamp(value)
}

func tool(identity *runstate.ToolIdentity) *handover.Tool {
	if identity == nil {
		return nil
	}
	return &handover.Tool{Name: identity.Name, Version: redact(identity.Version),
		ExecutableDigest: identity.ExecutableDigest}
}

// outcome judges a run by the last state of each of its operations.
func outcome(stages []Stage) string {
	if len(stages) == 0 {
		return OutcomePlanned
	}
	last := map[string]string{}
	for _, stage := range stages {
		last[stage.Operation] = stage.State
	}
	result := OutcomeSucceeded
	for _, state := range last {
		switch state {
		case "succeeded":
		case "failed":
			result = OutcomeFailed
		default:
			return OutcomeUnknown
		}
	}
	return result
}

// Count returns the number of runs with an outcome.
func (predicate Predicate) Count(outcome string) int {
	return len(slices.DeleteFunc(slices.Clone(predicate.Runs), func(run Run) bool { return run.Outcome != outcome }))
}
