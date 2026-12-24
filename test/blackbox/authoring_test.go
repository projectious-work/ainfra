package blackbox_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type authoringClient struct {
	t       *testing.T
	ctx     context.Context
	session *mcp.ClientSession
}

func connectMCP(t *testing.T, ctx context.Context, home, searchPath string, arguments ...string) authoringClient {
	t.Helper()
	process := exec.Command(binary, append([]string{"mcp", "serve", "--stdio"}, arguments...)...)
	process.Dir = home
	process.Env = []string{"TERM=dumb", "HOME=" + home, "PATH=" + searchPath}
	stderr := &strings.Builder{}
	process.Stderr = stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "authoring-journey", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: process}, nil)
	if err != nil {
		t.Fatalf("connect: %v, stderr: %s", err, stderr)
	}
	t.Cleanup(func() { _ = session.Close() })
	return authoringClient{t: t, ctx: ctx, session: session}
}

func (client authoringClient) call(name string, arguments, result any) bool {
	client.t.Helper()
	response, err := client.session.CallTool(client.ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		client.t.Fatalf("%s: %v", name, err)
	}
	contents, err := json.Marshal(response.StructuredContent)
	if err != nil {
		client.t.Fatal(err)
	}
	envelope := struct {
		OK     bool `json:"ok"`
		Result any  `json:"result"`
	}{Result: result}
	if err := json.Unmarshal(contents, &envelope); err != nil {
		client.t.Fatalf("%s: %v in %s", name, err, contents)
	}
	if envelope.OK == response.IsError {
		client.t.Fatalf("%s: inconsistent result %s", name, contents)
	}
	if !envelope.OK {
		client.t.Logf("%s refused: %s", name, contents)
	}
	return envelope.OK
}

func (client authoringClient) must(name string, arguments, result any) {
	client.t.Helper()
	if !client.call(name, arguments, result) {
		client.t.Fatalf("%s failed", name)
	}
}

type authoringIdentity struct {
	PlanID     string `json:"planId"`
	RunID      string `json:"runId"`
	PlanDigest string `json:"planDigest"`
}

type authoringApprover struct {
	t          *testing.T
	privateKey ed25519.PrivateKey
	trustPath  string
}

func newAuthoringApprover(t *testing.T) authoringApprover {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	trustPath := filepath.Join(t.TempDir(), "trust.json")
	writeBlackboxJSON(t, trustPath, map[string]any{"schemaVersion": 1, "issuers": []any{map[string]any{
		"id": "operator-1", "publicKey": base64.StdEncoding.EncodeToString(publicKey)}}})
	return authoringApprover{t: t, privateKey: privateKey, trustPath: trustPath}
}

func (approver authoringApprover) approve(root, operation, intent, planID, planDigest string) map[string]any {
	approver.t.Helper()
	approval := signedMCPApproval(approver.t, approver.privateKey, mcpBlackboxGrant{
		AuthorizationID: "approval-" + rand.Text(), Issuer: "operator-1", Caller: "agent-1",
		ProjectRoot: root, Operation: operation, PlanID: planID, PlanDigest: planDigest, Intent: intent,
		ApprovedAt: time.Now().UTC().Add(-time.Minute).Format(time.RFC3339),
		ExpiresAt:  time.Now().UTC().Add(time.Minute).Format(time.RFC3339)})
	return map[string]any{"planId": planID, "caller": "agent-1", "approval": approval}
}

func with(arguments map[string]any, key string, value any) map[string]any {
	arguments[key] = value
	return arguments
}

func authoringWorkspace(t *testing.T) (string, string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home, workspace := filepath.Join(base, "home"), filepath.Join(base, "workspace")
	for _, directory := range []string{home, workspace, filepath.Join(workspace, ".git")} {
		if err := os.Mkdir(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return home, workspace
}

// TestMCPAuthoringToTeardownJourney drives the compiled server with a real MCP
// client and real OpenTofu, starting from an empty authoring workspace.
func TestMCPAuthoringToTeardownJourney(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("tofu"); err != nil {
		t.Skip("OpenTofu is required for the authoring journey")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	home, workspace := authoringWorkspace(t)
	approver := newAuthoringApprover(t)
	statePath := filepath.Join(home, "journey.tfstate")

	author := connectMCP(t, ctx, home, os.Getenv("PATH"), "--authoring-workspace", workspace,
		"--capability", "authoring", "--authorization-trust", approver.trustPath)
	var index struct {
		Topics []struct {
			Topic string `json:"topic"`
		} `json:"topics"`
	}
	author.must("ainfra.guide", map[string]any{}, &index)
	if len(index.Topics) != 8 {
		t.Fatalf("guide index: %+v", index)
	}
	var topic struct {
		Topic struct {
			References []struct {
				URI string `json:"uri"`
			} `json:"references"`
		} `json:"topic"`
	}
	author.must("ainfra.guide", map[string]any{"topic": "create"}, &topic)
	var example struct {
		Files []struct{ Path, Content string } `json:"files"`
	}
	for _, reference := range topic.Topic.References {
		resource, err := author.session.ReadResource(ctx, &mcp.ReadResourceParams{URI: reference.URI})
		if err != nil {
			t.Fatalf("%s: %v", reference.URI, err)
		}
		if strings.HasPrefix(reference.URI, "ainfra://examples/") {
			if err := json.Unmarshal([]byte(resource.Contents[0].Text), &example); err != nil {
				t.Fatal(err)
			}
		}
	}
	changes := []map[string]any{}
	for _, file := range example.Files {
		content := file.Content
		if strings.HasSuffix(file.Path, "/backend.hcl") {
			content = "path = " + string(mustJSON(t, statePath)) + "\n"
		}
		changes = append(changes, map[string]any{"path": file.Path, "content": content, "expectedDigest": "absent"})
	}
	var plan authoringIdentity
	author.must("ainfra.authoring.plan", map[string]any{"changes": changes}, &plan)
	unapproved := map[string]any{"changes": changes, "planId": plan.PlanID, "caller": "agent-1", "approval": "the user approved"}
	if author.call("ainfra.authoring.write", unapproved, nil) {
		t.Fatal("conversational approval accepted")
	}
	if _, err := os.Stat(filepath.Join(workspace, "templates")); !os.IsNotExist(err) {
		t.Fatalf("refused write changed the workspace: %v", err)
	}
	approval := approver.approve(workspace, "authoring-write", "authoring-write", plan.PlanID, plan.PlanDigest)
	author.must("ainfra.authoring.write", with(approval, "changes", changes), nil)

	const mainFile = "templates/minimal-template/tofu/main.tf"
	revise := func(from, to string) {
		var file struct{ Content, Digest string }
		author.must("ainfra.authoring.read", map[string]any{"path": mainFile}, &file)
		revision := []map[string]any{{"path": mainFile, "expectedDigest": file.Digest,
			"content": strings.Replace(file.Content, from, to, 1)}}
		var identity authoringIdentity
		author.must("ainfra.authoring.plan", map[string]any{"changes": revision}, &identity)
		author.must("ainfra.authoring.write", with(approver.approve(workspace, "authoring-write",
			"authoring-write", identity.PlanID, identity.PlanDigest), "changes", revision), nil)
	}
	selection := map[string]any{"template": "minimal-template", "deployment": "minimal-deployment"}
	revise("var.environment_name", "var.missing_name")
	var validation struct {
		Complete bool
		Checks   []struct{ Check, Status, Message string }
	}
	if author.call("ainfra.authoring.validate", selection, &validation) || validation.Complete {
		t.Fatal("invalid native module passed validation")
	}
	for _, check := range validation.Checks {
		if strings.Contains(check.Message, home) || strings.Contains(check.Message, workspace) {
			t.Fatalf("diagnostic exposes a host path: %+v", check)
		}
	}
	revise("var.missing_name", "var.environment_name")
	author.must("ainfra.authoring.validate", selection, &validation)
	if !validation.Complete || len(validation.Checks) != 7 {
		t.Fatalf("validation: %+v", validation)
	}
	entries, err := os.ReadDir(filepath.Join(workspace, "templates/minimal-template/tofu"))
	if err != nil || len(entries) != 3 {
		t.Fatalf("validation wrote to the workspace: %v, %v", entries, err)
	}
	if err := author.session.Close(); err != nil {
		t.Fatal(err)
	}

	deployment := filepath.Join(workspace, "deployments", "minimal-deployment")
	operator := connectMCP(t, ctx, home, os.Getenv("PATH"), "--project", deployment,
		"--capability", "planning", "--capability", "deployment", "--capability", "destruction",
		"--authorization-trust", approver.trustPath)
	var lock authoringIdentity
	operator.must("ainfra.template.plan", map[string]any{"operation": "lock"}, &lock)
	operator.must("ainfra.template.write", with(approver.approve(deployment, "template-lock", "template-lock",
		lock.PlanID, lock.PlanDigest), "operation", "lock"), nil)
	var saved authoringIdentity
	operator.must("ainfra.plan.create", map[string]any{"intent": "apply"}, &saved)
	operator.must("ainfra.apply.execute", approver.approve(deployment, "apply", "apply", saved.RunID, saved.PlanDigest), nil)
	if resources := stateResources(t, statePath); resources != 1 {
		t.Fatalf("resources after apply = %d", resources)
	}
	operator.must("ainfra.status", map[string]any{}, nil)
	operator.must("ainfra.plan.create", map[string]any{"intent": "destroy"}, &saved)
	if operator.call("ainfra.destroy.execute", approver.approve(deployment, "apply", "apply", saved.RunID, saved.PlanDigest), nil) {
		t.Fatal("apply approval authorized destruction")
	}
	operator.must("ainfra.destroy.execute", approver.approve(deployment, "destroy", "destroy", saved.RunID, saved.PlanDigest), nil)
	if resources := stateResources(t, statePath); resources != 0 {
		t.Fatalf("resources after destroy = %d", resources)
	}
	if operator.call("ainfra.plan.create", map[string]any{"intent": "destroy"}, nil) {
		t.Fatal("empty destroy plan was accepted")
	}
}

func TestMCPAuthoringReportsMissingToolAsSkippedAndHidesDeploymentTools(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	home, workspace := authoringWorkspace(t)
	if err := os.CopyFS(filepath.Join(workspace, "templates"), os.DirFS("../../internal/guide/example/templates")); err != nil {
		t.Fatal(err)
	}
	client := connectMCP(t, ctx, home, t.TempDir(), "--authoring-workspace", workspace, "--capability", "authoring")
	tools, err := client.session.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 8 {
		t.Fatalf("authoring registry=%+v err=%v", tools, err)
	}
	for _, tool := range tools.Tools {
		if tool.Annotations.ReadOnlyHint == (tool.Name == "ainfra.authoring.write") {
			t.Fatalf("incorrect side-effect classification: %s", tool.Name)
		}
	}
	var validation struct {
		Complete bool
		Checks   []struct{ Check, Status string }
	}
	if client.call("ainfra.authoring.validate", map[string]any{"template": "minimal-template"}, &validation) || validation.Complete {
		t.Fatal("skipped native checks were treated as a pass")
	}
	if len(validation.Checks) != 5 || validation.Checks[0].Status != "pass" || validation.Checks[1].Status != "skipped" {
		t.Fatalf("checks: %+v", validation.Checks)
	}
	if client.call("ainfra.guide", map[string]any{"topic": "../create"}, nil) {
		t.Fatal("unknown guide topic accepted")
	}
}

func TestMCPAuthoringRejectsConflictingStartupPolicy(t *testing.T) {
	t.Parallel()
	home, workspace := authoringWorkspace(t)
	for _, arguments := range [][]string{
		{"--capability", "authoring"},
		{"--authoring-workspace", workspace},
		{"--authoring-workspace", workspace, "--capability", "planning"},
		{"--authoring-workspace", workspace, "--capability", "authoring", "--capability", "planning"},
		{"--authoring-workspace", workspace, "--capability", "authoring", "--project", workspace},
	} {
		process := exec.Command(binary, append([]string{"mcp", "serve", "--stdio"}, arguments...)...)
		process.Dir = home
		process.Env = []string{"HOME=" + home}
		output, err := process.Output()
		if err == nil || len(output) != 0 {
			t.Errorf("%v: output=%q err=%v", arguments, output, err)
		}
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	contents, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return contents
}

func stateResources(t *testing.T, path string) int {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var state struct{ Resources []any }
	if err := json.Unmarshal(contents, &state); err != nil {
		t.Fatal(err)
	}
	return len(state.Resources)
}

func TestMCPAuthoringReturnsMissingProviderLock(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	home, workspace := authoringWorkspace(t)
	if err := os.CopyFS(filepath.Join(workspace, "templates"), os.DirFS("../../internal/guide/example/templates")); err != nil {
		t.Fatal(err)
	}
	tools := t.TempDir()
	fake := "#!/bin/sh\nif [ -n \"$HCLOUD_TOKEN\" ]; then exit 9; fi\n" +
		"if [ \"$1\" = init ]; then printf '%s\\n' '# selections' > .terraform.lock.hcl; fi\n"
	if err := os.WriteFile(filepath.Join(tools, "tofu"), []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(filepath.Join(tools, "tofu")) })
	client := connectMCP(t, ctx, home, tools, "--authoring-workspace", workspace, "--capability", "authoring")
	var validation struct{ GeneratedLockFile string }
	if client.call("ainfra.authoring.validate", map[string]any{"template": "minimal-template"}, &validation) {
		t.Fatal("unlocked provider selections passed")
	}
	if validation.GeneratedLockFile != "# selections\n" {
		t.Fatalf("validation: %+v", validation)
	}
}

func TestMCPAuthoringChecksAnsibleSyntax(t *testing.T) {
	t.Parallel()
	for _, tool := range []string{"tofu", "ansible-playbook"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is required for the Ansible validation test")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	home, workspace := authoringWorkspace(t)
	target := filepath.Join(workspace, "templates", "template-example")
	if err := os.MkdirAll(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(target, os.DirFS("../../docs/specs/ainfra/v1/examples/template-example")); err != nil {
		t.Fatal(err)
	}
	client := connectMCP(t, ctx, home, os.Getenv("PATH"), "--authoring-workspace", workspace, "--capability", "authoring")
	validate := func() (bool, map[string]string) {
		var validation struct {
			Checks []struct{ Check, Status, Message string }
		}
		ok := client.call("ainfra.authoring.validate", map[string]any{"template": "template-example"}, &validation)
		status := map[string]string{}
		for _, check := range validation.Checks {
			status[check.Check] = check.Status
		}
		return ok, status
	}
	if ok, status := validate(); !ok || status["ansible.syntax"] != "pass" || status["ansible.convergence"] != "skipped" {
		t.Fatalf("ok=%v status=%v", ok, status)
	}
	if err := os.WriteFile(filepath.Join(target, "ansible", "site.yml"), []byte("- hosts: all\n  unknown_key: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, status := validate(); ok || status["ansible.syntax"] != "fail" {
		t.Fatalf("ok=%v status=%v", ok, status)
	}
}
