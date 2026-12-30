package app_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/projectious-work/ainfra/internal/app"
	"github.com/projectious-work/ainfra/internal/handover"
	"github.com/projectious-work/ainfra/internal/output"
)

// handoverLimit is the largest accepted size of one file of a handover.
const handoverLimit = 16 << 20

const handoverSpec = "../../docs/specs/target-handover/v1"

// casesAt is the clock that the specification sets for its cases.
var casesAt = time.Date(2026, 12, 24, 21, 0, 0, 0, time.UTC)

func verifyAt(directory, policy string, at time.Time) (output.TargetVerification, string) {
	result, err := app.VerifyTarget(app.TargetVerifyRequest{Directory: directory, Policy: policy},
		app.PlanHostOptions{WorkingDirectory: ".", Now: func() time.Time { return at }})
	var refused *handover.Failure
	if errors.As(err, &refused) {
		return result, refused.Code
	}
	if err != nil {
		return result, err.Error()
	}
	return result, ""
}

func handoverPath(name string) string {
	if name == "examples" {
		return filepath.Join(handoverSpec, "examples/handover")
	}
	return filepath.Join(handoverSpec, "fixtures/handover", name)
}

func TestHandoverCases(t *testing.T) {
	t.Parallel()
	catalog, err := os.ReadFile(filepath.Join(handoverSpec, "interfaces.toml"))
	if err != nil {
		t.Fatal(err)
	}
	member := regexp.MustCompile(`(?m)^(\w+) = (.*)$`)
	blocks := strings.Split(string(catalog), "[[case]]")[1:]
	if len(blocks) != 16 {
		t.Fatalf("cases = %d", len(blocks))
	}
	for _, block := range blocks {
		values := map[string]string{}
		for _, match := range member.FindAllStringSubmatch(block, -1) {
			values[match[1]] = strings.Trim(match[2], `"`)
		}
		result, code := verifyAt(handoverPath(values["handover"]),
			filepath.Join(handoverSpec, "fixtures/policies", values["policy"]+".yaml"), casesAt)
		if strings.HasPrefix(values["expect"], "AINFRA-") {
			if code != values["expect"] {
				t.Errorf("%v: %q", values, code)
			}
			continue
		}
		signers := values["signers"]
		if signers == "" {
			signers = "[]"
		}
		got, _ := json.Marshal(result.Signers)
		if code != "" || result.Trust != values["expect"] || string(got) != strings.ReplaceAll(signers, ", ", ",") {
			t.Errorf("%v: %q %+v", values, code, result)
		}
	}
}

func TestInvalidPoliciesAndHandoversAreRefused(t *testing.T) {
	t.Parallel()
	valid, err := os.ReadFile(filepath.Join(handoverSpec, "fixtures/policies/threshold-two.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	policy := filepath.Join(directory, "policy.yaml")
	expect := func(name, handover, policy, want string) {
		t.Helper()
		if _, code := verifyAt(handover, policy, casesAt); code != want {
			t.Errorf("%s: %q, want %q", name, code, want)
		}
	}
	write := func(path, contents string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	two := handoverPath("two-signers")
	invalid, err := filepath.Glob(filepath.Join(handoverSpec, "fixtures/invalid/policy-*.yaml"))
	if err != nil || len(invalid) == 0 {
		t.Fatal("no invalid policies", err)
	}
	for _, path := range invalid {
		expect(path, two, path, handover.CodeInvalid)
	}
	write(policy, string(valid))
	expect("valid copy", two, policy, "")
	keys := regexp.MustCompile(`publicKey: \S+`).FindAllString(string(valid), -1)
	for name, contents := range map[string]string{
		"doubled key":     strings.Replace(string(valid), keys[1], keys[0], 1),
		"high threshold":  strings.Replace(string(valid), "threshold: 2", "threshold: 3", 1),
		"reversed period": strings.Replace(string(valid), keys[0], keys[0]+"\n    notBefore: 2026-02-01T00:00:00Z\n    notAfter: 2026-01-01T00:00:00Z", 1),
		"unknown field":   string(valid) + "extra: true\n",
		"two documents":   string(valid) + "---\nkind: Other\n",
		"empty":           "",
	} {
		if contents == string(valid) {
			t.Fatalf("%s changes nothing", name)
		}
		write(policy, contents)
		expect(name, two, policy, handover.CodeInvalid)
	}
	write(policy, string(valid))
	if err := os.Chmod(policy, 0o620); err != nil {
		t.Fatal(err)
	}
	expect("policy writable by others", two, policy, handover.CodeInvalid)
	if err := os.Chmod(policy, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(directory, "policy-link.yaml")
	if err := os.Symlink(policy, link); err != nil {
		t.Fatal(err)
	}
	expect("link to a policy", two, link, "")
	expect("missing policy", two, filepath.Join(directory, "missing"), handover.CodeInvalid)
	expect("missing handover", filepath.Join(directory, "missing"), policy, handover.CodeInvalid)

	copyTo := func() string {
		t.Helper()
		target := filepath.Join(t.TempDir(), "handover")
		if err := os.CopyFS(target, os.DirFS(two)); err != nil {
			t.Fatal(err)
		}
		return target
	}
	changed := copyTo()
	write(filepath.Join(changed, "policy.yaml"), string(valid))
	expect("policy inside the handover", changed, filepath.Join(changed, "policy.yaml"), handover.CodeInvalid)
	inside := filepath.Join(directory, "inside.yaml")
	if err := os.Symlink(filepath.Join(changed, "policy.yaml"), inside); err != nil {
		t.Fatal(err)
	}
	expect("link into the handover", changed, inside, handover.CodeInvalid)
	alias := filepath.Join(directory, "alias")
	if err := os.Symlink(changed, alias); err != nil {
		t.Fatal(err)
	}
	expect("policy behind an alias of the handover", alias, filepath.Join(changed, "policy.yaml"), handover.CodeInvalid)
	expect("additional file", changed, policy, handover.CodeInvalid)
	for _, name := range []string{"result.json", "target.json", "provenance.json", "provenance.dsse.json"} {
		changed = copyTo()
		path := filepath.Join(changed, name)
		contents, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(contents)
		first := regexp.MustCompile(`"\w+": `).FindStringIndex(text)
		member := text[first[0]:first[1]]
		for defect, replacement := range map[string]string{
			"duplicate member": strings.Replace(text, member, member+"null, "+member, 1),
			"unknown member":   strings.Replace(text, member, `"unknown": 1, `+member, 1),
			"trailing data":    text + "{}",
			"empty":            "",
			"deep nesting":     strings.Repeat("[", handoverLimit),
		} {
			write(path, replacement)
			expect(name+" with "+defect, changed, policy, handover.CodeInvalid)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(policy, path); err != nil {
			t.Fatal(err)
		}
		expect(name+" as a link", changed, policy, handover.CodeInvalid)
	}
	if err := os.Truncate(func() string {
		changed = copyTo()
		return filepath.Join(changed, "result.json")
	}(), 16<<20+1); err != nil {
		t.Fatal(err)
	}
	expect("large file", changed, policy, handover.CodeInvalid)

	completed := time.Date(2026, 12, 24, 20, 9, 0, 0, time.UTC)
	for at, want := range map[time.Time]string{
		completed.Add(-5 * time.Minute):             "",
		completed.Add(-5*time.Minute - time.Second): handover.CodeAge,
		completed.Add(1000000 * time.Hour):          handover.CodeAge,
	} {
		if _, code := verifyAt(two, policy, at); code != want {
			t.Errorf("at %s: %q, want %q", at, code, want)
		}
	}
}

func TestVerificationNamesItsTargets(t *testing.T) {
	t.Parallel()
	result, code := verifyAt(handoverPath("examples"), filepath.Join(handoverSpec, "fixtures/policies/signed.yaml"), casesAt)
	if code != "" || result.Deployment != "development" || len(result.Targets) != 2 ||
		result.Targets[0].Name != "cluster" || !slices.Equal(result.Targets[1].Capabilities, []string{"docker", "ssh"}) {
		t.Errorf("%q %+v", code, result)
	}
}
