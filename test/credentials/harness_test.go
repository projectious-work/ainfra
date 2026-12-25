// Package credentials_test runs the acceptance journeys of
// deployment-credentials@v1 with the compiled binary. OpenTofu and Ansible
// Runner are recording stand-ins, OpenBao is simulated, and sops is real.
package credentials_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/projectious-work/ainfra/test/baomock"
)

const (
	secret         = "s3cret+value/äöü?" // #nosec G101 -- test value with characters that need encoding
	templateSource = "../../docs/specs/ainfra/v1/examples/template-example"
	// longVariable enables the tests that wait for real lease lifetimes.
	longVariable = "AINFRA_TEST_INFRA"
)

var ainfra string

func TestMain(m *testing.M) {
	temporary, err := os.MkdirTemp("", "ainfra-credentials-")
	if err != nil {
		panic(err)
	}
	ainfra = filepath.Join(temporary, "ainfra")
	if output, err := exec.Command("go", "build", "-o", ainfra, "../../cmd/ainfra").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build ainfra: %v\n%s", err, output)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.RemoveAll(temporary)
	os.Exit(code)
}

// The stand-ins record their environment and run an optional hook, so that a
// test can fail, delay, or inspect one child process.
const (
	recordChild = `control="$HOME/control"
{ echo "== $child"; env; } >> "$control/children"
if [ -n "$API_TOKEN_FILE" ]; then
  { ls -ld "$(dirname "$API_TOKEN_FILE")" "$API_TOKEN_FILE"; echo "content=$(cat "$API_TOKEN_FILE")"; } >> "$control/delivered"
fi
[ ! -f "$control/on-$child" ] || . "$control/on-$child"
`
	fakeTofu = `#!/bin/sh
child="$1"
` + recordChild + `case "$1" in
  version) echo '{"terraform_version":"1.10.6"}' ;;
  init) mkdir -p .terraform ;;
  plan)
    action=create
    for argument in "$@"; do
      case "$argument" in -out=*) output="${argument#-out=}" ;; -destroy) action=delete ;; esac
    done
    echo "$action" > "$output" ;;
  show)
    for argument in "$@"; do plan="$argument"; done
    printf '{"resource_changes":[{"change":{"actions":["%s"]}}]}\n' "$(cat "$plan")" ;;
  apply) ;;
  output) echo '{"ainfra_inventory":{"sensitive":false,"value":{"schema_version":"1","hosts":{"localhost":{"groups":["local"],"connection":{"type":"local"}}}}}}' ;;
  *) exit 91 ;;
esac
`
	fakeRunner = `#!/bin/sh
child=configure
[ "$1" != "--version" ] || child=runner-version
` + recordChild + `if [ "$1" = "--version" ]; then echo 'ansible-runner 2.4.1'; exit 0; fi
artifact=''
while [ "$#" -gt 0 ]; do
  if [ "$1" = "--artifact-dir" ]; then artifact="$2"; shift; fi
  shift
done
mkdir -p "$artifact/job/job_events"
# The real Runner keeps its complete environment in this file.
{ echo '{"command": ["ansible-playbook"], "env": "'; env; echo '"}'; } > "$artifact/job/command"
[ ! -f "$control/fail-$child" ] || exit 2
echo '{"event":"playbook_on_stats","event_data":{"changed":{},"dark":{},"failures":{},"ok":{"localhost":2},"processed":{"localhost":1},"skipped":{}}}' > "$artifact/job/job_events/stats.json"
`
)

// fixture is one isolated operator machine with one deployment.
type fixture struct {
	t                              *testing.T
	home, template, project, tools string
	environment                    map[string]string
}

const (
	tofuSlot = `
    - name: api
      description: provider token
      engine: tofu
      phases: [plan, apply, destroy]
      delivery: {environment: API_TOKEN}`
	ansibleSlot = `
    - name: host
      description: configuration token
      engine: ansible
      phases: [configure]
      delivery: {environment: HOST_TOKEN}`
	environmentProfile = `
  main:
    provider: environment
    variable: OPERATOR_TOKEN`
)

// prepare creates the machine. bindings and profiles are the YAML below their
// field, already indented.
func prepare(t *testing.T, slots, bindings, profiles string) *fixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, home: filepath.Join(root, "home"), template: filepath.Join(root, "project", "template-example"),
		project: filepath.Join(root, "project"), tools: filepath.Join(root, "tools")}
	for _, directory := range []string{f.path("control"), f.path("config/ainfra"), f.path("runtime"), f.project, f.tools} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.CopyFS(f.template, os.DirFS(templateSource)); err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(f.tools, "tofu"), fakeTofu, 0o700)
	f.write(filepath.Join(f.tools, "ansible-runner"), fakeRunner, 0o700)
	f.environment = map[string]string{"HOME": f.home, "PATH": f.tools + ":/usr/bin:/bin",
		"XDG_CONFIG_HOME": f.path("config"), "XDG_CACHE_HOME": f.path("cache"),
		"XDG_RUNTIME_DIR": f.path("runtime"), "OPERATOR_TOKEN": secret, "OTHER_TOKEN": "unrelated-credential"}
	f.setSlots(slots)
	f.setBindings(bindings)
	f.setProfiles(profiles)
	return f
}

func start(t *testing.T, slots, bindings, profiles string) *fixture {
	t.Helper()
	f := prepare(t, slots, bindings, profiles)
	f.ok("template", "lock")
	return f
}

func (f *fixture) path(name string) string { return filepath.Join(f.home, name) }

func (f *fixture) write(path, contents string, mode os.FileMode) {
	f.t.Helper()
	_ = os.Remove(path)
	if err := os.WriteFile(path, []byte(contents), mode); err != nil {
		f.t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) read(path string) string {
	f.t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		f.t.Fatal(err)
	}
	return string(contents)
}

func section(name, contents string) string {
	if contents == "" {
		return ""
	}
	return name + ":" + contents + "\n"
}

func (f *fixture) setSlots(slots string) {
	f.t.Helper()
	path := filepath.Join(f.template, "ainfra-template.yaml")
	manifest, _, _ := strings.Cut(f.read(path), "  credentials:")
	f.write(path, manifest+section("  credentials", slots), 0o600)
}

func (f *fixture) setBindings(bindings string) {
	f.t.Helper()
	f.write(filepath.Join(f.project, "ainfra.yaml"), `apiVersion: ainfra.projectious.work/v1
kind: Deployment
metadata:
  name: fixture
spec:
  template:
    source: local:./template-example
`+section("  credentialBindings", bindings), 0o600)
}

func configuration(profiles string) string {
	return "apiVersion: ainfra.projectious.work/v1\nkind: CLIConfig\n" + section("credentialProfiles", profiles)
}

func (f *fixture) setProfiles(profiles string) {
	f.t.Helper()
	f.write(f.path("config/ainfra/config.yaml"), configuration(profiles), 0o600)
}

// hook runs shell commands inside one child process.
func (f *fixture) hook(child, commands string) {
	f.t.Helper()
	f.write(f.path("control/on-"+child), commands+"\n", 0o600)
}

type finding struct {
	Code, Check, Status, Message, Reconciliation string
}

// result is one finished ainfra process.
type result struct {
	OK     bool `json:"ok"`
	Result struct {
		RunID            string `json:"runId"`
		ExecutionOutcome string `json:"executionOutcome"`
		Stages           []struct{ Operation, Status string }
		Recovery         struct{ InspectionRequired bool }
		Findings         []finding
		Effective        struct {
			Values   map[string]struct{ DisplayValue, Source string }
			Rejected []struct{ Key, Code string } `json:"rejectedProjectSettings"`
		} `json:"effectiveConfiguration"`
	} `json:"result"`
	Diagnostics []finding `json:"diagnostics"`

	exit int
	text string
}

func (r result) codes() string {
	var codes []string
	for _, diagnostic := range r.Diagnostics {
		codes = append(codes, strings.TrimPrefix(diagnostic.Code, "AINFRA-"))
	}
	return strings.Join(codes, ",")
}

func (r result) check(name string) finding {
	for _, candidate := range r.Result.Findings {
		if candidate.Check == name {
			return candidate
		}
	}
	return finding{}
}

func (f *fixture) command(arguments ...string) *exec.Cmd {
	command := exec.Command(ainfra, arguments...)
	command.Dir = f.project
	for name, value := range f.environment {
		command.Env = append(command.Env, name+"="+value)
	}
	return command
}

// run executes ainfra with JSON output. Every run also proves that the
// credential reached neither output stream.
func (f *fixture) run(arguments ...string) result {
	f.t.Helper()
	command := f.command(append(arguments, "--format", "json")...)
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	_ = command.Run()
	return f.decode(command, stdout.Bytes(), stderr.String())
}

func (f *fixture) decode(command *exec.Cmd, stdout []byte, stderr string) result {
	f.t.Helper()
	parsed := result{exit: command.ProcessState.ExitCode(), text: string(stdout) + stderr}
	if err := json.Unmarshal(stdout, &parsed); err != nil {
		f.t.Fatalf("%v: %v\n%s", command.Args, err, parsed.text)
	}
	requireAbsent(f.t, "command output", parsed.text)
	return parsed
}

func (f *fixture) ok(arguments ...string) result {
	f.t.Helper()
	done := f.run(arguments...)
	if done.exit != 0 || !done.OK {
		f.t.Fatalf("%v failed with exit code %d:\n%s", arguments, done.exit, done.text)
	}
	return done
}

// refused requires exactly the given codes and exit code.
func (f *fixture) refused(codes string, exit int, arguments ...string) result {
	f.t.Helper()
	done := f.run(arguments...)
	if done.OK || done.exit != exit || done.codes() != codes {
		f.t.Fatalf("%v: exit=%d codes=%s, want %d %s\n%s", arguments, done.exit, done.codes(), exit, codes, done.text)
	}
	return done
}

func (f *fixture) plan(flags ...string) string {
	f.t.Helper()
	return f.ok(append([]string{"plan"}, flags...)...).Result.RunID
}

func (f *fixture) runs() string { return f.path(".local/state/ainfra/runs") }

func (f *fixture) credentials(run string) []map[string]any {
	f.t.Helper()
	var record struct{ Credentials []map[string]any }
	if err := json.Unmarshal([]byte(f.read(filepath.Join(f.runs(), run, "plan-record.json"))), &record); err != nil {
		f.t.Fatal(err)
	}
	return record.Credentials
}

// children returns the names of the started child processes whose environment
// contains the text, in order.
func (f *fixture) children(text string) string {
	f.t.Helper()
	contents, err := os.ReadFile(f.path("control/children"))
	if err != nil {
		return ""
	}
	var names []string
	for _, block := range strings.Split(string(contents), "== ")[1:] {
		name, environment, _ := strings.Cut(block, "\n")
		if strings.Contains(environment, text) {
			names = append(names, name)
		}
	}
	return strings.Join(names, " ")
}

// engines returns the started children without version queries.
func (f *fixture) engines() string {
	f.t.Helper()
	var names []string
	for _, name := range strings.Fields(f.children("")) {
		if !strings.HasSuffix(name, "version") {
			names = append(names, name)
		}
	}
	return strings.Join(names, " ")
}

// requireNoPlanning accepts only init, whose phase needs none of the slots.
func (f *fixture) requireNoPlanning() {
	f.t.Helper()
	if engines := strings.ReplaceAll(f.engines(), "init", ""); strings.TrimSpace(engines) != "" {
		f.t.Errorf("started engines: %s", f.engines())
	}
}

func (f *fixture) forget() {
	_ = os.Remove(f.path("control/children"))
	_ = os.Remove(f.path("control/delivered"))
}

func forms(value string) []string {
	quoted, _ := json.Marshal(value)
	raw := []byte(value)
	return []string{value, base64.RawStdEncoding.EncodeToString(raw), base64.RawURLEncoding.EncodeToString(raw),
		strings.Trim(string(quoted), `"`)}
}

func requireAbsent(t *testing.T, place, contents string, values ...string) {
	t.Helper()
	for _, value := range append(values, secret) {
		for _, form := range forms(value) {
			if strings.Contains(contents, form) {
				t.Fatalf("%s contains the credential %q:\n%s", place, form, contents)
			}
		}
	}
}

// requireNowhere searches everything that ainfra persisted.
func (f *fixture) requireNowhere(values ...string) {
	f.t.Helper()
	for _, root := range []string{f.runs(), f.project, f.path("cache"), f.path("runtime")} {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if os.IsNotExist(err) {
				return nil
			}
			if err != nil || entry.IsDir() || strings.HasPrefix(entry.Name(), "opentofu.std") {
				return err
			}
			requireAbsent(f.t, path, f.read(path), values...)
			return nil
		})
		if err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f *fixture) requireNoDelivery() {
	f.t.Helper()
	found, err := filepath.Glob(f.path("runtime/ainfra-credentials/delivery-*"))
	if err != nil || len(found) != 0 {
		f.t.Fatalf("delivery directories remain: %v %v", found, err)
	}
}

// bao starts a simulated OpenBao and returns the YAML of a profile for it.
func (f *fixture) bao(auth, body string) (*baomock.Server, string) {
	f.t.Helper()
	server := baomock.New(map[string]baomock.Token{"static-token": {EntityID: "entity-1",
		Policies: []string{"reader"}, IdentityPolicies: []string{"deployer"}}})
	endpoint := httptest.NewTLSServer(server)
	f.t.Cleanup(endpoint.Close)
	f.write(f.path("ca.pem"), string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE",
		Bytes: endpoint.Certificate().Raw})), 0o644)
	f.write(f.path("token"), "static-token\n", 0o600)
	f.write(f.path("jwt-target"), "header.payload.signature\n", 0o600)
	_ = os.Remove(f.path("jwt"))
	if err := os.Symlink(f.path("jwt-target"), f.path("jwt")); err != nil {
		f.t.Fatal(err)
	}
	if auth == "" {
		auth = "{method: token-file, tokenFile: " + f.path("token") + "}"
	} else {
		auth = "{method: jwt, role: deployer, jwtFile: " + f.path("jwt") + "}"
	}
	return server, "\n  main:\n    provider: openbao\n    address: " + endpoint.URL +
		"\n    caFile: " + f.path("ca.pem") + "\n    auth: " + auth + body
}

const kvBody = `
    engine: kv-v2
    mount: secret
    path: app/token
    field: token`

func storeSecret(server *baomock.Server) {
	server.Change(func(s *baomock.Server) { s.PutKV("secret", "app/token", map[string]any{"token": secret, "count": 7}) })
}
