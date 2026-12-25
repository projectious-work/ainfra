package run

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/projectious-work/ainfra/internal/security"
	"github.com/projectious-work/ainfra/internal/tofu"
)

// operationsDirectory holds approvals of mutations that have no saved run. The
// leading dot keeps it apart from run directories.
const operationsDirectory = ".operations"

// LocalOperation is durable evidence for one approved mutation that has no
// saved run: an authoring write, a template write, or a reconciliation.
type LocalOperation struct {
	AuthorizationRecord
	ProjectRoot string `json:"projectRoot"`
	// Outcome is succeeded, failed, or empty when none was recorded.
	Outcome string `json:"-"`
}

// BeginLocalOperation consumes an approval before the first write. The record
// outlives the server session, so the same approval can never run twice. The
// returned function records the outcome.
func BeginLocalOperation(runsRoot string, operation LocalOperation) (func(error) error, error) {
	directory := filepath.Join(runsRoot, operationsDirectory)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return nil, fmt.Errorf("create operation evidence: %w", err)
	}
	// The signed approval binds the project and plan, so one name per approval
	// and plan is enough to detect every replay.
	name := key(operation.ProjectRoot, operation.PlanID) + "-" + key(operation.Issuer, operation.AuthorizationID)
	if err := writePrivate(directory, name+".json", operation); err != nil {
		var refusal *security.Refusal
		if errors.As(err, &refusal) {
			return nil, errors.New("MCP authorization was already consumed")
		}
		return nil, fmt.Errorf("record operation: %w", err)
	}
	return func(cause error) error {
		outcome := "succeeded"
		if cause != nil {
			outcome = "failed"
		}
		return writePrivate(directory, name+".outcome.json", map[string]string{"outcome": outcome})
	}, nil
}

// LocalOperations returns every recorded attempt of one plan for one project.
func LocalOperations(runsRoot, projectRoot, planID string) ([]LocalOperation, error) {
	directory := filepath.Join(runsRoot, operationsDirectory)
	entries, err := os.ReadDir(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read operation evidence: %w", err)
	}
	prefix := key(projectRoot, planID) + "-"
	var operations []LocalOperation
	for _, entry := range entries {
		name, isRecord := strings.CutSuffix(entry.Name(), ".json")
		if !isRecord || !strings.HasPrefix(name, prefix) || strings.HasSuffix(name, ".outcome") {
			continue
		}
		var operation LocalOperation
		if err := readStrictJSON(directory, entry.Name(), &operation); err != nil {
			return nil, fmt.Errorf("read operation evidence: %w", err)
		}
		var outcome struct {
			Outcome string `json:"outcome"`
		}
		err := readStrictJSON(directory, name+".outcome.json", &outcome)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("read operation outcome: %w", err)
		}
		operation.Outcome = outcome.Outcome
		operations = append(operations, operation)
	}
	return operations, nil
}

// SavedPlan is a saved plan with its sanitized summary and lifecycle evidence.
type SavedPlan struct {
	Record         PlanRecord
	Run            RunRecord
	Summary        tofu.Summary
	Events         []ExecutionEvent
	Authorizations []AuthorizationRecord
}

// LoadSavedPlan reads the evidence of one run without invoking an engine. It
// fails when the saved plan no longer matches its record.
func LoadSavedPlan(runsRoot, id, deploymentName string) (SavedPlan, error) {
	if !validID(id) || strings.HasPrefix(id, ".") {
		return SavedPlan{}, errors.New("invalid run ID")
	}
	root, err := security.ResolveContained(runsRoot, id)
	if err != nil {
		return SavedPlan{}, errors.New("no retained run has this ID")
	}
	var saved SavedPlan
	if err := readStrictJSON(root, "plan-record.json", &saved.Record); err != nil {
		return SavedPlan{}, errors.New("retained run has no readable plan record")
	}
	if saved.Record.SchemaVersion != 1 || saved.Record.RunID != id ||
		saved.Record.Deployment.Name != deploymentName {
		return SavedPlan{}, errors.New("retained run does not belong to this deployment")
	}
	if saved.Record.Plan.Path != "plan.tfplan" || saved.Record.Plan.SummaryPath != "plan.json" {
		return SavedPlan{}, errors.New("retained plan record has unsupported bindings")
	}
	digest, err := digestFile(filepath.Join(root, saved.Record.Plan.Path))
	if err != nil || digest != saved.Record.Plan.Digest {
		return SavedPlan{}, errors.New("saved plan does not match its record")
	}
	if err := errors.Join(readStrictJSON(root, "run.json", &saved.Run),
		readStrictJSON(root, saved.Record.Plan.SummaryPath, &saved.Summary)); err != nil {
		return SavedPlan{}, errors.New("retained run evidence is unreadable")
	}
	if saved.Events, err = ReadEvents(root); err != nil {
		return SavedPlan{}, err
	}
	if saved.Authorizations, err = readAuthorizations(root); err != nil {
		return SavedPlan{}, err
	}
	return saved, nil
}

func readAuthorizations(root string) ([]AuthorizationRecord, error) {
	var records []AuthorizationRecord
	for _, name := range []string{"authorization.json", "authorization-deploy.json", "authorization-configure.json"} {
		var record AuthorizationRecord
		err := readStrictJSON(root, name, &record)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, errors.New("retained authorization evidence is unreadable")
		}
		records = append(records, record)
	}
	return records, nil
}

func key(parts ...string) string {
	digest := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(digest[:16])
}

func writePrivate(root, name string, value any) error {
	contents, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	file, err := security.CreatePrivateFile(root, name)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(append(contents, '\n'))
	return errors.Join(writeErr, file.Sync(), file.Close())
}
