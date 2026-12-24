package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/projectious-work/ainfra/internal/app"
)

func TestDoctorRunDiagnosesLatestRunOfTheDeployment(t *testing.T) {
	t.Parallel()
	const (
		plan    = `{"schemaVersion":1,"deployment":{"name":"run-example"}}`
		started = `{"schemaVersion":1,"operation":"apply","state":"started","occurredAt":"2026-08-12T12:00:00Z"}`
		done    = `{"schemaVersion":1,"operation":"apply","state":"succeeded","occurredAt":"2026-08-12T12:01:00Z"}`
	)
	type files map[string]string
	const older, newer = "20260812T120000Z-example", "20260813T120000Z-example"
	for name, test := range map[string]struct {
		runs   map[string]files
		mode   os.FileMode
		status string
		path   string
	}{
		"nothing retained": {status: "skip"},
		"planned only":     {runs: map[string]files{older: {"plan-record.json": plan, "run.json": "{}"}}, status: "pass", path: older},
		"succeeded": {runs: map[string]files{older: {"plan-record.json": plan, "run.json": "{}",
			"events.jsonl": started + "\n" + done + "\n"}}, status: "pass", path: older},
		"no outcome": {runs: map[string]files{older: {"plan-record.json": plan, "run.json": "{}",
			"events.jsonl": started + "\n"}}, status: "warning", path: older},
		"invalid events": {runs: map[string]files{older: {"plan-record.json": plan, "run.json": "{}",
			"events.jsonl": "{}\n"}}, status: "fail", path: older + "/events.jsonl"},
		"incomplete": {runs: map[string]files{older: {"plan-record.json": plan}}, status: "fail", path: older + "/run.json"},
		"not owner-only": {runs: map[string]files{older: {"plan-record.json": plan, "run.json": "{}"}},
			mode: 0o755, status: "fail", path: older},
		"other deployment is newer": {runs: map[string]files{
			older: {"plan-record.json": plan, "run.json": "{}"},
			newer: {"plan-record.json": strings.Replace(plan, "run-example", "other", 1)},
		}, status: "pass", path: older},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			options := runDoctorOptions(t)
			options.RunDirectory = t.TempDir()
			for id, contents := range test.runs {
				root := filepath.Join(options.RunDirectory, id)
				if err := os.Mkdir(root, 0o700); err != nil {
					t.Fatal(err)
				}
				for file, content := range contents {
					if err := os.WriteFile(filepath.Join(root, file), []byte(content), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				if test.mode != 0 {
					if err := os.Chmod(root, test.mode); err != nil {
						t.Fatal(err)
					}
				}
			}
			response, err := app.DoctorRun(app.DoctorRunRequest{Target: runDeployment(t)}, options)
			if err != nil {
				t.Fatalf("doctor run: %v", err)
			}
			finding := response.Result.Findings[0]
			if finding.Status != test.status || finding.Path != test.path {
				t.Fatalf("finding = %+v, want status %q and path %q", finding, test.status, test.path)
			}
		})
	}
}

func runDeployment(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write(t, filepath.Join(root, "ainfra.yaml"), `apiVersion: ainfra.projectious.work/v1
kind: Deployment
metadata:
  name: run-example
spec:
  template:
    source: local:../template
`)
	return root
}

func runDoctorOptions(t *testing.T) app.DoctorEnvironmentOptions {
	t.Helper()
	return app.DoctorEnvironmentOptions{
		GOOS: "linux", GOARCH: "arm64", WorkingDirectory: t.TempDir(),
		HomeDirectory: t.TempDir(), CacheDirectory: "/cache", RunDirectory: "/runs",
		Environment: map[string]string{},
	}
}
