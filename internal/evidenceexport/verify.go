package evidenceexport

import (
	"errors"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/projectious-work/ainfra/internal/handover"
	"github.com/projectious-work/ainfra/internal/inventory"
	runstate "github.com/projectious-work/ainfra/internal/run"
	"github.com/projectious-work/ainfra/internal/signature"
)

const (
	maxText = 4096
	// maxCount is the largest integer that every JSON implementation represents.
	maxCount = 1<<53 - 1
)

var (
	namePattern   = regexp.MustCompile(`^[a-z][a-z0-9-]{1,62}$`)
	runPattern    = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-[0-9a-f]{32}$`)
	digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	commitPattern = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
	sourcePattern = regexp.MustCompile(`^(?:local|<redacted>|git::(?:https|ssh)://[^/?#@]+(?:/[^?#]*)?)$`)
	timePattern   = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$`)

	operations         = []string{"apply", "destroy", "output", "inventory", "configure", "configure-check"}
	approvedOperations = []string{"apply", "configure", "deploy", "destroy"}
	states             = []string{"started", "succeeded", "failed", "cancelled", "inspection-required"}
	reasons            = []string{runstate.UnreadablePlan, runstate.UnreadableRecord,
		runstate.UnreadableEvents, runstate.UnreadableEvidence}
)

// ValidRunID reports whether ainfra could have created a directory with this
// name. Other names are free text, which must not leave in an export.
func ValidRunID(id string) bool { return runPattern.MatchString(id) }

// Files holds the exact documents of an export. Envelope is nil when the
// export is not signed.
type Files struct{ Evidence, Envelope []byte }

// Verdict is a successful verification.
type Verdict struct {
	Predicate Predicate
	// Signers lists the counted signers. It is empty for an unsigned export.
	Signers []string
}

// Verify checks an export against the policy of its recipient. The first
// failed check decides the diagnostic.
func Verify(files Files, policy handover.Policy, now time.Time) (Verdict, error) {
	if policy.RequiresCapabilities() {
		return Verdict{}, Fail(CodeInvalid, "the policy is invalid: evidence has no capabilities")
	}
	if !utf8.Valid(files.Evidence) || !utf8.Valid(files.Envelope) {
		return Verdict{}, Fail(CodeInvalid, "a document of the export is not valid UTF-8")
	}
	statement, err := Read(files.Evidence)
	if err != nil {
		return Verdict{}, Fail(CodeInvalid, "%s is invalid: %s", EvidenceFile, err)
	}
	var envelope *signature.Envelope
	if files.Envelope != nil {
		if envelope, err = handover.ReadEnvelope(files.Envelope); err != nil {
			return Verdict{}, Fail(CodeInvalid, "%s is invalid: %s", EnvelopeFile, err)
		}
	}
	signers, err := policy.Trust(envelope, files.Evidence, now)
	if err != nil {
		return Verdict{}, Translate(err)
	}
	predicate := statement.Predicate
	if err := policy.Accept(predicate.Deployment, predicate.ExportedAt, now); err != nil {
		return Verdict{}, Translate(err)
	}
	return Verdict{Predicate: predicate, Signers: signers}, nil
}

// Read strictly decodes evidence.json.
func Read(contents []byte) (Statement, error) {
	var statement Statement
	if err := inventory.DecodeClosed(contents, &statement); err != nil {
		return Statement{}, err
	}
	return statement, statement.validate()
}

func (statement Statement) validate() error {
	predicate := statement.Predicate
	if statement.Type != statementType || statement.PredicateType != predicateType {
		return errors.New("the statement has an unsupported type")
	}
	if !namePattern.MatchString(predicate.Deployment) || !times(predicate.ExportedAt) ||
		predicate.Exporter.Name != "" || !validTool(&predicate.Exporter) ||
		predicate.Selection != SelectionAll && predicate.Selection != SelectionSelected {
		return errors.New("a member has an unsupported value")
	}
	if len(predicate.Runs) == 0 || predicate.Selection == SelectionSelected && len(predicate.UnreadableRuns) > 0 {
		return errors.New("the list of runs is not supported")
	}
	var ids, unreadable []string
	for _, run := range predicate.Runs {
		if err := run.validate(); err != nil {
			return err
		}
		ids = append(ids, run.ID)
	}
	for _, run := range predicate.UnreadableRuns {
		if !ValidRunID(run.ID) || !slices.Contains(reasons, run.Reason) || slices.Contains(ids, run.ID) {
			return errors.New("an unreadable run is invalid")
		}
		unreadable = append(unreadable, run.ID)
	}
	if !ascending(ids) || !ascending(unreadable) {
		return errors.New("the runs are not sorted by distinct IDs")
	}
	if !slices.Equal(statement.Subject, Attest(predicate).Subject) {
		return errors.New("the subjects do not agree with the runs")
	}
	return nil
}

func ascending(values []string) bool {
	return slices.IsSorted(values) && len(slices.Compact(slices.Clone(values))) == len(values)
}

func (run Run) validate() error {
	if run.Evidence.Files < 1 || run.Evidence.Files > maxCount || !digests(run.Evidence.Digest) ||
		run.Outcome != outcome(run.Stages) {
		return errors.New("a run is invalid")
	}
	return errors.Join(run.validateRecord(), run.validateStages())
}

func (run Run) validateRecord() error {
	if !ValidRunID(run.ID) || run.Intent != "apply" && run.Intent != "destroy" || !times(run.PlannedAt) ||
		!digests(run.DeploymentDigest, run.Template.Digest, run.Plan.Digest, run.Plan.RecordDigest) ||
		!texts(run.Template.Source) || !sourcePattern.MatchString(run.Template.Source) ||
		run.Template.Commit != "" && !commitPattern.MatchString(run.Template.Commit) ||
		run.Plan.Engine.Name != "opentofu" || !validTool(&run.Plan.Engine) {
		return errors.New("a run is invalid")
	}
	changes := run.Plan.Changes
	counts := []int{changes.Create, changes.Update, changes.Delete, changes.Replace, changes.Read, changes.NoOp}
	if slices.Min(counts) < 0 || slices.Max(counts) > maxCount {
		return errors.New("the changes of a run are invalid")
	}
	for _, input := range run.Inputs {
		if !texts(input.Path) || path.IsAbs(input.Path) || strings.Contains(input.Path, `\`) ||
			slices.Contains(strings.Split(input.Path, "/"), "..") || !digests(input.Digest) {
			return errors.New("an input is invalid")
		}
	}
	for _, approval := range run.Approvals {
		if !texts(approval.ID, approval.Caller, approval.Issuer) || !times(approval.RecordedAt, approval.ExpiresAt) ||
			!slices.Contains(approvedOperations, approval.Operation) {
			return errors.New("an approval is invalid")
		}
	}
	return nil
}

func (run Run) validateStages() error {
	for _, stage := range run.Stages {
		if !slices.Contains(operations, stage.Operation) || !slices.Contains(states, stage.State) ||
			stage.StartedAt != "" && !times(stage.StartedAt) || stage.FinishedAt != "" && !times(stage.FinishedAt) ||
			stage.ExitCode != nil && (*stage.ExitCode < -1 || *stage.ExitCode > 255) ||
			stage.State == "started" && (stage.StartedAt == "" || stage.FinishedAt != "" || stage.ExitCode != nil ||
				stage.Ainfra != nil || stage.Engine != nil) ||
			stage.Ainfra != nil && (stage.Ainfra.Name != "" || !validTool(stage.Ainfra)) ||
			stage.Engine != nil && (stage.Engine.Name == "" || !validTool(stage.Engine)) {
			return errors.New("a stage is invalid")
		}
	}
	return nil
}

func validTool(tool *handover.Tool) bool {
	return texts(tool.Version) && digests(tool.ExecutableDigest) &&
		slices.Contains([]string{"", "opentofu", "ansible-runner"}, tool.Name)
}

func texts(values ...string) bool {
	return !slices.ContainsFunc(values, func(value string) bool {
		return value == "" || utf8.RuneCountInString(value) > maxText || strings.ContainsFunc(value, isUnsafe)
	})
}

func digests(values ...string) bool {
	return !slices.ContainsFunc(values, func(value string) bool { return !digestPattern.MatchString(value) })
}

func times(values ...string) bool {
	return !slices.ContainsFunc(values, func(value string) bool {
		parsed, err := time.Parse(time.RFC3339, value)
		return err != nil || parsed.Year() < 1 || !timePattern.MatchString(value)
	})
}
