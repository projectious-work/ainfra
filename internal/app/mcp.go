package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/projectious-work/ainfra/internal/authoring"
	"github.com/projectious-work/ainfra/internal/config"
	"github.com/projectious-work/ainfra/internal/diagnostic"
	lockfile "github.com/projectious-work/ainfra/internal/lock"
	"github.com/projectious-work/ainfra/internal/migration"
	"github.com/projectious-work/ainfra/internal/output"
	"github.com/projectious-work/ainfra/internal/project"
	"github.com/projectious-work/ainfra/internal/reconcile"
	runstate "github.com/projectious-work/ainfra/internal/run"
	"github.com/projectious-work/ainfra/internal/security"
	"github.com/projectious-work/ainfra/internal/source"
	"github.com/projectious-work/ainfra/internal/template"
)

// MCPServeRequest contains server-start policy selected by the operator.
// Protocol-specific types belong to the MCP adapter and must not enter app.
type MCPServeRequest struct {
	ProjectPath        string
	AuthoringWorkspace string
	Capabilities       []string
	AuthorizationTrust string
}

// MCPServeOptions supplies the closed host facts captured before serving.
type MCPServeOptions struct {
	Plan          PlanHostOptions
	Template      TemplateLockOptions
	Doctor        DoctorEnvironmentOptions
	Authorization MCPAuthorizationProvider
	Now           func() time.Time
}

// MCPServeSession contains the immutable, validated project identity exposed
// to protocol adapters. Request handlers cannot replace this root.
type MCPServeSession struct {
	Project           output.Deployment
	workspace         *authoring.Workspace
	project           project.Deployment
	runsRoot          string
	cacheRoot         string
	settings          config.Settings
	planOptions       PlanHostOptions
	templateOptions   TemplateLockOptions
	reconcilePlanner  reconcile.Planner
	environmentDoctor output.Doctor
	capabilities      map[string]struct{}
	authorization     MCPAuthorizationProvider
	now               func() time.Time
}

const (
	// MCPAuthoringCapability exposes bounded template and deployment authoring.
	MCPAuthoringCapability = "authoring"
	// MCPPlanningCapability exposes non-applying planning operations.
	MCPPlanningCapability = "planning"
	// MCPDeploymentCapability gates authorized lifecycle mutations.
	MCPDeploymentCapability = "deployment"
	// MCPDestructionCapability additionally gates destroy execution.
	MCPDestructionCapability = "destruction"
)

// MCPReconciliationAction is one stable, reviewable project-local repair.
type MCPReconciliationAction struct {
	Check              string `json:"check"`
	Path               string `json:"path"`
	Kind               string `json:"kind"`
	Mode               string `json:"mode"`
	RollbackLimitation string `json:"rollbackLimitation"`
}

// MCPReconciliationPlan is a non-applying preview for the startup project.
type MCPReconciliationPlan struct {
	PlanID     string                    `json:"planId"`
	PlanDigest string                    `json:"planDigest"`
	Deployment output.Deployment         `json:"deployment"`
	Doctor     output.Doctor             `json:"doctor"`
	Actions    []MCPReconciliationAction `json:"actions"`
}

// MCPReconciliationResult records exact planned repairs and independent
// authorization without exposing host paths or opaque approval material.
type MCPReconciliationResult struct {
	PlanID        string                          `json:"planId"`
	PlanDigest    string                          `json:"planDigest"`
	Results       []MCPReconciliationActionResult `json:"results"`
	Authorization MCPAuthorization                `json:"authorization"`
}

// MCPReconciliationActionResult is the outcome of one reconciliation action.
type MCPReconciliationActionResult struct {
	Action MCPReconciliationAction `json:"action"`
	Status string                  `json:"status"`
	Error  string                  `json:"error,omitempty"`
}

// MCPDeploymentContract is the sanitized semantic deployment contract fixed at
// server startup. Its paths are validated project-relative pointers only.
type MCPDeploymentContract struct {
	Name        string                `json:"name"`
	Description string                `json:"description,omitempty"`
	Template    MCPDeploymentTemplate `json:"template"`
	Inputs      MCPDeploymentInputs   `json:"inputs"`
	SSH         MCPDeploymentSSH      `json:"ssh"`
}

// MCPDeploymentTemplate names the template source of a deployment.
type MCPDeploymentTemplate struct {
	Source string `json:"source"`
	Ref    string `json:"ref,omitempty"`
}

// MCPDeploymentInputs lists the project-relative input files of a deployment.
type MCPDeploymentInputs struct {
	TofuVariableFiles      []string `json:"tofuVariableFiles"`
	TofuBackendConfigFiles []string `json:"tofuBackendConfigFiles"`
	AnsibleVariableFiles   []string `json:"ansibleVariableFiles"`
}

// MCPDeploymentSSH points to the known-hosts file of a deployment.
type MCPDeploymentSSH struct {
	KnownHosts string `json:"knownHosts,omitempty"`
}

// MCPTemplateContract combines the verified immutable lock binding with the
// semantic template manifest. Cache and host filesystem paths are excluded.
type MCPTemplateContract struct {
	Source       string                    `json:"source"`
	RequestedRef string                    `json:"requestedRef,omitempty"`
	Resolved     string                    `json:"resolved"`
	Version      string                    `json:"version"`
	Digest       string                    `json:"digest"`
	Name         string                    `json:"name"`
	Tofu         MCPTemplateEngine         `json:"tofu"`
	Ansible      *MCPTemplateAnsibleEngine `json:"ansible,omitempty"`
	Inventory    string                    `json:"inventory"`
}

// MCPTemplatePlan is an approval-bindable non-publishing lock/update preview.
type MCPTemplatePlan struct {
	PlanID     string          `json:"planId"`
	PlanDigest string          `json:"planDigest"`
	Operation  string          `json:"operation"`
	Candidate  output.Template `json:"candidate"`
	// Upgrade is information for the reviewer. The plan digest does not cover
	// it, because the approval covers only the change of the lock.
	Upgrade *output.TemplateUpgrade `json:"upgrade,omitempty"`
}

// MCPTemplateWriteResult combines the exact published candidate with
// sanitized independent authorization evidence.
type MCPTemplateWriteResult struct {
	Plan          MCPTemplatePlan  `json:"plan"`
	Authorization MCPAuthorization `json:"authorization"`
}

// MCPTemplateMigrationPlan is a deterministic, path-free migration preview
// for the startup deployment's local template working copy.
type MCPTemplateMigrationPlan struct {
	PlanID     string         `json:"planId"`
	PlanDigest string         `json:"planDigest"`
	Plan       migration.Plan `json:"plan"`
}

// MCPTemplateEngine is the directory and version constraint of one engine.
type MCPTemplateEngine struct {
	Directory string `json:"directory"`
	Version   string `json:"version"`
}

// MCPTemplateAnsibleEngine adds the playbook to the Ansible engine.
type MCPTemplateAnsibleEngine struct {
	MCPTemplateEngine
	Playbook string `json:"playbook"`
}

// MCPExecutionRequest carries only exact reviewed-plan and independent approval
// inputs. Project and host policy remain fixed by the serving session.
type MCPExecutionRequest struct {
	PlanID   string
	Caller   string
	Approval string
	// CorrelationID is an optional opaque reference of the caller. It is only
	// retained as evidence and never grants authority.
	CorrelationID string
}

func (request MCPExecutionRequest) validate() error {
	if request.CorrelationID != "" && !validAuthorizationID(request.CorrelationID) {
		return errors.New("correlation ID is invalid")
	}
	return nil
}

// MCPApplyRequest preserves the initial apply-adapter request name.
type MCPApplyRequest = MCPExecutionRequest

// MCPExecutionResult combines normal execution semantics with sanitized approval
// evidence. Opaque approval material is never retained or returned.
type MCPExecutionResult struct {
	Execution     output.Execution `json:"execution"`
	Authorization MCPAuthorization `json:"authorization"`
}

// MCPApplyResult preserves the initial apply-adapter result name.
type MCPApplyResult = MCPExecutionResult

// Status reads sanitized retained lifecycle state for the fixed startup
// project. It does not rediscover a root or reload configuration.
func (session MCPServeSession) Status() (output.Status, error) {
	return statusForDeployment(session.project, session.runsRoot)
}

// InspectDeployment returns a detached copy of the validated startup contract.
// The source can contain a credential, so only its display form is returned.
func (session MCPServeSession) InspectDeployment() MCPDeploymentContract {
	displayed := ""
	if reference, err := source.Parse(session.project.Template.Source, session.project.Template.Ref); err == nil {
		displayed = reference.Display
	}
	return MCPDeploymentContract{Name: session.project.Metadata.Name,
		Description: session.project.Metadata.Description,
		Template: MCPDeploymentTemplate{Source: displayed,
			Ref: session.project.Template.Ref},
		Inputs: MCPDeploymentInputs{
			TofuVariableFiles:      append([]string(nil), session.project.Inputs.TofuVariableFiles...),
			TofuBackendConfigFiles: append([]string(nil), session.project.Inputs.TofuBackendConfigFiles...),
			AnsibleVariableFiles:   append([]string(nil), session.project.Inputs.AnsibleVariableFiles...),
		}, SSH: MCPDeploymentSSH{KnownHosts: session.project.SSH.KnownHosts}}
}

// InspectTemplate verifies the startup deployment-to-lock binding and the
// digest-addressed private cache before returning its sanitized contract.
func (session MCPServeSession) InspectTemplate() (MCPTemplateContract, error) {
	document, err := lockfile.Read(filepath.Join(session.project.Target.Root, lockfile.Filename))
	if err != nil {
		return MCPTemplateContract{}, fmt.Errorf("read template lock: %w", err)
	}
	reference, err := source.Parse(session.project.Template.Source, session.project.Template.Ref)
	if err != nil || document.Template.Source != reference.Display ||
		document.Template.RequestedRef != reference.RequestedRef {
		return MCPTemplateContract{}, errors.New("template lock does not match deployment source binding")
	}
	cachePath := filepath.Join(session.cacheRoot, "templates", "sha256",
		strings.TrimPrefix(document.Template.Digest, "sha256:"))
	observed, err := source.TreeDigest(cachePath)
	if err != nil || observed != document.Template.Digest {
		return MCPTemplateContract{}, errors.New("verified template cache does not match template lock")
	}
	contract, err := template.LoadMaterialized(cachePath)
	if err != nil {
		return MCPTemplateContract{}, fmt.Errorf("load verified template contract: %w", err)
	}
	result := MCPTemplateContract{Source: document.Template.Source,
		RequestedRef: document.Template.RequestedRef, Resolved: document.Template.Resolved,
		Version: document.Template.Version, Digest: document.Template.Digest,
		Name: contract.Name, Tofu: MCPTemplateEngine{Directory: contract.Tofu.Directory,
			Version: contract.Tofu.Version}, Inventory: contract.Inventory}
	if contract.Ansible != nil {
		result.Ansible = &MCPTemplateAnsibleEngine{MCPTemplateEngine: MCPTemplateEngine{
			Directory: contract.Ansible.Directory, Version: contract.Ansible.Version},
			Playbook: contract.Ansible.Playbook}
	}
	return result, nil
}

// DoctorDeployment runs the existing deployment checks against the fixed
// startup snapshot. Reconciliation is neither planned nor applied.
func (session MCPServeSession) DoctorDeployment(ctx context.Context) (output.Doctor, error) {
	result, _, err := diagnoseDeployment(ctx, session.project, session.cacheRoot, session.credentialInspection(),
		reconcile.Planner{}, false, false)
	return result, err
}

func (session MCPServeSession) credentialInspection() *credentialInspection {
	return &credentialInspection{settings: session.settings, parent: session.planOptions.ParentEnvironment}
}

// DoctorRun validates the latest retained evidence layout beneath the fixed
// startup project without reading infrastructure state.
func (session MCPServeSession) DoctorRun() output.Doctor {
	return diagnoseLatestRun(session.runsRoot, session.Project.Name)
}

// DoctorTemplate diagnoses only the verified template bound to the startup
// project. Missing lock/cache evidence produces the same typed skip/failure
// findings as doctor all and never triggers source acquisition.
func (session MCPServeSession) DoctorTemplate(ctx context.Context) (output.Doctor, error) {
	deployment, _, err := diagnoseDeployment(ctx, session.project, session.cacheRoot, nil,
		reconcile.Planner{}, false, false)
	if err != nil {
		return output.Doctor{}, err
	}
	findings := resolvedTemplateFindings(ctx, deployment.Findings)
	return output.Doctor{Scope: "template", Summary: summarizeDoctorFindings(findings),
		Findings: findings}, nil
}

// DoctorEnvironment returns the diagnostic snapshot captured before the MCP
// transport opened.
func (session MCPServeSession) DoctorEnvironment() output.Doctor {
	return session.environmentDoctor
}

// Redactor knows every credential that this session acquires.
func (session MCPServeSession) Redactor() *security.Redactor { return session.planOptions.Redactor }

// CapabilityEnabled reports whether an optional startup capability was
// explicitly allowlisted.
func (session MCPServeSession) CapabilityEnabled(capability string) bool {
	_, enabled := session.capabilities[capability]
	return enabled
}

// PlanReconciliation computes registered local repairs without applying them.
func (session MCPServeSession) PlanReconciliation(ctx context.Context) (MCPReconciliationPlan, error) {
	result, _, err := session.reconciliationPlan(ctx)
	return result, err
}

func (session MCPServeSession) reconciliationPlan(ctx context.Context) (MCPReconciliationPlan, reconcile.Plan, error) {
	doctorResult, actions, err := diagnoseDeployment(ctx, session.project,
		session.cacheRoot, session.credentialInspection(), session.reconcilePlanner, false, true)
	if err != nil {
		return MCPReconciliationPlan{}, reconcile.Plan{}, err
	}
	doctorResult = sanitizeMCPDoctor(doctorResult, session.Project.Root)
	result := MCPReconciliationPlan{Deployment: session.Project, Doctor: doctorResult,
		Actions: make([]MCPReconciliationAction, len(actions))}
	for index, action := range actions {
		relative, relativeErr := filepath.Rel(session.Project.Root, action.Path)
		if relativeErr != nil || relative == ".." ||
			strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
			return MCPReconciliationPlan{}, reconcile.Plan{},
				errors.New("reconciliation action escaped project root")
		}
		result.Actions[index] = MCPReconciliationAction{Check: action.CheckID,
			Path: filepath.ToSlash(relative), Kind: string(action.Kind),
			Mode:               fmt.Sprintf("%04o", action.Mode.Perm()),
			RollbackLimitation: action.RollbackLimitation}
	}
	binding, err := json.Marshal(struct {
		Deployment string                    `json:"deployment"`
		Actions    []MCPReconciliationAction `json:"actions"`
	}{Deployment: session.Project.Name, Actions: result.Actions})
	if err != nil {
		return MCPReconciliationPlan{}, reconcile.Plan{}, err
	}
	digest := sha256.Sum256(binding)
	encoded := hex.EncodeToString(digest[:])
	result.PlanID = "reconcile-" + encoded[:32]
	result.PlanDigest = "sha256:" + encoded
	return result, reconcile.Plan{DeploymentRoot: session.Project.Root, Actions: actions}, nil
}

func sanitizeMCPDoctor(result output.Doctor, projectRoot string) output.Doctor {
	result.Findings = append([]diagnostic.Diagnostic(nil), result.Findings...)
	for index := range result.Findings {
		path := result.Findings[index].Path
		if path == "" {
			continue
		}
		relative, err := filepath.Rel(projectRoot, path)
		if err != nil || relative == ".." ||
			strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
			result.Findings[index].Path = ""
			continue
		}
		result.Findings[index].Path = filepath.ToSlash(relative)
	}
	return result
}

// ReconcileAuthorized independently authorizes and applies one exact current
// reconciliation plan. Planner.Apply rechecks all actions under the normal
// deployment operation lock before the first write.
func (session MCPServeSession) ReconcileAuthorized(ctx context.Context,
	request MCPExecutionRequest,
) (result MCPReconciliationResult, err error) {
	if err := request.validate(); err != nil {
		return MCPReconciliationResult{}, err
	}
	plan, native, err := session.reconciliationPlan(ctx)
	if err != nil {
		return MCPReconciliationResult{}, err
	}
	if request.PlanID != plan.PlanID {
		return MCPReconciliationResult{}, errors.New("reconciliation plan changed; review a new plan")
	}
	authorization, err := session.AuthorizeMutation(ctx, MCPMutationAuthorizationRequest{
		Approval: request.Approval, Operation: "reconcile", PlanID: plan.PlanID,
		PlanDigest: plan.PlanDigest, Intent: "reconcile", Caller: request.Caller,
	})
	if err != nil {
		return MCPReconciliationResult{}, err
	}
	finish, err := session.beginLocalOperation(request, "reconcile", plan.PlanDigest, authorization)
	if err != nil {
		return MCPReconciliationResult{}, err
	}
	defer func() { err = errors.Join(err, finish(err)) }()
	now := session.now
	if now == nil {
		now = time.Now
	}
	expiresAt, err := time.Parse(time.RFC3339, authorization.ExpiresAt)
	if err != nil || !expiresAt.After(now().UTC()) {
		return MCPReconciliationResult{}, errors.New("MCP authorization expired before execution")
	}
	if err := ctx.Err(); err != nil {
		return MCPReconciliationResult{}, err
	}
	applied, err := session.reconcilePlanner.Apply(native, reconcile.FileLocker{})
	result = MCPReconciliationResult{PlanID: plan.PlanID, PlanDigest: plan.PlanDigest,
		Authorization: authorization, Results: make([]MCPReconciliationActionResult, len(applied))}
	failed := false
	for index, actionResult := range applied {
		actionError := ""
		if actionResult.Status != "applied" {
			failed = true
			actionError = "reconciliation action failed"
		}
		result.Results[index] = MCPReconciliationActionResult{Action: plan.Actions[index],
			Status: actionResult.Status, Error: actionError}
	}
	if err == nil && failed {
		err = errors.New("one or more reconciliation actions failed")
	}
	return result, err
}

// CreatePlan creates a reviewed saved plan through the normal planning core
// while retaining the project and configuration fixed at server startup.
func (session MCPServeSession) CreatePlan(ctx context.Context, intent string) (output.Plan, error) {
	destroy := false
	switch intent {
	case "apply":
	case "destroy":
		destroy = true
	default:
		return output.Plan{}, errors.New("plan intent must be apply or destroy")
	}
	return planForDeployment(ctx, session.project, session.settings, destroy, session.planOptions)
}

// PlanTemplateLock resolves and validates the candidate lock binding without
// publishing ainfra.lock. Cache materialization is the only permitted write.
func (session MCPServeSession) PlanTemplateLock(ctx context.Context,
	operation string,
) (MCPTemplatePlan, error) {
	plan, _, err := session.templateLockPlan(ctx, operation)
	return plan, err
}

// PlanTemplateMigration analyzes only the startup deployment's fixed local
// source. Remote and digest-addressed cached content are never migration roots.
func (session MCPServeSession) PlanTemplateMigration(targetVersion string) (
	MCPTemplateMigrationPlan, error,
) {
	reference, err := source.Parse(session.project.Template.Source, session.project.Template.Ref)
	if err != nil {
		return MCPTemplateMigrationPlan{}, fmt.Errorf("parse template source: %w", err)
	}
	if reference.Kind != source.KindLocal {
		return MCPTemplateMigrationPlan{},
			errors.New("template migration requires the bound local working copy")
	}
	resolved, err := source.ResolveLocal(reference, session.Project.Root)
	if err != nil {
		return MCPTemplateMigrationPlan{}, fmt.Errorf("resolve local template source: %w", err)
	}
	plan, err := migration.Analyze(resolved.Path, targetVersion)
	if err != nil {
		return MCPTemplateMigrationPlan{}, session.withoutPaths(err, resolved.Path)
	}
	binding, err := json.Marshal(struct {
		Deployment string         `json:"deployment"`
		Source     string         `json:"source"`
		Plan       migration.Plan `json:"plan"`
	}{Deployment: session.Project.Name, Source: reference.Canonical, Plan: plan})
	if err != nil {
		return MCPTemplateMigrationPlan{}, err
	}
	digest := sha256.Sum256(binding)
	encoded := hex.EncodeToString(digest[:])
	return MCPTemplateMigrationPlan{PlanID: "migration-" + encoded[:32],
		PlanDigest: "sha256:" + encoded, Plan: plan}, nil
}

// pathFreeError replaces the directories of the host in the text of an error.
type pathFreeError struct {
	text  string
	cause error
}

func (failure *pathFreeError) Error() string { return failure.text }
func (failure *pathFreeError) Unwrap() error { return failure.cause }

func (session MCPServeSession) withoutPaths(err error, more ...string) error {
	text := security.Printable(err.Error())
	for _, directory := range append(more, session.cacheRoot, session.project.Target.Root) {
		if directory != "" {
			text = strings.ReplaceAll(text, directory, "...")
		}
	}
	return &pathFreeError{text: text, cause: err}
}

func (session MCPServeSession) templateLockPlan(ctx context.Context,
	operation string,
) (MCPTemplatePlan, lockfile.Document, error) {
	allowUpdate := false
	switch operation {
	case "lock":
	case "update":
		allowUpdate = true
	default:
		return MCPTemplatePlan{}, lockfile.Document{},
			errors.New("template operation must be lock or update")
	}
	options := session.templateOptions
	options.CacheDirectory, options.settings = session.cacheRoot, session.settings
	// The source stays fixed for the session, but the operator can enter a
	// missing binding in the meantime.
	deployment := session.project
	current, err := project.Load(project.ResolveOptions{ExplicitPath: session.project.Target.Root})
	if err != nil {
		return MCPTemplatePlan{}, lockfile.Document{}, session.withoutPaths(err)
	}
	deployment.CredentialBindings = current.CredentialBindings
	candidate, document, upgrade, err := planTemplateLockMutation(ctx, deployment, options, allowUpdate)
	if err != nil {
		return MCPTemplatePlan{}, lockfile.Document{}, session.withoutPaths(err)
	}
	binding, err := json.Marshal(struct {
		Operation string          `json:"operation"`
		Candidate output.Template `json:"candidate"`
	}{Operation: operation, Candidate: candidate})
	if err != nil {
		return MCPTemplatePlan{}, lockfile.Document{}, err
	}
	digest := sha256.Sum256(binding)
	encoded := hex.EncodeToString(digest[:])
	return MCPTemplatePlan{PlanID: "template-" + encoded[:32],
		PlanDigest: "sha256:" + encoded, Operation: operation, Candidate: candidate,
		Upgrade: upgrade}, document, nil
}

// WriteTemplateAuthorized publishes one exact lock/update candidate only after
// independent approval and an under-lock source/precondition recheck.
func (session MCPServeSession) WriteTemplateAuthorized(ctx context.Context, operation string,
	request MCPExecutionRequest,
) (result MCPTemplateWriteResult, err error) {
	if err := request.validate(); err != nil {
		return MCPTemplateWriteResult{}, err
	}
	plan, _, err := session.templateLockPlan(ctx, operation)
	if err != nil {
		return MCPTemplateWriteResult{}, err
	}
	if request.PlanID != plan.PlanID {
		return MCPTemplateWriteResult{}, errors.New("template plan changed; review a new plan")
	}
	authorization, err := session.AuthorizeMutation(ctx, MCPMutationAuthorizationRequest{
		Approval: request.Approval, Operation: "template-" + operation, PlanID: plan.PlanID,
		PlanDigest: plan.PlanDigest, Intent: "template-" + operation, Caller: request.Caller,
	})
	if err != nil {
		return MCPTemplateWriteResult{}, err
	}
	finish, err := session.beginLocalOperation(request, "template-"+operation, plan.PlanDigest, authorization)
	if err != nil {
		return MCPTemplateWriteResult{}, err
	}
	defer func() { err = errors.Join(err, finish(err)) }()
	unlock, err := (reconcile.FileLocker{}).Lock(session.Project.Root, project.ManifestName)
	if err != nil {
		return MCPTemplateWriteResult{}, fmt.Errorf("acquire deployment operation lock: %w", err)
	}
	defer func() { _ = unlock() }()
	current, document, err := session.templateLockPlan(ctx, operation)
	if err != nil {
		return MCPTemplateWriteResult{}, err
	}
	if current.PlanID != plan.PlanID || current.PlanDigest != plan.PlanDigest {
		return MCPTemplateWriteResult{}, errors.New("template plan changed under operation lock")
	}
	now := session.now
	if now == nil {
		now = time.Now
	}
	expiresAt, err := time.Parse(time.RFC3339, authorization.ExpiresAt)
	if err != nil || !expiresAt.After(now().UTC()) {
		return MCPTemplateWriteResult{}, errors.New("MCP authorization expired before execution")
	}
	if err := ctx.Err(); err != nil {
		return MCPTemplateWriteResult{}, err
	}
	if current.Candidate.Changed {
		if err := lockfile.Write(filepath.Join(session.Project.Root, lockfile.Filename), document); err != nil {
			return MCPTemplateWriteResult{}, err
		}
	}
	return MCPTemplateWriteResult{Plan: current, Authorization: authorization}, nil
}

// ApplyAuthorized independently authorizes and then executes one exact saved
// apply plan through the normal application core.
func (session MCPServeSession) ApplyAuthorized(ctx context.Context,
	request MCPApplyRequest,
) (MCPApplyResult, error) {
	return session.executeAuthorizedPlan(ctx, request, "apply", "apply",
		func(options PlanHostOptions, beforeExecute func() error) (output.Execution, error) {
			return applyForDeploymentWithHook(ctx, session.project, session.settings,
				request.PlanID, options, beforeExecute)
		})
}

// ConfigureAuthorized independently authorizes configuration of one exact
// successfully applied retained run using startup-fixed configuration.
func (session MCPServeSession) ConfigureAuthorized(ctx context.Context,
	request MCPExecutionRequest,
) (MCPExecutionResult, error) {
	if err := request.validate(); err != nil {
		return MCPExecutionResult{}, err
	}
	binding, err := runstate.LoadAuthorizationBinding(session.runsRoot,
		request.PlanID, session.Project.Name, "apply")
	if err != nil {
		return MCPExecutionResult{}, err
	}
	authorization, err := session.AuthorizeMutation(ctx, MCPMutationAuthorizationRequest{
		Approval: request.Approval, Operation: "configure", PlanID: binding.PlanID,
		PlanDigest: binding.PlanDigest, Intent: binding.Intent, Caller: request.Caller,
	})
	if err != nil {
		return MCPExecutionResult{}, err
	}
	now := session.now
	if now == nil {
		now = time.Now
	}
	if _, err := requireListedLock(session.project, session.settings, session.planOptions.Now); err != nil {
		return MCPExecutionResult{}, err
	}
	recorded := false
	execution, err := configureForDeployment(ctx, session.project, session.settings,
		binding.PlanID, false, session.approvedOptions(binding.PlanDigest), func() error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			expiresAt, parseErr := time.Parse(time.RFC3339, authorization.ExpiresAt)
			current := now().UTC()
			if parseErr != nil || !expiresAt.After(current) {
				return errors.New("MCP authorization expired before execution")
			}
			record := runstate.NewAuthorizationRecord(authorization.AuthorizationID, "configure",
				binding.PlanID, binding.PlanDigest, authorization.Caller, authorization.Issuer,
				authorization.ExpiresAt, current)
			record.CorrelationID = request.CorrelationID
			if recordErr := runstate.RecordOperationAuthorization(session.runsRoot,
				"authorization-configure.json", record); recordErr != nil {
				return recordErr
			}
			recorded = true
			return nil
		})
	if recorded {
		execution.Evidence = append(execution.Evidence, output.Evidence{
			Kind: "authorization", Path: "authorization-configure.json", Sensitive: false})
	}
	return MCPExecutionResult{Execution: execution, Authorization: authorization}, err
}

// DeployAuthorized independently authorizes and executes the complete
// apply/output/inventory/configure/check pipeline for one reviewed apply plan.
func (session MCPServeSession) DeployAuthorized(ctx context.Context,
	request MCPExecutionRequest,
) (MCPExecutionResult, error) {
	if err := request.validate(); err != nil {
		return MCPExecutionResult{}, err
	}
	binding, err := runstate.LoadAuthorizationBinding(session.runsRoot,
		request.PlanID, session.Project.Name, "apply")
	if err != nil {
		return MCPExecutionResult{}, err
	}
	authorization, err := session.AuthorizeMutation(ctx, MCPMutationAuthorizationRequest{
		Approval: request.Approval, Operation: "deploy", PlanID: binding.PlanID,
		PlanDigest: binding.PlanDigest, Intent: binding.Intent, Caller: request.Caller,
	})
	if err != nil {
		return MCPExecutionResult{}, err
	}
	now := session.now
	if now == nil {
		now = time.Now
	}
	expiresAt, err := time.Parse(time.RFC3339, authorization.ExpiresAt)
	if err != nil {
		return MCPExecutionResult{}, errors.New("MCP authorization expiry is invalid")
	}
	recorded := false
	beforeExecute := func() error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		current := now().UTC()
		if !expiresAt.After(current) {
			return errors.New("MCP authorization expired before execution")
		}
		if recorded {
			return nil
		}
		record := runstate.NewAuthorizationRecord(authorization.AuthorizationID, "deploy",
			binding.PlanID, binding.PlanDigest, authorization.Caller, authorization.Issuer,
			authorization.ExpiresAt, current)
		record.CorrelationID = request.CorrelationID
		if err := runstate.RecordOperationAuthorization(session.runsRoot,
			"authorization-deploy.json", record); err != nil {
			return err
		}
		recorded = true
		return nil
	}
	execution, err := deployForDeploymentWithHook(ctx, session.project, session.settings,
		binding.PlanID, session.approvedOptions(binding.PlanDigest), beforeExecute)
	if recorded {
		execution.Evidence = append(execution.Evidence, output.Evidence{
			Kind: "authorization", Path: "authorization-deploy.json", Sensitive: false})
	}
	return MCPExecutionResult{Execution: execution, Authorization: authorization}, err
}

// DestroyAuthorized independently authorizes and executes one exact saved
// destroy plan. It is exposed only by the separate destruction capability.
func (session MCPServeSession) DestroyAuthorized(ctx context.Context,
	request MCPExecutionRequest,
) (MCPExecutionResult, error) {
	return session.executeAuthorizedPlan(ctx, request, "destroy", "destroy",
		func(options PlanHostOptions, beforeExecute func() error) (output.Execution, error) {
			return destroyForDeploymentWithHook(ctx, session.project, session.settings,
				request.PlanID, options, beforeExecute)
		})
}

// approvedOptions binds an execution to the plan that the operator approved,
// because the files of the run are read again afterwards.
func (session MCPServeSession) approvedOptions(planDigest string) PlanHostOptions {
	options := session.planOptions
	options.approvedPlan = planDigest
	return options
}

func (session MCPServeSession) executeAuthorizedPlan(ctx context.Context,
	request MCPExecutionRequest, operation, intent string,
	execute func(PlanHostOptions, func() error) (output.Execution, error),
) (MCPExecutionResult, error) {
	if err := request.validate(); err != nil {
		return MCPExecutionResult{}, err
	}
	binding, err := runstate.LoadAuthorizationBinding(session.runsRoot,
		request.PlanID, session.Project.Name, intent)
	if err != nil {
		return MCPExecutionResult{}, err
	}
	authorization, err := session.AuthorizeMutation(ctx, MCPMutationAuthorizationRequest{
		Approval: request.Approval, Operation: operation, PlanID: binding.PlanID,
		PlanDigest: binding.PlanDigest, Intent: binding.Intent, Caller: request.Caller,
	})
	if err != nil {
		return MCPExecutionResult{}, err
	}
	now := session.now
	if now == nil {
		now = time.Now
	}
	recorded := false
	execution, err := execute(session.approvedOptions(binding.PlanDigest), func() error {
		expiresAt, parseErr := time.Parse(time.RFC3339, authorization.ExpiresAt)
		current := now().UTC()
		if err := ctx.Err(); err != nil {
			return err
		}
		if parseErr != nil || !expiresAt.After(current) {
			return errors.New("MCP authorization expired before execution")
		}
		record := runstate.NewAuthorizationRecord(authorization.AuthorizationID, operation,
			binding.PlanID, binding.PlanDigest, authorization.Caller, authorization.Issuer,
			authorization.ExpiresAt, current)
		record.CorrelationID = request.CorrelationID
		if recordErr := runstate.RecordAuthorization(session.runsRoot, record); recordErr != nil {
			return recordErr
		}
		recorded = true
		return nil
	})
	if recorded {
		execution.Evidence = append(execution.Evidence, output.Evidence{
			Kind: "authorization", Path: "authorization.json", Sensitive: false})
	}
	result := MCPExecutionResult{Execution: execution, Authorization: authorization}
	return result, err
}

// AuthorizeMutation verifies an exact mutation binding against the provider
// fixed at server startup. The project root is always replaced by the
// canonical startup root and cannot come from a protocol request.
func (session MCPServeSession) AuthorizeMutation(ctx context.Context,
	request MCPMutationAuthorizationRequest,
) (MCPAuthorization, error) {
	request.ProjectRoot = session.Project.Root
	now := session.now
	if now == nil {
		now = time.Now
	}
	return VerifyMCPAuthorization(ctx, session.authorization, request, now())
}

// PrepareMCPServe resolves one project and validates its normal configuration
// before a protocol transport starts accepting requests.
func PrepareMCPServe(ctx context.Context, request MCPServeRequest,
	options MCPServeOptions,
) (MCPServeSession, error) {
	capabilities, err := validateMCPCapabilities(request.Capabilities)
	if err != nil {
		return MCPServeSession{}, err
	}
	if _, enabled := capabilities[MCPAuthoringCapability]; enabled || request.AuthoringWorkspace != "" {
		return prepareMCPAuthoring(ctx, request, capabilities, options)
	}
	planOptions := options.Plan
	environmentPath := planOptions.Environment["AINFRA_PROJECT"]
	if request.ProjectPath != "" && environmentPath != "" &&
		request.ProjectPath != environmentPath {
		return MCPServeSession{}, errors.New("--project conflicts with AINFRA_PROJECT")
	}
	deployment, err := project.Load(project.ResolveOptions{
		WorkingDirectory: planOptions.WorkingDirectory,
		ProjectPath:      request.ProjectPath,
		EnvironmentPath:  environmentPath,
	})
	if err != nil {
		return MCPServeSession{}, fmt.Errorf("load MCP project: %w", err)
	}
	settings, err := resolvePlanConfiguration(PlanRequest{}, deployment.Target.Root, planOptions)
	if err != nil {
		return MCPServeSession{}, fmt.Errorf("resolve MCP configuration: %w", err)
	}
	doctorOptions := options.Doctor
	doctorOptions.Environment = cloneEnvironment(doctorOptions.Environment)
	delete(doctorOptions.Environment, "AINFRA_PROJECT")
	environment, err := DoctorEnvironment(ctx, DoctorEnvironmentRequest{
		ProjectPath: deployment.Target.Root, NonInteractive: true,
	}, doctorOptions)
	if err != nil {
		return MCPServeSession{}, fmt.Errorf("diagnose MCP environment: %w", err)
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	return MCPServeSession{Project: output.Deployment{
		Name: deployment.Metadata.Name,
		Root: deployment.Target.Root,
	}, project: deployment, runsRoot: settings.Paths.Runs, settings: settings,
		cacheRoot: settings.Paths.Cache, environmentDoctor: environment.Result,
		capabilities: capabilities, authorization: options.Authorization, now: now,
		planOptions:     clonePlanHostOptions(planOptions),
		templateOptions: cloneTemplateLockOptions(options.Template)}, nil
}

func cloneTemplateLockOptions(options TemplateLockOptions) TemplateLockOptions {
	options.Environment = cloneEnvironment(options.Environment)
	return options
}

func clonePlanHostOptions(options PlanHostOptions) PlanHostOptions {
	options.Environment = cloneEnvironment(options.Environment)
	options.ParentEnvironment = append([]string(nil), options.ParentEnvironment...)
	return options
}

func validateMCPCapabilities(requested []string) (map[string]struct{}, error) {
	capabilities := make(map[string]struct{}, len(requested))
	for _, capability := range requested {
		switch capability {
		case MCPAuthoringCapability, MCPPlanningCapability, MCPDeploymentCapability, MCPDestructionCapability:
		default:
			return nil, fmt.Errorf("unsupported MCP capability %q", capability)
		}
		if _, duplicate := capabilities[capability]; duplicate {
			return nil, fmt.Errorf("duplicate MCP capability %q", capability)
		}
		capabilities[capability] = struct{}{}
	}
	if _, destruction := capabilities[MCPDestructionCapability]; destruction {
		if _, deployment := capabilities[MCPDeploymentCapability]; !deployment {
			return nil, errors.New("MCP destruction capability requires deployment capability")
		}
	}
	return capabilities, nil
}

func cloneEnvironment(source map[string]string) map[string]string {
	cloned := make(map[string]string, len(source))
	for name, value := range source {
		cloned[name] = value
	}
	return cloned
}
