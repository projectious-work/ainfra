package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/projectious-work/ainfra/internal/app"
	"github.com/projectious-work/ainfra/internal/credential"
	"github.com/projectious-work/ainfra/internal/evidenceexport"
	"github.com/projectious-work/ainfra/internal/output"
	"github.com/projectious-work/ainfra/internal/reconcile"
)

const evidenceSpec = "../../docs/specs/evidence-export/v1"

func evidencePath(name string) string {
	if name == "examples" {
		return filepath.Join(evidenceSpec, "examples/export")
	}
	return filepath.Join(evidenceSpec, "fixtures/export", name)
}

func verifyEvidence(directory, policy string, at time.Time) (output.EvidenceVerification, string) {
	result, err := app.VerifyEvidence(app.EvidenceVerifyRequest{Directory: directory, Policy: policy},
		app.PlanHostOptions{Now: func() time.Time { return at }})
	var failure *evidenceexport.Failure
	if errors.As(err, &failure) {
		return result, failure.Code
	}
	if err != nil {
		return result, err.Error()
	}
	return result, ""
}

func TestEvidenceCases(t *testing.T) {
	t.Parallel()
	catalog, err := os.ReadFile(filepath.Join(evidenceSpec, "interfaces.toml"))
	if err != nil {
		t.Fatal(err)
	}
	member := regexp.MustCompile(`(?m)^(\w+) = (.*)$`)
	blocks := strings.Split(strings.Split(string(catalog), "[[invalid]]")[0], "[[case]]")[1:]
	if len(blocks) != 38 {
		t.Fatalf("cases = %d", len(blocks))
	}
	at := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	for _, block := range blocks {
		values := map[string]string{"signers": "[]"}
		for _, match := range member.FindAllStringSubmatch(block, -1) {
			values[match[1]] = strings.Trim(match[2], `"`)
		}
		result, code := verifyEvidence(evidencePath(values["export"]),
			filepath.Join(evidenceSpec, "fixtures/policies", values["policy"]+".yaml"), at)
		if strings.HasPrefix(values["expect"], "AINFRA-") {
			if code != values["expect"] {
				t.Errorf("%v: %q", values, code)
			}
			continue
		}
		signers, _ := json.Marshal(result.Signers)
		if code != "" || result.Trust != values["expect"] || string(signers) != values["signers"] ||
			result.Runs != (output.EvidenceRuns{Planned: 1, Succeeded: 1, Failed: 1, Unreadable: 1}) {
			t.Errorf("%v: %q %+v", values, code, result)
		}
	}
}

func TestInvalidEvidenceIsRefused(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	policy := filepath.Join(evidenceSpec, "fixtures/policies/unsigned-allowed.yaml")
	contents, err := os.ReadFile(filepath.Join(evidencePath("unsigned"), "evidence.json"))
	if err != nil {
		t.Fatal(err)
	}
	valid := string(contents)
	check := func(name, evidence, want string) string {
		t.Helper()
		directory := t.TempDir()
		if err := os.WriteFile(filepath.Join(directory, "evidence.json"), []byte(evidence), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, code := verifyEvidence(directory, policy, at); code != want {
			t.Errorf("%s: %q, want %q", name, code, want)
		}
		return directory
	}
	replace := func(old, replacement string) string {
		t.Helper()
		if !strings.Contains(valid, old) {
			t.Fatalf("%q is missing", old)
		}
		return strings.Replace(valid, old, replacement, 1)
	}
	const invalid = evidenceexport.CodeInvalid
	directory := check("valid", valid, "")
	check("duplicate member", replace(`"deployment": "development"`, `"deployment": "x1", "deployment": "development"`), invalid)
	check("trailing data", valid+"{}", invalid)
	check("missing member", replace(`"selection": "all",`, ""), invalid)
	check("null list", replace(`"approvals": []`, `"approvals": null`), invalid)
	check("changed outcome", replace(`"outcome": "failed"`, `"outcome": "succeeded"`), invalid)
	check("selected with unreadable runs", replace(`"selection": "all"`, `"selection": "selected"`), invalid)
	check("other predicate", replace("operational-evidence/v1", "deployment-provenance/v1"), invalid)
	check("future", replace(`"exportedAt": "2026-12-24T20:00:00Z"`, `"exportedAt": "2026-12-25T12:06:00Z"`), evidenceexport.CodeAge)
	check("tolerated clock", replace(`"exportedAt": "2026-12-24T20:00:00Z"`, `"exportedAt": "2026-12-25T12:04:00Z"`), "")
	fixtures, err := filepath.Glob(filepath.Join(evidenceSpec, "fixtures/invalid/evidence-*.json"))
	if err != nil || len(fixtures) != 9 {
		t.Fatal(fixtures, err)
	}
	for _, path := range fixtures {
		fixture, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		check(path, string(fixture), invalid)
	}
	if _, code := verifyEvidence(handoverPath("examples"), policy, at); code != invalid {
		t.Errorf("a handover: %q", code)
	}

	inside := filepath.Join(directory, "policy.yaml")
	policyContents, err := os.ReadFile(policy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inside, policyContents, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, code := verifyEvidence(directory, inside, at); code != invalid {
		t.Errorf("a policy inside the export: %q", code)
	}
	if _, code := verifyEvidence(directory, policy, at); code != invalid {
		t.Errorf("an additional file: %q", code)
	}
	linked := t.TempDir()
	target, err := filepath.Abs(filepath.Join(evidencePath("unsigned"), "evidence.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(linked, "evidence.json")); err != nil {
		t.Fatal(err)
	}
	if _, code := verifyEvidence(linked, policy, at); code != invalid {
		t.Errorf("a link: %q", code)
	}
}

// recordedProject creates a deployment whose run storage holds the recorded
// runs of the specification.
func recordedProject(t *testing.T) (app.PlanHostOptions, string, string) {
	t.Helper()
	root := t.TempDir()
	deployment, runs := filepath.Join(root, "deployment"), filepath.Join(root, "state/ainfra/runs")
	for _, directory := range []string{deployment, runs} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	manifest := "apiVersion: ainfra.projectious.work/v1\nkind: Deployment\nmetadata:\n  name: development\n" +
		"spec:\n  template:\n    source: local:./template\n"
	if err := os.WriteFile(filepath.Join(deployment, "ainfra.yaml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	recorded := filepath.Join(evidenceSpec, "fixtures/run-storage/runs")
	err := filepath.WalkDir(recorded, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(recorded, path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return os.MkdirAll(filepath.Join(runs, relative), 0o700)
		}
		contents, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(runs, relative), contents, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	return app.PlanHostOptions{WorkingDirectory: root, HomeDirectory: root, RunDirectory: runs,
		AinfraVersion: "1.0.0"}, deployment, runs
}

func exportEvidence(options app.PlanHostOptions, deployment, name string, runs ...string) (string, string) {
	directory := filepath.Join(options.WorkingDirectory, name)
	_, err := app.ExportEvidence(context.Background(), app.EvidenceExportRequest{Target: deployment,
		Directory: directory, RunIDs: runs}, options)
	return directory, refusalCode(err)
}

func refusalCode(err error) string {
	var failure *evidenceexport.Failure
	if errors.As(err, &failure) {
		return failure.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func TestRecordedRunsOfTheSpecification(t *testing.T) {
	t.Parallel()
	options, deployment, _ := recordedProject(t)
	directory, code := exportEvidence(options, deployment, "evidence")
	if code != "" {
		t.Fatal(code)
	}
	decode := func(path string) map[string]any {
		contents, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var value map[string]any
		if err := json.Unmarshal(contents, &value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	expected := decode(filepath.Join(evidenceSpec, "fixtures/run-storage/expected.json"))
	predicate, _ := decode(filepath.Join(directory, "evidence.json"))["predicate"].(map[string]any)
	for name, want := range expected {
		if !reflect.DeepEqual(predicate[name], want) {
			got, _ := json.MarshalIndent(predicate[name], "", " ")
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestEvidenceExportRefusals(t *testing.T) {
	t.Parallel()
	options, deployment, runs := recordedProject(t)
	refuse := func(want string, selected ...string) {
		t.Helper()
		directory, code := exportEvidence(options, deployment, "refused", selected...)
		if code != want {
			t.Errorf("code %q, want %q", code, want)
		}
		if _, err := os.Lstat(directory); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the destination exists: %v", err)
		}
	}
	release, err := (reconcile.FileLocker{}).Lock(deployment, "ainfra.yaml")
	if err != nil {
		t.Fatal(err)
	}
	refuse(evidenceexport.CodeBusy)
	if err := release(); err != nil {
		t.Fatal(err)
	}
	release, err = (reconcile.FileLocker{}).TryShared(deployment, "ainfra.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, code := exportEvidence(options, deployment, "together"); code != "" {
		t.Errorf("a second export was refused: %s", code)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	interrupted, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = app.ExportEvidence(interrupted, app.EvidenceExportRequest{Target: deployment,
		Directory: filepath.Join(options.WorkingDirectory, "refused")}, options)
	if refusalCode(err) != evidenceexport.CodeStorage {
		t.Errorf("interruption: %v", err)
	}

	// Without a readable run, the refusal names the unreadable ones.
	const suffix = "T090000Z-0123456789abcdef0123456789abcdef"
	for _, day := range []string{"20261201", "20261202", "20261203"} {
		if err := os.RemoveAll(filepath.Join(runs, day+suffix)); err != nil {
			t.Fatal(err)
		}
	}
	_, err = app.ExportEvidence(context.Background(), app.EvidenceExportRequest{Target: deployment,
		Directory: filepath.Join(options.WorkingDirectory, "refused")}, options)
	if refusalCode(err) != evidenceexport.CodeRun || !strings.Contains(err.Error(), "11 cannot be described") ||
		!strings.Contains(err.Error(), "20261207"+suffix+" invalid-events") {
		t.Errorf("only unreadable runs: %v", err)
	}
	if err := errors.Join(os.RemoveAll(runs), os.WriteFile(runs, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	refuse(evidenceexport.CodeStorage)
	refuse(evidenceexport.CodeStorage, "20261201"+suffix)
	if err := os.WriteFile(filepath.Join(deployment, "ainfra.yaml"), []byte("kind: Unknown\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	refuse(evidenceexport.CodeContract)
}

func TestClosedRunIsListed(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root opens every directory")
	}
	options, deployment, runs := recordedProject(t)
	const id = "20261201T090000Z-0123456789abcdef0123456789abcdef"
	closed := filepath.Join(runs, id)
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o700) })
	directory, code := exportEvidence(options, deployment, "evidence")
	contents, err := os.ReadFile(filepath.Join(directory, "evidence.json"))
	if code != "" || err != nil || !regexp.MustCompile(id+`",\s+"reason": "invalid-record"`).Match(contents) {
		t.Errorf("a closed run: %q %v", code, err)
	}
	if _, code := exportEvidence(options, deployment, "selected", id); code != evidenceexport.CodeRun {
		t.Errorf("a closed run was selected: %q", code)
	}
}

// A failing plan removes its run while an export reads the others.
func TestEvidenceExportSurvivesFailingPlans(t *testing.T) {
	t.Parallel()
	options, deployment, runs := recordedProject(t)
	source := filepath.Join(runs, "20261203T090000Z-0123456789abcdef0123456789abcdef")
	stop, stopped := make(chan struct{}), make(chan error, 1)
	go func() {
		for {
			select {
			case <-stop:
				stopped <- nil
				return
			default:
			}
			volatile := filepath.Join(runs, "20261205T100000Z-0123456789abcdef0123456789abcdef")
			if err := errors.Join(os.CopyFS(volatile, os.DirFS(source)), os.RemoveAll(volatile)); err != nil {
				stopped <- err
				return
			}
		}
	}()
	for index := range 40 {
		if _, code := exportEvidence(options, deployment, fmt.Sprint("evidence-", index)); code != "" {
			t.Errorf("export %d: %s", index, code)
		}
	}
	close(stop)
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
}

// The limit applies before the key is obtained, whose source is missing here.
func TestLargeEvidenceIsRefusedBeforeTheKeyIsObtained(t *testing.T) {
	t.Parallel()
	options, deployment, runs := recordedProject(t)
	configuration := filepath.Join(options.WorkingDirectory, "config.yaml")
	contents := "apiVersion: ainfra.projectious.work/v1\nkind: CLIConfig\ncredentialProfiles:\n  main:\n" +
		"    provider: environment\n    variable: MISSING_KEY\nevidenceExport:\n  signingProfile: main\n"
	if err := os.WriteFile(configuration, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	const id = "20261203T090000Z-0123456789abcdef0123456789abcdef"
	export := func() error {
		_, err := app.ExportEvidence(context.Background(), app.EvidenceExportRequest{Target: deployment,
			ConfigPath: configuration, Directory: filepath.Join(options.WorkingDirectory, "evidence")}, options)
		return err
	}
	if failures, _ := credential.Failures(export()); len(failures) != 1 || failures[0].Code != "AINFRA-E6005" {
		t.Errorf("the missing key: %+v", failures)
	}
	record, err := os.ReadFile(filepath.Join(runs, id, "plan-record.json"))
	if err != nil {
		t.Fatal(err)
	}
	input := `{"path": "x", "digest": "sha256:` + strings.Repeat("0", 64) + `"}`
	inputs := `"inputs": [` + strings.Repeat(input+",", 9000) + input + "]"
	large := strings.Replace(string(record), `"inputs": []`, inputs, 1)
	for index := range 12 {
		name := fmt.Sprintf("20261203T0900%02dZ-1123456789abcdef0123456789abcdef", index)
		if err := os.CopyFS(filepath.Join(runs, name), os.DirFS(filepath.Join(runs, id))); err != nil {
			t.Fatal(err)
		}
		for file, text := range map[string]string{"plan-record.json": large, "run.json": ""} {
			path := filepath.Join(runs, name, file)
			if text == "" {
				contents, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				text = string(contents)
			}
			if err := os.WriteFile(path, []byte(strings.ReplaceAll(text, id, name)), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if code := refusalCode(export()); code != evidenceexport.CodeSize {
		t.Errorf("large evidence: %q", code)
	}
}

func TestSecretShapesEqualTheSpecification(t *testing.T) {
	t.Parallel()
	catalog, err := os.ReadFile(filepath.Join(evidenceSpec, "interfaces.toml"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(string(catalog), "patterns = [\n")
	section, _, _ = strings.Cut(section, "\n]")
	var patterns []string
	for _, line := range strings.Split(section, "\n") {
		patterns = append(patterns, strings.Trim(strings.TrimSpace(line), "',"))
	}
	if !slices.Equal(patterns, evidenceexport.SecretPatterns) {
		t.Errorf("patterns: %q", patterns)
	}
}
