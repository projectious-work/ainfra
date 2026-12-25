package run

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/projectious-work/ainfra/internal/security"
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
	if !validID(id) || strings.HasPrefix(id, ".") {
		return Recorded{}, ErrNoRun
	}
	recorded, err := loadRecorded(runsRoot, id, deploymentName)
	if err == nil && recorded.StagesError == nil && recorded.EvidenceError == nil {
		return recorded, nil
	}
	if _, missing := os.Lstat(filepath.Join(runsRoot, id)); errors.Is(missing, os.ErrNotExist) {
		return Recorded{}, ErrNoRun
	}
	return recorded, err
}

func loadRecorded(runsRoot, id, deploymentName string) (Recorded, error) {
	root, err := security.ResolveContained(runsRoot, id)
	if err != nil {
		return Recorded{}, ErrNoRun
	}
	name, err := recordedDeployment(root)
	if err != nil {
		return Recorded{}, err
	}
	if name != "" && name != deploymentName {
		return Recorded{}, ErrOtherDeployment
	}
	if _, err := os.Lstat(filepath.Join(root, "run.json")); errors.Is(err, os.ErrNotExist) {
		return Recorded{}, &UnreadableError{UnreadablePlan}
	}
	var recorded Recorded
	if err := recorded.readRecords(root, id); err != nil {
		return Recorded{}, &UnreadableError{UnreadableRecord}
	}
	recorded.Stages, recorded.StagesError = recordedStages(root)
	manifest, files, err := BuildEvidenceManifest(root)
	sum := sha256.Sum256(manifest)
	recorded.EvidenceFiles, recorded.EvidenceDigest = files, "sha256:"+hex.EncodeToString(sum[:])
	recorded.EvidenceError = err
	return recorded, nil
}

// recordedDeployment reads only the name, also from a record that a newer
// ainfra version wrote. The name is empty when the record does not reveal it.
func recordedDeployment(root string) (string, error) {
	directory, err := os.OpenRoot(root)
	if err != nil {
		return "", ErrNoRun
	}
	contents, readErr := directory.ReadFile("plan-record.json")
	if err := errors.Join(readErr, directory.Close()); errors.Is(err, os.ErrNotExist) {
		return "", &UnreadableError{UnreadablePlan}
	} else if err != nil {
		return "", &UnreadableError{UnreadableRecord}
	}
	var record struct {
		Deployment struct{ Name string }
	}
	if json.Unmarshal(contents, &record) != nil {
		return "", nil
	}
	return record.Deployment.Name, nil
}

func (recorded *Recorded) readRecords(root, id string) error {
	if err := readStrictJSON(root, "plan-record.json", &recorded.Record); err != nil {
		return err
	}
	record := recorded.Record
	if record.SchemaVersion != 1 || record.RunID != id || record.Deployment.Name == "" ||
		record.Intent != "apply" && record.Intent != "destroy" || record.Engine.Name != "opentofu" ||
		record.Plan.Path != "plan.tfplan" || record.Plan.SummaryPath != "plan.json" {
		return errors.New("the plan record is not supported")
	}
	var run RunRecord
	if err := readStrictJSON(root, "run.json", &run); err != nil {
		return err
	}
	if run.SchemaVersion != 1 || run.RunID != id || run.Operation != "plan" || run.State != "succeeded" {
		return errors.New("the run record is not supported")
	}
	if err := readStrictJSON(root, record.Plan.SummaryPath, &recorded.Summary); err != nil {
		return err
	}
	var err error
	if recorded.PlannedAt, err = time.Parse(time.RFC3339, run.CreatedAt); err != nil {
		return err
	}
	if recorded.RecordDigest, err = digestFile(filepath.Join(root, "plan-record.json")); err != nil {
		return err
	}
	// A missing or changed plan is a fact worth reporting, not an error.
	digest, err := digestFile(filepath.Join(root, record.Plan.Path))
	recorded.PlanUnchanged = err == nil && digest == record.Plan.Digest
	if recorded.Authorizations, err = readAuthorizations(root); err != nil {
		return err
	}
	for _, approval := range recorded.Authorizations {
		destroys := approval.Operation == "destroy"
		if approval.SchemaVersion != 1 || approval.PlanID != id || approval.PlanDigest != record.Plan.Digest ||
			destroys != (record.Intent == "destroy") {
			return errors.New("an approval belongs to another plan")
		}
	}
	return nil
}

var (
	recordedOperations = []string{"apply", "destroy", "output", "inventory", "configure", "configure-check"}
	recordedStates     = []string{"started", "succeeded", "failed", "cancelled", "inspection-required"}
)

// recordedStages joins the events of each execution with its tools.
func recordedStages(root string) ([]RecordedStage, error) {
	events, err := ReadEvents(root)
	if err != nil {
		return nil, err
	}
	records, err := ReadStages(root)
	if err != nil {
		return nil, err
	}
	stages := []RecordedStage{}
	last := map[string]int{}
	for _, event := range events {
		at, err := time.Parse(time.RFC3339Nano, event.OccurredAt)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(recordedOperations, event.Operation) || !slices.Contains(recordedStates, event.State) {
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
