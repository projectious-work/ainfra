// Package output owns semantic command results and their renderers.
package output

import (
	"github.com/projectious-work/ainfra/internal/diagnostic"
	"github.com/projectious-work/ainfra/internal/migration"
)

// APIVersion is the current machine-result envelope version.
const APIVersion = "ainfra.result/v1"

// Command is a canonical machine-interface command identifier.
type Command string

const (
	// CommandHelp identifies static command help.
	CommandHelp Command = "help"
	// CommandInvocation identifies a failure before command dispatch.
	CommandInvocation Command = "invocation"
	// CommandInit identifies local deployment initialization.
	CommandInit Command = "init"
	// CommandDoctorEnvironment identifies local environment diagnostics.
	CommandDoctorEnvironment Command = "doctor.environment"
	// CommandDoctorDeployment identifies local deployment diagnostics.
	CommandDoctorDeployment Command = "doctor.deployment"
	// CommandDoctorTemplate identifies local resolved-template diagnostics.
	CommandDoctorTemplate Command = "doctor.template"
	// CommandDoctorRun identifies retained local run diagnostics.
	CommandDoctorRun Command = "doctor.run"
	// CommandDoctorAll identifies the complete applicable diagnostic set.
	CommandDoctorAll Command = "doctor.all"
	// CommandTemplateLock identifies initial immutable template locking.
	CommandTemplateLock Command = "template.lock"
	// CommandTemplateUpdate identifies explicit template lock replacement.
	CommandTemplateUpdate Command = "template.update"
	// CommandTemplateMigrate identifies template contract migration analysis.
	CommandTemplateMigrate Command = "template.migrate"
	// CommandPlan identifies saved planning.
	CommandPlan Command = "plan"
	// CommandApply identifies exact reviewed-plan execution.
	CommandApply Command = "apply"
	// CommandDestroy identifies exact reviewed destroy-plan execution.
	CommandDestroy Command = "destroy"
	// CommandLogs identifies retained run-evidence browsing.
	CommandLogs Command = "logs"
	// CommandStatus identifies retained deployment status.
	CommandStatus Command = "status"
	// CommandOutput identifies standardized output collection.
	CommandOutput Command = "output"
	// CommandInventory identifies deterministic inventory generation.
	CommandInventory Command = "inventory"
	// CommandConfigure identifies native Ansible configuration.
	CommandConfigure Command = "configure"
	// CommandDeploy identifies the complete applicable deployment pipeline.
	CommandDeploy Command = "deploy"
	// CommandTargetExport identifies the export of a target handover.
	CommandTargetExport Command = "target.export"
	// CommandTargetVerify identifies the verification of a target handover.
	CommandTargetVerify Command = "target.verify"
	// CommandEvidenceExport identifies the export of recorded evidence.
	CommandEvidenceExport Command = "evidence.export"
	// CommandEvidenceVerify identifies the verification of exported evidence.
	CommandEvidenceVerify Command = "evidence.verify"
	// CommandCatalogBuild identifies the creation of a template catalog.
	CommandCatalogBuild Command = "catalog.build"
	// CommandCatalogVerify identifies the verification of a template catalog.
	CommandCatalogVerify Command = "catalog.verify"
	// CommandSchemaExport identifies the export of the published schemas.
	CommandSchemaExport Command = "schema.export"
	// CommandCompletion identifies the generation of a shell completion script.
	CommandCompletion Command = "completion"
	// CommandVersion identifies the version command.
	CommandVersion Command = "version"
)

// Envelope is the closed top-level machine-result contract.
type Envelope struct {
	APIVersion  string                  `json:"apiVersion"`
	Command     Command                 `json:"command"`
	OK          bool                    `json:"ok"`
	Result      any                     `json:"result"`
	Diagnostics []diagnostic.Diagnostic `json:"diagnostics"`
}

// Success constructs a successful result with a non-null semantic value.
func Success(command Command, result any) Envelope {
	if result == nil {
		panic("successful output requires a result")
	}
	return Envelope{
		APIVersion:  APIVersion,
		Command:     command,
		OK:          true,
		Result:      result,
		Diagnostics: []diagnostic.Diagnostic{},
	}
}

// Failure constructs an unsuccessful result with at least one diagnostic.
func Failure(command Command, diagnostics ...diagnostic.Diagnostic) Envelope {
	if len(diagnostics) == 0 {
		panic("failed output requires a diagnostic")
	}
	return Envelope{
		APIVersion:  APIVersion,
		Command:     command,
		OK:          false,
		Result:      nil,
		Diagnostics: diagnostics,
	}
}

// PartialFailure constructs an unsuccessful command that still produced a
// schema-valid meaningful result, such as a complete doctor report.
func PartialFailure(
	command Command,
	result any,
	diagnostics ...diagnostic.Diagnostic,
) Envelope {
	if result == nil || len(diagnostics) == 0 {
		panic("partial failure requires a result and diagnostic")
	}
	return Envelope{
		APIVersion: APIVersion, Command: command, OK: false, Result: result,
		Diagnostics: diagnostics,
	}
}

// Version is the semantic result for the version command.
type Version struct {
	Version                   string                    `json:"version"`
	Commit                    string                    `json:"commit"`
	BuiltAt                   string                    `json:"builtAt"`
	GoVersion                 string                    `json:"goVersion"`
	Platform                  string                    `json:"platform"`
	SupportedContractVersions SupportedContractVersions `json:"supportedContractVersions"`
}

// SupportedContractVersions identifies every contract accepted by the binary.
type SupportedContractVersions struct {
	DocumentAPIVersions          []string `json:"documentApiVersions"`
	ResultAPIVersions            []string `json:"resultApiVersions"`
	StandardOutputSchemaVersions []string `json:"standardOutputSchemaVersions"`
}

// Doctor is the semantic result shared by every doctor scope.
type Doctor struct {
	Scope                  string                  `json:"scope"`
	Summary                DoctorSummary           `json:"summary"`
	Findings               []diagnostic.Diagnostic `json:"findings"`
	EffectiveConfiguration *EffectiveConfiguration `json:"effectiveConfiguration,omitempty"`
}

// DoctorSummary counts every registered check outcome.
type DoctorSummary struct {
	Pass    int `json:"pass"`
	Skip    int `json:"skip"`
	Warning int `json:"warning"`
	Fail    int `json:"fail"`
}

// Init is the semantic result of creating a minimal deployment contract.
type Init struct {
	Deployment   Deployment `json:"deployment"`
	CreatedPaths []string   `json:"createdPaths"`
}

// Template is the semantic result of a template lock mutation.
type Template struct {
	Source           string `json:"source"`
	ResolvedRevision string `json:"resolvedRevision"`
	ContentDigest    string `json:"contentDigest"`
	Changed          bool   `json:"changed"`
	// Preview is set when nothing was written.
	Preview bool             `json:"preview,omitempty"`
	Upgrade *TemplateUpgrade `json:"upgrade,omitempty"`
	// The following fields belong to a contract migration.
	TargetContractVersion string              `json:"targetContractVersion,omitempty"`
	ChangeCount           *int                `json:"changeCount,omitempty"`
	Findings              []migration.Finding `json:"findings,omitzero"`
}

// TemplateUpgrade describes the move of a deployment to another template.
type TemplateUpgrade struct {
	Comparison string              `json:"comparison"`
	From       TemplateIdentity    `json:"from"`
	To         TemplateIdentity    `json:"to"`
	Ready      bool                `json:"ready"`
	Findings   []migration.Finding `json:"findings"`
	// ManifestPatch is the change of ainfra.yaml as a unified diff.
	ManifestPatch string `json:"manifestPatch,omitempty"`
}

// TemplateIdentity names one exact template.
type TemplateIdentity struct {
	Name             string `json:"name,omitempty"`
	Version          string `json:"version"`
	ResolvedRevision string `json:"resolvedRevision"`
	ContentDigest    string `json:"contentDigest"`
}

// Deployment identifies one canonical local deployment.
type Deployment struct {
	Name string `json:"name"`
	Root string `json:"root"`
}

// Plan is the semantic result of creating a reviewed saved plan.
type Plan struct {
	Deployment     Deployment   `json:"deployment"`
	RunID          string       `json:"runId"`
	Intent         string       `json:"intent"`
	PlanDigest     string       `json:"planDigest"`
	TemplateDigest string       `json:"templateDigest"`
	InputDigest    string       `json:"inputDigest"`
	EngineReport   EngineReport `json:"engineReport"`
	Evidence       []Evidence   `json:"evidence"`
	NextCommands   []string     `json:"nextCommands"`
}

// Protocol identifies an engine's stable machine protocol.
type Protocol struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// EngineReport summarizes one engine boundary without sensitive values.
type EngineReport struct {
	Engine   string   `json:"engine"`
	Status   string   `json:"status"`
	ExitCode *int     `json:"exitCode"`
	Protocol Protocol `json:"protocol"`
}

// Execution is the semantic result of one mutating lifecycle operation.
type Execution struct {
	Deployment       Deployment     `json:"deployment"`
	RunID            string         `json:"runId"`
	Operation        string         `json:"operation"`
	ExecutionOutcome string         `json:"executionOutcome"`
	Stages           []StageReport  `json:"stages,omitempty"`
	EngineReports    []EngineReport `json:"engineReports"`
	Evidence         []Evidence     `json:"evidence"`
	Recovery         Recovery       `json:"recovery"`
}

// StageReport records the applicability and outcome of a composed lifecycle
// stage, including stages that intentionally do not invoke an engine.
type StageReport struct {
	Operation     string `json:"operation"`
	Applicability string `json:"applicability"`
	Status        string `json:"status"`
	Reason        string `json:"reason,omitempty"`
}

// Recovery states whether and how a failed execution may continue.
type Recovery struct {
	AutomaticRetryAllowed bool     `json:"automaticRetryAllowed"`
	InspectionRequired    bool     `json:"inspectionRequired"`
	NextCommands          []string `json:"nextCommands"`
}

// Evidence points to one retained run artifact.
type Evidence struct {
	Kind      string `json:"kind"`
	Engine    string `json:"engine,omitempty"`
	Path      string `json:"path"`
	Sensitive bool   `json:"sensitive"`
}

// Logs summarizes a selected retained-evidence view. Records are used only by
// the text renderer; machine consumers follow the stable evidence references.
type Logs struct {
	Deployment          Deployment `json:"deployment"`
	RunID               string     `json:"runId"`
	View                string     `json:"view"`
	Source              string     `json:"source,omitempty"`
	StructuredFiltering string     `json:"structuredFiltering"`
	DisplayedRecords    int        `json:"displayedRecords"`
	Evidence            []Evidence `json:"evidence"`
	Records             []string   `json:"-"`
}

// Status summarizes retained runs without interpreting engine state.
type Status struct {
	Deployment Deployment  `json:"deployment"`
	Runs       []RunStatus `json:"runs"`
}

// RunStatus is derived only from ainfra-owned immutable records and events.
type RunStatus struct {
	RunID            string    `json:"runId"`
	Operation        string    `json:"operation"`
	ExecutionOutcome string    `json:"executionOutcome"`
	StartedAt        string    `json:"startedAt"`
	FinishedAt       string    `json:"finishedAt,omitempty"`
	Recovery         *Recovery `json:"recovery,omitempty"`
}

// Artifact is the semantic result of producing one retained run artifact.
type Artifact struct {
	Deployment    Deployment `json:"deployment"`
	RunID         string     `json:"runId"`
	Applicability string     `json:"applicability"`
	Artifact      *Evidence  `json:"artifact,omitempty"`
	ContentDigest string     `json:"contentDigest,omitempty"`
	Reason        string     `json:"reason,omitempty"`
}

// EffectiveConfiguration is the display-safe configuration/provenance view.
type EffectiveConfiguration struct {
	Values                  map[string]EffectiveConfigurationValue `json:"values"`
	Files                   []ConfigurationFile                    `json:"files"`
	RejectedProjectSettings []RejectedProjectSetting               `json:"rejectedProjectSettings"`
}

// EffectiveConfigurationValue reports one value without exposing secrets.
type EffectiveConfigurationValue struct {
	DisplayValue      string   `json:"displayValue"`
	Source            string   `json:"source"`
	SourceDetail      string   `json:"sourceDetail,omitempty"`
	OverriddenSources []string `json:"overriddenSources"`
}

// ConfigurationFile reports one normative file layer.
type ConfigurationFile struct {
	Layer  string `json:"layer"`
	Path   string `json:"path"`
	Status string `json:"status"`
}

// RejectedProjectSetting explains one prohibited repository-controlled key.
type RejectedProjectSetting struct {
	Key     string `json:"key"`
	Path    string `json:"path"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Help is the closed semantic result for static command help.
type Help struct {
	Topic       string          `json:"topic"`
	Usage       string          `json:"usage"`
	Summary     string          `json:"summary"`
	Subcommands []HelpNamedItem `json:"subcommands"`
	Arguments   []HelpArgument  `json:"arguments"`
	Options     []HelpOption    `json:"options"`
}

// HelpNamedItem describes a static child command.
type HelpNamedItem struct {
	Name    string `json:"name"`
	Summary string `json:"summary"`
}

// HelpArgument describes one positional argument.
type HelpArgument struct {
	Name       string `json:"name"`
	Required   bool   `json:"required"`
	Repeatable bool   `json:"repeatable"`
	Summary    string `json:"summary"`
}

// HelpOption describes one command option.
type HelpOption struct {
	Names     []string `json:"names"`
	ValueName string   `json:"valueName,omitempty"`
	Summary   string   `json:"summary"`
}

// TargetExport is the semantic result of exporting the targets of one run.
type TargetExport struct {
	Deployment    Deployment       `json:"deployment"`
	RunID         string           `json:"runId"`
	Applicability string           `json:"applicability"`
	Reason        string           `json:"reason,omitempty"`
	URI           string           `json:"uri,omitempty"`
	Directory     string           `json:"directory,omitempty"`
	Signed        *bool            `json:"signed,omitempty"`
	Documents     []TargetDocument `json:"documents,omitempty"`
}

// TargetDocument is one exported file with the digest of its bytes.
type TargetDocument struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
}

// TargetVerification is the semantic result of a successful verification. It
// states what the producer recorded, not that the infrastructure still exists.
type TargetVerification struct {
	URI         string          `json:"uri"`
	Deployment  string          `json:"deployment"`
	RunID       string          `json:"runId"`
	Trust       string          `json:"trust"`
	Signers     []string        `json:"signers"`
	CompletedAt string          `json:"completedAt"`
	Targets     []TargetSummary `json:"targets"`
}

// TargetSummary names one verified target and what it offers.
type TargetSummary struct {
	Name         string   `json:"name"`
	Capabilities []string `json:"capabilities"`
}

// EvidenceExport is the semantic result of exporting recorded evidence.
type EvidenceExport struct {
	Deployment Deployment       `json:"deployment"`
	Directory  string           `json:"directory"`
	Selection  string           `json:"selection"`
	Signed     bool             `json:"signed"`
	Runs       EvidenceRuns     `json:"runs"`
	Documents  []TargetDocument `json:"documents"`
}

// EvidenceRuns counts the runs of an export by outcome.
type EvidenceRuns struct {
	Planned    int `json:"planned"`
	Succeeded  int `json:"succeeded"`
	Failed     int `json:"failed"`
	Unknown    int `json:"unknown"`
	Unreadable int `json:"unreadable"`
}

// EvidenceVerification is the semantic result of a successful verification.
// It states what ainfra recorded, not that the record is complete.
type EvidenceVerification struct {
	Deployment string       `json:"deployment"`
	ExportedAt string       `json:"exportedAt"`
	Selection  string       `json:"selection"`
	Trust      string       `json:"trust"`
	Signers    []string     `json:"signers"`
	Runs       EvidenceRuns `json:"runs"`
}

// CatalogBuild is the semantic result of building a template catalog.
type CatalogBuild struct {
	Name      string `json:"name"`
	Sequence  int    `json:"sequence"`
	IssuedAt  string `json:"issuedAt"`
	Directory string `json:"directory"`
	Signed    bool   `json:"signed"`
	Digest    string `json:"digest"`
	Templates int    `json:"templates"`
}

// CatalogVerification is the semantic result of a successful verification. It
// repeats what the publisher recorded.
type CatalogVerification struct {
	Name      string            `json:"name"`
	Publisher string            `json:"publisher"`
	Sequence  int               `json:"sequence"`
	IssuedAt  string            `json:"issuedAt"`
	Trust     string            `json:"trust"`
	Signers   []string          `json:"signers"`
	Templates []CatalogTemplate `json:"templates"`
}

// CatalogTemplate is one listed version with the decision of the policy.
type CatalogTemplate struct {
	Name         string         `json:"name"`
	Version      string         `json:"version"`
	Description  string         `json:"description,omitempty"`
	Source       string         `json:"source"`
	Ref          string         `json:"ref"`
	Commit       string         `json:"commit"`
	Digest       string         `json:"digest"`
	State        string         `json:"state"`
	Reason       string         `json:"reason,omitempty"`
	Since        string         `json:"since,omitempty"`
	Replacement  string         `json:"replacement,omitempty"`
	Accepted     bool           `json:"accepted"`
	Refusals     []string       `json:"refusals"`
	Supported    bool           `json:"supported"`
	Engines      CatalogEngines `json:"engines"`
	Inventory    string         `json:"inventory"`
	Attestations []string       `json:"attestations"`
}

// CatalogEngines holds the version ranges of a listed template.
type CatalogEngines struct {
	OpenTofu string `json:"opentofu"`
	Ansible  string `json:"ansible,omitempty"`
}

// SchemaExport is the semantic result of exporting the published schemas.
type SchemaExport struct {
	Directory string       `json:"directory"`
	Files     []SchemaFile `json:"files"`
}

// SchemaFile is one file of the schema bundle.
type SchemaFile struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
}

// Completion is the completion script for one shell.
type Completion struct {
	Shell  string `json:"shell"`
	Script string `json:"script"`
}
