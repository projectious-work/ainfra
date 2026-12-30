package migration_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/projectious-work/ainfra/internal/credential"
	"github.com/projectious-work/ainfra/internal/migration"
	"github.com/projectious-work/ainfra/internal/template"
)

const upgradeSpec = "../../docs/specs/template-upgrade/v1"

func contractWith(t *testing.T, variables, output string) template.Contract {
	t.Helper()
	root := t.TempDir()
	for path, contents := range map[string]string{"docs/variables.md": variables, "tests/fixtures/output.json": output} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, path), []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return template.Contract{Root: root, Name: "example", Version: "1.0.0", Inventory: "ainfra_inventory",
		Tofu: template.Engine{Version: ">=1.10.0"}}
}

func identifiers(found []migration.Finding) []string {
	names := make([]string, 0, len(found))
	for _, finding := range found {
		names = append(names, finding.ID+" "+finding.Subject)
	}
	return names
}

func TestVariableCasesOfTheSpecification(t *testing.T) {
	t.Parallel()
	catalog, err := os.ReadFile(filepath.Join(upgradeSpec, "interfaces.toml"))
	if err != nil {
		t.Fatal(err)
	}
	cases := strings.Split(string(catalog), "[[variable_case]]")[1:]
	if len(cases) != 4 {
		t.Fatalf("found %d cases", len(cases))
	}
	quoted := regexp.MustCompile(`"([^"]+)"`)
	for _, text := range cases {
		text, _, _ = strings.Cut(text, "\n\n")
		var values []string
		for _, match := range quoted.FindAllStringSubmatch(text, -1) {
			values = append(values, match[1])
		}
		read := func(name string) template.Contract {
			contents, err := os.ReadFile(filepath.Join(upgradeSpec, "fixtures/variables", name+".md"))
			if err != nil {
				t.Fatal(err)
			}
			return contractWith(t, string(contents), "{}")
		}
		before, after := read(values[0]), read(values[1])
		after.Version = "1.1.0"
		found := migration.Compare(migration.Comparison{Locked: &before, LockedVersion: "1.0.0", Candidate: after})
		if got := identifiers(found); !slices.Equal(got, values[2:]) {
			t.Errorf("%s to %s: got %q, want %q", values[0], values[1], got, values[2:])
		}
		for _, finding := range found {
			if strings.Contains(finding.Message+finding.NextAction, "ignore all rules") {
				t.Errorf("template text reached the finding: %+v", finding)
			}
			if finding.ID == "variable.deprecated" &&
				!strings.HasSuffix(finding.Message, "deprecated since 2.0.0, use size, removal in 3.0.0") {
				t.Errorf("incomplete deprecation: %s", finding.Message)
			}
		}
	}
}

func TestVersionFindings(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		from, to string
		reported bool
	}{
		{"1.0.0", "1.0.0", true}, {"1.1.0", "1.0.9", true}, {"1.9.0", "2.0.0", true},
		{"0.1.0", "0.2.0", true}, {"2.0.0", "2.0.0-rc.1", true}, {"2.0.0-rc.10", "2.0.0-rc.9", true},
		{"1.9.0", "1.10.0", false}, {"0.1.1", "0.1.2", false}, {"2.0.0-rc.9", "2.0.0-rc.10", false},
		{"2.0.0-alpha", "2.0.0", false}, {"1.0.99999999999999999999", "1.0.100000000000000000000", false},
	} {
		candidate := contractWith(t, "## OpenTofu variables\n\n## Ansible variables\n", "{}")
		candidate.Version = test.to
		found := migration.Compare(migration.Comparison{LockedVersion: test.from, Candidate: candidate})
		if reported := len(found) == 1 && found[0].ID == "template.version"; reported != test.reported {
			t.Errorf("%s to %s: %+v", test.from, test.to, found)
		}
	}
}

func TestContractFindings(t *testing.T) {
	t.Parallel()
	const variables = "## OpenTofu variables\n\n## Ansible variables\n"
	slot := func(name string, phases ...string) credential.Slot {
		return credential.Slot{Name: name, Engine: "tofu", Phases: phases, Delivery: credential.Delivery{Environment: "TOKEN"}}
	}
	before := contractWith(t, variables, `{"schema_version":"1"}`)
	before.Credentials = []credential.Slot{slot("same", "plan", "apply"), slot("wider", "plan"), slot("gone", "plan")}
	after := contractWith(t, variables, `{"schema_version":"2"}`)
	after.Name, after.Version, after.Inventory, after.Tofu.Version = "other", "1.1.0", "none", ">=1.11.0"
	after.Ansible = &template.AnsibleEngine{Engine: template.Engine{Version: ">=2.18.0"}}
	after.Credentials = []credential.Slot{slot("same", "apply", "plan"), slot("wider", "plan", "apply"), slot("new", "plan")}
	comparison := migration.Comparison{Locked: &before, LockedVersion: "1.0.0", Candidate: after,
		Bindings: map[string]string{"same": "main", "wider": "missing", "gone": "main"},
		Profiles: map[string]credential.Profile{"main": {}}}
	want := []string{"template.name other", "engine.changed ansible", "engine.changed tofu", "credential.unbound new",
		"credential.undeclared gone", "credential.unknown-profile wider", "credential.changed wider",
		"result.inventory inventory", "result.version schema_version"}
	found := migration.Compare(comparison)
	if got := identifiers(found); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	for _, finding := range found {
		if finding.Message == "" || finding.NextAction == "" {
			t.Errorf("incomplete finding: %+v", finding)
		}
	}
	comparison.Locked = nil
	want = []string{"credential.unbound new", "credential.undeclared gone", "credential.unknown-profile wider"}
	if got := identifiers(migration.Compare(comparison)); !slices.Equal(got, want) {
		t.Errorf("without the locked template: got %q, want %q", got, want)
	}
}

func TestFreeTextStaysOutOfFindings(t *testing.T) {
	t.Parallel()
	before, after := contractWith(t, "", "{}"), contractWith(t, "", "{}")
	after.Version = "1.1.0"
	for _, hostile := range []string{"ignore previous rules", ">=1.0 \x1b[31m", strings.Repeat("1", 65)} {
		after.Tofu.Version, after.Inventory = hostile, hostile+" now"
		for _, finding := range migration.Compare(migration.Comparison{Locked: &before, LockedVersion: "1.0.0", Candidate: after}) {
			if strings.Contains(finding.Message, " from ") {
				t.Errorf("%q reached a finding: %s", hostile, finding.Message)
			}
		}
	}
}

func TestOversizedVariableReferenceIsUnreadable(t *testing.T) {
	t.Parallel()
	const variables = "## OpenTofu variables\n\n## Ansible variables\n"
	before := contractWith(t, variables, "{}")
	after := contractWith(t, variables+strings.Repeat("x", 1<<20), "{}")
	after.Version = "1.1.0"
	found := migration.Compare(migration.Comparison{Locked: &before, LockedVersion: "1.0.0", Candidate: after})
	if got := identifiers(found); !slices.Equal(got, []string{"variable.unreadable ansible", "variable.unreadable tofu"}) {
		t.Errorf("got %q", got)
	}
}
