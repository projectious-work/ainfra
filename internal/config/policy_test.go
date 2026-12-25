package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/projectious-work/ainfra/internal/config"
	"github.com/projectious-work/ainfra/internal/policy"
)

const policySpecification = "../../docs/specs/policy-checks/v1/"

func resolvePolicy(t *testing.T, diagnostic bool, files ...config.File) (config.Effective, error) {
	t.Helper()
	return config.Resolve(config.ResolveOptions{Defaults: config.Defaults("/cache", "/runs"),
		Files: files, DiagnosticProject: diagnostic})
}

func policyCode(err error) string {
	if failures := policy.Failures(err); len(failures) == 1 {
		return failures[0].Code
	}
	return ""
}

func TestPolicyChecksAreResolvedAndShown(t *testing.T) {
	t.Parallel()
	example := policySpecification + "examples/config.yaml"
	effective, err := resolvePolicy(t, false, config.File{Layer: config.LayerUser, Path: example},
		config.File{Layer: config.LayerExplicit, Path: example, Required: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(effective.Settings.Policy.At(policy.GatePlan)) != 1 || len(effective.Settings.Policy.At(policy.GateDestroy)) != 0 {
		t.Errorf("checks %+v", effective.Settings.Policy)
	}
	shown := false
	for _, entry := range effective.Entries {
		if entry.Key == "policyChecks" {
			shown = entry.Value == "company-rules (plan, apply)" && entry.Source == config.LayerExplicit && len(entry.Overridden) == 0
		}
	}
	if !shown {
		t.Errorf("entries %+v", effective.Entries)
	}
}

func TestInvalidPolicyChecksAreRefused(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(policySpecification + "fixtures/invalid/config-*.yaml")
	if err != nil || len(files) == 0 {
		t.Fatal("no fixtures", err)
	}
	empty := filepath.Join(t.TempDir(), "null.yaml")
	if err := os.WriteFile(empty, []byte("apiVersion: ainfra.projectious.work/v1\nkind: CLIConfig\npolicyChecks:\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, file := range append(files, empty) {
		effective, err := resolvePolicy(t, false, config.File{Layer: config.LayerUser, Path: file})
		if err != nil || policyCode(effective.Settings.Policy.Failure) != policy.CodeInvalid {
			t.Errorf("%s: %v, %v", file, err, effective.Settings.Policy.Failure)
		}
	}
}

func TestProjectCannotConfigurePolicyChecks(t *testing.T) {
	t.Parallel()
	file := config.File{Layer: config.LayerProject, Path: policySpecification + "examples/config.yaml"}
	if _, err := resolvePolicy(t, false, file); policyCode(err) != policy.CodeUntrusted {
		t.Errorf("got %v", err)
	}
	effective, err := resolvePolicy(t, true, file)
	if err != nil || strings.Join(effective.Rejected, " ") != "policyChecks" || len(effective.Settings.Policy.Definitions) != 0 {
		t.Errorf("rejected %v: %v", effective.Rejected, err)
	}
}
