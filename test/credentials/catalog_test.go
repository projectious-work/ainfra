package credentials_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// These tests run the acceptance journeys of template-catalog@v1. Git reads
// the published templates from local repositories.

const (
	catalogSpec = "../../docs/specs/template-catalog/v1"
	catalogURL  = "https://git.example.invalid/templates.git"
	testReport  = "https://in-toto.io/attestation/test-result/v0.1"
	publishing  = "templateCatalog:\n  signingProfile: main\n"
	revokedNow  = "\n    status:\n      state: revoked\n      reason: The firewall is open.\n      since: 2026-12-25T00:00:00Z"
)

// publisher is one template repository with its catalogs.
type publisher struct {
	*fixture
	repository string
}

func publish(t *testing.T) publisher {
	t.Helper()
	f := prepare(t, "", "", "")
	p := publisher{f, f.path("git/templates.git")}
	if err := os.CopyFS(filepath.Join(p.repository, "template-example"), os.DirFS(f.template)); err != nil {
		t.Fatal(err)
	}
	f.write(f.path(".gitconfig"), fmt.Sprintf("[url \"file://%s/\"]\n\tinsteadOf = https://git.example.invalid/\n"+
		"[user]\n\tname = Test\n\temail = test@example.invalid\n[init]\n\tdefaultBranch = main\n", f.path("git")), 0o600)
	p.git("init", "--quiet")
	return p
}

func (p publisher) git(arguments ...string) string {
	p.t.Helper()
	command := exec.Command("git", append([]string{"-C", p.repository}, arguments...)...)
	command.Env = []string{"HOME=" + p.home, "PATH=/usr/bin:/bin"}
	contents, err := command.CombinedOutput()
	if err != nil {
		p.t.Fatalf("git %v: %v\n%s", arguments, err, contents)
	}
	return strings.TrimSpace(string(contents))
}

func (p publisher) manifest() string {
	return filepath.Join(p.repository, "template-example", "ainfra-template.yaml")
}

// release publishes one version and returns its entry of the source file.
func (p publisher) release(version string) string {
	p.t.Helper()
	lines := strings.Split(p.read(p.manifest()), "\n")
	for index, line := range lines {
		if strings.HasPrefix(line, "  version:") {
			lines[index] = "  version: " + version
		}
	}
	p.write(p.manifest(), strings.Join(lines, "\n"), 0o600)
	p.git("add", "--all")
	p.git("commit", "--quiet", "--message", version)
	p.git("tag", "v"+version)
	return fmt.Sprintf("  - source: git::%s//template-example\n    ref: v%s\n    commit: %s",
		catalogURL, version, p.git("rev-parse", "HEAD"))
}

func (p publisher) source(sequence int, entries ...string) string {
	p.t.Helper()
	path := p.path(fmt.Sprintf("catalog-%d.yaml", sequence))
	p.write(path, fmt.Sprintf("apiVersion: ainfra.projectious.work/v1\nkind: TemplateCatalogSource\nname: tests\n"+
		"publisher:\n  name: Test Team\nsequence: %d\ntemplates:\n%s\n", sequence, strings.Join(entries, "\n")), 0o600)
	return path
}

func (p publisher) config(contents string) {
	p.t.Helper()
	p.write(p.path("config/ainfra/config.yaml"), configuration(environmentProfile)+contents, 0o600)
}

func (p publisher) trust(public ed25519.PublicKey, extra string) string {
	p.t.Helper()
	encoded, err := x509.MarshalPKIXPublicKey(public)
	if err != nil {
		p.t.Fatal(err)
	}
	path := p.path("catalog-policy.yaml")
	p.write(path, "apiVersion: ainfra.projectious.work/v1\nkind: CatalogPolicy\ncatalogs: [tests]\nmaximumAge: 1h\n"+extra+
		"signers:\n  - name: publisher\n    publicKey: "+base64.StdEncoding.EncodeToString(encoded)+"\n", 0o600)
	return path
}

// enforce configures the catalog with paths relative to the configuration.
func (p publisher) enforce(directory string) {
	p.t.Helper()
	p.config(fmt.Sprintf("templateCatalog:\n  directory: ../../%s\n  policy: ../../catalog-policy.yaml\n", directory))
}

func (p publisher) use(source string) {
	p.t.Helper()
	path := filepath.Join(p.project, "ainfra.yaml")
	head, _, _ := strings.Cut(p.read(path), "  template:")
	p.write(path, head+"  template:\n"+source+"\n", 0o600)
}

func gitTemplate(version string) string {
	return "    source: git::" + catalogURL + "//template-example\n    ref: v" + version
}

type catalogEntry struct {
	Name, Version, Digest, Commit, State, Replacement string
	Accepted                                          bool
	Refusals                                          []string
}

func (p publisher) entries(directory string) []catalogEntry {
	p.t.Helper()
	var decoded struct {
		Result struct{ Templates []catalogEntry }
	}
	done := p.ok("catalog", "verify", p.path(directory), "--policy", p.path("catalog-policy.yaml"))
	if err := json.Unmarshal([]byte(done.text), &decoded); err != nil {
		p.t.Fatal(err)
	}
	return decoded.Result.Templates
}

func TestCatalogIsBuiltSignedAndContinued(t *testing.T) {
	t.Parallel()
	p := publish(t)
	public, key := signingKey(t)
	p.environment["OPERATOR_TOKEN"] = key
	p.config(publishing)
	policy := p.trust(public, "")
	first, second := p.release("1.0.0"), p.release("1.1.0")
	attested := second + "\n    attestations:\n      - type: " + testReport +
		"\n        uri: https://example.invalid/report.json\n        digest: sha256:" + strings.Repeat("0", 64)

	built := p.ok("catalog", "build", p.source(1, attested, first), "--to", p.path("one"))
	material := strings.Split(key, "\n")[1]
	if !strings.Contains(built.text, `"signed":true`) || strings.Contains(built.text, material) || p.children("") != "" {
		t.Errorf("children %q, result %s", p.children(""), built.text)
	}
	p.requireNowhere(material)
	for name, schema := range map[string]string{"catalog.json": "catalog", "catalog.dsse.json": "catalog-envelope"} {
		program, err := filepath.Abs("../../.venv/bin/check-jsonschema")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(program); err != nil {
			t.Log("check-jsonschema is not installed; skipping the schemas")
			break
		}
		if output, err := exec.Command(program, "--schemafile", catalogSpec+"/schemas/"+schema+".schema.json",
			filepath.Join(p.path("one"), name)).CombinedOutput(); err != nil {
			t.Errorf("%s: %v\n%s", name, err, output)
		}
	}
	envelope := object(t, p.read(p.path("one/catalog.dsse.json")))
	signature, err := base64.StdEncoding.DecodeString(envelope["signatures"].([]any)[0].(map[string]any)["sig"].(string))
	if err != nil {
		t.Fatal(err)
	}
	document := p.read(p.path("one/catalog.json"))
	p.requireOpenSSL(public, fmt.Sprintf("DSSEv1 50 application/vnd.projectious.ainfra.catalog.v1+json %d %s",
		len(document), document), signature)

	// The digest is the one that a lock of the same version contains.
	entries := p.entries("one")
	p.use(gitTemplate("1.1.0"))
	if locked := p.ok("template", "lock"); len(entries) != 2 || entries[0].Version != "1.1.0" ||
		!strings.Contains(locked.text, entries[0].Digest) || !strings.Contains(locked.text, entries[0].Commit) {
		t.Errorf("entries %+v, lock %s", entries, locked.text)
	}
	text, err := p.command("catalog", "verify", p.path("one"), "--policy", policy).Output()
	if err != nil || !strings.Contains(string(text), "does not prove that a template is free of errors") {
		t.Errorf("text: %v %s", err, text)
	}

	refuse := func(codes string, exit int, arguments ...string) {
		t.Helper()
		p.refused(codes, exit, append([]string{"catalog", "build"}, arguments...)...)
		if _, err := os.Lstat(p.path("two")); !os.IsNotExist(err) {
			t.Errorf("%v created a catalog: %v", arguments, err)
		}
		if left, _ := filepath.Glob(p.path(".ainfra-catalog-*")); len(left) != 0 {
			t.Errorf("unfinished catalogs remain: %v", left)
		}
	}
	to, previous := []string{"--to", p.path("two")}, []string{"--previous", p.path("one")}
	refuse("E7808", 2, p.source(1, first), "--to", p.path("one"))
	refuse("E7808", 2, p.source(1, first), "--to", p.path("missing/two"))
	refuse("E7801", 2, append(to, p.path("missing.yaml"))...)
	refuse("E7801", 2, append(to, p.source(1, strings.Replace(first, "https://", "https://user:word@", 1)))...)
	refuse("E7809", 5, append(to, p.source(2, second, first))...)
	refuse("E7809", 5, append(to, append(previous, p.source(1, second, first))...)...)
	refuse("E7809", 5, append(to, append(previous, p.source(2, second))...)...)
	refuse("E7809", 5, append(to, p.source(1, strings.Replace(second, "ref: v1.1.0", "ref: v1.0.0", 1)))...)
	refuse("E3001", 2, append(to, p.source(1, strings.Replace(first, "//template-example", "", 1)))...)
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p.environment["OPERATOR_TOKEN"] = encodeKey(t, rsaKey)
	refuse("E7807", 4, append(to, p.source(1, first))...)
	p.environment["OPERATOR_TOKEN"] = key

	// The revocation needs neither the repository nor its tag.
	gone := p.path("git/gone.git")
	if err := os.Rename(p.repository, gone); err != nil {
		t.Fatal(err)
	}
	refuse("E3001", 2, append(to, append(previous, p.source(2, second, first+revokedNow))...)...)
	all := p.source(2, second+strings.ReplaceAll(revokedNow, "firewall", "bastion"), first+revokedNow)
	p.ok("catalog", "build", all, "--to", p.path("two"), "--previous", p.path("one"))
	for index, entry := range p.entries("two") {
		if entry.State != "revoked" || entry.Accepted || entry.Digest != entries[index].Digest {
			t.Errorf("entry: %+v", entry)
		}
	}
	if err := os.Rename(gone, p.repository); err != nil {
		t.Fatal(err)
	}
	p.refused("E7809", 5, "catalog", "build", p.source(3, second+revokedNow, first), "--to", p.path("three"),
		"--previous", p.path("two"))
}

func TestCatalogIsEnforced(t *testing.T) {
	t.Parallel()
	p := publish(t)
	public, key := signingKey(t)
	p.environment["OPERATOR_TOKEN"] = key
	p.config(publishing)
	p.trust(public, "")
	first, second := p.release("1.0.0"), p.release("1.1.0")
	p.release("1.2.0")
	p.ok("catalog", "build", p.source(1, second, first), "--to", p.path("one"))
	p.ok("catalog", "build", p.source(2, second, first+revokedNow+"\n      replacement: 1.1.0"),
		"--to", p.path("two"), "--previous", p.path("one"))
	lock := filepath.Join(p.project, "ainfra.lock")

	// A version that is not listed cannot be locked, or used with an old lock.
	p.enforce("one")
	p.use(gitTemplate("1.2.0"))
	p.refused("E7804", 4, "template", "lock")
	p.requireAbsentFile(lock)
	p.config("")
	p.ok("template", "lock")
	p.enforce("one")
	p.refused("E7804", 4, "plan")
	if p.children("") != "" {
		t.Errorf("children: %s", p.children(""))
	}

	// A listed version works from its repository and from a local copy.
	p.use(gitTemplate("1.0.0"))
	p.ok("template", "update")
	p.git("checkout", "--quiet", "v1.0.0")
	if err := os.RemoveAll(p.template); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(p.template, os.DirFS(filepath.Join(p.repository, "template-example"))); err != nil {
		t.Fatal(err)
	}
	p.use("    source: local:./template-example")
	p.ok("template", "update")
	reviewed := p.plan()
	run := p.plan()
	// The later stages do not check again.
	p.hook("apply", `mv "$HOME/one" "$HOME/away"`)
	p.ok("deploy", "--plan", run)
	p.hook("apply", ":")
	p.refused("E7801", 2, "plan")

	// After the revocation, only reading and removal work.
	p.enforce("two")
	before := p.read(lock)
	p.forget()
	for _, arguments := range [][]string{{"plan"}, {"apply", "--plan", reviewed}, {"deploy", "--plan", reviewed},
		{"configure", "--run", run}, {"template", "update"}} {
		refused := p.refused("E7805", 4, arguments...)
		if !strings.Contains(refused.text, "1.0.0") || !strings.Contains(refused.text, "1.1.0") {
			t.Errorf("message: %s", refused.text)
		}
	}
	if p.children("") != "" || p.read(lock) != before {
		t.Errorf("children %q, lock %s", p.children(""), p.read(lock))
	}
	client, ctx := p.serve("planning")
	var listed struct {
		Trust     string
		Templates []catalogEntry
	}
	client.Must("ainfra_catalog_inspect", map[string]any{}, &listed)
	if listed.Trust != "signed" || len(listed.Templates) != 2 || listed.Templates[1].State != "revoked" ||
		listed.Templates[1].Replacement != "1.1.0" {
		t.Errorf("MCP result: %+v", listed)
	}
	response, err := client.Session.CallTool(ctx, &mcp.CallToolParams{Name: "ainfra_catalog_inspect",
		Arguments: map[string]any{"directory": p.path("one")}})
	if err == nil && !response.IsError {
		t.Error("the tool accepted a directory")
	}
	for name, arguments := range map[string]map[string]any{"ainfra.plan.create": {"intent": "apply"},
		"ainfra.template.plan": {"operation": "update"}} {
		response, err = client.Session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
		if err != nil {
			t.Fatal(err)
		}
		if contents, _ := json.Marshal(response.StructuredContent); !response.IsError || !strings.Contains(string(contents), "AINFRA-E7805") {
			t.Errorf("%s: %s", name, contents)
		}
	}
	p.ok("status")
	p.ok("destroy", "--plan", p.plan("--destroy"))

	p.trust(public, "attestations: ["+testReport+"]\n")
	p.use(gitTemplate("1.1.0"))
	p.refused("E7806", 4, "template", "update")
	if p.read(lock) != before {
		t.Error("a refused update changed the lock")
	}
}

func (f *fixture) requireAbsentFile(path string) {
	f.t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		f.t.Errorf("%s exists: %v", path, err)
	}
}

func TestCatalogSettingsAreOnlyForTheOperator(t *testing.T) {
	t.Parallel()
	f := start(t, "", "", "")
	setting := "templateCatalog:\n  directory: catalog\n  policy: policy.yaml\n"
	project := filepath.Join(f.project, "ainfra.config.yaml")
	f.write(project, configuration("")+setting, 0o600)
	if done := f.run("plan"); done.OK || f.children("") != "" {
		t.Errorf("a project selected a catalog: %s", done.text)
	}
	rejected := f.run("doctor", "environment", "--project", f.project).Result.Effective.Rejected
	if len(rejected) != 1 || rejected[0].Key != "templateCatalog" || rejected[0].Code != "AINFRA-E2107" {
		t.Errorf("rejected settings: %+v", rejected)
	}
	if err := os.Remove(project); err != nil {
		t.Fatal(err)
	}
	user := f.path("config/ainfra/config.yaml")
	f.write(user, configuration("")+setting, 0o622)
	f.refused("E6003", 4, "plan")
	f.write(user, configuration("")+setting, 0o600)
	f.refused("E7801", 2, "plan")
	for _, incomplete := range []string{"templateCatalog:\n  directory: catalog\n", "templateCatalog: {}\n",
		"templateCatalog:\n", "templateCatalog:\n  directory: ''\n  policy: ''\n"} {
		f.write(user, configuration("")+incomplete, 0o600)
		if text, err := f.command("plan").CombinedOutput(); err == nil || f.children("") != "" ||
			!strings.Contains(string(text), "templateCatalog") {
			t.Errorf("%q: %v %s", incomplete, err, text)
		}
	}
}
