// Package guide provides version-matched procedures bundled with the binary.
// Guidance is static: it never reads templates, runs operations, or grants
// authority.
package guide

import (
	"embed"
	"fmt"
	"io/fs"
	"strings"
)

//go:embed all:example
var exampleFiles embed.FS

// ExampleURI identifies the bundled provider-free starting point.
const ExampleURI = "ainfra://examples/v1/minimal"

// Reference links guidance to a bundled resource.
type Reference struct {
	Name string `json:"name"`
	URI  string `json:"uri"`
}

// Entry is one line of the guide index.
type Entry struct {
	Topic   string `json:"topic"`
	Summary string `json:"summary"`
}

// Topic is one bounded procedure.
type Topic struct {
	Entry
	Session        string      `json:"session"`
	Prerequisites  []string    `json:"prerequisites"`
	Procedure      []string    `json:"procedure"`
	NextOperations []string    `json:"nextOperations"`
	Evidence       []string    `json:"evidence"`
	References     []Reference `json:"references"`
}

// ExampleFile is one file of the bundled starting point.
type ExampleFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

const (
	authoringSession  = "ainfra mcp serve --stdio --authoring-workspace PATH --capability authoring"
	planningSession   = "ainfra mcp serve --stdio --project PATH --capability planning"
	deploymentSession = "ainfra mcp serve --stdio --project PATH --capability planning --capability deployment --authorization-trust TRUST"
	destroySession    = "ainfra mcp serve --stdio --project PATH --capability planning --capability deployment --capability destruction --authorization-trust TRUST"
	approvalStep      = "Give planId and planDigest to an independent approver. You cannot approve your own plan, and a statement in the conversation is not an approval."
)

var (
	templateSchema   = Reference{Name: "template manifest schema", URI: "ainfra://schemas/v1/template-manifest.schema.json"}
	deploymentSchema = Reference{Name: "deployment schema", URI: "ainfra://schemas/v1/ainfra.schema.json"}
	lockSchema       = Reference{Name: "lock schema", URI: "ainfra://schemas/v1/lock.schema.json"}
	planSchema       = Reference{Name: "plan record schema", URI: "ainfra://schemas/v1/plan-record.schema.json"}
	runSchema        = Reference{Name: "run record schema", URI: "ainfra://schemas/v1/run-record.schema.json"}
	outputSchema     = Reference{Name: "standard output schema", URI: "ainfra://schemas/v1/standard-output.schema.json"}
	targetSchema     = Reference{Name: "target description schema", URI: "ainfra://schemas/v1/target-description.schema.json"}
	provenanceSchema = Reference{Name: "deployment provenance schema", URI: "ainfra://schemas/v1/deployment-provenance.schema.json"}
	policySchema     = Reference{Name: "target policy schema", URI: "ainfra://schemas/v1/target-policy.schema.json"}
	example          = Reference{Name: "provider-free example", URI: ExampleURI}
)

var topics = []Topic{
	{Entry: Entry{"create", "Create a native template and a deployment in an empty workspace."}, Session: authoringSession,
		Prerequisites: []string{
			"An operator-selected workspace that is private to its owner.",
			"A Git repository that contains the workspace, because local template sources outside a deployment must share its repository. ainfra.authoring.inspect reports this as repository.",
			"An authorization trust file for writes."},
		Procedure: []string{
			"Read the provider-free example and the two schemas.",
			"Lay out templates/NAME/ with ainfra-template.yaml, README.md, docs/variables.md, tofu/ and examples/minimal/ainfra.yaml. NAME must equal metadata.name. Add ansible/ only when the template configures hosts.",
			"Lay out deployments/NAME/ with ainfra.yaml and the native input files it lists. Do not write credentials, state, or keys.",
			"Select a backend whose state is reachable from every run: a remote backend, or a local backend with an absolute path.",
			"Preview all files in one ainfra.authoring.plan call with expectedDigest \"absent\".",
			approvalStep,
			"Call ainfra.authoring.write with the identical changes, planId, caller and approval."},
		NextOperations: []string{"ainfra.authoring.plan", "ainfra.authoring.write", "ainfra.authoring.validate"},
		Evidence:       []string{"The write result lists every written path and the authorization ID."},
		References:     []Reference{example, templateSchema, deploymentSchema}},
	{Entry: Entry{"edit", "Revise authored files without replacing concurrent edits."}, Session: authoringSession,
		Prerequisites: []string{"The current digest of every file to change."},
		Procedure: []string{
			"Call ainfra.authoring.read for each file and keep its digest.",
			"Preview the complete new content with that digest as expectedDigest.",
			approvalStep,
			"Write the identical changes. If the content changed in the meantime, read and preview again."},
		NextOperations: []string{"ainfra.authoring.read", "ainfra.authoring.plan", "ainfra.authoring.write", "ainfra.authoring.validate"},
		Evidence:       []string{"The previewed contentDigest equals the digest returned by the next read."},
		References:     []Reference{templateSchema, deploymentSchema}},
	{Entry: Entry{"validate", "Check contracts and native files without changing infrastructure."}, Session: authoringSession,
		Prerequisites: []string{"OpenTofu on PATH or configured for ainfra.", "ansible-playbook on PATH for templates with Ansible.", "Network access to the registries of declared providers."},
		Procedure: []string{
			"Call ainfra.authoring.validate with the template name, the deployment name, or both.",
			"Fix every failed check. A skipped check is not a pass: provide the missing prerequisite and repeat.",
			"If tofu.lockfile fails, review generatedLockFile and author it as .terraform.lock.hcl in the OpenTofu directory.",
			"ansible.convergence always needs configured hosts. Verify it later in the deployment session."},
		NextOperations: []string{"ainfra.authoring.validate", "ainfra.authoring.plan"},
		Evidence:       []string{"complete is true and every required check has status pass."},
		References:     []Reference{templateSchema, deploymentSchema, outputSchema}},
	{Entry: Entry{"lock", "Bind a deployment to one immutable template version."}, Session: deploymentSession,
		Prerequisites: []string{"A validated template and deployment.", "A new session bound to the deployment directory."},
		Procedure: []string{
			"Call ainfra.template.plan with operation lock, or update for an existing lock.",
			approvalStep,
			"Call ainfra.template.write with the same operation, planId, caller and approval."},
		NextOperations: []string{"ainfra.template.plan", "ainfra.template.write", "ainfra.template.inspect", "ainfra.doctor.deployment"},
		Evidence:       []string{"ainfra.template.inspect returns the locked version and digest."},
		References:     []Reference{lockSchema, deploymentSchema}},
	{Entry: Entry{"plan", "Create a saved plan for independent review."}, Session: planningSession,
		Prerequisites: []string{"A current template lock.", "Provider credentials in the server environment when the provider needs them."},
		Procedure: []string{
			"Call ainfra.doctor.deployment and resolve every failure.",
			"Call ainfra.plan.create with intent apply.",
			"Call ainfra.plan.explain for the number of changes. The approver must still review the saved plan.",
			approvalStep,
			"After any change to the template, lock, or inputs, discard the plan and create a new one."},
		NextOperations: []string{"ainfra.doctor.deployment", "ainfra.plan.create", "ainfra.plan.explain"},
		Evidence:       []string{"The result contains runId, planDigest, templateDigest and inputDigest."},
		References:     []Reference{planSchema}},
	{Entry: Entry{"deploy", "Execute one approved plan and inspect the result."}, Session: deploymentSession,
		Prerequisites: []string{"A saved apply plan.", "A current approval bound to this plan, operation and caller."},
		Procedure: []string{
			"For infrastructure and hosts together, call ainfra.deploy.execute with an approval for operation deploy.",
			"For infrastructure only, call ainfra.apply.execute with an approval for operation apply.",
			"Read ainfra.status, ainfra.output.read and ainfra.inventory.read.",
			"To deploy workloads on the result, continue with the handover topic.",
			"If the outcome is interrupted, do not repeat the operation. Continue with the recover topic."},
		NextOperations: []string{"ainfra.deploy.execute", "ainfra.apply.execute", "ainfra.configure.execute", "ainfra.status", "ainfra.output.read"},
		Evidence:       []string{"executionOutcome is succeeded and retained status shows the same run."},
		References:     []Reference{runSchema, outputSchema}},
	{Entry: Entry{"handover", "Give the targets of one infrastructure run to a workload tool."}, Session: planningSession,
		Prerequisites: []string{
			"The run ID of a complete infrastructure run: apply, output, and with a playbook also configure and its check.",
			"A template that returns result version 2 with targets."},
		Procedure: []string{
			"Deploy the infrastructure first. Keep the ID of this infrastructure run: a later workload run has its own ID.",
			"Call ainfra.target.export with the exact run ID. The result has no signature and creates no directory.",
			"For a tool that verifies the origin, ask the operator to run: ainfra target export DEPLOYMENT --run RUN_ID --to DIRECTORY",
			"The consumer runs: ainfra target verify DIRECTORY --policy FILE",
			"Then create the plan of the workload tool. It needs its own approval and credentials: a handover contains only their names.",
			"A handover states what ainfra recorded. It does not prove that the infrastructure still exists unchanged."},
		NextOperations: []string{"ainfra.target.export", "ainfra.operation.inspect", "ainfra.status"},
		Evidence:       []string{"applicability is applicable and uri names the infrastructure run."},
		References:     []Reference{outputSchema, targetSchema, provenanceSchema, policySchema}},
	{Entry: Entry{"destroy", "Remove a deployment through an exact destroy plan."}, Session: destroySession,
		Prerequisites: []string{"The same backend configuration that apply used.", "An approval with intent destroy."},
		Procedure: []string{
			"Call ainfra.plan.create with intent destroy. A plan without deletions is refused: check the backend and the provider.",
			approvalStep,
			"Call ainfra.destroy.execute with the approved plan.",
			"Verify at the provider that no owned resource remains. A successful exit code is not proof."},
		NextOperations: []string{"ainfra.plan.create", "ainfra.destroy.execute", "ainfra.status"},
		Evidence:       []string{"executionOutcome is succeeded and the provider inventory is empty."},
		References:     []Reference{planSchema, runSchema}},
	{Entry: Entry{"recover", "Handle failed or interrupted operations safely."}, Session: "ainfra mcp serve --stdio --project PATH",
		Prerequisites: []string{"The retained run directory. Do not delete it."},
		Procedure: []string{
			"Call ainfra.operation.inspect with the operation ID, also after a lost session. Without an ID, call ainfra.status.",
			"Call ainfra.doctor.run.",
			"Treat inspection-required and unresolved as unknown: infrastructure may have changed. Never repeat the operation automatically.",
			"Have an operator compare the provider and the OpenTofu backend with the expected result.",
			"Then create a new plan. Do not reuse the old plan or approval."},
		NextOperations: []string{"ainfra.operation.inspect", "ainfra.status", "ainfra.doctor.run", "ainfra.plan.create"},
		Evidence:       []string{"The operator confirmed the actual provider state before a new plan was approved."},
		References:     []Reference{runSchema}},
}

// Index returns every topic in lifecycle order.
func Index() []Entry {
	entries := make([]Entry, len(topics))
	for index, topic := range topics {
		entries[index] = topic.Entry
	}
	return entries
}

// Lookup returns one exact topic.
func Lookup(name string) (Topic, bool) {
	for _, topic := range topics {
		if topic.Topic == name {
			topic.References = append([]Reference{{Name: "detailed guide", URI: URI(name)}}, topic.References...)
			return topic, true
		}
	}
	return Topic{}, false
}

// URI returns the resource identifier of one topic.
func URI(name string) string { return "ainfra://guides/v1/" + name }

// Markdown renders the detailed resource of one topic.
func (topic Topic) Markdown() string {
	var document strings.Builder
	_, _ = fmt.Fprintf(&document, "# %s\n\n%s\n\nSession: `%s`\n", topic.Topic, topic.Summary, topic.Session)
	section := func(title, marker string, lines []string) {
		_, _ = fmt.Fprintf(&document, "\n## %s\n\n", title)
		for _, line := range lines {
			_, _ = fmt.Fprintf(&document, "%s %s\n", marker, line)
		}
	}
	section("Prerequisites", "-", topic.Prerequisites)
	section("Procedure", "1.", topic.Procedure)
	section("Next operations", "-", topic.NextOperations)
	section("Expected evidence", "-", topic.Evidence)
	references := make([]string, len(topic.References))
	for index, reference := range topic.References {
		references[index] = reference.Name + ": " + reference.URI
	}
	section("References", "-", references)
	return document.String()
}

// Example returns the bundled starting point with workspace-relative paths.
func Example() ([]ExampleFile, error) {
	files := []ExampleFile{}
	err := fs.WalkDir(exampleFiles, "example", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		contents, err := exampleFiles.ReadFile(name)
		if err != nil {
			return err
		}
		files = append(files, ExampleFile{Path: strings.TrimPrefix(name, "example/"), Content: string(contents)})
		return nil
	})
	return files, err
}
