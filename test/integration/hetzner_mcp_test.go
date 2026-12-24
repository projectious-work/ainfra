package integration_test

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/projectious-work/ainfra/test/mcptest"
)

// TestHetznerLifecycleThroughMCP lets an MCP client author the Hetzner template
// in an empty workspace and take it to teardown with signed approvals only.
func TestHetznerLifecycleThroughMCP(t *testing.T) {
	t.Parallel()
	d := deployHetzner(t)
	approver := mcptest.NewApprover(t)
	workspace := temporary(t)
	if err := os.Mkdir(filepath.Join(workspace, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*commandTimeout)
	defer cancel()

	author := d.serve(t, ctx, authoringEnvironment(d.environment),
		"--authoring-workspace", workspace, "--capability", "authoring", "--authorization-trust", approver.TrustPath)
	changes := authoredFiles(t, d.root)
	var planned mcptest.Identity
	author.Must("ainfra.authoring.plan", map[string]any{"changes": changes}, &planned)
	write := approver.Approve(workspace, "authoring-write", planned.PlanID, planned.PlanDigest)
	write["changes"] = changes
	author.Must("ainfra.authoring.write", write, nil)
	var validation struct {
		Checks []struct{ Check, Status, Message string }
	}
	author.Call("ainfra.authoring.validate", map[string]any{"template": "hetzner-kubernetes-baseline", "deployment": "hetzner"}, &validation)
	if len(validation.Checks) != 9 {
		t.Errorf("validation reported %d checks, want 9", len(validation.Checks))
	}
	for _, check := range validation.Checks {
		// Ansible is optional for these tests, and convergence needs hosts.
		optional := strings.HasPrefix(check.Check, "ansible.") && check.Status == "skipped"
		if check.Status != "pass" && !optional {
			t.Errorf("validation: %+v", check)
		}
	}
	d.requireResources(t, map[string]int{})

	deployment := filepath.Join(workspace, "deployments", "hetzner")
	operator := d.serve(t, ctx, d.environment, "--project", deployment, "--capability", "planning",
		"--capability", "deployment", "--capability", "destruction", "--authorization-trust", approver.TrustPath)
	var lock mcptest.Identity
	operator.Must("ainfra.template.plan", map[string]any{"operation": "lock"}, &lock)
	approvedLock := approver.Approve(deployment, "template-lock", lock.PlanID, lock.PlanDigest)
	approvedLock["operation"] = "lock"
	operator.Must("ainfra.template.write", approvedLock, nil)

	var saved mcptest.Identity
	operator.Must("ainfra.plan.create", map[string]any{"intent": "apply"}, &saved)
	d.requireResources(t, map[string]int{})
	operator.Must("ainfra.apply.execute", approver.Approve(deployment, "apply", saved.RunID, saved.PlanDigest), nil)
	d.requireResources(t, map[string]int{"firewalls": 1, "networks": 1, "placement_groups": 1, "servers": 3, "ssh_keys": 1})
	operator.Must("ainfra.status", map[string]any{}, nil)

	operator.Must("ainfra.plan.create", map[string]any{"intent": "destroy"}, &saved)
	operator.Must("ainfra.destroy.execute", approver.Approve(deployment, "destroy", saved.RunID, saved.PlanDigest), nil)
	d.requireResources(t, map[string]int{})
}

// serve connects a client to a new ainfra MCP server.
func (d *deployment) serve(t *testing.T, ctx context.Context, environment []string, arguments ...string) mcptest.Client {
	t.Helper()
	server := exec.Command(ainfraBinary, append([]string{"mcp", "serve", "--stdio"}, arguments...)...)
	server.Dir, server.Env = temporary(t), environment
	return mcptest.Connect(t, ctx, server)
}

// authoringEnvironment removes the provider token, which authoring must not
// need, and adds Ansible when it is installed.
func authoringEnvironment(environment []string) []string {
	var result []string
	for _, entry := range environment {
		if strings.HasPrefix(entry, "OPERATOR_TOKEN=") {
			continue
		}
		if ansible, err := exec.LookPath("ansible-playbook"); err == nil && strings.HasPrefix(entry, "PATH=") {
			entry += string(os.PathListSeparator) + filepath.Dir(ansible)
		}
		result = append(result, entry)
	}
	return result
}

// authoredFiles turns a prepared deployment into one authoring change set.
func authoredFiles(t *testing.T, root string) []map[string]any {
	t.Helper()
	var changes []map[string]any
	err := fs.WalkDir(os.DirFS(root), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || name == "ainfra.lock" {
			return err
		}
		contents, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			return err
		}
		target := "deployments/hetzner/" + name
		if inner, ok := strings.CutPrefix(name, "template/"); ok {
			target = "templates/hetzner-kubernetes-baseline/" + inner
		}
		changes = append(changes, map[string]any{"path": target, "expectedDigest": "absent",
			"content": strings.Replace(string(contents), "local:./template", "local:../../templates/hetzner-kubernetes-baseline", 1)})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return changes
}
