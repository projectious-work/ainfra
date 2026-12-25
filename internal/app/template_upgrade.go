package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/projectious-work/ainfra/internal/config"
	"github.com/projectious-work/ainfra/internal/credential"
	"github.com/projectious-work/ainfra/internal/diagnostic"
	lockfile "github.com/projectious-work/ainfra/internal/lock"
	"github.com/projectious-work/ainfra/internal/migration"
	"github.com/projectious-work/ainfra/internal/output"
	"github.com/projectious-work/ainfra/internal/project"
	"github.com/projectious-work/ainfra/internal/reconcile"
	"github.com/projectious-work/ainfra/internal/source"
	"github.com/projectious-work/ainfra/internal/template"
)

// UpgradeFailure is a refusal that template-upgrade@v1 gives its own code.
type UpgradeFailure struct {
	Code  string
	Next  string
	Cause error
}

func (failure *UpgradeFailure) Error() string { return failure.Cause.Error() }
func (failure *UpgradeFailure) Unwrap() error { return failure.Cause }

// Diagnostic describes the refusal for one command component.
func (failure *UpgradeFailure) Diagnostic(component string) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{Code: failure.Code, Severity: diagnostic.SeverityError,
		Message: failure.Error(), Component: component, NextAction: failure.Next}
}

func bindingRefused(format string, arguments ...any) error {
	return &UpgradeFailure{Code: "AINFRA-E3101", Cause: fmt.Errorf(format, arguments...),
		Next: "Compare --bind with the slots of the template and with spec.credentialBindings in ainfra.yaml."}
}

func editRefused(err error) error {
	if !errors.Is(err, project.ErrUnsafeEdit) {
		return err
	}
	return &UpgradeFailure{Code: "AINFRA-E3102", Cause: err,
		Next: "Add the binding to spec.credentialBindings in ainfra.yaml by hand, and rerun the command without --bind."}
}

// updateTemplate previews or performs the move of a deployment to the template
// that its manifest selects now.
func updateTemplate(ctx context.Context, deployment project.Deployment, request TemplateLockRequest,
	options TemplateLockOptions,
) (output.Template, error) {
	if !request.Preview {
		unlock, err := (reconcile.FileLocker{}).Lock(deployment.Target.Root, project.ManifestName)
		if err != nil {
			return output.Template{}, fmt.Errorf("acquire deployment operation lock: %w", err)
		}
		defer func() { _ = unlock() }()
		// Another operation may have held the lock for a long time.
		if deployment, err = project.Load(project.ResolveOptions{ExplicitPath: deployment.Target.Root}); err != nil {
			return output.Template{}, fmt.Errorf("load deployment contract: %w", err)
		}
	}
	contents, err := project.ReadManifest(deployment.Target)
	if err != nil {
		return output.Template{}, err
	}
	previous := deployment.CredentialBindings
	deployment.CredentialBindings = mergeBindings(previous, request.Bindings)
	result, document, upgrade, err := planTemplateLockMutation(ctx, deployment, options, true)
	if err != nil {
		return output.Template{}, err
	}
	edit, err := planBindings(contents, previous, request.Bindings, upgrade)
	if err != nil {
		return output.Template{}, err
	}
	if edit != nil {
		upgrade.ManifestPatch = edit.Patch()
	}
	result.Upgrade, result.Preview = upgrade, request.Preview
	if request.Preview {
		return result, nil
	}
	if edit != nil {
		if err := edit.Write(deployment.Target.Root); err != nil {
			return output.Template{}, editRefused(err)
		}
	}
	if result.Changed {
		if err := lockfile.Write(filepath.Join(deployment.Target.Root, lockfile.Filename), document); err != nil {
			if edit != nil {
				err = fmt.Errorf("ainfra.yaml already has the new binding, but the lock was not written; repeat the command: %w", err)
			}
			return output.Template{}, err
		}
	}
	return result, nil
}

func mergeBindings(existing, added map[string]string) map[string]string {
	merged := map[string]string{}
	for slot, profile := range added {
		merged[slot] = profile
	}
	for slot, profile := range existing {
		merged[slot] = profile
	}
	return merged
}

func planBindings(contents []byte, existing, added map[string]string,
	upgrade *output.TemplateUpgrade,
) (*project.ManifestEdit, error) {
	if len(added) == 0 {
		return nil, nil
	}
	slots := make([]string, 0, len(added))
	for slot := range added {
		slots = append(slots, slot)
	}
	slices.Sort(slots)
	for _, slot := range slots {
		if current, bound := existing[slot]; bound && current != added[slot] {
			return nil, bindingRefused("the credential %q is already bound to the profile %q", slot, current)
		}
		if slices.ContainsFunc(upgrade.Findings, func(finding migration.Finding) bool {
			return finding.ID == migration.FindingUndeclared && finding.Subject == slot
		}) {
			return nil, bindingRefused("the template declares no credential %q", slot)
		}
	}
	edit, err := project.PlanBindings(contents, added)
	return edit, editRefused(err)
}

// compareTemplates reads the locked template only from the verified cache.
func compareTemplates(deployment project.Deployment, existing, document lockfile.Document,
	candidate template.Contract, options TemplateLockOptions,
) *output.TemplateUpgrade {
	upgrade := &output.TemplateUpgrade{Comparison: "candidate-only",
		From: templateIdentity(existing), To: templateIdentity(document), Ready: true}
	upgrade.To.Name = candidate.Name
	comparison := migration.Comparison{LockedVersion: existing.Template.Version, Candidate: candidate,
		SameContent: existing.Template.Digest == document.Template.Digest,
		Bindings:    deployment.CredentialBindings, Profiles: knownProfiles(options.settings.Credentials)}
	if locked, err := lockedTemplate(options.CacheDirectory, existing.Template.Digest); err == nil {
		upgrade.Comparison, upgrade.From.Name = "complete", locked.Name
		comparison.Locked = &locked
	}
	upgrade.Findings = migration.Compare(comparison)
	upgrade.Ready = !slices.ContainsFunc(upgrade.Findings, func(finding migration.Finding) bool {
		return finding.Action == migration.ActionRequired
	})
	return upgrade
}

func templateIdentity(document lockfile.Document) output.TemplateIdentity {
	return output.TemplateIdentity{Version: document.Template.Version,
		ResolvedRevision: document.Template.Resolved, ContentDigest: document.Template.Digest}
}

func lockedTemplate(cacheRoot, digest string) (template.Contract, error) {
	path := filepath.Join(cacheRoot, "templates", "sha256", strings.TrimPrefix(digest, "sha256:"))
	if err := source.RequirePrivateTree(path); err != nil {
		return template.Contract{}, err
	}
	observed, err := source.TreeDigest(path)
	if err != nil {
		return template.Contract{}, err
	}
	if observed != digest {
		return template.Contract{}, errors.New("cached template differs from the lock")
	}
	return template.LoadMaterialized(path)
}

func knownProfiles(credentials config.Credentials) map[string]credential.Profile {
	if credentials.Profiles == nil {
		return map[string]credential.Profile{}
	}
	return credentials.Profiles
}

// TemplateMigrateRequest selects a local template and its target contract.
type TemplateMigrateRequest struct {
	Source        string
	TargetVersion string
	ConfigPath    string
}

// TemplateMigrate analyzes a local template. The contract has one version, so
// there is no automatic change to write.
func TemplateMigrate(request TemplateMigrateRequest, options TemplateLockOptions) (output.Template, error) {
	refuse := func(err error) (output.Template, error) {
		return output.Template{}, &UpgradeFailure{Code: "AINFRA-E3103", Cause: err,
			Next: "Select the directory of a valid template and --to v1. Check the template with 'ainfra doctor template'."}
	}
	root := request.Source
	if !filepath.IsAbs(root) {
		root = filepath.Join(options.WorkingDirectory, root)
	}
	options, err := resolveTemplateConfiguration(
		TemplateLockRequest{ConfigPath: request.ConfigPath}, "", options)
	if err != nil {
		return output.Template{}, fmt.Errorf("resolve template configuration: %w", err)
	}
	plan, err := migration.Analyze(root, request.TargetVersion)
	if err != nil {
		return refuse(err)
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return refuse(err)
	}
	if credential.Within(filepath.Join(options.CacheDirectory, "templates"), canonical) {
		return refuse(errors.New("a template in the cache cannot be migrated"))
	}
	digest, err := source.TreeDigest(root)
	if err != nil {
		return refuse(err)
	}
	changes := len(plan.Changes)
	return output.Template{Source: root, ResolvedRevision: plan.SourceVersion, ContentDigest: digest,
		TargetContractVersion: plan.TargetVersion, ChangeCount: &changes, Findings: plan.Findings}, nil
}
