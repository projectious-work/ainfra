// Package tofu constructs and executes controlled OpenTofu invocations.
package tofu

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	childexec "github.com/projectious-work/ainfra/internal/exec"
	"github.com/projectious-work/ainfra/internal/security"
)

// Run executes one already-policy-bound OpenTofu request.
type Run func(context.Context, childexec.Request) (childexec.Result, error)

// Adapter binds OpenTofu to an immutable executable and explicit environment.
type Adapter struct {
	Executable  security.Executable
	Environment security.Environment
	Run         Run
	EvidenceIO  childexec.IOPolicy
}

// Invocation is a display-safe record of an OpenTofu boundary call.
type Invocation struct {
	Executable  string
	Arguments   []string
	WorkingRoot string
	WorkingDir  string
}

// Outcome records the invocation and observed process result.
type Outcome struct {
	Invocation Invocation
	Result     childexec.Result
}

// Summary is a secret-free structural count derived from OpenTofu plan JSON.
type Summary struct {
	Create  int `json:"create"`
	Update  int `json:"update"`
	Delete  int `json:"delete"`
	Replace int `json:"replace"`
	Read    int `json:"read"`
	NoOp    int `json:"noOp"`
}

// ResourceChange counts equal changes of a saved plan. It never contains a
// resource name, an address, or a value.
type ResourceChange struct {
	Mode     string `json:"mode"`
	Type     string `json:"type"`
	Provider string `json:"provider"`
	Action   string `json:"action"`
	Count    int    `json:"count"`
}

// Version returns the OpenTofu version reported by the bound executable.
func (adapter Adapter) Version(ctx context.Context, root string) (string, error) {
	var output bytes.Buffer
	_, err := adapter.executeWithIO(ctx, root, ".", []string{"version", "-json"},
		childexec.IOPolicy{Stdout: &boundedWriter{destination: &output, remaining: 1 << 20}})
	if err != nil {
		return "", err
	}
	var document struct {
		Version string `json:"terraform_version"`
	}
	if err := json.Unmarshal(output.Bytes(), &document); err != nil {
		return "", fmt.Errorf("decode OpenTofu version: %w", err)
	}
	if document.Version == "" {
		return "", errors.New("OpenTofu version response omitted terraform_version")
	}
	return document.Version, nil
}

// Init initializes the native module with declared backend files in order.
func (adapter Adapter) Init(ctx context.Context, root, directory string, backendFiles []string) (Outcome, error) {
	arguments := []string{"init", "-input=false", "-no-color"}
	for _, path := range backendFiles {
		if err := validateInputPath(root, directory, path); err != nil {
			return Outcome{}, fmt.Errorf("backend configuration: %w", err)
		}
		arguments = append(arguments, "-backend-config="+filepath.Clean(path))
	}
	return adapter.execute(ctx, root, directory, arguments)
}

// FormatCheck reports whether native files are canonically formatted.
func (adapter Adapter) FormatCheck(ctx context.Context, root, directory string) (Outcome, error) {
	return adapter.execute(ctx, root, directory, []string{"fmt", "-check", "-recursive", "-no-color"})
}

// InitWithoutBackend resolves providers and modules without configuring or
// contacting a state backend.
func (adapter Adapter) InitWithoutBackend(ctx context.Context, root, directory string) (Outcome, error) {
	return adapter.execute(ctx, root, directory, []string{"init", "-backend=false", "-input=false", "-no-color"})
}

// Validate checks an initialized native module without planning a change.
func (adapter Adapter) Validate(ctx context.Context, root, directory string) (Outcome, error) {
	return adapter.execute(ctx, root, directory, []string{"validate", "-no-color"})
}

// Plan creates an apply or destroy saved plan with variable files in order.
func (adapter Adapter) Plan(ctx context.Context, root, directory, output string, variableFiles []string, destroy bool) (Outcome, error) {
	if err := validateOutputPath(root, directory, output); err != nil {
		return Outcome{}, fmt.Errorf("saved plan output: %w", err)
	}
	arguments := []string{"plan", "-input=false", "-no-color", "-out=" + filepath.Clean(output)}
	if destroy {
		arguments = append(arguments, "-destroy")
	}
	for _, path := range variableFiles {
		if err := validateInputPath(root, directory, path); err != nil {
			return Outcome{}, fmt.Errorf("variable file: %w", err)
		}
		arguments = append(arguments, "-var-file="+filepath.Clean(path))
	}
	return adapter.execute(ctx, root, directory, arguments)
}

// Apply executes only an existing contained saved plan.
func (adapter Adapter) Apply(ctx context.Context, root, directory, planPath string) (Outcome, error) {
	if err := validateInputPath(root, directory, planPath); err != nil {
		return Outcome{}, fmt.Errorf("saved plan: %w", err)
	}
	return adapter.execute(ctx, root, directory,
		[]string{"apply", "-input=false", "-no-color", filepath.Clean(planPath)})
}

// Output reads the complete bounded output envelope, rejects a sensitive
// declared output, and returns only that output's JSON value. Other output
// values are never returned to the application layer or persisted.
func (adapter Adapter) Output(ctx context.Context, root, directory, name string) ([]byte, Outcome, error) {
	if name == "" {
		return nil, Outcome{}, errors.New("declared output name required")
	}
	for _, character := range name {
		if character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' ||
			character >= '0' && character <= '9' || character == '_' || character == '-' {
			continue
		}
		return nil, Outcome{}, errors.New("declared output name is invalid")
	}
	var output bytes.Buffer
	outcome, err := adapter.executeWithIO(ctx, root, directory,
		[]string{"output", "-json"},
		childexec.IOPolicy{Stdout: &boundedWriter{destination: &output, remaining: 16 << 20}})
	if err != nil {
		return nil, outcome, err
	}
	var document map[string]struct {
		Sensitive bool            `json:"sensitive"`
		Value     json.RawMessage `json:"value"`
	}
	decoder := json.NewDecoder(bytes.NewReader(output.Bytes()))
	if err := decoder.Decode(&document); err != nil {
		return nil, outcome, fmt.Errorf("decode OpenTofu outputs: %w", err)
	}
	selected, exists := document[name]
	if !exists {
		return nil, outcome, fmt.Errorf("OpenTofu omitted declared output %q", name)
	}
	if selected.Sensitive {
		return nil, outcome, fmt.Errorf("declared output %q is sensitive", name)
	}
	if len(selected.Value) == 0 || bytes.Equal(selected.Value, []byte("null")) {
		return nil, outcome, fmt.Errorf("declared output %q has no value", name)
	}
	return append([]byte(nil), selected.Value...), outcome, nil
}

// ShowSummary derives action counts without retaining values from raw plan JSON.
func (adapter Adapter) ShowSummary(ctx context.Context, root, directory, planPath string) (Summary, Outcome, error) {
	summary, _, outcome, err := adapter.ShowChanges(ctx, root, directory, planPath)
	return summary, outcome, err
}

// ShowChanges additionally counts the changes for each type of resource.
func (adapter Adapter) ShowChanges(ctx context.Context, root, directory, planPath string) (
	Summary, []ResourceChange, Outcome, error,
) {
	if err := validateInputPath(root, directory, planPath); err != nil {
		return Summary{}, nil, Outcome{}, fmt.Errorf("saved plan: %w", err)
	}
	var output bytes.Buffer
	outcome, err := adapter.executeWithIO(ctx, root, directory, []string{"show", "-json", filepath.Clean(planPath)}, childexec.IOPolicy{Stdout: &boundedWriter{destination: &output, remaining: 16 << 20}})
	if err != nil {
		return Summary{}, nil, outcome, err
	}
	var document struct {
		ResourceChanges []struct {
			Mode         string `json:"mode"`
			Type         string `json:"type"`
			ProviderName string `json:"provider_name"`
			Change       struct {
				Actions []string `json:"actions"`
			} `json:"change"`
		} `json:"resource_changes"`
	}
	decoder := json.NewDecoder(bytes.NewReader(output.Bytes()))
	if err := decoder.Decode(&document); err != nil {
		return Summary{}, nil, outcome, fmt.Errorf("decode OpenTofu plan summary: %w", err)
	}
	var summary Summary
	counts := map[ResourceChange]int{}
	for _, resource := range document.ResourceChanges {
		actions, action := resource.Change.Actions, ""
		switch {
		case len(actions) == 1 && actions[0] == "create":
			summary.Create++
			action = "create"
		case len(actions) == 1 && actions[0] == "update":
			summary.Update++
			action = "update"
		case len(actions) == 1 && actions[0] == "delete":
			summary.Delete++
			action = "delete"
		case len(actions) == 1 && actions[0] == "read":
			summary.Read++
			action = "read"
		case len(actions) == 1 && actions[0] == "no-op":
			summary.NoOp++
			action = "no-op"
		case len(actions) == 2 && ((actions[0] == "delete" && actions[1] == "create") || (actions[0] == "create" && actions[1] == "delete")):
			summary.Replace++
			action = "replace"
		default:
			return Summary{}, nil, outcome, errors.New("OpenTofu plan contains unsupported actions")
		}
		counts[ResourceChange{Mode: resource.Mode, Type: resource.Type, Provider: resource.ProviderName, Action: action}]++
	}
	changes := make([]ResourceChange, 0, len(counts))
	for change, count := range counts {
		change.Count = count
		changes = append(changes, change)
	}
	slices.SortFunc(changes, func(left, right ResourceChange) int {
		return cmp.Or(cmp.Compare(left.Mode, right.Mode), cmp.Compare(left.Type, right.Type),
			cmp.Compare(left.Provider, right.Provider), cmp.Compare(left.Action, right.Action))
	})
	return summary, changes, outcome, nil
}

type boundedWriter struct {
	destination *bytes.Buffer
	remaining   int
}

func (writer *boundedWriter) Write(contents []byte) (int, error) {
	if len(contents) > writer.remaining {
		return 0, errors.New("OpenTofu plan summary exceeds size limit")
	}
	written, err := writer.destination.Write(contents)
	writer.remaining -= written
	return written, err
}

func (adapter Adapter) execute(ctx context.Context, root, directory string, arguments []string) (Outcome, error) {
	return adapter.executeWithIO(ctx, root, directory, arguments, adapter.EvidenceIO)
}

func (adapter Adapter) executeWithIO(ctx context.Context, root, directory string, arguments []string, policy childexec.IOPolicy) (Outcome, error) {
	run := adapter.Run
	if run == nil {
		runner := childexec.Runner{}
		run = runner.Run
	}
	invocation := Invocation{Executable: adapter.Executable.Path(), Arguments: append([]string(nil), arguments...), WorkingRoot: root, WorkingDir: directory}
	result, err := run(ctx, childexec.Request{Executable: adapter.Executable, Args: arguments, WorkingRoot: root, WorkingDir: directory, Environment: adapter.Environment, IO: policy})
	outcome := Outcome{Invocation: invocation, Result: result}
	if err != nil {
		return outcome, err
	}
	if result.Cancelled {
		return outcome, context.Canceled
	}
	if result.ExitCode != 0 {
		return outcome, fmt.Errorf("opentofu exited with status %d", result.ExitCode)
	}
	return outcome, nil
}

func validateInputPath(root, directory, path string) error {
	if path == "" || filepath.IsAbs(path) {
		return errors.New("contained relative path required")
	}
	resolved, err := security.ResolveContained(root, filepath.Join(directory, path))
	if err != nil {
		return err
	}
	return security.RequireRegular(resolved)
}

func validateOutputPath(root, directory, path string) error {
	if path == "" || filepath.IsAbs(path) {
		return errors.New("contained relative path required")
	}
	parent, err := security.ResolveContained(root, filepath.Join(directory, filepath.Dir(path)))
	if err != nil {
		return err
	}
	info, err := filepath.Abs(parent)
	if err != nil || info == "" {
		return errors.New("invalid output parent")
	}
	return nil
}
