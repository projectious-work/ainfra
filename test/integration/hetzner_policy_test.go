package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/projectious-work/ainfra/test/mcptest"
)

const (
	policyAllow = `{"schemaVersion":1,"decision":"allow","violations":[]}`
	policyDeny  = `{"schemaVersion":1,"decision":"deny","violations":[{"rule":"freeze","message":"no changes today"},{"rule":"limit","message":"too many servers"}]}`
)

// policyCheck is a program that records its input and answers from a file.
type policyCheck struct {
	d         *deployment
	directory string
}

func (d *deployment) home() string { return strings.TrimPrefix(d.environment[0], "HOME=") }

func (d *deployment) appendConfiguration(t *testing.T, text string) {
	t.Helper()
	path := filepath.Join(d.home(), "config", "ainfra", "config.yaml")
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, string(contents)+text)
}

func (d *deployment) policyCheck(t *testing.T, gates string) policyCheck {
	t.Helper()
	check := policyCheck{d: d, directory: filepath.Join(d.home(), "policy")}
	if err := os.Mkdir(check.directory, 0o700); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(check.directory, "check")
	write(t, program, "#!/bin/sh\ncat > "+check.directory+"/input.json\ncat "+check.directory+"/decision.json\n")
	if err := os.Chmod(program, 0o700); err != nil {
		t.Fatal(err)
	}
	check.answer(t, policyAllow)
	d.appendConfiguration(t, "policyChecks:\n  rules:\n    executable: "+program+"\n    gates: "+gates+"\n")
	return check
}

func (check policyCheck) answer(t *testing.T, decision string) {
	t.Helper()
	write(t, filepath.Join(check.directory, "decision.json"), decision)
}

type policyInput struct {
	Gate, Intent, RunID string
	Template            struct{ Name, Source string }
	Plan                struct {
		Summary   map[string]int
		Resources []struct {
			Mode, Type, Provider, Action string
			Count                        int
		}
	}
	CredentialSlots []string
}

func (check policyCheck) input(t *testing.T) policyInput {
	t.Helper()
	contents, err := os.ReadFile(filepath.Join(check.directory, "input.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{check.d.publicKey, providerToken, "k3s-admin", "198.51.100", check.d.root} {
		if strings.Contains(string(contents), value) {
			t.Errorf("the input contains the value %q", value)
		}
	}
	valid(t, "policy-input.schema.json", string(contents))
	var input policyInput
	if err := json.Unmarshal(contents, &input); err != nil {
		t.Fatal(err)
	}
	return input
}

// valid checks documents against a published schema.
func valid(t *testing.T, schema string, documents ...string) {
	t.Helper()
	program, err := filepath.Abs("../../.venv/bin/check-jsonschema")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(program); err != nil {
		t.Log("check-jsonschema is not installed; skipping the schemas")
		return
	}
	arguments := []string{"--schemafile", "../../docs/specs/policy-checks/v1/schemas/" + schema}
	for index, document := range documents {
		path := filepath.Join(t.TempDir(), fmt.Sprintf("%d.json", index))
		write(t, path, document)
		arguments = append(arguments, path)
	}
	if output, err := exec.Command(program, arguments...).CombinedOutput(); err != nil {
		t.Errorf("%s: %v\n%s", schema, err, output)
	}
}

// refused requires an exit code and exactly the given diagnostic codes.
func (d *deployment) refused(t *testing.T, exit int, codes string, arguments ...string) {
	t.Helper()
	output, err := d.run(append(arguments, "--format", "json")...)
	var status *exec.ExitError
	if !errors.As(err, &status) || status.ExitCode() != exit {
		t.Fatalf("%v: want exit code %d, got %v", arguments, exit, err)
	}
	var envelope struct{ Diagnostics []struct{ Code string } }
	if err := json.Unmarshal([]byte(output), &envelope); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	var got []string
	for _, diagnostic := range envelope.Diagnostics {
		got = append(got, strings.TrimPrefix(diagnostic.Code, "AINFRA-"))
	}
	if strings.Join(got, " ") != codes {
		t.Fatalf("%v: want %s, got:\n%s", arguments, codes, output)
	}
}

func (d *deployment) runs(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(d.home(), ".local", "state", "ainfra", "runs"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return len(entries)
}

func TestPolicyChecksDecideAtEveryGate(t *testing.T) {
	t.Parallel()
	d := deployHetzner(t)
	check := d.policyCheck(t, "[plan, apply, destroy]")

	check.answer(t, policyDeny)
	d.refused(t, 4, "E8211 E8211", "plan")
	if d.runs(t) != 0 {
		t.Error("a denied plan left a run")
	}
	check.answer(t, policyAllow)
	run := d.plan(t)
	planned := check.input(t)
	servers := 0
	total := 0
	for _, change := range planned.Plan.Resources {
		total += change.Count
		if change.Type == "hcloud_server" && change.Action == "create" && change.Mode == "managed" &&
			strings.HasSuffix(change.Provider, "/hetznercloud/hcloud") {
			servers += change.Count
		}
	}
	sum := 0
	for _, count := range planned.Plan.Summary {
		sum += count
	}
	if planned.Gate != "plan" || planned.Intent != "apply" || planned.RunID != run || servers != 3 || total != sum ||
		planned.Template.Name != "hetzner-kubernetes-baseline" || planned.Template.Source != "local:" ||
		strings.Join(planned.CredentialSlots, " ") != "hcloud-api" {
		t.Errorf("input of the gate plan: %+v", planned)
	}

	// Without a token, a credential failure would hide a gate that runs late.
	check.answer(t, policyDeny)
	environment := d.environment
	d.environment = nil
	for _, entry := range environment {
		if !strings.HasPrefix(entry, "OPERATOR_TOKEN=") {
			d.environment = append(d.environment, entry)
		}
	}
	d.refused(t, 4, "E8211 E8211", "apply", "--plan", run)
	d.environment = environment
	d.requireResources(t, map[string]int{})
	check.answer(t, "")
	d.refused(t, 1, "E8212", "apply", "--plan", run)
	check.answer(t, policyAllow)
	d.ainfra(t, "apply", "--plan", run)
	applied := check.input(t)
	if applied.Gate != "apply" || len(applied.Plan.Resources) != len(planned.Plan.Resources) {
		t.Errorf("input of the gate apply: %+v", applied)
	}
	lines := strings.Split(strings.TrimSpace(d.artifact(t, run, "policy.jsonl")), "\n")
	if len(lines) != 4 {
		t.Errorf("the run has %d evidence lines, want 4", len(lines))
	}
	valid(t, "policy-evidence.schema.json", lines...)

	check.answer(t, policyDeny)
	before := d.runs(t)
	d.refused(t, 4, "E8211 E8211", "plan", "--destroy")
	if d.runs(t) != before {
		t.Error("a denied destroy plan left a run")
	}
	check.answer(t, policyAllow)
	teardown := d.plan(t, "--destroy")
	check.answer(t, policyDeny)
	d.refused(t, 4, "E8211 E8211", "destroy", "--plan", teardown)
	check.answer(t, policyAllow)
	d.ainfra(t, "destroy", "--plan", teardown)
	if input := check.input(t); input.Gate != "destroy" || input.Intent != "destroy" {
		t.Errorf("input of the gate destroy: %+v", input)
	}
	d.requireResources(t, map[string]int{})
}

func TestPolicyChecksKeepTheApprovalOverMCP(t *testing.T) {
	t.Parallel()
	d := deployHetzner(t)
	check := d.policyCheck(t, "[plan, apply]")
	approver := mcptest.NewApprover(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*commandTimeout)
	defer cancel()
	operator := d.serve(t, ctx, d.environment, "--project", d.root, "--capability", "planning",
		"--capability", "deployment", "--authorization-trust", approver.TrustPath)
	check.answer(t, policyDeny)
	operator.Refuse("ainfra.plan.create", map[string]any{"intent": "apply"}, "AINFRA-E8211")
	check.answer(t, policyAllow)
	var saved mcptest.Identity
	operator.Must("ainfra.plan.create", map[string]any{"intent": "apply"}, &saved)
	approval := approver.Approve(d.root, "apply", saved.RunID, saved.PlanDigest)
	check.answer(t, policyDeny)
	operator.Refuse("ainfra.apply.execute", approval, "AINFRA-E8211")
	d.requireResources(t, map[string]int{})
	check.answer(t, policyAllow)
	operator.Must("ainfra.apply.execute", approval, nil)
	d.requireResources(t, map[string]int{"firewalls": 1, "networks": 1, "placement_groups": 1, "servers": 3, "ssh_keys": 1})
}

func TestProjectCannotChangePolicyChecks(t *testing.T) {
	t.Parallel()
	d := deployHetzner(t)
	d.policyCheck(t, "[plan]")
	project := filepath.Join(d.root, "ainfra.config.yaml")
	write(t, project, "apiVersion: ainfra.projectious.work/v1\nkind: CLIConfig\npolicyChecks:\n  rules:\n    executable: /bin/true\n    gates: [plan]\n")
	d.refused(t, 4, "E8214", "plan")
	if err := os.Remove(project); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(d.home(), "other.yaml")
	write(t, other, "apiVersion: ainfra.projectious.work/v1\nkind: CLIConfig\npolicyChecks:\n  rules:\n    executable: /bin/true\n    gates: [plan]\n")
	d.refused(t, 2, "E8213", "plan", "--config", other)
	d.refused(t, 2, "E8213", "doctor", "environment", "--config", other)
}

// TestPolicyExamplesWithOPA runs the published policies with the documented
// command. It needs Open Policy Agent 1.0 or later in PATH.
func TestPolicyExamplesWithOPA(t *testing.T) {
	t.Parallel()
	opa, err := exec.LookPath("opa")
	if err != nil {
		t.Skip("Open Policy Agent is not installed")
	}
	if opa, err = filepath.EvalSymlinks(opa); err != nil {
		t.Fatal(err)
	}
	d := deployHetzner(t)
	configuration := "policyChecks:\n"
	for _, name := range []string{"limits", "providers"} {
		contents, err := os.ReadFile("../../docs/specs/policy-checks/v1/examples/policies/" + name + ".rego")
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(d.home(), name+".rego")
		write(t, path, string(contents))
		configuration += "  " + name + ":\n    executable: " + opa + "\n    arguments: [eval, --stdin-input, --format=raw, --data, " +
			path + ", data.ainfra.decision]\n    files: [" + path + "]\n    gates: [plan, apply, destroy]\n"
	}
	d.appendConfiguration(t, configuration)
	// The template is local, so only the rule about its source is violated.
	d.refused(t, 4, "E8211", "plan")
	path := filepath.Join(d.home(), "providers.rego")
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, strings.Replace(string(contents), "git::https://github.com/example/", "local:", 1))
	d.planAndApply(t)
	write(t, path, string(contents))
	d.planAndDestroy(t)
	d.requireResources(t, map[string]int{})
}
