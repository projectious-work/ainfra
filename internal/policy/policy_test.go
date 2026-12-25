package policy_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/projectious-work/ainfra/internal/policy"
	"github.com/projectious-work/ainfra/internal/security"
	"go.yaml.in/yaml/v3"
)

const (
	allow = `{"schemaVersion":1,"decision":"allow","violations":[]}`
	deny  = `{"schemaVersion":1,"decision":"deny","violations":[{"rule":"r1","message":"no"},{"rule":"r2","message":"never"}]}`
)

// fixture is a trusted directory next to an untrusted deployment.
type fixture struct {
	t                         *testing.T
	trusted, deployment, runs string
	checks                    map[string]policy.Check
	redactor                  *security.Redactor
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	value := &fixture{t: t, trusted: filepath.Join(root, "operator"), deployment: filepath.Join(root, "deployment"),
		runs: filepath.Join(root, "run"), checks: map[string]policy.Check{}, redactor: &security.Redactor{}}
	for _, directory := range []string{value.trusted, value.deployment, value.runs} {
		if err := os.Mkdir(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	value.write(filepath.Join(value.trusted, "config.yaml"), "", 0o600)
	return value
}

func (value *fixture) write(path, contents string, mode os.FileMode) string {
	value.t.Helper()
	if err := os.WriteFile(path, []byte(contents), mode); err != nil {
		value.t.Fatal(err)
	}
	return path
}

func (value *fixture) program(name, script string) policy.Check {
	value.t.Helper()
	path := value.write(filepath.Join(value.trusted, name+".sh"), "#!/bin/sh\n"+script+"\n", 0o700)
	check := policy.Check{Name: name, Executable: path, Gates: []string{policy.GateApply}, Timeout: 20 * time.Second}
	value.checks[name] = check
	return check
}

func (value *fixture) evaluate(ctx context.Context) error {
	return policy.Gate{Checks: policy.Checks{Definitions: value.checks,
		Sources: []string{filepath.Join(value.trusted, "config.yaml")}},
		UntrustedRoots: []string{value.deployment}, RunRoot: value.runs, Redactor: value.redactor,
		Parent: []string{"HOME=/operator", "PATH=/usr/bin:/bin", "HCLOUD_TOKEN=provider-token"}}.
		Evaluate(ctx, policy.Input{Gate: policy.GateApply})
}

func (value *fixture) evidence() string {
	contents, err := os.ReadFile(filepath.Join(value.runs, policy.EvidenceFile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		value.t.Fatal(err)
	}
	return string(contents)
}

func codes(err error) string {
	var result []string
	for _, failure := range policy.Failures(err) {
		result = append(result, strings.TrimPrefix(failure.Code, "AINFRA-"))
	}
	return strings.Join(result, " ")
}

func TestAllowedCheckReceivesOnlyTheDocument(t *testing.T) {
	t.Parallel()
	value := newFixture(t)
	seen := filepath.Join(value.trusted, "seen")
	check := value.program("rules", `{ cat; echo; env | cut -d= -f1 | sort | tr '\n' ' '; ls -A | wc -l; pwd; echo "$1"; } > `+seen+"\necho '"+allow+"'")
	check.Arguments = []string{"$(id) *"}
	rules := value.write(filepath.Join(value.trusted, "rules.txt"), "abc", 0o600)
	check.Files = []string{rules}
	value.checks["rules"] = check
	if err := value.evaluate(context.Background()); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(contents), "\n")
	if !strings.HasPrefix(lines[0], `{"schemaVersion":1,"gate":"apply"`) || strings.Contains(string(contents), "provider-token") ||
		!strings.Contains(lines[1], "HOME ") || strings.Contains(lines[1], "HCLOUD_TOKEN") ||
		!strings.HasSuffix(strings.TrimSpace(lines[1]), "0") || lines[3] != "$(id) *" {
		t.Errorf("the program saw:\n%s", contents)
	}
	if _, err := os.Stat(lines[2]); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the working directory %q still exists: %v", lines[2], err)
	}
	var line struct {
		Outcome string
		Files   []struct{ Path, Digest string }
	}
	if err := json.Unmarshal([]byte(value.evidence()), &line); err != nil || line.Outcome != "allow" ||
		len(line.Files) != 1 || line.Files[0].Path != rules ||
		line.Files[0].Digest != "sha256:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("evidence %q: %v", value.evidence(), err)
	}
}

func TestEverythingButAllowStops(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct{ script, codes, message string }{
		"deny":             {"echo '" + deny + "'", "E8211 E8211", "never"},
		"exit code":        {"echo '" + allow + "'; echo broken >&2; exit 1", "E8212", "status 1 (broken)"},
		"no output":        {"exit 0", "E8212", "no decision"},
		"duplicate member": {`echo '{"schemaVersion":1,"decision":"deny","decision":"allow","violations":[]}'`, "E8212", "twice"},
		"other case":       {`echo '{"schemaVersion":1,"Decision":"allow","violations":[]}'`, "E8212", "unknown field"},
		"null list":        {`echo '{"schemaVersion":1,"decision":"allow","violations":null}'`, "E8212", "list"},
		"second document":  {"echo '" + allow + allow + "'", "E8212", "exactly one"},
		"too much output":  {"echo '" + allow + "'; head -c 1100000 /dev/zero | tr '\\0' ' '; sleep 60", "E8212", "1 MiB"},
		"signal":           {"kill -9 $$", "E8212", "signal"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			value := newFixture(t)
			value.program("rules", test.script)
			err := value.evaluate(context.Background())
			if codes(err) != test.codes || !strings.Contains(err.Error(), test.message) {
				t.Errorf("got %q: %v", codes(err), err)
			}
			if strings.Count(value.evidence(), "\n") != 1 || strings.Contains(value.evidence(), `"allow"`) {
				t.Errorf("evidence %q", value.evidence())
			}
		})
	}
}

func TestPublishedInvalidDecisionsAreRefused(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("../../docs/specs/policy-checks/v1/fixtures/invalid/decision-*.json")
	if err != nil || len(files) == 0 {
		t.Fatal("no fixtures", err)
	}
	for _, file := range files {
		contents, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		value := newFixture(t)
		value.program("rules", "cat <<'END'\n"+string(contents)+"END")
		if err := value.evaluate(context.Background()); codes(err) != "E8212" {
			t.Errorf("%s: %v", file, err)
		}
	}
}

func TestTimeoutEndsTheProcessGroup(t *testing.T) {
	t.Parallel()
	for name, script := range map[string]string{
		"program": "sleep 60",
		"child":   "(sleep 60) & echo '" + allow + "'",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			value := newFixture(t)
			check := value.program("rules", script)
			check.Timeout = time.Second
			value.checks["rules"] = check
			started := time.Now()
			err := value.evaluate(context.Background())
			if codes(err) != "E8212" || !strings.Contains(err.Error(), "within 1 seconds") || time.Since(started) > 20*time.Second {
				t.Errorf("after %s: %v", time.Since(started), err)
			}
		})
	}
}

func TestInterruptionStartsNoFurtherCheck(t *testing.T) {
	t.Parallel()
	value := newFixture(t)
	started := filepath.Join(value.trusted, "started")
	value.program("a1", "touch "+started+"; sleep 60")
	value.program("b1", "touch "+started+"-second; echo '"+allow+"'")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for {
			if _, err := os.Stat(started); err == nil {
				cancel()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	if err := value.evaluate(ctx); codes(err) != "E8212" || !strings.Contains(err.Error(), "interrupted") {
		t.Errorf("got %v", err)
	}
	if _, err := os.Stat(started + "-second"); err == nil || value.evidence() != "" {
		t.Errorf("a further check started, evidence %q", value.evidence())
	}
}

func TestChecksRunInOrderAndAllReport(t *testing.T) {
	t.Parallel()
	value := newFixture(t)
	value.program("b1", "echo '"+deny+"'")
	value.program("a1", "exit 3")
	value.program("c1", "echo '"+allow+"'")
	other := value.program("d1", "exit 4")
	other.Gates = []string{policy.GatePlan}
	value.checks["d1"] = other
	if got := codes(value.evaluate(context.Background())); got != "E8212 E8211 E8211" {
		t.Errorf("codes %q", got)
	}
	if strings.Count(value.evidence(), "\n") != 3 {
		t.Errorf("evidence %q", value.evidence())
	}
}

func TestEvidenceIsRequired(t *testing.T) {
	t.Parallel()
	value := newFixture(t)
	value.program("rules", "echo '"+allow+"'")
	if err := os.Mkdir(filepath.Join(value.runs, policy.EvidenceFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := codes(value.evaluate(context.Background())); got != "E8212" {
		t.Errorf("codes %q", got)
	}
}

func TestCredentialsAreRedacted(t *testing.T) {
	t.Parallel()
	value := newFixture(t)
	value.redactor.Add("known-credential")
	value.program("a1", `echo '{"schemaVersion":1,"decision":"deny","violations":[{"rule":"r1","message":"known-credential password=hunter2"}]}'`)
	value.program("b1", "echo 'known-credential password=hunter2' >&2; exit 1")
	err := value.evaluate(context.Background())
	for _, text := range []string{err.Error(), value.evidence()} {
		if strings.Contains(text, "known-credential") || strings.Contains(text, "hunter2") {
			t.Errorf("not redacted: %s", text)
		}
	}
}

func TestUntrustedFilesStopEveryCheck(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*fixture, *policy.Check){
		"missing program": func(_ *fixture, check *policy.Check) { check.Executable += "-missing" },
		"program in the deployment": func(value *fixture, check *policy.Check) {
			check.Executable = value.write(filepath.Join(value.deployment, "check"), "#!/bin/sh\n", 0o700)
		},
		"program that others can write": func(value *fixture, check *policy.Check) {
			if err := os.Chmod(check.Executable, 0o777); err != nil {
				value.t.Fatal(err)
			}
		},
		"program that is not executable": func(value *fixture, check *policy.Check) {
			check.Executable = value.write(filepath.Join(value.trusted, "data"), "", 0o600)
		},
		"file in the deployment": func(value *fixture, check *policy.Check) {
			check.Files = []string{value.write(filepath.Join(value.deployment, "rules"), "", 0o600)}
		},
		"directory as file": func(value *fixture, check *policy.Check) { check.Files = []string{value.trusted} },
		"link through the deployment": func(value *fixture, check *policy.Check) {
			rules := value.write(filepath.Join(value.trusted, "rules"), "", 0o600)
			inner := filepath.Join(value.deployment, "link")
			outer := filepath.Join(value.trusted, "outer")
			if err := errors.Join(os.Symlink(rules, inner), os.Symlink(inner, outer)); err != nil {
				value.t.Fatal(err)
			}
			check.Files = []string{outer}
		},
		"argument in the deployment": func(value *fixture, check *policy.Check) {
			check.Arguments = []string{"--data=" + value.deployment + "/rules.rego"}
		},
		"configuration that others can write": func(value *fixture, _ *policy.Check) {
			if err := os.Chmod(filepath.Join(value.trusted, "config.yaml"), 0o666); err != nil {
				value.t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			value := newFixture(t)
			started := filepath.Join(value.trusted, "started")
			value.program("a1", "touch "+started+"; echo '"+allow+"'")
			check := value.program("b1", "touch "+started+"; echo '"+allow+"'")
			change(value, &check)
			value.checks["b1"] = check
			if err := value.evaluate(context.Background()); codes(err) != "E8214" {
				t.Errorf("got %v", err)
			}
			if _, err := os.Stat(started); err == nil || value.evidence() != "" {
				t.Error("a check started")
			}
		})
	}
	value := newFixture(t)
	check := value.program("rules", "echo '"+allow+"'")
	check.Arguments = []string{value.deployment + "-rules/a"}
	value.checks["rules"] = check
	if err := value.evaluate(context.Background()); err != nil {
		t.Errorf("a neighbour of the deployment is refused: %v", err)
	}
}

func parse(t *testing.T, text string) (map[string]policy.Check, error) {
	t.Helper()
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(text), &node); err != nil {
		t.Fatal(err)
	}
	return policy.Parse(node.Content[0])
}

func TestDefinitionsOfSeveralFilesAreCombined(t *testing.T) {
	t.Parallel()
	first, err := parse(t, "rules: {executable: /bin/a, gates: [apply, plan], timeout: 60s, files: [/b, /a]}")
	if err != nil {
		t.Fatal(err)
	}
	equal, err := parse(t, "rules: {executable: /bin/a, gates: [plan, apply], timeout: 1m, files: [/a, /b], arguments: []}\nmore: {executable: /bin/b, gates: [destroy]}")
	if err != nil {
		t.Fatal(err)
	}
	changed, err := parse(t, "rules: {executable: /bin/a, gates: [plan], timeout: 60s, files: [/a, /b]}")
	if err != nil {
		t.Fatal(err)
	}
	var checks policy.Checks
	if err := errors.Join(checks.Add(first, "one"), checks.Add(equal, "two")); err != nil {
		t.Fatal(err)
	}
	if got := checks.String(); got != "more (destroy); rules (plan, apply)" {
		t.Errorf("checks %q", got)
	}
	if checks.Definitions["more"].Timeout != 30*time.Second {
		t.Error("the default timeout is not 30 seconds")
	}
	if err := checks.Add(changed, "three"); codes(err) != "E8213" || len(checks.At(policy.GateApply)) != 1 {
		t.Errorf("a changed definition gives %v", err)
	}
	for number := range 14 {
		name := "extra-" + string(rune('a'+number))
		if err := checks.Add(map[string]policy.Check{name: {Name: name}}, "four"); err != nil {
			t.Fatal(err)
		}
	}
	if err := checks.Add(map[string]policy.Check{"last": {Name: "last"}}, "five"); codes(err) != "E8213" {
		t.Errorf("a 17th check gives %v", err)
	}
}
