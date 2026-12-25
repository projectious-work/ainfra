package credentials_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/projectious-work/ainfra/test/baomock"
	"github.com/projectious-work/ainfra/test/mcptest"
)

// These tests run the acceptance journeys of target-handover@v1 with the
// stand-ins of this package.

const (
	handoverSpec = "../../docs/specs/target-handover/v1"
	signingSetup = "targetHandover:\n  signingProfile: main\n"
	hostsOnly    = `"hosts":{"localhost":{"groups":["local"],"connection":{"type":"local"}}}`
	oneTarget    = `"targets":{"cluster":{"capabilities":["kubernetes"],
"platforms":[{"os":"linux","architecture":"amd64"}],
"endpoints":[{"protocol":"kubernetes","network":"private","address":"10.0.0.2","port":6443,"credential":"admin","trust":"ca"}],
"references":{"credentials":{"admin":{"type":"kubeconfig"}},"trust":{"ca":{"type":"x509-ca"}}}}}`
	versionTwo = `{"schema_version":"2",` + hostsOnly + `,` + oneTarget + `}`
)

// returns makes the simulated OpenTofu return this standard output.
func (f *fixture) returns(standard string) {
	f.t.Helper()
	f.write(f.path("control/output.json"), `{"ainfra_inventory":{"sensitive":false,"value":`+standard+`}}`, 0o600)
	f.hook("output", `cat "$HOME/control/output.json"; exit 0`)
}

func startHandover(t *testing.T) *fixture {
	t.Helper()
	f := start(t, "", "", "")
	f.returns(versionTwo)
	return f
}

func (f *fixture) deployed() string {
	f.t.Helper()
	run := f.plan()
	f.ok("deploy", "--plan", run)
	return run
}

func (f *fixture) evidence(run, name string) string { return filepath.Join(f.runs(), run, name) }

func (f *fixture) requireMissing(path string) {
	f.t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		f.t.Errorf("%s exists: %v", path, err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".ainfra-export-*")); len(left) != 0 {
		f.t.Errorf("unfinished exports remain: %v", left)
	}
}

func digest(contents string) string {
	sum := sha256.Sum256([]byte(contents))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func object(t *testing.T, contents string) map[string]any {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal([]byte(contents), &value); err != nil {
		t.Fatal(err)
	}
	return value
}

// field reads one value by its path, for example "run.id".
func field(value any, path string) any {
	for _, name := range strings.Split(path, ".") {
		members, _ := value.(map[string]any)
		value = members[name]
	}
	return value
}

func TestRunsWithoutTargetsAreNotApplicable(t *testing.T) {
	t.Parallel()
	refuse := func(f *fixture) {
		t.Helper()
		run, to := f.deployed(), f.path("handover")
		done := f.ok("target", "export", "--run", run, "--to", to)
		if !strings.Contains(done.text, `"applicability":"not-applicable"`) || !strings.Contains(done.text, `"reason":`) {
			t.Errorf("result: %s", done.text)
		}
		f.requireMissing(to)
		f.requireMissing(f.evidence(run, "handover"))
	}
	refuse(start(t, "", "", ""))

	none := prepare(t, "", "", "")
	none.write(filepath.Join(none.template, "ainfra-template.yaml"), strings.Replace(
		none.read("../../docs/specs/ainfra/v1/examples/manifest-infrastructure-only.yaml"),
		"infrastructure-only-example", "template-example", 1), 0o600)
	if err := os.RemoveAll(filepath.Join(none.template, "ansible")); err != nil {
		t.Fatal(err)
	}
	none.ok("template", "lock")
	refuse(none)
}

func TestTargetsDoNotChangeTheInventory(t *testing.T) {
	t.Parallel()
	inventories := map[string]bool{}
	for _, standard := range []string{`{"schema_version":"1",` + hostsOnly + `}`, versionTwo} {
		f := start(t, "", "", "")
		f.returns(standard)
		inventories[f.read(f.evidence(f.deployed(), "inventory.yaml"))] = true
	}
	if len(inventories) != 1 {
		t.Errorf("inventories: %v", inventories)
	}
}

func TestInvalidResultsAreRefusedWhenCollected(t *testing.T) {
	t.Parallel()
	f := startHandover(t)
	run := f.plan()
	f.ok("apply", "--plan", run)
	var fixtures []string
	for _, pattern := range []string{"invalid/result-*.json", "refused/result-*.json"} {
		found, err := filepath.Glob(filepath.Join(handoverSpec, "fixtures", pattern))
		if err != nil || len(found) == 0 {
			t.Fatal("no fixtures: ", pattern, err)
		}
		fixtures = append(fixtures, found...)
	}
	for _, path := range fixtures {
		t.Log(path)
		f.returns(f.read(path))
		f.refused("E4101", 1, "output", "--run", run)
	}
	f.returns(strings.ReplaceAll(versionTwo, `"admin"`, `"xoxb-123456789"`))
	f.refused("E4101", 1, "output", "--run", run)
	f.returns(versionTwo)
	f.ok("output", "--run", run)
}

func TestUnsignedExportEqualsTheRunEvidence(t *testing.T) {
	t.Parallel()
	f := startHandover(t)
	run, to := f.deployed(), f.path("handover")
	f.forget()
	exported := f.ok("target", "export", "--run", run, "--to", to)
	if !strings.Contains(exported.text, `"signed":false`) || f.children("") != "" {
		t.Errorf("started %q, result %s", f.children(""), exported.text)
	}

	entries, err := os.ReadDir(to)
	if err != nil || len(entries) != 3 {
		t.Fatalf("files: %v %v", entries, err)
	}
	for path, mode := range map[string]os.FileMode{"": os.ModeDir | 0o700, "result.json": 0o600, "target.json": 0o600, "provenance.json": 0o600} {
		if information, err := os.Lstat(filepath.Join(to, path)); err != nil || information.Mode() != mode {
			t.Errorf("%q: %v %v", path, information, err)
		}
	}
	result, target, provenance := f.read(to+"/result.json"), f.read(to+"/target.json"), f.read(to+"/provenance.json")
	if result != f.read(f.evidence(run, "output.json")) {
		t.Error("result.json differs from the retained result")
	}
	statement, described := object(t, provenance), object(t, target)
	predicate := statement["predicate"].(map[string]any)
	subjects := fmt.Sprint(statement["subject"])
	if want := fmt.Sprintf("[map[digest:map[sha256:%s] name:result.json] map[digest:map[sha256:%s] name:target.json]]",
		digest(result)[7:], digest(target)[7:]); subjects != want {
		t.Errorf("subjects %s, want %s", subjects, want)
	}

	record := object(t, f.read(f.evidence(run, "plan-record.json")))
	manifest := f.read(f.evidence(run, "handover/evidence.sha256"))
	for path, want := range map[string]any{
		"deployment": record["deployment"], "template": record["template"], "inputs": record["inputs"],
		"lock.digest": digest(f.read(filepath.Join(f.project, "ainfra.lock"))),
		"plan.id":     run, "plan.intent": "apply", "plan.digest": digest(f.read(f.evidence(run, "plan.tfplan"))),
		"plan.recordDigest": digest(f.read(f.evidence(run, "plan-record.json"))),
		"run.id":            run, "run.operation": "apply", "run.state": "succeeded",
		"evidence.digest": digest(manifest), "evidence.files": float64(strings.Count(manifest, "\n")),
	} {
		if got := field(predicate, path); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}
	if _, ok := predicate["inputs"].([]any); !ok {
		t.Error("inputs is not a list")
	}
	lines := strings.Split(strings.TrimSpace(manifest), "\n")
	if !slices.IsSortedFunc(lines, func(a, b string) int { return strings.Compare(a[66:], b[66:]) }) {
		t.Errorf("the manifest is not sorted:\n%s", manifest)
	}
	check := exec.Command("sha256sum", "--check", "--quiet", "handover/evidence.sha256")
	check.Dir = filepath.Join(f.runs(), run)
	if output, err := check.CombinedOutput(); err != nil {
		t.Errorf("sha256sum: %v %s", err, output)
	}
	if strings.Contains(manifest, "workspace/") || !strings.Contains(manifest, "  tools.jsonl\n") {
		t.Errorf("manifest:\n%s", manifest)
	}

	var operations []string
	program, tofu, runner := digest(f.read(ainfra)), digest(f.read(f.tools+"/tofu")), digest(f.read(f.tools+"/ansible-runner"))
	for _, value := range predicate["stages"].([]any) {
		stage := value.(map[string]any)
		operation := stage["operation"].(string)
		operations = append(operations, operation)
		engine := map[string]string{"apply": tofu, "output": tofu, "configure": runner, "configure-check": runner}[operation]
		if field(stage, "ainfra.executableDigest") != program || (engine == "") != (stage["engine"] == nil) ||
			engine != "" && field(stage, "engine.executableDigest") != engine {
			t.Errorf("stage: %v", stage)
		}
	}
	if got := strings.Join(operations, " "); got != "apply output inventory configure configure-check" {
		t.Errorf("stages: %s", got)
	}
	last := predicate["stages"].([]any)[4]
	if field(described, "run.completedAt") != field(last, "finishedAt") || described["uri"] != "ainfra://fixture/runs/"+run ||
		fmt.Sprint(described["targets"]) != fmt.Sprint(object(t, result)["targets"]) ||
		field(described, "run.appliedAt") != field(predicate["stages"].([]any)[0], "finishedAt") {
		t.Errorf("target.json: %s", target)
	}
	// The only paths are those of inputs, and no engine output leaves the run.
	for _, text := range []string{f.home, f.project, "plan.tfplan", "HOME=", "ansible.cfg"} {
		if strings.Contains(target+provenance, text) {
			t.Errorf("the handover contains %q", text)
		}
	}
	schemas(t, to)
}

// schemas checks exported files with an independent validator.
func schemas(t *testing.T, directory string) {
	t.Helper()
	program, err := filepath.Abs("../../.venv/bin/check-jsonschema")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(program); err != nil {
		t.Log("check-jsonschema is not installed; skipping the schemas")
		return
	}
	for name, schema := range map[string]string{"result.json": "standard-output", "target.json": "target-description",
		"provenance.json": "deployment-provenance", "provenance.dsse.json": "provenance-envelope"} {
		path := filepath.Join(directory, name)
		if _, err := os.Stat(path); os.IsNotExist(err) {
			continue
		}
		if output, err := exec.Command(program, "--schemafile", handoverSpec+"/schemas/"+schema+".schema.json", path).CombinedOutput(); err != nil {
			t.Errorf("%s: %v\n%s", name, err, output)
		}
	}
}

func (f *fixture) serve(capabilities ...string) (mcptest.Client, context.Context) {
	f.t.Helper()
	return f.serveTrusted("", capabilities...)
}

// serveTrusted also accepts the approvals of one trust store.
func (f *fixture) serveTrusted(trust string, capabilities ...string) (mcptest.Client, context.Context) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	f.t.Cleanup(cancel)
	arguments := []string{"mcp", "serve", "--stdio"}
	for _, capability := range capabilities {
		arguments = append(arguments, "--capability", capability)
	}
	if trust != "" {
		arguments = append(arguments, "--authorization-trust", trust)
	}
	return mcptest.Connect(f.t, ctx, f.command(arguments...)), ctx
}

func TestEveryExportOfARunIsEqual(t *testing.T) {
	t.Parallel()
	f := startHandover(t)
	_, key := signingKey(t)
	f.environment["OPERATOR_TOKEN"] = key
	f.write(f.path("config/ainfra/config.yaml"), configuration(environmentProfile)+signingSetup, 0o600)
	run := f.deployed()

	// MCP exports first, so that the CLI must return what MCP retained.
	client, ctx := f.serve("planning")
	var exported struct {
		Applicability, URI string
		Documents          []struct{ Name, Digest string }
		Target             map[string]any
	}
	client.Must("ainfra.target.export", map[string]any{"runId": run}, &exported)
	if exported.Applicability != "applicable" || exported.URI != "ainfra://fixture/runs/"+run || len(exported.Documents) != 3 {
		t.Fatalf("MCP result: %+v", exported)
	}
	response, err := client.Session.CallTool(ctx, &mcp.CallToolParams{Name: "ainfra.target.export",
		Arguments: map[string]any{"runId": run, "to": f.path("mcp")}})
	if err == nil && !response.IsError {
		t.Error("the tool accepted a destination")
	}
	f.requireMissing(f.path("mcp"))

	first, second := f.path("first"), f.path("second")
	f.ok("target", "export", "--run", run, "--to", first)
	f.ok("target", "export", "--run", run, "--to", second)
	for _, document := range exported.Documents {
		contents := f.read(filepath.Join(first, document.Name))
		if digest(contents) != document.Digest || contents != f.read(filepath.Join(second, document.Name)) {
			t.Errorf("%s differs", document.Name)
		}
	}
	if fmt.Sprint(object(t, f.read(first+"/target.json"))) != fmt.Sprint(exported.Target) {
		t.Errorf("target: %v", exported.Target)
	}

	other := f.path("other")
	refuse := func(codes string, exit int, path string, change func(string) string, restore ...func()) {
		t.Helper()
		before := f.read(path)
		f.write(path, change(before), 0o600)
		f.refused(codes, exit, "target", "export", "--run", run, "--to", other)
		if client.Call("ainfra.target.export", map[string]any{"runId": run}, nil) {
			t.Errorf("MCP accepted a changed %s", path)
		}
		f.requireMissing(other)
		f.write(path, before, 0o600)
		for _, undo := range restore {
			undo()
		}
		f.ok("target", "export", "--run", run, "--to", other)
		if err := os.RemoveAll(other); err != nil {
			t.Fatal(err)
		}
	}
	replace := func(old, replacement string) func(string) string {
		return func(contents string) string {
			if !strings.Contains(contents, old) {
				t.Fatalf("%q is missing", old)
			}
			return strings.Replace(contents, old, replacement, 1)
		}
	}
	refuse("E7002", 5, f.evidence(run, "handover/target.json"), replace("10.0.0.2", "10.0.0.3"))
	refuse("E7002", 5, f.evidence(run, "handover/provenance.json"), replace("sha256:", "sha256:0"))
	refuse("E7002", 5, f.evidence(run, "handover/evidence.sha256"), replace("  ", "  x"))
	refuse("E7002", 5, f.evidence(run, "output.json"), replace("10.0.0.2", "10.0.0.3"))
	targetPath, provenancePath := f.evidence(run, "handover/target.json"), f.evidence(run, "handover/provenance.json")
	target, provenance := f.read(targetPath), f.read(provenancePath)
	completed := regexp.MustCompile(`"completedAt": "([^"]+)"`).FindStringSubmatch(target)
	for name, old := range map[string]string{"run": completed[0], "run and stages": completed[1]} {
		later := func(text string) string {
			return strings.ReplaceAll(text, old, strings.Replace(old, completed[1], "2099-01-01T00:00:00Z", 1))
		}
		f.write(targetPath, later(target), 0o600)
		refuse("E7002", 5, provenancePath, func(text string) string {
			return strings.ReplaceAll(later(text), strings.TrimPrefix(digest(target), "sha256:"),
				strings.TrimPrefix(digest(later(target)), "sha256:"))
		}, func() { f.write(targetPath, target, 0o600) })
		if f.read(provenancePath) != provenance {
			t.Fatalf("%s: the provenance was not restored", name)
		}
	}
	// Collecting output again repeats a stage but keeps the first handover.
	f.ok("output", "--run", run)
	f.ok("target", "export", "--run", run, "--to", f.path("repeated"))
	if f.read(f.path("repeated/provenance.json")) != provenance {
		t.Error("the provenance changed after collecting output again")
	}
	refuse("E4101", 1, filepath.Join(f.project, "ainfra.yaml"), replace("name: fixture", "name: changed"))
	refuse("E4101", 1, filepath.Join(f.project, "ainfra.lock"), replace("sha256:", "sha256:0"))
	f.refused("E0001", 2, "target", "export", "--to", other)
	f.refused("E0001", 2, "target", "export", "--run", run)
	f.refused("E4101", 1, "target", "export", "--run", "latest", "--to", other)

	authoring, _ := f.serve()
	tools, err := authoring.Session.ListTools(ctx, nil)
	if err != nil || slices.ContainsFunc(tools.Tools, func(tool *mcp.Tool) bool { return tool.Name == "ainfra.target.export" }) {
		t.Errorf("the tool is offered without the capability planning: %v", err)
	}
}

func TestIncompleteRunsAreRefused(t *testing.T) {
	t.Parallel()
	refuse := func(f *fixture, codes string, exit int, run string) {
		t.Helper()
		to := f.path("handover")
		f.refused(codes, exit, "target", "export", "--run", run, "--to", to)
		f.requireMissing(to)
		f.requireMissing(f.evidence(run, "handover"))
	}
	f := startHandover(t)
	run := f.plan()
	refuse(f, "E7001", 1, run)
	f.ok("apply", "--plan", run)
	refuse(f, "E7001", 1, run)
	f.ok("output", "--run", run)
	refuse(f, "E7001", 1, run)
	f.ok("inventory", "--run", run)
	f.ok("configure", "--run", run)
	refuse(f, "E7001", 1, run)
	f.ok("configure", "--run", run, "--check")
	stages := f.read(f.evidence(run, "tools.jsonl"))
	if err := os.Remove(f.evidence(run, "tools.jsonl")); err != nil {
		t.Fatal(err)
	}
	refuse(f, "E7001", 1, run)
	f.write(f.evidence(run, "tools.jsonl"), stages, 0o600)
	link := f.evidence(run, "link")
	if err := os.Symlink("/etc/hostname", link); err != nil {
		t.Fatal(err)
	}
	refuse(f, "E7001", 1, run)
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	events := f.read(f.evidence(run, "events.jsonl"))
	f.write(f.evidence(run, "events.jsonl"), events+strings.Replace(
		strings.SplitAfter(events, "\n")[0], `"operation":"apply"`, `"operation":"configure"`, 1), 0o600)
	refuse(f, "E7005", 6, run)
	f.write(f.evidence(run, "events.jsonl"), events, 0o600)
	// A later plan changes nothing yet, but a started apply does.
	later := f.plan()
	f.ok("target", "export", "--run", run, "--to", f.path("complete"))
	if err := os.RemoveAll(f.evidence(run, "handover")); err != nil {
		t.Fatal(err)
	}
	f.hook("apply", "exit 1")
	if f.run("apply", "--plan", later).OK {
		t.Fatal("apply succeeded")
	}
	refuse(f, "E7002", 5, run)

	f = startHandover(t)
	run = f.deployed()
	f.ok("destroy", "--plan", f.plan("--destroy"))
	refuse(f, "E7002", 5, run)

	f = startHandover(t)
	f.hook("configure", "exit 1")
	run = f.plan()
	if f.run("deploy", "--plan", run).OK {
		t.Fatal("deploy succeeded")
	}
	refuse(f, "E7001", 1, run)
}

func TestUnsafeDestinationsAreRefused(t *testing.T) {
	t.Parallel()
	f := startHandover(t)
	run := f.deployed()
	existing := f.path("existing")
	if err := os.Mkdir(existing, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, to := range []string{existing, f.path("missing/handover"), filepath.Join(f.project, "handover"),
		filepath.Join(f.runs(), "handover"), f.evidence(run, "export")} {
		f.refused("E7004", 2, "target", "export", "--run", run, "--to", to)
		if to != existing {
			f.requireMissing(to)
		}
	}
	link := f.path("link")
	if err := os.Symlink(f.project, link); err != nil {
		t.Fatal(err)
	}
	f.refused("E7004", 2, "target", "export", "--run", run, "--to", link+"/handover")
	f.requireMissing(f.evidence(run, "handover"))
}

func signingKey(t *testing.T) (ed25519.PublicKey, string) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return public, encodeKey(t, private)
}

func encodeKey(t *testing.T, key any) string {
	t.Helper()
	encoded, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encoded}))
}

func (f *fixture) policy(name string, public ed25519.PublicKey) string {
	f.t.Helper()
	encoded, err := x509.MarshalPKIXPublicKey(public)
	if err != nil {
		f.t.Fatal(err)
	}
	path := f.path(name)
	f.write(path, "apiVersion: ainfra.projectious.work/v1\nkind: TargetPolicy\ndeployments: [fixture]\n"+
		"maximumAge: 1h\nsigners:\n  - name: operator\n    publicKey: "+base64.StdEncoding.EncodeToString(encoded)+"\n", 0o600)
	return path
}

func TestSignedExport(t *testing.T) {
	t.Parallel()
	public, key := signingKey(t)
	sources := map[string]func(*fixture) string{
		"environment": func(f *fixture) string {
			f.environment["OPERATOR_TOKEN"] = key
			return environmentProfile
		},
		"sops": func(f *fixture) string {
			return f.encrypt("key: |\n  "+strings.ReplaceAll(strings.TrimSpace(key), "\n", "\n  ")+"\n") + "[key]"
		},
		"openbao": func(f *fixture) string {
			server, profile := f.bao("jwt", kvBody)
			server.Change(func(s *baomock.Server) { s.PutKV("secret", "app/token", map[string]any{"token": key}) })
			return profile
		},
	}
	for name, source := range sources {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := startHandover(t)
			f.write(f.path("config/ainfra/config.yaml"), configuration(source(f))+signingSetup, 0o600)
			run, to := f.deployed(), f.path("handover")
			f.forget()
			done := f.ok("target", "export", "--run", run, "--to", to)
			material := strings.Split(key, "\n")[1]
			if strings.Contains(done.text, material) || strings.Contains(done.text, "PRIVATE KEY") || f.children("") != "" {
				t.Errorf("children %q, output %s", f.children(""), done.text)
			}
			f.requireNowhere(material)
			schemas(t, to)

			var envelope struct {
				PayloadType, Payload string
				Signatures           []struct{ KeyID, Sig string }
			}
			if err := json.Unmarshal([]byte(f.read(to+"/provenance.dsse.json")), &envelope); err != nil {
				t.Fatal(err)
			}
			payload, err := base64.StdEncoding.DecodeString(envelope.Payload)
			if err != nil || string(payload) != f.read(to+"/provenance.json") || len(envelope.Signatures) != 1 {
				t.Fatalf("envelope: %v %+v", err, envelope)
			}
			signature, err := base64.StdEncoding.DecodeString(envelope.Signatures[0].Sig)
			if err != nil {
				t.Fatal(err)
			}
			f.requireOpenSSL(public, fmt.Sprintf("DSSEv1 28 application/vnd.in-toto+json %d %s", len(payload), payload), signature)

			policy := f.policy("policy.yaml", public)
			verified := f.ok("target", "verify", to, "--policy", policy)
			if !strings.Contains(verified.text, `"trust":"signed"`) || !strings.Contains(verified.text, `"signers":["operator"]`) {
				t.Errorf("verification: %s", verified.text)
			}
			text, err := f.command("target", "verify", to, "--policy", policy).Output()
			if err != nil || !strings.Contains(string(text), "does not prove that the infrastructure still exists") {
				t.Errorf("text: %v %s", err, text)
			}
			other, _ := signingKey(t)
			f.refused("E7011", 4, "target", "verify", to, "--policy", f.policy("other.yaml", other))
		})
	}
}

// requireOpenSSL verifies a signature with a program that shares no code with
// ainfra.
func (f *fixture) requireOpenSSL(public ed25519.PublicKey, message string, signature []byte) {
	f.t.Helper()
	version, err := exec.Command("openssl", "version").Output()
	if err != nil || !strings.HasPrefix(string(version), "OpenSSL 3") {
		f.t.Logf("OpenSSL 3 is not installed (%s); skipping the independent verification", version)
		return
	}
	encoded, err := x509.MarshalPKIXPublicKey(public)
	if err != nil {
		f.t.Fatal(err)
	}
	f.write(f.path("public.pem"), string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: encoded})), 0o600)
	f.write(f.path("message"), message, 0o600)
	f.write(f.path("signature"), string(signature), 0o600)
	if output, err := exec.Command("openssl", "pkeyutl", "-verify", "-pubin", "-inkey", f.path("public.pem"), "-rawin",
		"-in", f.path("message"), "-sigfile", f.path("signature")).CombinedOutput(); err != nil {
		f.t.Errorf("openssl: %v %s", err, output)
	}
}

func TestUnusableSigningKeysCreateNothing(t *testing.T) {
	t.Parallel()
	f := startHandover(t)
	run, to := f.deployed(), f.path("handover")
	configured := f.path("config/ainfra/config.yaml")
	refuse := func(codes string, exit int, arguments ...string) {
		t.Helper()
		f.refused(codes, exit, append([]string{"target", "export", "--run", run, "--to", to}, arguments...)...)
		f.requireMissing(to)
		f.requireMissing(f.evidence(run, "handover"))
	}
	f.write(configured, configuration(environmentProfile)+signingSetup, 0o600)
	large, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	_, good := signingKey(t)
	for name, key := range map[string]string{"RSA": encodeKey(t, large), "damaged": strings.Replace(good, "MC4C", "MC4D", 1),
		"no PEM": secret, "two keys": good + good, "leading text": "note\n" + good} {
		t.Log(name)
		f.environment["OPERATOR_TOKEN"] = key
		refuse("E7003", 4)
	}
	delete(f.environment, "OPERATOR_TOKEN")
	refuse("E6005", 1)
	f.environment["OPERATOR_TOKEN"] = good
	f.write(configured, configuration("")+signingSetup, 0o600)
	refuse("E6002", 2)
	_, profile := f.bao("jwt", dynamicBody+"password")
	f.write(configured, configuration(profile)+signingSetup, 0o600)
	refuse("E7003", 4)

	f.write(configured, configuration(environmentProfile)+signingSetup, 0o666)
	refuse("E6003", 4)
	inline := f.read(filepath.Join(handoverSpec, "fixtures/invalid/config-inline-key.yaml"))
	f.write(configured, inline, 0o600)
	contents, err := f.command("target", "export", "--run", run, "--to", to).CombinedOutput()
	if err == nil || strings.Contains(string(contents), "PRIVATE KEY") {
		t.Errorf("inline key: %v %s", err, contents)
	}
	f.requireMissing(to)
	inside := filepath.Join(f.project, "operator.yaml")
	f.write(configured, configuration(environmentProfile), 0o600)
	f.write(inside, configuration("")+signingSetup, 0o600)
	refuse("E6003", 4, "--config", inside)
	f.write(filepath.Join(f.project, "ainfra.config.yaml"), configuration("")+signingSetup, 0o600)
	refuse("E6003", 4)
	rejected := f.run("doctor", "environment").Result.Effective.Rejected
	if len(rejected) != 1 || rejected[0].Key != "targetHandover" || rejected[0].Code != "AINFRA-E2107" {
		t.Errorf("rejected project settings: %+v", rejected)
	}
}
