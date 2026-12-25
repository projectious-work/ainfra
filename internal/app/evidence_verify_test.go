package app_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/projectious-work/ainfra/internal/app"
	"github.com/projectious-work/ainfra/internal/evidenceexport"
	"github.com/projectious-work/ainfra/internal/output"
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
	blocks := strings.Split(string(catalog), "[[case]]")[1:]
	if len(blocks) != 12 {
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
	if err != nil || len(fixtures) != 4 {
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
