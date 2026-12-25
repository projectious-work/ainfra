package credentials_test

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/projectious-work/ainfra/internal/reconcile"
	"github.com/projectious-work/ainfra/test/mcptest"
)

// These tests run the acceptance journeys of the draft evidence-export@v1
// with the stand-ins of this package.

const (
	evidenceSpec  = "../../docs/specs/evidence-export/v1"
	evidenceSetup = "evidenceExport:\n  signingProfile: main\n"
)

type evidenceTool struct{ Name, Version, ExecutableDigest string }

type evidenceRun struct {
	ID, Intent, Outcome string
	Template            struct{ Source string }
	Plan                struct {
		Unchanged bool
		Changes   map[string]int
	}
	Approvals []map[string]string
	Stages    []struct {
		Operation, State, StartedAt, FinishedAt string
		ExitCode                                *int
		Ainfra, Engine                          *evidenceTool
	}
	Evidence struct {
		Files  int
		Digest string
	}
}

type evidence struct {
	Subject []struct {
		Name   string
		Digest struct{ SHA256 string }
	}
	Predicate struct {
		Deployment, Selection string
		Runs                  []evidenceRun
		UnreadableRuns        []struct{ ID, Reason string }
	}
}

// exported runs one export and returns its statement and exact text.
func (f *fixture) exported(name string, arguments ...string) (evidence, string) {
	f.t.Helper()
	to := f.path(name)
	f.ok(append([]string{"evidence", "export", "--to", to}, arguments...)...)
	contents := f.read(filepath.Join(to, "evidence.json"))
	var statement evidence
	if err := json.Unmarshal([]byte(contents), &statement); err != nil {
		f.t.Fatal(err)
	}
	f.evidenceSchemas(to)
	return statement, contents
}

func (f *fixture) evidenceSchemas(directory string) {
	f.t.Helper()
	program, err := filepath.Abs("../../.venv/bin/check-jsonschema")
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := os.Stat(program); err != nil {
		f.t.Log("check-jsonschema is not installed; skipping the schemas")
		return
	}
	for name, schema := range map[string]string{"evidence.json": "operational-evidence",
		"evidence.dsse.json": "provenance-envelope"} {
		path := filepath.Join(directory, name)
		if _, err := os.Stat(path); os.IsNotExist(err) {
			continue
		}
		if output, err := exec.Command(program, "--schemafile",
			evidenceSpec+"/schemas/"+schema+".schema.json", path).CombinedOutput(); err != nil {
			f.t.Errorf("%s: %v\n%s", name, err, output)
		}
	}
}

// treeSnapshot describes every file below the roots with its mode and content.
func (f *fixture) treeSnapshot(roots ...string) string {
	f.t.Helper()
	var all strings.Builder
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			information, err := entry.Info()
			if err != nil {
				return err
			}
			content := ""
			if information.Mode().IsRegular() {
				content = digest(f.read(path))
			}
			_, _ = fmt.Fprintf(&all, "%s %s %s\n", path, information.Mode(), content)
			return nil
		})
		if err != nil {
			f.t.Fatal(err)
		}
	}
	return all.String()
}

func (run evidenceRun) summary() string {
	parts := []string{run.Intent, run.Outcome}
	for _, stage := range run.Stages {
		parts = append(parts, stage.Operation+"="+stage.State)
	}
	return strings.Join(parts, " ")
}

func find(t *testing.T, statement evidence, id string) evidenceRun {
	t.Helper()
	index := slices.IndexFunc(statement.Predicate.Runs, func(run evidenceRun) bool { return run.ID == id })
	if index < 0 {
		t.Fatalf("the run %s is missing", id)
	}
	return statement.Predicate.Runs[index]
}

func TestEvidenceCoversRunsInEveryState(t *testing.T) {
	t.Parallel()
	f := startHandover(t)
	want := map[string]string{}
	planned := f.plan()
	want[planned] = "apply planned"

	f.hook("apply", "exit 7")
	failed := f.plan()
	if f.run("apply", "--plan", failed).OK {
		t.Fatal("apply succeeded")
	}
	want[failed] = "apply failed apply=failed"
	f.hook("apply", "kill -9 $$")
	interrupted := f.plan()
	if f.run("apply", "--plan", interrupted).OK {
		t.Fatal("apply succeeded")
	}
	want[interrupted] = "apply unknown apply=inspection-required"
	f.hook("apply", "")
	deployed := f.deployed()
	f.ok("output", "--run", deployed)
	want[deployed] = "apply succeeded apply=succeeded output=succeeded inventory=succeeded " +
		"configure=succeeded configure-check=succeeded output=succeeded"
	destroyed := f.plan("--destroy")
	f.ok("destroy", "--plan", destroyed)
	want[destroyed] = "destroy succeeded destroy=succeeded"

	f.forget()
	before := f.treeSnapshot(f.runs(), f.project)
	statement, text := f.exported("evidence")
	if f.treeSnapshot(f.runs(), f.project) != before || f.children("") != "" {
		t.Errorf("the export changed something or started %q", f.children(""))
	}
	if len(statement.Predicate.Runs) != len(want) || len(statement.Predicate.UnreadableRuns) != 0 ||
		statement.Predicate.Selection != "all" || len(statement.Subject) != len(want) {
		t.Fatalf("statement: %s", text)
	}
	for index, run := range statement.Predicate.Runs {
		if run.summary() != want[run.ID] {
			t.Errorf("run %s: %q, want %q", run.ID, run.summary(), want[run.ID])
		}
		if !run.Plan.Unchanged || len(run.Approvals) != 0 || run.Template.Source != "local" {
			t.Errorf("run: %+v", run)
		}
		// An independent program calculates the same digest of the evidence.
		manifest, err := exec.Command("sh", "-c", `cd "$1" && find . -type f -not -path './workspace/*' -not -path './handover/*' `+
			`-not -path '*/.*' | sed 's|^\./||' | LC_ALL=C sort | xargs -d '\n' sha256sum`, "sh", f.evidence(run.ID, "")).Output()
		if err != nil {
			t.Fatal(err)
		}
		subject := statement.Subject[index]
		if digest(string(manifest)) != run.Evidence.Digest || "sha256:"+subject.Digest.SHA256 != run.Evidence.Digest ||
			subject.Name != "runs/"+run.ID+"/evidence.sha256" || strings.Count(string(manifest), "\n") != run.Evidence.Files {
			t.Errorf("evidence of %s: %+v %+v", run.ID, run.Evidence, subject)
		}
	}
	stage := find(t, statement, failed).Stages[0]
	if stage.ExitCode == nil || *stage.ExitCode != 7 || stage.StartedAt == "" || stage.FinishedAt == "" ||
		stage.Engine == nil || stage.Engine.Name != "opentofu" || stage.Ainfra == nil {
		t.Errorf("failed stage: %+v", stage)
	}
	for _, private := range []string{f.home, f.project, "10.0.0.2", "localhost", "cluster", "admin",
		"plan.tfplan", "HOME=", "template-example"} {
		if strings.Contains(text, private) {
			t.Errorf("the export contains %q", private)
		}
	}
	information, err := os.Stat(f.path("evidence"))
	if err != nil || information.Mode().Perm() != 0o700 {
		t.Errorf("directory: %v %v", information, err)
	}
	if information, err = os.Stat(f.path("evidence/evidence.json")); err != nil || information.Mode().Perm() != 0o600 {
		t.Errorf("file: %v %v", information, err)
	}

	// The current state of the deployment does not matter.
	for _, name := range []string{"ainfra.lock", "template-example/ainfra-template.yaml"} {
		if err := os.Remove(filepath.Join(f.project, name)); err != nil {
			t.Fatal(err)
		}
	}
	again, _ := f.exported("again")
	if fmt.Sprint(again.Subject) != fmt.Sprint(statement.Subject) {
		t.Error("the subjects changed")
	}
	selected, _ := f.exported("selected", "--run", deployed, "--run", failed)
	if len(selected.Predicate.Runs) != 2 || selected.Predicate.Selection != "selected" ||
		find(t, selected, failed).Outcome != "failed" || find(t, selected, deployed).Outcome != "succeeded" {
		t.Errorf("selected: %+v", selected.Predicate)
	}
	to := f.path("refused")
	f.refused("E7101", 1, "evidence", "export", "--to", to, "--run", failed, "--run", failed)
	f.refused("E7101", 1, "evidence", "export", "--to", to, "--run", "latest")
	f.refused("E7101", 1, "evidence", "export", "--to", to, "--run", strings.Replace(failed, "2", "1", 1))
	f.refused("E0001", 2, "evidence", "export", "--to", to, "--run", "")
	f.refused("E0001", 2, "evidence", "export")
	f.refused("E7104", 2, "evidence", "export", f.path("no-deployment"), "--to", to)
	f.requireMissing(to)

	human, err := f.command("evidence", "export", "--to", f.path("text")).Output()
	if err != nil || !strings.Contains(string(human), "fewer than a complete deployment") {
		t.Errorf("text: %v %s", err, human)
	}
}

func TestEvidenceListsUnreadableRuns(t *testing.T) {
	t.Parallel()
	f := startHandover(t)
	f.refused("E7101", 1, "evidence", "export", "--to", f.path("none"))
	f.requireMissing(f.path("none"))

	good := f.deployed()
	want := map[string]string{}
	refuse := func(id string) {
		t.Helper()
		f.refused("E7101", 1, "evidence", "export", "--to", f.path("refused"), "--run", id)
		f.requireMissing(f.path("refused"))
	}
	bare := f.plan()
	if err := os.Remove(f.evidence(bare, "plan-record.json")); err != nil {
		t.Fatal(err)
	}
	want[bare] = "incomplete-plan"
	running := f.plan()
	if err := os.Remove(f.evidence(running, "run.json")); err != nil {
		t.Fatal(err)
	}
	want[running] = "incomplete-plan"
	record := f.plan()
	f.write(f.evidence(record, "run.json"), "{}", 0o600)
	want[record] = "invalid-record"
	events := f.plan()
	f.write(f.evidence(events, "events.jsonl"), "damaged\n", 0o600)
	want[events] = "invalid-events"
	linked := f.plan()
	if err := os.Symlink("/etc/hostname", f.evidence(linked, "link")); err != nil {
		t.Fatal(err)
	}
	want[linked] = "invalid-evidence"
	other := f.plan()
	f.write(f.evidence(other, "plan-record.json"), strings.Replace(f.read(f.evidence(other, "plan-record.json")),
		`"name": "fixture"`, `"future": true, "name": "another"`, 1), 0o600)
	refuse(other)
	changed := f.plan()
	f.write(f.evidence(changed, "plan.tfplan"), "changed", 0o600)
	if err := os.Remove(f.evidence(good, "tools.jsonl")); err != nil {
		t.Fatal(err)
	}

	statement, text := f.exported("evidence")
	if strings.Contains(text, other) || len(statement.Predicate.Runs) != 2 ||
		len(statement.Predicate.UnreadableRuns) != len(want) {
		t.Errorf("statement: %s", text)
	}
	for _, run := range statement.Predicate.UnreadableRuns {
		if want[run.ID] != run.Reason {
			t.Errorf("%s: %q, want %q", run.ID, run.Reason, want[run.ID])
		}
		refuse(run.ID)
	}
	if find(t, statement, changed).Plan.Unchanged {
		t.Error("the changed plan is not reported")
	}
	for _, stage := range find(t, statement, good).Stages {
		if stage.Ainfra != nil || stage.Engine != nil || stage.State != "succeeded" {
			t.Errorf("a stage without evidence of its tools: %+v", stage)
		}
	}
}

func TestEvidenceIsSanitized(t *testing.T) {
	t.Parallel()
	f := startHandover(t)
	run := f.plan()
	path := f.evidence(run, "plan-record.json")
	token := "ghp_" + strings.Repeat("a", 24)
	f.write(path, strings.Replace(f.read(path), `"source": "local:./template-example"`,
		`"source": "git::https://user:`+token+`@git.example.com/a/b.git?access_token=hidden"`, 1), 0o600)
	record := f.read(path)
	if !strings.Contains(record, token) {
		record = strings.Replace(record, `"source": "local:template-example"`,
			`"source": "git::https://user:`+token+`@git.example.com/a/b.git?access_token=hidden"`, 1)
	}
	record = strings.Replace(record, `"inputs": []`, `"inputs": [{"path": "inputs/`+token+`", "digest": "`+digest("x")+`"}]`, 1)
	f.write(path, record, 0o600)
	if strings.Count(record, token) != 2 {
		t.Fatalf("the record was not prepared: %s", record)
	}
	_, text := f.exported("evidence")
	if strings.Contains(text, token) || strings.Contains(text, "user") || strings.Contains(text, "hidden") ||
		!strings.Contains(text, "git.example.com/a/b.git") {
		t.Errorf("evidence: %s", text)
	}
}

func TestEvidenceNamesApprovals(t *testing.T) {
	t.Parallel()
	f := startHandover(t)
	approver := mcptest.NewApprover(t)
	client, _ := f.serve()
	if client.Call("ainfra_evidence_export", map[string]any{"runId": "20261224T200000Z-0123456789abcdef"}, nil) {
		t.Error("an unknown run was exported")
	}
	operator, ctx := f.serveTrusted(approver.TrustPath, "planning", "deployment")
	var identity mcptest.Identity
	operator.Must("ainfra.plan.create", map[string]any{"intent": "apply"}, &identity)
	arguments := approver.Approve(f.project, "deploy", identity.RunID, identity.PlanDigest)
	arguments["correlationId"] = "ticket-4711"
	operator.Must("ainfra.deploy.execute", arguments, nil)
	if !strings.Contains(f.read(f.evidence(identity.RunID, "authorization-deploy.json")), "ticket-4711") {
		t.Fatal("the correlation ID was not recorded")
	}
	manual := f.deployed()

	statement, text := f.exported("evidence")
	approvals := find(t, statement, identity.RunID).Approvals
	if len(approvals) != 1 || approvals[0]["operation"] != "deploy" || approvals[0]["caller"] != arguments["caller"] ||
		approvals[0]["issuer"] == "" || !strings.HasPrefix(approvals[0]["id"], "approval-") ||
		approvals[0]["recordedAt"] == "" || approvals[0]["expiresAt"] == "" {
		t.Errorf("approvals: %+v", approvals)
	}
	if len(find(t, statement, manual).Approvals) != 0 || strings.Contains(text, "ticket-4711") {
		t.Errorf("evidence: %s", text)
	}

	// An agent without any capability reads the same facts and writes nothing.
	before := f.treeSnapshot(f.runs(), f.project)
	var single struct{ Statement evidence }
	client.Must("ainfra_evidence_export", map[string]any{"runId": identity.RunID}, &single)
	if len(single.Statement.Predicate.Runs) != 1 ||
		fmt.Sprint(single.Statement.Predicate.Runs[0].Approvals) != fmt.Sprint(approvals) {
		t.Errorf("MCP: %+v", single)
	}
	release, err := (reconcile.FileLocker{}).Lock(f.project, "ainfra.yaml")
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Session.CallTool(ctx, &mcp.CallToolParams{Name: "ainfra_evidence_export",
		Arguments: map[string]any{"runId": identity.RunID}})
	if err != nil {
		t.Fatal(err)
	}
	if refused, err := json.Marshal(response.StructuredContent); err != nil || !response.IsError ||
		!strings.Contains(string(refused), "AINFRA-E7105") {
		t.Errorf("a busy deployment over MCP: %v %s", err, refused)
	}
	f.refused("E7105", 1, "evidence", "export", "--to", f.path("busy"))
	f.requireMissing(f.path("busy"))
	if err := release(); err != nil {
		t.Fatal(err)
	}
	response, err = client.Session.CallTool(ctx, &mcp.CallToolParams{Name: "ainfra_evidence_export",
		Arguments: map[string]any{"runId": identity.RunID, "to": f.path("mcp")}})
	if err == nil && !response.IsError {
		t.Error("the tool accepted a destination")
	}
	if f.treeSnapshot(f.runs(), f.project) != before {
		t.Error("the tool wrote something")
	}
	f.requireMissing(f.path("mcp"))
}

func TestEvidenceDestinationsAreRefused(t *testing.T) {
	t.Parallel()
	f := startHandover(t)
	f.plan()
	existing := f.path("existing")
	if err := os.Mkdir(existing, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, to := range []string{existing, f.path("missing/evidence"), filepath.Join(f.project, "evidence"),
		filepath.Join(f.runs(), "evidence")} {
		f.refused("E7102", 2, "evidence", "export", "--to", to)
		if to != existing {
			f.requireMissing(to)
		}
	}
}

func TestSignedEvidence(t *testing.T) {
	t.Parallel()
	f := startHandover(t)
	public, key := signingKey(t)
	f.environment["OPERATOR_TOKEN"] = key
	configured := f.path("config/ainfra/config.yaml")
	f.write(configured, configuration(environmentProfile)+signingSetup, 0o600)
	f.plan()
	to := f.path("handover-key-only")
	f.exported("handover-key-only")
	f.requireMissing(filepath.Join(to, "evidence.dsse.json"))

	f.write(configured, configuration(environmentProfile)+evidenceSetup, 0o600)
	to = f.path("evidence")
	f.exported("evidence")
	f.requireNowhere(strings.Split(key, "\n")[1])
	var envelope struct {
		Payload    string
		Signatures []struct{ KeyID, Sig string }
	}
	if err := json.Unmarshal([]byte(f.read(to+"/evidence.dsse.json")), &envelope); err != nil {
		t.Fatal(err)
	}
	payload, err := base64.StdEncoding.DecodeString(envelope.Payload)
	if err != nil || string(payload) != f.read(to+"/evidence.json") || len(envelope.Signatures) != 1 {
		t.Fatalf("envelope: %v %+v", err, envelope)
	}
	signature, err := base64.StdEncoding.DecodeString(envelope.Signatures[0].Sig)
	if err != nil {
		t.Fatal(err)
	}
	f.requireOpenSSL(public, fmt.Sprintf("DSSEv1 28 application/vnd.in-toto+json %d %s", len(payload), payload), signature)
	policy := f.policy("policy.yaml", public)
	if verified := f.ok("evidence", "verify", to, "--policy", policy); !strings.Contains(verified.text, `"trust":"signed"`) {
		t.Errorf("verification: %s", verified.text)
	}
	text, err := f.command("evidence", "verify", to, "--policy", policy).Output()
	if err != nil || !strings.Contains(string(text), "does not prove that the record is complete") {
		t.Errorf("text: %v %s", err, text)
	}
	other, _ := signingKey(t)
	f.refused("E7111", 4, "evidence", "verify", to, "--policy", f.policy("other.yaml", other))

	to = f.path("refused")
	refuse := func(codes string, exit int) {
		t.Helper()
		f.refused(codes, exit, "evidence", "export", "--to", to)
		f.requireMissing(to)
	}
	large, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f.environment["OPERATOR_TOKEN"] = encodeKey(t, large)
	refuse("E7103", 4)
	delete(f.environment, "OPERATOR_TOKEN")
	refuse("E6005", 1)
	f.environment["OPERATOR_TOKEN"] = key
	_, profile := f.bao("jwt", dynamicBody+"password")
	f.write(configured, configuration(profile)+evidenceSetup, 0o600)
	refuse("E7103", 4)
	f.write(configured, f.read(filepath.Join(evidenceSpec, "fixtures/invalid/config-inline-key.yaml")), 0o600)
	if contents, err := f.command("evidence", "export", "--to", to).CombinedOutput(); err == nil ||
		!strings.Contains(string(contents), "AINFRA-E0003") {
		t.Errorf("inline key: %s", contents)
	}
	f.requireMissing(to)
	f.write(configured, configuration(environmentProfile), 0o600)
	f.write(filepath.Join(f.project, "ainfra.config.yaml"), configuration("")+evidenceSetup, 0o600)
	refuse("E6003", 4)
	rejected := f.run("doctor", "environment").Result.Effective.Rejected
	if len(rejected) != 1 || rejected[0].Key != "evidenceExport" || rejected[0].Code != "AINFRA-E2107" {
		t.Errorf("rejected project settings: %+v", rejected)
	}
}
