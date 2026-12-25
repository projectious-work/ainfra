package run

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/projectious-work/ainfra/internal/inventory"
	"github.com/projectious-work/ainfra/internal/tofu"
)

// Reasons why a run cannot be described.
const (
	UnreadablePlan     = "incomplete-plan"
	UnreadableRecord   = "invalid-record"
	UnreadableEvents   = "invalid-events"
	UnreadableEvidence = "invalid-evidence"
)

var (
	// ErrOtherDeployment states that a run belongs to another deployment.
	ErrOtherDeployment = errors.New("the run belongs to another deployment")
	// ErrNoRun states that the run storage has no run with this ID. A run whose
	// planning fails disappears while others are read.
	ErrNoRun = errors.New("no retained run has this ID")
)

// UnreadableError states why a run cannot be described.
type UnreadableError struct{ Reason string }

func (failure *UnreadableError) Error() string { return "the run is unreadable: " + failure.Reason }

// RecordedStage is one execution of a stage. What was not recorded is empty.
type RecordedStage struct {
	Operation, State      string
	StartedAt, FinishedAt time.Time
	ExitCode              *int
	Ainfra, Engine        *ToolIdentity
}

// Recorded is everything that a run says about itself, in whatever state it
// is. Unlike Reviewed, it does not authorize any operation.
type Recorded struct {
	Record         PlanRecord
	RecordDigest   string
	PlannedAt      time.Time
	Summary        tofu.Summary
	PlanUnchanged  bool
	Authorizations []AuthorizationRecord
	Stages         []RecordedStage
	EvidenceFiles  int
	EvidenceDigest string
	// StagesError and EvidenceError state why the stages or the files of the
	// run cannot be read. The rest of the record is complete.
	StagesError, EvidenceError error
}

// LoadRecorded reads one run without changing it and without comparing it with
// the current deployment.
func LoadRecorded(runsRoot, id, deploymentName string) (Recorded, error) {
	path := filepath.Join(runsRoot, id)
	if !validID(id) || strings.HasPrefix(id, ".") {
		return Recorded{}, ErrNoRun
	}
	information, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) || err == nil && !information.IsDir() {
		return Recorded{}, ErrNoRun
	}
	directory, err := os.OpenRoot(path)
	if err != nil {
		return Recorded{}, unreadable(path, UnreadableRecord)
	}
	defer func() { _ = directory.Close() }()
	recorded, reason, err := loadRecorded(directory, id, deploymentName)
	if reason != "" {
		err = unreadable(path, reason)
	} else if recorded.StagesError != nil || recorded.EvidenceError != nil {
		if _, missing := os.Lstat(path); errors.Is(missing, os.ErrNotExist) {
			err = ErrNoRun
		}
	}
	return recorded, err
}

// unreadable gives the reason, unless the run disappeared meanwhile.
func unreadable(path, reason string) error {
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return ErrNoRun
	}
	return &UnreadableError{reason}
}

func loadRecorded(directory *os.Root, id, deploymentName string) (recorded Recorded, reason string, err error) {
	contents, err := readRecord(directory, "plan-record.json", maxRecordBytes)
	if errors.Is(err, os.ErrNotExist) {
		return Recorded{}, UnreadablePlan, nil
	}
	if err != nil {
		return Recorded{}, UnreadableRecord, nil
	}
	// The name counts also in a record that a newer ainfra version wrote.
	var binding struct {
		Deployment struct{ Name string }
	}
	if json.Unmarshal(contents, &binding) == nil && binding.Deployment.Name != "" &&
		binding.Deployment.Name != deploymentName {
		return Recorded{}, "", ErrOtherDeployment
	}
	if _, err := directory.Lstat("run.json"); errors.Is(err, os.ErrNotExist) {
		return Recorded{}, UnreadablePlan, nil
	}
	if err := recorded.readRecords(directory, id); err != nil {
		return Recorded{}, UnreadableRecord, nil
	}
	recorded.Stages, recorded.StagesError = recordedStages(directory)
	manifest, files, err := BuildEvidenceManifest(directory.Name())
	sum := sha256.Sum256(manifest)
	recorded.EvidenceFiles, recorded.EvidenceDigest = files, "sha256:"+hex.EncodeToString(sum[:])
	recorded.EvidenceError = err
	return recorded, "", nil
}

const maxRecordBytes = 1 << 20

func readRecord(directory *os.Root, name string, limit int64) ([]byte, error) {
	information, err := directory.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !information.Mode().IsRegular() || information.Size() > limit {
		return nil, errors.New("the record is not a regular file of a supported size")
	}
	contents, err := directory.ReadFile(name)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(contents) {
		return nil, errors.New("the record is not valid UTF-8")
	}
	return contents, nil
}

func decodeRecord(directory *os.Root, name string, target any) error {
	contents, err := readRecord(directory, name, maxRecordBytes)
	if err != nil {
		return err
	}
	return inventory.DecodeClosed(contents, target)
}

// decodeLines decodes an optional file with one JSON object on each line.
func decodeLines[Record any](directory *os.Root, name string) ([]Record, error) {
	contents, err := readRecord(directory, name, maxEventBytes)
	if errors.Is(err, os.ErrNotExist) || err == nil && len(contents) == 0 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var records []Record
	for _, line := range bytes.Split(bytes.TrimSuffix(contents, []byte{'\n'}), []byte{'\n'}) {
		var record Record
		if err := inventory.DecodeClosed(line, &record); err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, nil
}

func (recorded *Recorded) readRecords(directory *os.Root, id string) error {
	if err := decodeRecord(directory, "plan-record.json", &recorded.Record); err != nil {
		return err
	}
	record := recorded.Record
	if record.SchemaVersion != 1 || record.RunID != id || record.Deployment.Name == "" ||
		record.Intent != "apply" && record.Intent != "destroy" || record.Engine.Name != "opentofu" ||
		record.Plan.Path != "plan.tfplan" || record.Plan.SummaryPath != "plan.json" {
		return errors.New("the plan record is not supported")
	}
	var run RunRecord
	if err := decodeRecord(directory, "run.json", &run); err != nil {
		return err
	}
	if run.SchemaVersion != 1 || run.RunID != id || run.Operation != "plan" || run.State != "succeeded" {
		return errors.New("the run record is not supported")
	}
	if err := decodeRecord(directory, record.Plan.SummaryPath, &recorded.Summary); err != nil {
		return err
	}
	var err error
	if recorded.PlannedAt, err = time.Parse(time.RFC3339, run.CreatedAt); err != nil {
		return err
	}
	if recorded.RecordDigest, err = digestFile(filepath.Join(directory.Name(), "plan-record.json")); err != nil {
		return err
	}
	// A missing or changed plan is a fact worth reporting, not an error.
	digest, err := digestFile(filepath.Join(directory.Name(), record.Plan.Path))
	recorded.PlanUnchanged = err == nil && digest == record.Plan.Digest
	recorded.Authorizations, err = recordedApprovals(directory, record)
	return err
}

// recordedApprovals returns the approvals that belong to exactly this plan.
func recordedApprovals(directory *os.Root, record PlanRecord) ([]AuthorizationRecord, error) {
	var approvals []AuthorizationRecord
	for _, file := range []struct{ name, operation, intent string }{
		{"authorization.json", record.Intent, record.Intent},
		{"authorization-deploy.json", "deploy", "apply"},
		{"authorization-configure.json", "configure", "apply"},
	} {
		var approval AuthorizationRecord
		err := decodeRecord(directory, file.name, &approval)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if approval.SchemaVersion != 1 || approval.PlanID != record.RunID || approval.PlanDigest != record.Plan.Digest ||
			approval.Operation != file.operation || record.Intent != file.intent {
			return nil, errors.New("an approval belongs to another plan")
		}
		approvals = append(approvals, approval)
	}
	return approvals, nil
}

var (
	recordedOperations = []string{"apply", "destroy", "output", "inventory", "configure", "configure-check"}
	recordedStates     = []string{"started", "succeeded", "failed", "cancelled", "inspection-required"}
)

// recordedStages joins the events of each execution with its tools.
func recordedStages(directory *os.Root) ([]RecordedStage, error) {
	events, err := decodeLines[ExecutionEvent](directory, "events.jsonl")
	if err != nil {
		return nil, err
	}
	records, err := decodeLines[StageRecord](directory, stagesFile)
	if err != nil {
		return nil, err
	}
	for _, record := range records {
		_, startErr := time.Parse(time.RFC3339Nano, record.StartedAt)
		_, endErr := time.Parse(time.RFC3339Nano, record.FinishedAt)
		if startErr != nil || endErr != nil || record.SchemaVersion != 1 ||
			!slices.Contains(recordedOperations, record.Operation) || !slices.Contains(recordedStates[1:4], record.State) {
			return nil, errors.New("the tools of a stage have an unsupported value")
		}
	}
	stages := []RecordedStage{}
	last := map[string]int{}
	for _, event := range events {
		at, err := time.Parse(time.RFC3339Nano, event.OccurredAt)
		if err != nil {
			return nil, err
		}
		if event.SchemaVersion != 1 || !slices.Contains(recordedOperations, event.Operation) || !slices.Contains(recordedStates, event.State) {
			return nil, errors.New("an event has an unsupported value")
		}
		index, seen := last[event.Operation]
		if event.State == "started" {
			last[event.Operation] = len(stages)
			stages = append(stages, RecordedStage{Operation: event.Operation, State: event.State, StartedAt: at})
			continue
		}
		// An interrupted stage reports twice: how it ended, and that an
		// operator must inspect the infrastructure.
		if !seen || stages[index].State != "started" && event.State != "inspection-required" {
			index = len(stages)
			last[event.Operation] = index
			stages = append(stages, RecordedStage{Operation: event.Operation})
		}
		stage := &stages[index]
		stage.State = event.State
		if stage.FinishedAt.IsZero() {
			stage.FinishedAt = at
		}
		if event.ExitCode != nil {
			stage.ExitCode = event.ExitCode
		}
		for _, record := range records {
			if record.Operation == event.Operation && record.State == event.State && record.FinishedAt == event.OccurredAt {
				ainfra := record.Ainfra
				stage.Ainfra, stage.Engine = &ainfra, record.Engine
			}
		}
	}
	return stages, nil
}
