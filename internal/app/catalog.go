package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/projectious-work/ainfra/internal/catalog"
	"github.com/projectious-work/ainfra/internal/config"
	"github.com/projectious-work/ainfra/internal/credential"
	lockfile "github.com/projectious-work/ainfra/internal/lock"
	"github.com/projectious-work/ainfra/internal/output"
	"github.com/projectious-work/ainfra/internal/project"
	"github.com/projectious-work/ainfra/internal/signature"
	"github.com/projectious-work/ainfra/internal/source"
	"github.com/projectious-work/ainfra/internal/template"
)

// CatalogBuildRequest selects the source file of a publisher and a new
// directory. Previous is the last published catalog.
type CatalogBuildRequest struct{ File, Directory, Previous, ConfigPath string }

// CatalogVerifyRequest selects a catalog and the policy of its consumer.
type CatalogVerifyRequest struct{ Directory, Policy string }

// BuildCatalog creates a catalog from exact Git commits. It starts no engine.
func BuildCatalog(ctx context.Context, request CatalogBuildRequest, options PlanHostOptions) (output.CatalogBuild, error) {
	settings, err := resolvePlanConfiguration(PlanRequest{ConfigPath: request.ConfigPath}, "", options)
	if err != nil {
		return output.CatalogBuild{}, catalog.Fail(catalog.CodeInvalid, "resolve the configuration: %s", err)
	}
	contents, err := readSource(absolutePath(request.File, options.WorkingDirectory))
	if err != nil {
		return output.CatalogBuild{}, catalog.Fail(catalog.CodeInvalid, "the source file cannot be read or is too large")
	}
	declared, err := catalog.ParseSource(contents)
	if err != nil {
		return output.CatalogBuild{}, err
	}
	var previous *catalog.Document
	if request.Previous != "" {
		files, err := readCatalogDirectory(absolutePath(request.Previous, options.WorkingDirectory))
		if err != nil {
			return output.CatalogBuild{}, err
		}
		document, _, err := files.Read()
		if err != nil {
			return output.CatalogBuild{}, err
		}
		previous = &document
	}
	if err := declared.Continues(previous); err != nil {
		return output.CatalogBuild{}, err
	}
	destination, err := newDirectory(request.Directory, options.WorkingDirectory)
	if err != nil {
		return output.CatalogBuild{}, catalog.Fail(catalog.CodeDestination, "%s", err)
	}
	entries := make([]catalog.Entry, 0, len(declared.Templates))
	for _, selected := range declared.Templates {
		entry, recorded := selected.Recorded(previous)
		if !recorded {
			if entry, err = acquireEntry(ctx, selected, settings); err != nil {
				return output.CatalogBuild{}, err
			}
		}
		entry.Status, entry.Attestations = selected.State(), selected.Attestations
		entries = append(entries, entry)
	}
	document := declared.Build(entries, currentTime(options.Now))
	if err := document.Follows(previous); err != nil {
		return output.CatalogBuild{}, err
	}
	var files catalog.Files
	if files.Document, err = catalog.Encode(document); err != nil {
		return output.CatalogBuild{}, err
	}
	// The key is the last thing to obtain, after every check that can refuse.
	if files.Envelope, err = signCatalog(ctx, files.Document, settings, options); err != nil {
		return output.CatalogBuild{}, err
	}
	err = writeDirectory(destination, ".ainfra-catalog-", catalogFiles(&files), nil)
	if errors.Is(err, errDestination) {
		return output.CatalogBuild{}, catalog.Fail(catalog.CodeDestination, "%s", err)
	}
	if err != nil {
		return output.CatalogBuild{}, err
	}
	return output.CatalogBuild{Name: document.Name, Sequence: document.Sequence, IssuedAt: document.IssuedAt,
		Directory: destination, Signed: files.Envelope != nil, Digest: catalog.Hash(files.Document),
		Templates: len(entries)}, nil
}

// acquireEntry reads every fact from the content of the exact commit.
func acquireEntry(ctx context.Context, selected catalog.SourceEntry, settings config.Settings) (catalog.Entry, error) {
	reference, err := source.Parse(selected.Source, selected.Ref)
	if err != nil {
		return catalog.Entry{}, catalog.Fail(catalog.CodeInvalid, "the source file is invalid: %s", err)
	}
	acquired, err := acquireHostGit(ctx, reference, settings.Paths.Cache, settings.Executables.Git)
	if err != nil {
		return catalog.Entry{}, fmt.Errorf("acquire %s at %s: %w", reference.Display, selected.Ref, err)
	}
	if acquired.Commit != selected.Commit {
		return catalog.Entry{}, catalog.Fail(catalog.CodeConflict, "%s at %s is commit %s, not %s",
			reference.Display, selected.Ref, acquired.Commit, selected.Commit)
	}
	contract, err := template.LoadMaterialized(acquired.Materialized.Path)
	if err != nil {
		return catalog.Entry{}, fmt.Errorf("validate %s at %s: %w", reference.Display, selected.Ref, err)
	}
	entry := catalog.Entry{Name: contract.Name, Version: contract.Version,
		Description: strings.Join(strings.Fields(contract.Description), " "),
		Source:      selected.Source, Ref: selected.Ref, Commit: acquired.Commit,
		Digest: acquired.Materialized.Digest, Contract: contract.APIVersion,
		Engines: catalog.Engines{OpenTofu: contract.Tofu.Version}, Inventory: contract.Inventory}
	if contract.Ansible != nil {
		entry.Engines.Ansible = contract.Ansible.Version
	}
	return entry, nil
}

// signCatalog returns nil when the operator configured no signing profile.
func signCatalog(ctx context.Context, document []byte, settings config.Settings, options PlanHostOptions) ([]byte, error) {
	profile := settings.Catalog.SigningProfile
	if profile == "" {
		return nil, nil
	}
	for _, path := range settings.Credentials.Files {
		if err := credential.CheckProfileSource(path); err != nil {
			return nil, err
		}
	}
	if settings.Credentials.Failure != nil {
		return nil, settings.Credentials.Failure
	}
	value, err := signingValue(ctx, profile, "", settings, options)
	if errors.Is(err, credential.ErrDynamic) {
		return nil, catalog.Fail(catalog.CodeKey, "the signing profile must not use a dynamic secret")
	}
	if err != nil {
		return nil, err
	}
	key, err := signature.ParseKey(value)
	if err != nil {
		return nil, catalog.Fail(catalog.CodeKey, "%s", err)
	}
	envelope, err := signature.Sign(document, catalog.PayloadType, key)
	if err != nil {
		return nil, catalog.Fail(catalog.CodeKey, "%s", err)
	}
	return envelope, nil
}

func readSource(path string) ([]byte, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	contents, readErr := readDocument(root, filepath.Base(path))
	return contents, errors.Join(readErr, root.Close())
}

func catalogFiles(files *catalog.Files) []documentFile {
	return []documentFile{{catalog.DocumentFile, &files.Document, false}, {catalog.EnvelopeFile, &files.Envelope, true}}
}

// readCatalogDirectory ignores other files, because a catalog usually lies in
// a Git repository.
func readCatalogDirectory(directory string) (catalog.Files, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return catalog.Files{}, catalog.Fail(catalog.CodeInvalid, "the catalog directory cannot be read")
	}
	defer func() { _ = root.Close() }()
	var files catalog.Files
	for _, file := range catalogFiles(&files) {
		contents, err := readDocument(root, file.name)
		if file.optional && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return catalog.Files{}, catalog.Fail(catalog.CodeInvalid,
				"%s is missing, not a regular file, or too large", file.name)
		}
		*file.contents = contents
	}
	return files, nil
}

func verifiedCatalog(directory, policyPath string, now func() time.Time) (catalog.Verified, error) {
	contents, err := readTrustedPolicy(policyPath, directory)
	if err != nil {
		return catalog.Verified{}, catalog.Fail(catalog.CodeInvalid, "%s", err)
	}
	policy, err := catalog.ParsePolicy(contents)
	if err != nil {
		return catalog.Verified{}, err
	}
	files, err := readCatalogDirectory(directory)
	if err != nil {
		return catalog.Verified{}, err
	}
	return policy.Verify(files, currentTime(now))
}

func currentTime(now func() time.Time) time.Time {
	if now == nil {
		return time.Now()
	}
	return now()
}

// VerifyCatalog checks a catalog against the policy of its consumer and lists
// its versions. It needs no deployment, network, or credential.
func VerifyCatalog(request CatalogVerifyRequest, options PlanHostOptions) (output.CatalogVerification, error) {
	verified, err := verifiedCatalog(absolutePath(request.Directory, options.WorkingDirectory),
		absolutePath(request.Policy, options.WorkingDirectory), options.Now)
	if err != nil {
		return output.CatalogVerification{}, err
	}
	return catalogVerification(verified), nil
}

func catalogVerification(verified catalog.Verified) output.CatalogVerification {
	document := verified.Document
	result := output.CatalogVerification{Name: document.Name, Publisher: document.Publisher.Name,
		Sequence: document.Sequence, IssuedAt: document.IssuedAt, Trust: "unsigned", Signers: verified.Signers,
		Templates: make([]output.CatalogTemplate, 0, len(document.Templates))}
	if len(verified.Signers) > 0 {
		result.Trust = "signed"
	}
	contracts := Version(Build{}).SupportedContractVersions.DocumentAPIVersions
	for _, entry := range document.Templates {
		refusals := verified.Refusals(entry)
		result.Templates = append(result.Templates, output.CatalogTemplate{Name: entry.Name,
			Version: entry.Version, Description: entry.Description, Source: entry.Source, Ref: entry.Ref,
			Commit: entry.Commit, Digest: entry.Digest, State: entry.Status.State, Reason: entry.Status.Reason,
			Since: entry.Status.Since, Replacement: entry.Status.Replacement,
			Accepted: len(refusals) == 0, Refusals: refusals,
			Supported: slices.Contains(contracts, entry.Contract),
			Engines:   output.CatalogEngines{OpenTofu: entry.Engines.OpenTofu, Ansible: entry.Engines.Ansible},
			Inventory: entry.Inventory, Attestations: entry.Types()})
	}
	return result
}

// requireListed refuses template content that the configured catalog does not
// allow. Without a configured catalog, every template is allowed.
func requireListed(deployment project.Deployment, settings config.Settings, digest string,
	now func() time.Time,
) error {
	if settings.Catalog.Directory == "" {
		return nil
	}
	if err := checkCredentialSources(deployment, settings.Credentials); err != nil {
		return err
	}
	verified, err := verifiedCatalog(settings.Catalog.Directory, settings.Catalog.Policy, now)
	if err != nil {
		return err
	}
	return verified.Allow(digest)
}

// requireListedLock checks the locked template before any program starts. It
// returns the checked digest, or nothing without a configured catalog.
func requireListedLock(deployment project.Deployment, settings config.Settings, now func() time.Time) (string, error) {
	if settings.Catalog.Directory == "" {
		return "", nil
	}
	lock, err := lockfile.Read(filepath.Join(deployment.Target.Root, lockfile.Filename))
	if err != nil {
		return "", fmt.Errorf("read template lock: %w", err)
	}
	return lock.Template.Digest, requireListed(deployment, settings, lock.Template.Digest, now)
}

func requireListedConfigure(deployment project.Deployment, configPath string, options PlanHostOptions) error {
	settings, err := resolvePlanConfiguration(PlanRequest{ConfigPath: configPath}, deployment.Target.Root, options)
	if err != nil {
		return fmt.Errorf("resolve configure configuration: %w", err)
	}
	_, err = requireListedLock(deployment, settings, options.Now)
	return err
}

// InspectCatalog verifies and lists the catalog that the operator configured.
func (session MCPServeSession) InspectCatalog() (output.CatalogVerification, error) {
	configured := session.settings.Catalog
	if configured.Directory == "" {
		return output.CatalogVerification{}, catalog.Fail(catalog.CodeInvalid,
			"the operator configured no template catalog; every template is allowed")
	}
	if err := checkCredentialSources(session.project, session.settings.Credentials); err != nil {
		return output.CatalogVerification{}, err
	}
	verified, err := verifiedCatalog(configured.Directory, configured.Policy, session.planOptions.Now)
	if err != nil {
		return output.CatalogVerification{}, err
	}
	return catalogVerification(verified), nil
}
