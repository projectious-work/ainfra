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
	"github.com/projectious-work/ainfra/internal/catalog"
	"github.com/projectious-work/ainfra/internal/output"
)

const catalogSpec = "../../docs/specs/template-catalog/v1"

func verifyCatalog(directory, policy string, at time.Time) (output.CatalogVerification, string) {
	result, err := app.VerifyCatalog(app.CatalogVerifyRequest{Directory: directory, Policy: policy},
		app.PlanHostOptions{WorkingDirectory: ".", Now: func() time.Time { return at }})
	var refused *catalog.Failure
	if errors.As(err, &refused) {
		return result, refused.Code
	}
	if err != nil {
		return result, err.Error()
	}
	return result, ""
}

func catalogPath(name string) string {
	if name == "examples" {
		return filepath.Join(catalogSpec, "examples/catalog")
	}
	return filepath.Join(catalogSpec, "fixtures/catalogs", name)
}

func catalogPolicy(name string) string {
	return filepath.Join(catalogSpec, "fixtures/policies", name+".yaml")
}

// catalogCasesAt is the clock that the specification sets for its cases.
var catalogCasesAt = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

func TestCatalogCases(t *testing.T) {
	t.Parallel()
	contents, err := os.ReadFile(filepath.Join(catalogSpec, "interfaces.toml"))
	if err != nil {
		t.Fatal(err)
	}
	member := regexp.MustCompile(`(?m)^(\w+) = (.*)$`)
	blocks := strings.Split(string(contents), "[[case]]\n")[1:]
	if len(blocks) != 16 {
		t.Fatalf("cases = %d", len(blocks))
	}
	list := func(values []string) string {
		encoded, _ := json.Marshal(values)
		return strings.ReplaceAll(string(encoded), ",", ", ")
	}
	for _, block := range blocks {
		values := map[string]string{}
		for _, match := range member.FindAllStringSubmatch(block, -1) {
			values[match[1]] = strings.Trim(match[2], `"`)
		}
		result, code := verifyCatalog(catalogPath(values["catalog"]), catalogPolicy(values["policy"]), catalogCasesAt)
		if strings.HasPrefix(values["expect"], "AINFRA-") {
			if code != values["expect"] {
				t.Errorf("%v: %q", values, code)
			}
			continue
		}
		var accepted []string
		for _, entry := range result.Templates {
			if entry.Accepted {
				accepted = append(accepted, entry.Version)
			}
			if entry.Accepted != (len(entry.Refusals) == 0) || !entry.Supported {
				t.Errorf("%v: %+v", values, entry)
			}
		}
		if code != "" || result.Trust != values["expect"] || list(result.Signers) != values["signers"] ||
			list(accepted) != values["accepted"] {
			t.Errorf("%v: %q %+v", values, code, result)
		}
	}
}

func TestInvalidCatalogsAndPoliciesAreRefused(t *testing.T) {
	t.Parallel()
	expect := func(name, directory, policy, want string) {
		t.Helper()
		if _, code := verifyCatalog(directory, policy, catalogCasesAt); code != want {
			t.Errorf("%s: %q, want %q", name, code, want)
		}
	}
	write := func(path, contents string, mode os.FileMode) string {
		t.Helper()
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	read := func(path string) string {
		t.Helper()
		contents, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(contents)
	}
	unsigned := catalogPolicy("unsigned-allowed")
	var invalid []string
	for _, pattern := range []string{"fixtures/invalid/catalog-*.json", "fixtures/refused/catalog-*.json"} {
		found, err := filepath.Glob(filepath.Join(catalogSpec, pattern))
		if err != nil || len(found) < 4 {
			t.Fatal("fixtures are missing", pattern, err)
		}
		invalid = append(invalid, found...)
	}
	for _, path := range invalid {
		directory := t.TempDir()
		write(filepath.Join(directory, "catalog.json"), read(path), 0o600)
		expect(path, directory, unsigned, catalog.CodeInvalid)
	}
	policies, err := filepath.Glob(filepath.Join(catalogSpec, "fixtures/invalid/policy-*.yaml"))
	if err != nil || len(policies) == 0 {
		t.Fatal("policies are missing", err)
	}
	for _, path := range policies {
		expect(path, catalogPath("examples"), path, catalog.CodeInvalid)
	}

	two, base := catalogPath("two-signers"), t.TempDir()
	valid := read(catalogPolicy("threshold-two"))
	keys := regexp.MustCompile(`publicKey: \S+`).FindAllString(valid, -1)
	for name, contents := range map[string]string{
		"doubled key":        strings.Replace(valid, keys[1], keys[0], 1),
		"high threshold":     strings.Replace(valid, "threshold: 2", "threshold: 3", 1),
		"attestation scheme": valid + "attestations: [\"http://example.invalid/type\"]\n",
		"two documents":      valid + "---\nkind: Other\n",
		"sequence zero":      valid + "minimumSequence: 0\n",
		"empty":              "",
	} {
		expect(name, two, write(filepath.Join(base, "policy.yaml"), contents, 0o600), catalog.CodeInvalid)
	}
	policy := write(filepath.Join(base, "policy.yaml"), valid, 0o600)
	expect("valid copy", two, policy, "")
	expect("policy writable by others", two, write(filepath.Join(base, "open.yaml"), valid, 0o622), catalog.CodeInvalid)
	expect("missing policy", two, filepath.Join(base, "missing"), catalog.CodeInvalid)
	expect("missing catalog", filepath.Join(base, "missing"), policy, catalog.CodeInvalid)

	copyTo := func() string {
		t.Helper()
		target := filepath.Join(t.TempDir(), "catalog")
		if err := os.CopyFS(target, os.DirFS(two)); err != nil {
			t.Fatal(err)
		}
		return target
	}
	changed := copyTo()
	inside := write(filepath.Join(changed, "policy.yaml"), valid, 0o600)
	expect("policy inside the catalog", changed, inside, catalog.CodeInvalid)
	expect("other files are ignored", changed, policy, "")
	for _, name := range []string{"catalog.json", "catalog.dsse.json"} {
		changed = copyTo()
		path := filepath.Join(changed, name)
		text := read(path)
		first := regexp.MustCompile(`"\w+": `).FindString(text)
		for defect, contents := range map[string]string{
			"duplicate member": strings.Replace(text, first, first+"null, "+first, 1),
			"trailing data":    text + "{}",
			"empty":            "",
		} {
			write(path, contents, 0o600)
			expect(name+" with "+defect, changed, policy, catalog.CodeInvalid)
		}
		if err := errors.Join(os.Remove(path), os.Symlink(policy, path)); err != nil {
			t.Fatal(err)
		}
		expect(name+" as a link", changed, policy, catalog.CodeInvalid)
	}
	changed = copyTo()
	if err := os.Truncate(filepath.Join(changed, "catalog.json"), 16<<20+1); err != nil {
		t.Fatal(err)
	}
	expect("large file", changed, policy, catalog.CodeInvalid)

	issued := time.Date(2026, 12, 25, 6, 0, 0, 0, time.UTC)
	for at, want := range map[time.Time]string{
		issued.Add(-5 * time.Minute):             "",
		issued.Add(-5*time.Minute - time.Second): catalog.CodeAge,
		issued.Add(720 * time.Hour):              "",
		issued.Add(720*time.Hour + time.Second):  catalog.CodeAge,
	} {
		if _, code := verifyCatalog(two, policy, at); code != want {
			t.Errorf("at %s: %q, want %q", at, code, want)
		}
	}
}
