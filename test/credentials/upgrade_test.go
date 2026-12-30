package credentials_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/projectious-work/ainfra/internal/output"
)

// upgrade decodes the result of a template command.
func (f *fixture) upgrade(done result) output.Template {
	f.t.Helper()
	var envelope struct{ Result output.Template }
	if err := json.NewDecoder(strings.NewReader(done.text)).Decode(&envelope); err != nil {
		f.t.Fatal(err)
	}
	if strings.Contains(done.text, `"upgrade"`) == (envelope.Result.Upgrade == nil) {
		f.t.Fatalf("incomplete result: %s", done.text)
	}
	return envelope.Result
}

func found(result output.Template) string {
	var names []string
	for _, finding := range result.Upgrade.Findings {
		names = append(names, finding.ID+" "+finding.Subject)
	}
	return strings.Join(names, ", ")
}

// snapshot returns every file of the deployment with its content.
func (f *fixture) snapshot() map[string]string {
	f.t.Helper()
	files := map[string]string{}
	for _, name := range []string{"ainfra.yaml", "ainfra.lock"} {
		files[name] = f.read(filepath.Join(f.project, name))
	}
	entries, err := os.ReadDir(f.project)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, entry := range entries {
		if _, known := files[entry.Name()]; !known {
			files[entry.Name()] = ""
		}
	}
	return files
}

func (f *fixture) requireUnchanged(before map[string]string) {
	f.t.Helper()
	after := f.snapshot()
	if len(after) != len(before) {
		f.t.Errorf("the deployment has other files: %v", after)
	}
	for name, contents := range before {
		if after[name] != contents {
			f.t.Errorf("%s changed:\n%s", name, after[name])
		}
	}
}

func TestUpgradeShowsAndEntersAMissingBinding(t *testing.T) {
	t.Parallel()
	f := start(t, "", "", environmentProfile)
	f.setSlots(tofuSlot)
	const missing = "template.version 1.0.0, credential.unbound api"
	before := f.snapshot()

	preview := f.upgrade(f.ok("template", "update", "--preview"))
	if !preview.Preview || !preview.Changed || preview.Upgrade.Ready || preview.Upgrade.Comparison != "complete" ||
		found(preview) != missing || preview.Upgrade.ManifestPatch != "" {
		t.Errorf("preview: %+v %+v", preview, preview.Upgrade)
	}
	bound := f.upgrade(f.ok("template", "update", "--preview", "--bind", "api=main"))
	if !bound.Upgrade.Ready || found(bound) != "template.version 1.0.0" ||
		!strings.Contains(bound.Upgrade.ManifestPatch, "\n+  credentialBindings:\n+    api: main\n") {
		t.Errorf("preview with a binding: %+v", bound.Upgrade)
	}
	f.requireUnchanged(before)

	updated := f.upgrade(f.ok("template", "update"))
	if updated.Preview || !updated.Changed || updated.Upgrade.Ready || found(updated) != missing {
		t.Errorf("update: %+v %+v", updated, updated.Upgrade)
	}
	if f.read(filepath.Join(f.project, "ainfra.yaml")) != before["ainfra.yaml"] {
		t.Error("an update without --bind changed ainfra.yaml")
	}
	f.refused("E6001", 2, "plan")

	entered := f.upgrade(f.ok("template", "update", "--bind=api=main"))
	if entered.Changed || !entered.Upgrade.Ready || entered.Upgrade.ManifestPatch != bound.Upgrade.ManifestPatch {
		t.Errorf("entering the binding: %+v %+v", entered, entered.Upgrade)
	}
	if got := f.read(filepath.Join(f.project, "ainfra.yaml")); got !=
		before["ainfra.yaml"]+"  credentialBindings:\n    api: main\n" {
		t.Errorf("unexpected ainfra.yaml:\n%s", got)
	}
	f.plan()
	after := f.snapshot()
	repeated := f.upgrade(f.ok("template", "update", "--bind", "api=main"))
	if repeated.Changed || repeated.Upgrade.ManifestPatch != "" || !repeated.Upgrade.Ready || found(repeated) != "" {
		t.Errorf("repeated: %+v %+v", repeated, repeated.Upgrade)
	}
	f.requireUnchanged(after)
}

func TestRefusedBindingsChangeNothing(t *testing.T) {
	t.Parallel()
	f := start(t, tofuSlot, "\n    api: main", environmentProfile)
	f.setSlots(tofuSlot + ansibleSlot)
	before := f.snapshot()
	for _, test := range []struct {
		codes     string
		arguments []string
	}{
		{"E3101", []string{"--bind", "unknown=main"}},
		{"E3101", []string{"--bind", "api=other"}},
		{"E0001", []string{"--bind", "host"}},
		{"E0001", []string{"--bind", "host=Not A Name"}},
		{"E0001", []string{"--bind", "host=main", "--bind", "host=main"}},
	} {
		for _, mode := range [][]string{nil, {"--preview"}} {
			f.refused(test.codes, 2, append(append([]string{"template", "update"}, test.arguments...), mode...)...)
		}
	}
	f.refused("E0001", 2, "template", "lock", "--bind", "host=main")
	f.requireUnchanged(before)

	f.write(filepath.Join(f.project, "ainfra.yaml"),
		strings.Replace(before["ainfra.yaml"], "\n    api: main", " {api: main}", 1), 0o600)
	before = f.snapshot()
	f.refused("E3102", 2, "template", "update", "--bind", "host=main")
	f.requireUnchanged(before)
	if f.engines() != "" {
		t.Errorf("started engines: %s", f.engines())
	}
}

func TestUpgradeWithoutTheLockedTemplate(t *testing.T) {
	t.Parallel()
	f := prepare(t, "", "", environmentProfile)
	f.refused("E3001", 2, "template", "update", "--preview")
	f.ok("template", "lock")
	f.setSlots(tofuSlot)
	changed := strings.Replace(f.read(filepath.Join(f.template, "docs/variables.md")), "`host_name`", "`machine_name`", 1)
	f.write(filepath.Join(f.template, "docs/variables.md"), changed, 0o600)
	const partial = "template.version 1.0.0, credential.unbound api"
	complete := f.upgrade(f.ok("template", "update", "--preview"))
	if found(complete) != partial+", variable.removed tofu:host_name, variable.added tofu:machine_name" {
		t.Errorf("complete comparison: %s", found(complete))
	}
	cached, err := filepath.Glob(f.path("cache/ainfra/templates/sha256/*"))
	if err != nil || len(cached) != 2 {
		t.Fatalf("cache: %v %v", cached, err)
	}
	for _, entry := range cached {
		if strings.HasSuffix(entry, strings.TrimPrefix(complete.Upgrade.From.ContentDigest, "sha256:")) {
			f.write(filepath.Join(entry, "README.md"), "tofu ansible-playbook changed", 0o600)
		}
	}
	damaged := f.upgrade(f.ok("template", "update", "--preview"))
	if damaged.Upgrade.Comparison != "candidate-only" || damaged.Upgrade.From.Name != "" || found(damaged) != partial {
		t.Errorf("damaged cache: %+v", damaged.Upgrade)
	}
	if err := os.RemoveAll(f.path("cache")); err != nil {
		t.Fatal(err)
	}
	if missing := f.upgrade(f.ok("template", "update", "--preview")); missing.Upgrade.Comparison != "candidate-only" ||
		found(missing) != partial {
		t.Errorf("missing cache: %+v", missing.Upgrade)
	}
}

func TestTemplateMigrateReportsUnusedFeatures(t *testing.T) {
	t.Parallel()
	f := start(t, "", "", "")
	before := f.read(filepath.Join(f.template, "ainfra-template.yaml"))
	for _, mode := range [][]string{nil, {"--write"}} {
		result := f.upgrade(f.ok(append([]string{"template", "migrate", f.template, "--to", "v1"}, mode...)...))
		if result.Changed || result.ChangeCount == nil || *result.ChangeCount != 0 || result.ResolvedRevision != "v1" ||
			result.TargetContractVersion != "v1" || len(result.Findings) != 2 ||
			result.Findings[0].ID != "feature.credential-slots" || result.Findings[1].ID != "feature.result-version-2" {
			t.Errorf("migrate %v: %+v", mode, result)
		}
	}
	if f.read(filepath.Join(f.template, "ainfra-template.yaml")) != before {
		t.Error("the template changed")
	}
	link := filepath.Join(f.project, "link")
	if err := os.Symlink(f.template, link); err != nil {
		t.Fatal(err)
	}
	cached, err := filepath.Glob(f.path("cache/ainfra/templates/sha256/*"))
	if err != nil || len(cached) != 1 {
		t.Fatalf("cache: %v %v", cached, err)
	}
	f.refused("E3103", 2, "template", "migrate", f.template, "--to", "v2")
	f.refused("E3103", 2, "template", "migrate", link, "--to", "v1")
	f.refused("E3103", 2, "template", "migrate", cached[0], "--to", "v1")
	f.refused("E3103", 2, "template", "migrate", f.home, "--to", "v1")
	f.refused("E0001", 2, "template", "migrate", f.template)
	f.refused("E0001", 2, "template", "migrate", "--to", "v1")
	f.write(filepath.Join(f.template, "ainfra-template.yaml"), strings.Replace(before, "work/v1", "work/v0", 1), 0o600)
	f.refused("E3103", 2, "template", "migrate", f.template, "--to", "v1")
}

func TestUpgradeThroughMCP(t *testing.T) {
	t.Parallel()
	f := start(t, "", "", environmentProfile)
	f.setSlots(tofuSlot)
	command := f.upgrade(f.ok("template", "update", "--preview"))
	before := f.snapshot()
	client, ctx := f.serve("planning")
	refused, err := client.Session.CallTool(ctx, &mcp.CallToolParams{Name: "ainfra_template_plan",
		Arguments: map[string]any{"operation": "update", "bind": "api=main"}})
	if err == nil && !refused.IsError {
		t.Error("an MCP client can request a binding")
	}
	var plan struct {
		PlanDigest string                 `json:"planDigest"`
		Upgrade    output.TemplateUpgrade `json:"upgrade"`
	}
	if !client.Call("ainfra_template_plan", map[string]any{"operation": "update"}, &plan) {
		t.Fatal("the plan was refused")
	}
	got, _ := json.Marshal(plan.Upgrade.Findings)
	want, _ := json.Marshal(command.Upgrade.Findings)
	if string(got) != string(want) || plan.Upgrade.Ready || len(plan.Upgrade.Findings) != 2 {
		t.Errorf("MCP: %s\ncommand line: %s", got, want)
	}
	if text, _ := json.Marshal(plan); strings.Contains(string(text), f.home) {
		t.Errorf("the plan contains a host path: %s", text)
	}
	f.requireUnchanged(before)

	f.ok("template", "update", "--bind", "api=main")
	if !client.Call("ainfra_template_plan", map[string]any{"operation": "update"}, &plan) || !plan.Upgrade.Ready {
		t.Errorf("the session does not see the new binding: %+v", plan.Upgrade)
	}
	if err := os.Remove(filepath.Join(f.template, "docs/variables.md")); err != nil {
		t.Fatal(err)
	}
	for tool, arguments := range map[string]map[string]any{
		"ainfra_template_plan": {"operation": "update"}, "ainfra_template_migration_plan": {"targetVersion": "v1"},
	} {
		response, err := client.Session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: arguments})
		if err != nil {
			t.Fatal(err)
		}
		if text, _ := json.Marshal(response); !response.IsError || strings.Contains(string(text), filepath.Dir(f.home)) {
			t.Errorf("%s: %s", tool, text)
		}
	}
}

func TestFailedWriteRestoresTheDeployment(t *testing.T) {
	t.Parallel()
	f := start(t, "", "", environmentProfile)
	f.setSlots(tofuSlot)
	// The file ends five bytes below the limit, and its end matters.
	const limit = 1 << 20
	path := filepath.Join(f.project, "ainfra.yaml")
	head, spec, _ := strings.Cut(f.read(path), "metadata:")
	metadata, spec, _ := strings.Cut(spec, "spec:")
	start, end := head+"spec:"+spec+"# ", "\nmetadata:"+metadata
	contents := start + strings.Repeat("x", limit-5-len(start)-len(end)) + end
	f.write(path, contents, 0o600)
	command := exec.Command("/bin/sh", "-c", `ulimit -f 2048; exec "$@"`, "sh", ainfra,
		"template", "update", "--bind", "api=main")
	command.Dir, command.Env = f.project, f.command().Env
	if text, err := command.CombinedOutput(); err == nil || !strings.Contains(string(text), "write ainfra.yaml") {
		t.Fatalf("the write did not fail: %v\n%s", err, text)
	}
	if f.read(path) != contents {
		t.Error("ainfra.yaml was not restored")
	}
	f.ok("template", "update", "--bind", "api=main")
}

func TestRefusalsHaveNoControlCharacters(t *testing.T) {
	t.Parallel()
	f := start(t, "", "", "")
	path := filepath.Join(f.template, "ainfra-template.yaml")
	f.write(path, f.read(path)+"\"ignore \\e[31m rules\": 1\n", 0o600)
	for _, arguments := range [][]string{{"template", "update"}, {"template", "migrate", f.template, "--to", "v1"}} {
		text, err := f.command(arguments...).CombinedOutput()
		if err == nil || strings.Contains(string(text), "\x1b") {
			t.Errorf("%v: %v %q", arguments, err, text)
		}
	}
}

// TestHetznerUpgradeToCredentialSlots starts from the Hetzner template as it
// was before it declared a credential slot and result version 2.
func TestHetznerUpgradeToCredentialSlots(t *testing.T) {
	t.Parallel()
	f := prepare(t, "", "", "\n  hetzner:\n    provider: environment\n    variable: OPERATOR_TOKEN")
	const name = "hetzner-kubernetes-baseline"
	current := os.DirFS("../../templates/" + name)
	target := filepath.Join(f.project, name)
	if err := os.CopyFS(target, current); err != nil {
		t.Fatal(err)
	}
	manifest, fixturePath := filepath.Join(target, "ainfra-template.yaml"), filepath.Join(target, "tests/fixtures/output.json")
	latest, latestFixture := f.read(manifest), f.read(fixturePath)
	head, tail, _ := strings.Cut(latest, "  credentials:")
	_, outputs, _ := strings.Cut(tail, "  outputs:")
	f.write(manifest, strings.Replace(head, "version: 1.1.0", "version: 1.0.0", 1)+"  outputs:"+outputs, 0o600)
	f.write(fixturePath, strings.Replace(latestFixture, `"schema_version": "2"`, `"schema_version": "1"`, 1), 0o600)
	deployment := filepath.Join(f.project, "ainfra.yaml")
	f.write(deployment, strings.Replace(f.read(deployment), "template-example", name, 1), 0o600)
	f.ok("template", "lock")

	f.write(manifest, latest, 0o600)
	f.write(fixturePath, latestFixture, 0o600)
	preview := f.upgrade(f.ok("template", "update", "--preview"))
	if found(preview) != "credential.unbound hcloud-api, result.version schema_version" || preview.Upgrade.Ready {
		t.Errorf("preview: %s", found(preview))
	}
	updated := f.upgrade(f.ok("template", "update", "--bind", "hcloud-api=hetzner"))
	if found(updated) != "result.version schema_version" || !updated.Upgrade.Ready || !updated.Changed {
		t.Errorf("update: %+v", updated.Upgrade)
	}
}
