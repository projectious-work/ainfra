package run

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/projectious-work/ainfra/internal/credential"
	"github.com/projectious-work/ainfra/internal/security"
	"github.com/projectious-work/ainfra/internal/tofu"
)

// PlanRecord is the immutable reviewed-plan binding persisted in a run.
type PlanRecord struct {
	SchemaVersion int             `json:"schemaVersion"`
	RunID         string          `json:"runId"`
	Intent        string          `json:"intent"`
	Deployment    NamedBinding    `json:"deployment"`
	Template      TemplateBinding `json:"template"`
	Inputs        []InputBinding  `json:"inputs"`
	Engine        EngineBinding   `json:"engine"`
	Plan          PlanBinding     `json:"plan"`
	// Credentials is absent for a template without credential slots.
	Credentials *[]credential.Binding `json:"credentials,omitempty"`
}

// NamedBinding binds a named document to its digest.
type NamedBinding struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
}

// TemplateBinding binds the resolved template source to its digest.
type TemplateBinding struct {
	Source string `json:"source"`
	Commit string `json:"commit,omitempty"`
	Digest string `json:"digest"`
}

// InputBinding binds one input file to its digest.
type InputBinding struct {
	Path   string `json:"path"`
	Digest string `json:"digest"`
}

// EngineBinding binds the engine version to the digest of its executable.
type EngineBinding struct {
	Name             string `json:"name"`
	Version          string `json:"version"`
	ExecutableDigest string `json:"executableDigest"`
}

// PlanBinding binds the saved plan and its summary to the plan digest.
type PlanBinding struct {
	Path        string `json:"path"`
	Digest      string `json:"digest"`
	SummaryPath string `json:"summaryPath"`
}

// RunRecord is immutable initial lifecycle metadata. Outcomes are separate.
type RunRecord struct {
	SchemaVersion     int      `json:"schemaVersion"`
	RunID             string   `json:"runId"`
	Operation         string   `json:"operation"`
	State             string   `json:"state"`
	CreatedAt         string   `json:"createdAt"`
	PlanRecord        string   `json:"planRecord"`
	OutcomeReferences []string `json:"outcomeReferences,omitempty"`
}

// PublishPlan atomically creates the immutable plan, run, and summary records.
func PublishPlan(prepared Prepared, deploymentName, engineVersion string, createdAt time.Time, summary tofu.Summary) (PlanRecord, error) {
	return PublishPlanIntent(prepared, deploymentName, engineVersion, "apply", createdAt, summary)
}

// PublishPlanIntent atomically publishes a plan with its exact intent.
func PublishPlanIntent(prepared Prepared, deploymentName, engineVersion, intent string, createdAt time.Time, summary tofu.Summary) (PlanRecord, error) {
	return PublishPlanCredentials(prepared, deploymentName, engineVersion, intent, createdAt, summary, nil)
}

// NewPlanRecord binds the saved plan of a prepared run without publishing it.
func NewPlanRecord(prepared Prepared, deploymentName, engineVersion, intent string,
	credentials *[]credential.Binding,
) (PlanRecord, error) {
	planDigest, err := digestFile(prepared.Root + string(os.PathSeparator) + "plan.tfplan")
	if err != nil {
		return PlanRecord{}, fmt.Errorf("bind saved plan: %w", err)
	}
	inputs := make([]InputBinding, len(prepared.NativeInputs))
	for index, binding := range prepared.NativeInputs {
		inputs[index] = InputBinding{Path: binding.Path, Digest: binding.Digest}
	}
	return PlanRecord{SchemaVersion: 1, RunID: prepared.ID, Intent: intent, Deployment: NamedBinding{Name: deploymentName, Digest: prepared.Deployment.Digest}, Template: TemplateBinding{Source: prepared.TemplateSource, Commit: gitCommit(prepared.TemplateResolved), Digest: prepared.TemplateDigest}, Inputs: inputs, Engine: EngineBinding{Name: "opentofu", Version: engineVersion, ExecutableDigest: prepared.ExecutableDigest}, Plan: PlanBinding{Path: "plan.tfplan", Digest: planDigest, SummaryPath: "plan.json"}, Credentials: credentials}, nil
}

// PublishPlanCredentials additionally binds the identity of the credentials.
// A nil list states that the template declares no credential slot.
func PublishPlanCredentials(prepared Prepared, deploymentName, engineVersion, intent string, createdAt time.Time, summary tofu.Summary, credentials *[]credential.Binding) (PlanRecord, error) {
	record, err := NewPlanRecord(prepared, deploymentName, engineVersion, intent, credentials)
	if err != nil {
		return PlanRecord{}, err
	}
	runRecord := RunRecord{SchemaVersion: 1, RunID: prepared.ID, Operation: "plan", State: "succeeded", CreatedAt: createdAt.UTC().Format(time.RFC3339), PlanRecord: "plan-record.json"}
	for _, output := range []struct {
		name  string
		value any
	}{{"plan.json", summary}, {"plan-record.json", record}, {"run.json", runRecord}} {
		if err := writeJSON(prepared.Root, output.name, output.value); err != nil {
			return PlanRecord{}, err
		}
	}
	return record, nil
}

func writeJSON(root, name string, value any) error {
	contents, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	contents = append(contents, '\n')
	staging := "." + name + ".staging"
	file, err := security.CreatePrivateFile(root, staging)
	if err != nil {
		return fmt.Errorf("create %s: %w", name, err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(root + string(os.PathSeparator) + staging)
		}
	}()
	_, writeErr := file.Write(contents)
	err = errors.Join(writeErr, file.Sync(), file.Close())
	if err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	privateRoot, err := os.OpenRoot(root)
	if err != nil {
		return fmt.Errorf("open run root: %w", err)
	}
	renameErr := privateRoot.Rename(staging, name)
	closeErr := privateRoot.Close()
	if err := errors.Join(renameErr, closeErr); err != nil {
		return fmt.Errorf("publish %s: %w", name, err)
	}
	cleanup = false
	return nil
}

// PublishArtifact atomically writes one private, validated run artifact and
// returns its content digest.
func PublishArtifact(root, name string, contents []byte) (string, error) {
	if name != "output.json" && name != "inventory.yaml" {
		return "", errors.New("unsupported run artifact")
	}
	staging := "." + name + ".staging"
	file, err := security.CreatePrivateFile(root, staging)
	if err != nil {
		return "", fmt.Errorf("create %s: %w", name, err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(root + string(os.PathSeparator) + staging)
		}
	}()
	_, writeErr := file.Write(contents)
	err = errors.Join(writeErr, file.Sync(), file.Close())
	if err != nil {
		return "", fmt.Errorf("write %s: %w", name, err)
	}
	privateRoot, err := os.OpenRoot(root)
	if err != nil {
		return "", fmt.Errorf("open run root: %w", err)
	}
	renameErr := privateRoot.Rename(staging, name)
	closeErr := privateRoot.Close()
	if err := errors.Join(renameErr, closeErr); err != nil {
		return "", fmt.Errorf("publish %s: %w", name, err)
	}
	cleanup = false
	digest, err := digestFile(root + string(os.PathSeparator) + name)
	if err != nil {
		return "", fmt.Errorf("digest %s: %w", name, err)
	}
	return digest, nil
}

func gitCommit(resolved string) string {
	if len(resolved) == 40 || len(resolved) == 64 {
		return resolved
	}
	return ""
}
