package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/projectious-work/ainfra/internal/ansible"
	"github.com/projectious-work/ainfra/internal/authoring"
	childexec "github.com/projectious-work/ainfra/internal/exec"
	"github.com/projectious-work/ainfra/internal/output"
	"github.com/projectious-work/ainfra/internal/project"
	"github.com/projectious-work/ainfra/internal/security"
	"github.com/projectious-work/ainfra/internal/source"
	"github.com/projectious-work/ainfra/internal/template"
	"github.com/projectious-work/ainfra/internal/tofu"
)

const (
	authoringValidationTimeout = 10 * time.Minute
	maxValidationMessageBytes  = 8 << 10
)

// authoringEnvironment deliberately omits provider credentials: validation
// neither needs nor may use deployment authority.
var authoringEnvironment = []string{"HOME", "PATH", "SSL_CERT_DIR", "SSL_CERT_FILE"}

// MCPAuthoringWorkspace is a snapshot of the startup-bound authoring root.
type MCPAuthoringWorkspace struct {
	Root       string           `json:"root"`
	Repository bool             `json:"repository"`
	Files      []authoring.File `json:"files"`
	Omitted    int              `json:"omitted"`
}

// MCPAuthoringFile is one authored file with its content precondition.
type MCPAuthoringFile struct {
	authoring.File
	Content string `json:"content"`
}

// MCPAuthoringWriteResult records exactly which files were replaced.
type MCPAuthoringWriteResult struct {
	Plan          authoring.Plan   `json:"plan"`
	Written       []string         `json:"written"`
	Authorization MCPAuthorization `json:"authorization"`
}

// MCPAuthoringCheck is one contract or native-tool validation outcome. A
// skipped check is never a pass.
type MCPAuthoringCheck struct {
	Check   string `json:"check"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

// MCPAuthoringValidation is a non-mutating validation report. Complete is
// true only when no required check failed or was skipped.
type MCPAuthoringValidation struct {
	Template          string              `json:"template,omitempty"`
	Deployment        string              `json:"deployment,omitempty"`
	Complete          bool                `json:"complete"`
	Checks            []MCPAuthoringCheck `json:"checks"`
	GeneratedLockFile string              `json:"generatedLockFile,omitempty"`
}

func prepareMCPAuthoring(ctx context.Context, request MCPServeRequest,
	capabilities map[string]struct{}, options MCPServeOptions,
) (MCPServeSession, error) {
	_, enabled := capabilities[MCPAuthoringCapability]
	switch {
	case request.AuthoringWorkspace == "":
		return MCPServeSession{}, errors.New("MCP authoring capability requires --authoring-workspace")
	case !enabled || len(capabilities) != 1:
		return MCPServeSession{}, errors.New("--authoring-workspace requires exactly the authoring capability")
	case request.ProjectPath != "":
		return MCPServeSession{}, errors.New("--project conflicts with --authoring-workspace")
	case options.Plan.Environment["AINFRA_PROJECT"] != "":
		return MCPServeSession{}, errors.New("AINFRA_PROJECT conflicts with --authoring-workspace")
	}
	selected := request.AuthoringWorkspace
	if !filepath.IsAbs(selected) {
		selected = filepath.Join(options.Plan.WorkingDirectory, selected)
	}
	workspace, err := authoring.Open(selected)
	if err != nil {
		return MCPServeSession{}, err
	}
	// The workspace is agent-writable, so it never contributes configuration.
	settings, err := resolvePlanConfiguration(PlanRequest{}, "", options.Plan)
	if err != nil {
		return MCPServeSession{}, fmt.Errorf("resolve MCP configuration: %w", err)
	}
	doctorOptions := options.Doctor
	doctorOptions.Environment = cloneEnvironment(doctorOptions.Environment)
	doctorOptions.WorkingDirectory = string(filepath.Separator)
	environment, err := DoctorEnvironmentContext(ctx, DoctorEnvironmentRequest{NonInteractive: true}, doctorOptions)
	if err != nil {
		return MCPServeSession{}, fmt.Errorf("diagnose MCP environment: %w", err)
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	return MCPServeSession{Project: output.Deployment{Name: "authoring", Root: workspace.Root()},
		workspace: &workspace, settings: settings, environmentDoctor: environment.Result,
		capabilities: capabilities, authorization: options.Authorization, now: now,
		runsRoot: settings.Paths.Runs, planOptions: clonePlanHostOptions(options.Plan)}, nil
}

// DeploymentBound reports whether the session serves one deployment rather
// than an authoring workspace.
func (session MCPServeSession) DeploymentBound() bool { return session.workspace == nil }

func (session MCPServeSession) authoringWorkspace() (authoring.Workspace, error) {
	if session.workspace == nil || !session.CapabilityEnabled(MCPAuthoringCapability) {
		return authoring.Workspace{}, errors.New("MCP authoring capability is not enabled")
	}
	return *session.workspace, nil
}

// InspectAuthoring lists authored files and their content preconditions.
func (session MCPServeSession) InspectAuthoring() (MCPAuthoringWorkspace, error) {
	workspace, err := session.authoringWorkspace()
	if err != nil {
		return MCPAuthoringWorkspace{}, err
	}
	files, omitted, err := workspace.List()
	if err != nil {
		return MCPAuthoringWorkspace{}, err
	}
	return MCPAuthoringWorkspace{Root: workspace.Root(), Repository: source.InRepository(workspace.Root()),
		Files: files, Omitted: omitted}, nil
}

// ReadAuthoring returns one authored file.
func (session MCPServeSession) ReadAuthoring(path string) (MCPAuthoringFile, error) {
	workspace, err := session.authoringWorkspace()
	if err != nil {
		return MCPAuthoringFile{}, err
	}
	file, content, err := workspace.Read(path)
	return MCPAuthoringFile{File: file, Content: content}, err
}

// PlanAuthoring previews one exact change set without writing it.
func (session MCPServeSession) PlanAuthoring(changes []authoring.Change) (authoring.Plan, error) {
	workspace, err := session.authoringWorkspace()
	if err != nil {
		return authoring.Plan{}, err
	}
	return workspace.Preview(changes)
}

// WriteAuthoringAuthorized writes one independently approved change set.
func (session MCPServeSession) WriteAuthoringAuthorized(ctx context.Context,
	request MCPExecutionRequest, changes []authoring.Change,
) (MCPAuthoringWriteResult, error) {
	if err := request.validate(); err != nil {
		return MCPAuthoringWriteResult{}, err
	}
	workspace, err := session.authoringWorkspace()
	if err != nil {
		return MCPAuthoringWriteResult{}, err
	}
	var (
		authorization MCPAuthorization
		finish        func(error) error
	)
	plan, written, err := workspace.Commit(request.PlanID, changes, func(plan authoring.Plan) error {
		verified, err := VerifyMCPAuthorization(ctx, session.authorization, MCPMutationAuthorizationRequest{
			Approval: request.Approval, ProjectRoot: workspace.Root(), Operation: "authoring-write",
			PlanID: plan.PlanID, PlanDigest: plan.PlanDigest, Intent: "authoring-write",
			Caller: request.Caller}, session.now())
		if err != nil {
			return err
		}
		authorization = verified
		finish, err = session.beginLocalOperation(request, "authoring-write", plan.PlanDigest, verified)
		return err
	})
	if finish != nil {
		err = errors.Join(err, finish(err))
	}
	return MCPAuthoringWriteResult{Plan: plan, Written: written, Authorization: authorization}, err
}

// ValidateAuthoring checks a private copy of one template, one deployment, or
// both. It never plans, applies, or writes to the authoring workspace.
func (session MCPServeSession) ValidateAuthoring(ctx context.Context, templateName, deploymentName string) (MCPAuthoringValidation, error) {
	workspace, err := session.authoringWorkspace()
	if err != nil {
		return MCPAuthoringValidation{}, err
	}
	if templateName == "" && deploymentName == "" {
		return MCPAuthoringValidation{}, errors.New("a template or deployment name is required")
	}
	ctx, cancel := context.WithTimeout(ctx, authoringValidationTimeout)
	defer cancel()
	temporary, err := os.MkdirTemp("", "ainfra-authoring-")
	if err != nil {
		return MCPAuthoringValidation{}, fmt.Errorf("create private validation copy: %w", err)
	}
	defer func() { _ = os.RemoveAll(temporary) }()
	copyRoot, err := filepath.EvalSymlinks(temporary)
	if err != nil {
		return MCPAuthoringValidation{}, err
	}
	validation := &authoringValidator{session: session, root: copyRoot, workspaceRoot: workspace.Root(),
		result: MCPAuthoringValidation{Template: templateName, Deployment: deploymentName, Checks: []MCPAuthoringCheck{}}}
	for directory, name := range map[string]string{"templates": templateName, "deployments": deploymentName} {
		if name == "" {
			continue
		}
		if !authoring.ValidName(name) {
			return MCPAuthoringValidation{}, fmt.Errorf("invalid name %q", name)
		}
		if err := workspace.Export(directory+"/"+name, copyRoot); err != nil {
			return MCPAuthoringValidation{}, fmt.Errorf("copy authored files: %w", err)
		}
	}
	if templateName != "" {
		validation.template(ctx, templateName)
	}
	if deploymentName != "" {
		validation.deployment(deploymentName)
	}
	if err := ctx.Err(); err != nil {
		return MCPAuthoringValidation{}, err
	}
	validation.result.Complete = true
	for _, check := range validation.result.Checks {
		if check.Status != "pass" && check.Check != "ansible.convergence" {
			validation.result.Complete = false
		}
	}
	return validation.result, nil
}

type authoringValidator struct {
	session             MCPServeSession
	root, workspaceRoot string
	result              MCPAuthoringValidation
}

func (validator *authoringValidator) record(check, status, message string) {
	message = strings.ReplaceAll(message, validator.root, "<workspace>")
	message = strings.ReplaceAll(message, validator.workspaceRoot, "<workspace>")
	message = strings.TrimSpace(security.RedactString(message, nil))
	if len(message) > maxValidationMessageBytes {
		message = strings.ToValidUTF8(message[:maxValidationMessageBytes], "") + "\n[truncated]"
	}
	validator.result.Checks = append(validator.result.Checks, MCPAuthoringCheck{Check: check, Status: status, Message: message})
}

func (validator *authoringValidator) finish(check string, diagnostics string, err error) bool {
	if err != nil {
		validator.record(check, "fail", strings.TrimSpace(diagnostics+"\n"+err.Error()))
		return false
	}
	validator.record(check, "pass", "")
	return true
}

func (validator *authoringValidator) skip(reason string, checks ...string) {
	for _, check := range checks {
		validator.record(check, "skipped", reason)
	}
}

func (validator *authoringValidator) template(ctx context.Context, name string) {
	relative := filepath.Join("templates", name)
	contract, err := template.Load(filepath.Join(validator.root, relative))
	if !validator.finish("template.contract", "", err) {
		validator.skip("The template contract must pass first.",
			"tofu.format", "tofu.init", "tofu.lockfile", "tofu.validate", "ansible.syntax")
		return
	}
	validator.tofu(ctx, filepath.Join(relative, filepath.FromSlash(contract.Tofu.Directory)))
	if contract.Ansible == nil {
		return
	}
	validator.ansible(ctx, filepath.Join(relative, filepath.FromSlash(contract.Ansible.Directory)), contract.Ansible.Playbook)
	validator.skip("Convergence needs configured hosts; verify it in the deployment session.", "ansible.convergence")
}

func (validator *authoringValidator) tofu(ctx context.Context, directory string) {
	executable, environment, err := validator.tool(validator.session.settings.Executables.Tofu, "tofu", nil)
	if err != nil {
		validator.skip(err.Error(), "tofu.format", "tofu.init", "tofu.lockfile", "tofu.validate")
		return
	}
	diagnostics := &truncatingBuffer{remaining: 2 * maxValidationMessageBytes}
	adapter := tofu.Adapter{Executable: executable, Environment: environment,
		EvidenceIO: childexec.IOPolicy{Stdout: diagnostics, Stderr: diagnostics}}
	_, err = adapter.FormatCheck(ctx, validator.root, directory)
	validator.finish("tofu.format", diagnostics.take(), err)
	lockPath := filepath.Join(validator.root, directory, ".terraform.lock.hcl")
	before, _ := os.ReadFile(lockPath) // #nosec G304 -- fixed name in the private copy.
	_, err = adapter.InitWithoutBackend(ctx, validator.root, directory)
	if !validator.finish("tofu.init", diagnostics.take(), err) {
		validator.skip("OpenTofu initialization must pass first.", "tofu.lockfile", "tofu.validate")
		return
	}
	after, _ := os.ReadFile(lockPath) // #nosec G304 -- fixed name in the private copy.
	if bytes.Equal(before, after) {
		validator.record("tofu.lockfile", "pass", "")
	} else {
		validator.record("tofu.lockfile", "fail",
			"Provider selections are not locked. Review generatedLockFile and author it as .terraform.lock.hcl.")
		validator.result.GeneratedLockFile = string(after)
	}
	_, err = adapter.Validate(ctx, validator.root, directory)
	validator.finish("tofu.validate", diagnostics.take(), err)
}

func (validator *authoringValidator) ansible(ctx context.Context, directory, playbook string) {
	executable, environment, err := validator.tool("", "ansible-playbook", map[string]string{
		"ANSIBLE_LOCAL_TEMP": filepath.Join(validator.root, "ansible-temp"), "ANSIBLE_NOCOLOR": "1",
		"ANSIBLE_RETRY_FILES_ENABLED": "0", "LC_ALL": "C.UTF-8"})
	if err != nil {
		validator.skip(err.Error(), "ansible.syntax")
		return
	}
	diagnostics := &truncatingBuffer{remaining: 2 * maxValidationMessageBytes}
	_, err = (ansible.Adapter{Executable: executable, Environment: environment}).SyntaxCheck(ctx,
		validator.root, directory, playbook, childexec.IOPolicy{Stdout: diagnostics, Stderr: diagnostics})
	validator.finish("ansible.syntax", diagnostics.take(), err)
}

func (validator *authoringValidator) deployment(name string) {
	relative := filepath.Join("deployments", name)
	deployment, err := project.Load(project.ResolveOptions{ProjectPath: filepath.Join(validator.root, relative)})
	if !validator.finish("deployment.contract", "", err) {
		validator.skip("The deployment contract must pass first.", "deployment.source")
		return
	}
	reference, err := source.Parse(deployment.Template.Source, deployment.Template.Ref)
	if err == nil && reference.Kind != source.KindLocal {
		validator.skip("Remote sources are resolved by template lock, not during authoring.", "deployment.source")
		return
	}
	if err == nil {
		_, err = source.ResolveLocal(reference, filepath.Join(validator.workspaceRoot, relative))
	}
	validator.finish("deployment.source", "", err)
}

func (validator *authoringValidator) tool(configured, name string, explicit map[string]string) (
	security.Executable, security.Environment, error,
) {
	path := configured
	if path == "" {
		found, err := exec.LookPath(name)
		if err != nil {
			return security.Executable{}, security.Environment{}, fmt.Errorf("%s was not found on PATH", name)
		}
		path = found
	}
	executable, err := security.ResolveExecutable(path)
	if err != nil {
		return security.Executable{}, security.Environment{}, fmt.Errorf("%s cannot be used: %w", name, err)
	}
	environment, err := security.BuildEnvironment(validator.session.planOptions.ParentEnvironment,
		authoringEnvironment, explicit)
	return executable, environment, err
}

// truncatingBuffer bounds child diagnostics without failing the child.
type truncatingBuffer struct {
	mu        sync.Mutex
	contents  bytes.Buffer
	remaining int
}

func (buffer *truncatingBuffer) Write(contents []byte) (int, error) {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	if available := buffer.remaining - buffer.contents.Len(); available > 0 {
		buffer.contents.Write(contents[:min(len(contents), available)])
	}
	return len(contents), nil
}

func (buffer *truncatingBuffer) take() string {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	defer buffer.contents.Reset()
	return strings.ToValidUTF8(buffer.contents.String(), "")
}
