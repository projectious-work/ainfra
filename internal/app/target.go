package app

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/projectious-work/ainfra/internal/config"
	"github.com/projectious-work/ainfra/internal/credential"
	"github.com/projectious-work/ainfra/internal/handover"
	"github.com/projectious-work/ainfra/internal/inventory"
	lockfile "github.com/projectious-work/ainfra/internal/lock"
	"github.com/projectious-work/ainfra/internal/output"
	"github.com/projectious-work/ainfra/internal/project"
	"github.com/projectious-work/ainfra/internal/reconcile"
	runstate "github.com/projectious-work/ainfra/internal/run"
	"github.com/projectious-work/ainfra/internal/security"
	"github.com/projectious-work/ainfra/internal/template"
)

const (
	handoverFileLimit = 16 << 20
	policyFileLimit   = 1 << 20
)

// TargetExportRequest selects one exact run and a new directory.
type TargetExportRequest struct {
	ArtifactRequest
	Directory string
}

// TargetVerifyRequest selects a handover and the policy of its consumer.
type TargetVerifyRequest struct{ Directory, Policy string }

// handoverDraft holds the documents of one run. A reason states why the run
// has no targets.
type handoverDraft struct {
	reason   string
	files    handover.Files
	document handover.Document
	// manifest is set only before the first export.
	manifest []byte
	root     string
}

// ExportTarget writes the handover of one exact run into a new directory.
func ExportTarget(ctx context.Context, request TargetExportRequest, options PlanHostOptions) (output.TargetExport, error) {
	if request.RunID == "" {
		return output.TargetExport{}, errors.New("--run requires an exact applied run ID")
	}
	environmentPath := options.Environment["AINFRA_PROJECT"]
	if request.Target != "" && (request.ProjectPath != "" || environmentPath != "") {
		return output.TargetExport{}, errors.New("deployment TARGET conflicts with another project selection")
	}
	deployment, err := project.Load(project.ResolveOptions{WorkingDirectory: options.WorkingDirectory,
		ExplicitPath: request.Target, ProjectPath: request.ProjectPath, EnvironmentPath: environmentPath})
	if err != nil {
		return output.TargetExport{}, fmt.Errorf("load deployment contract: %w", err)
	}
	settings, err := resolvePlanConfiguration(PlanRequest{ConfigPath: request.ConfigPath}, deployment.Target.Root, options)
	if err != nil {
		return output.TargetExport{}, fmt.Errorf("resolve export configuration: %w", err)
	}
	draft, unlock, err := prepareHandover(deployment, settings, request.RunID)
	if err != nil {
		return output.TargetExport{}, err
	}
	defer func() { _ = unlock() }()
	result := output.TargetExport{RunID: request.RunID, Applicability: "applicable",
		Deployment: output.Deployment{Name: deployment.Metadata.Name, Root: deployment.Target.Root}}
	if draft.reason != "" {
		result.Applicability, result.Reason = "not-applicable", draft.reason
		return result, nil
	}
	destination, err := exportDestination(request.Directory, options.WorkingDirectory,
		settings.Paths.Runs, deployment.Target.Root)
	if err != nil {
		return output.TargetExport{}, err
	}
	// The key is the last thing to obtain, after every check that can refuse.
	key, err := signingKey(ctx, deployment, settings, options)
	if err != nil {
		return output.TargetExport{}, err
	}
	if key != nil {
		if draft.files.Envelope, err = handover.Sign(draft.files.Provenance, key); err != nil {
			return output.TargetExport{}, err
		}
	}
	if err := draft.retain(); err != nil {
		return output.TargetExport{}, err
	}
	if err := writeHandover(destination, draft.files); err != nil {
		return output.TargetExport{}, err
	}
	signed := key != nil
	result.URI, result.Directory, result.Signed = draft.document.URI, destination, &signed
	result.Documents = targetDocuments(draft.files)
	return result, nil
}

func targetDocuments(files handover.Files) []output.TargetDocument {
	documents := []output.TargetDocument{}
	for _, file := range handoverFiles(&files) {
		if *file.contents != nil {
			documents = append(documents, output.TargetDocument{Name: file.name, Digest: handover.Hash(*file.contents)})
		}
	}
	return documents
}

type handoverFile struct {
	name     string
	contents *[]byte
	optional bool
}

func handoverFiles(files *handover.Files) []handoverFile {
	return []handoverFile{{handover.ResultFile, &files.Result, false}, {handover.TargetFile, &files.Target, false},
		{handover.ProvenanceFile, &files.Provenance, false}, {handover.EnvelopeFile, &files.Envelope, true}}
}

// prepareHandover verifies the run without starting a program and creates its
// documents, or returns those of the first export. The caller releases the
// operation lock of the deployment.
func prepareHandover(deployment project.Deployment, settings config.Settings, runID string) (
	draft handoverDraft, unlock func() error, err error,
) {
	unlock, err = (reconcile.FileLocker{}).Lock(deployment.Target.Root, project.ManifestName)
	if err != nil {
		return handoverDraft{}, nil, fmt.Errorf("acquire deployment operation lock: %w", err)
	}
	defer func() {
		if err != nil {
			_ = unlock()
			unlock = nil
		}
	}()
	lockPath := filepath.Join(deployment.Target.Root, lockfile.Filename)
	lock, err := lockfile.Read(lockPath)
	if err != nil {
		return handoverDraft{}, unlock, fmt.Errorf("read template lock: %w", err)
	}
	contract, err := template.LoadMaterialized(filepath.Join(settings.Paths.Cache, "templates", "sha256",
		strings.TrimPrefix(lock.Template.Digest, "sha256:")))
	if err != nil {
		return handoverDraft{}, unlock, fmt.Errorf("load locked template: %w", err)
	}
	reviewed, err := reviewWithoutExecution(deployment, settings, lock, runID)
	if err != nil {
		return handoverDraft{}, unlock, err
	}
	if err := requireCurrentRun(settings.Paths.Runs, runID, deployment.Metadata.Name); err != nil {
		return handoverDraft{}, unlock, err
	}
	if contract.Inventory == "none" {
		return handoverDraft{reason: "template declares inventory mode none"}, unlock, nil
	}
	history, err := handoverStages(reviewed.Root, contract.Ansible != nil)
	if err != nil {
		return handoverDraft{}, unlock, err
	}
	draft = handoverDraft{root: reviewed.Root}
	if draft.files.Result, err = readPrivateArtifact(reviewed.Root, "output.json", handoverFileLimit); err != nil {
		return handoverDraft{}, unlock, fmt.Errorf("read validated output: %w", err)
	}
	standard, err := inventory.Parse(draft.files.Result)
	if err != nil {
		return handoverDraft{}, unlock, fmt.Errorf("revalidate retained output: %w", err)
	}
	if standard.SchemaVersion != inventory.SchemaVersion2 {
		return handoverDraft{reason: "the result of the run has schema version 1 and no targets"}, unlock, nil
	}
	retained, err := runstate.ReadHandover(reviewed.Root,
		handover.TargetFile, handover.ProvenanceFile, runstate.EvidenceManifest)
	if err != nil {
		return handoverDraft{}, unlock, handover.Fail(handover.CodeReplaced, "%s", err)
	}
	predicate, err := recordedPredicate(reviewed, lockPath, latestStages(history))
	if err != nil {
		return handoverDraft{}, unlock, err
	}
	if retained != nil {
		err = draft.reuse(retained, predicate, history)
	} else {
		err = draft.create(standard.Targets, predicate)
	}
	return draft, unlock, err
}

// reviewWithoutExecution verifies the bindings of the run like 'ainfra
// output'. The digest of OpenTofu proves its version without starting it.
func reviewWithoutExecution(deployment project.Deployment, settings config.Settings,
	lock lockfile.Document, runID string,
) (runstate.Reviewed, error) {
	path := settings.Executables.Tofu
	if path == "" {
		var err error
		if path, err = exec.LookPath("tofu"); err != nil {
			return runstate.Reviewed{}, fmt.Errorf("discover OpenTofu executable: %w", err)
		}
	}
	executable, err := security.ResolveExecutable(path)
	if err != nil {
		return runstate.Reviewed{}, fmt.Errorf("validate OpenTofu executable: %w", err)
	}
	reviewed, err := runstate.LoadReviewed(runstate.ReviewOptions{ID: runID, RunsRoot: settings.Paths.Runs,
		CacheRoot: settings.Paths.Cache, Deployment: deployment, Lock: lock, Executable: executable})
	if err != nil {
		return runstate.Reviewed{}, fmt.Errorf("reverify applied run: %w", err)
	}
	return reviewed, nil
}

// handoverStages returns the evidence of every execution of a stage, in order,
// and refuses a run whose stages did not all succeed.
func handoverStages(root string, playbook bool) ([]handover.Stage, error) {
	events, err := runstate.ReadEvents(root)
	if err != nil {
		return nil, handover.Fail(handover.CodeEvidence, "the events of the run cannot be read: %s", err)
	}
	outcomes := map[string]string{}
	for _, event := range events {
		outcomes[event.Operation] = event.State
	}
	for _, state := range outcomes {
		if state != "succeeded" && state != "failed" {
			return nil, handover.Fail(handover.CodeInspection, "the outcome of the run is unknown and requires inspection")
		}
	}
	required := []string{"apply", "output"}
	if playbook {
		required = append(required, "configure", "configure-check")
	}
	for _, operation := range append(slices.Sorted(maps.Keys(outcomes)), required...) {
		if outcomes[operation] != "succeeded" {
			return nil, handover.Fail(handover.CodeEvidence, "the stage %s of the run did not succeed", operation)
		}
	}
	records, err := runstate.ReadStages(root)
	if err != nil {
		return nil, handover.Fail(handover.CodeEvidence, "%s", err)
	}
	var history []handover.Stage
	for _, record := range records {
		stage, err := convertStage(record)
		if err != nil {
			return nil, handover.Fail(handover.CodeEvidence, "the evidence of the stage %s is invalid", record.Operation)
		}
		history = append(history, stage)
	}
	stages := latestStages(history)
	for operation := range outcomes {
		if !slices.ContainsFunc(stages, func(stage handover.Stage) bool {
			return stage.Operation == operation && stage.State == "succeeded"
		}) {
			return nil, handover.Fail(handover.CodeEvidence,
				"the run has no evidence of the tools of the stage %s; an older ainfra version may have executed it", operation)
		}
	}
	return history, nil
}

// latestStages keeps the last execution of every stage. Collecting output
// again repeats a stage.
func latestStages(history []handover.Stage) []handover.Stage {
	var stages []handover.Stage
	for _, stage := range history {
		stages = slices.DeleteFunc(stages, func(other handover.Stage) bool { return other.Operation == stage.Operation })
		stages = append(stages, stage)
	}
	return stages
}

func convertStage(record runstate.StageRecord) (handover.Stage, error) {
	started, startErr := time.Parse(time.RFC3339Nano, record.StartedAt)
	finished, finishErr := time.Parse(time.RFC3339Nano, record.FinishedAt)
	stage := handover.Stage{Operation: record.Operation, State: record.State,
		StartedAt: handover.Timestamp(started), FinishedAt: handover.Timestamp(finished),
		Ainfra: handover.Tool(record.Ainfra)}
	if record.Engine != nil {
		engine := handover.Tool(*record.Engine)
		stage.Engine = &engine
	}
	return stage, errors.Join(startErr, finishErr)
}

// requireCurrentRun refuses a run that a later apply or destroy of the same
// deployment replaced, whatever the outcome of that operation was.
func requireCurrentRun(runsRoot, runID, deployment string) error {
	applied, err := infrastructureStart(filepath.Join(runsRoot, runID))
	if err != nil {
		return handover.Fail(handover.CodeEvidence, "the events of the run cannot be read: %s", err)
	}
	if applied.IsZero() {
		return nil // Nothing to replace. The check of the stages refuses this run.
	}
	entries, err := os.ReadDir(runsRoot)
	if err != nil {
		return fmt.Errorf("read retained runs: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || entry.Name() == runID {
			continue
		}
		root := filepath.Join(runsRoot, entry.Name())
		started, err := infrastructureStart(root)
		if err == nil && (started.IsZero() || started.Before(applied)) {
			continue
		}
		var record runstate.PlanRecord
		if readErr := readStrictArtifact(root, "plan-record.json", &record); readErr == nil &&
			record.Deployment.Name != deployment {
			continue
		} else if err != nil || readErr != nil {
			return handover.Fail(handover.CodeReplaced,
				"the run %s cannot be read, so it is unknown whether it replaced this run", entry.Name())
		}
		return handover.Fail(handover.CodeReplaced, "the later run %s changed the infrastructure", entry.Name())
	}
	return nil
}

// infrastructureStart returns when a run started to change infrastructure, or
// the zero time when it never did.
func infrastructureStart(root string) (time.Time, error) {
	events, err := runstate.ReadEvents(root)
	if err != nil {
		return time.Time{}, err
	}
	for _, event := range events {
		if event.State == "started" && (event.Operation == "apply" || event.Operation == "destroy") {
			return time.Parse(time.RFC3339Nano, event.OccurredAt)
		}
	}
	return time.Time{}, nil
}

func recordedPredicate(reviewed runstate.Reviewed, lockPath string, stages []handover.Stage) (handover.Predicate, error) {
	record := reviewed.Record
	lock, err := os.ReadFile(lockPath) // #nosec G304 -- the fixed lock file of the selected deployment.
	if err != nil {
		return handover.Predicate{}, fmt.Errorf("read template lock: %w", err)
	}
	planRecord, err := readPrivateArtifact(reviewed.Root, "plan-record.json", 1<<20)
	if err != nil {
		return handover.Predicate{}, fmt.Errorf("read plan record: %w", err)
	}
	var run runstate.RunRecord
	if err := readStrictArtifact(reviewed.Root, "run.json", &run); err != nil {
		return handover.Predicate{}, fmt.Errorf("read run record: %w", err)
	}
	planned, err := time.Parse(time.RFC3339, run.CreatedAt)
	if err != nil {
		return handover.Predicate{}, handover.Fail(handover.CodeEvidence, "the time of the plan is invalid")
	}
	predicate := handover.Predicate{Deployment: handover.Named(record.Deployment),
		Lock: handover.Digest{Digest: handover.Hash(lock)}, Template: handover.Template(record.Template),
		Inputs: make([]handover.Input, len(record.Inputs)),
		Plan: handover.Plan{ID: record.RunID, Intent: record.Intent, Digest: record.Plan.Digest,
			RecordDigest: handover.Hash(planRecord)},
		Run: handover.Run{ID: record.RunID, Operation: "apply", State: "succeeded",
			PlannedAt: handover.Timestamp(planned)}}
	for index, input := range record.Inputs {
		predicate.Inputs[index] = handover.Input(input)
	}
	setStages(&predicate, stages)
	return predicate, nil
}

// setStages also derives the times of the run from its stages.
func setStages(predicate *handover.Predicate, stages []handover.Stage) {
	predicate.Stages = stages
	for _, stage := range stages {
		if stage.Operation == "apply" {
			predicate.Run.AppliedAt = stage.FinishedAt
		}
		predicate.Run.CompletedAt = stage.FinishedAt
	}
}

// create builds the documents of the first export.
func (draft *handoverDraft) create(targets map[string]inventory.Target, predicate handover.Predicate) error {
	manifest, count, err := runstate.BuildEvidenceManifest(draft.root)
	if err != nil {
		return handover.Fail(handover.CodeEvidence, "the evidence of the run cannot be listed: %s", err)
	}
	draft.manifest = manifest
	predicate.Evidence = handover.Evidence{Files: count, Digest: handover.Hash(manifest)}
	draft.document = handover.Describe(draft.files.Result, targets, predicate.Deployment, predicate.Run)
	if draft.files.Target, err = handover.Encode(draft.document); err != nil {
		return err
	}
	draft.files.Provenance, err = handover.Encode(
		handover.Attest(draft.files.Result, draft.files.Target, predicate))
	if err != nil {
		return err
	}
	if _, err := draft.files.Read(); err != nil {
		return fmt.Errorf("validate the new handover: %w", err)
	}
	return nil
}

// reuse accepts the documents of the first export only when they still
// describe this run. Stages that were repeated after the first export do not
// change it, so its stages must be those of an earlier point of the history.
func (draft *handoverDraft) reuse(retained map[string][]byte, current handover.Predicate,
	history []handover.Stage,
) error {
	draft.files.Target, draft.files.Provenance = retained[handover.TargetFile], retained[handover.ProvenanceFile]
	content, err := draft.files.Read()
	if err != nil {
		return handover.Fail(handover.CodeReplaced, "the retained handover changed: %s", err)
	}
	recorded, manifest := content.Statement.Predicate, retained[runstate.EvidenceManifest]
	known := false
	for end := len(history); end > 0 && !known; end-- {
		setStages(&current, latestStages(history[:end]))
		known = recorded.Run == current.Run && reflect.DeepEqual(recorded.Stages, current.Stages)
	}
	if !known || recorded.Deployment != current.Deployment || recorded.Template != current.Template ||
		recorded.Plan != current.Plan ||
		!slices.Equal(recorded.Inputs, current.Inputs) ||
		recorded.Evidence.Digest != handover.Hash(manifest) ||
		recorded.Evidence.Files != strings.Count(string(manifest), "\n") {
		return handover.Fail(handover.CodeReplaced, "the retained handover does not match the run")
	}
	draft.document = content.Target
	return nil
}

// retain stores the documents of the first export in the run.
func (draft *handoverDraft) retain() error {
	if draft.manifest == nil {
		return nil
	}
	if err := runstate.RetainHandover(draft.root, map[string][]byte{
		handover.TargetFile: draft.files.Target, handover.ProvenanceFile: draft.files.Provenance,
		runstate.EvidenceManifest: draft.manifest}); err != nil {
		return fmt.Errorf("retain the handover: %w", err)
	}
	return nil
}

// signingKey obtains the configured key, or nil when signing is off.
func signingKey(ctx context.Context, deployment project.Deployment, settings config.Settings,
	options PlanHostOptions,
) (ed25519.PrivateKey, error) {
	if settings.SigningProfile == "" {
		return nil, nil
	}
	if err := checkCredentialConfiguration(deployment, settings.Credentials); err != nil {
		return nil, err
	}
	value, err := credential.Value(ctx, settings.SigningProfile, settings.Credentials.Profiles,
		credential.Host{Parent: options.ParentEnvironment, SOPSPath: settings.Executables.SOPS,
			RunsRoot: settings.Paths.Runs, DeploymentRoot: deployment.Target.Root, Redactor: options.Redactor})
	if errors.Is(err, credential.ErrDynamic) {
		return nil, handover.Fail(handover.CodeKey, "the signing profile must not use a dynamic secret")
	}
	if err != nil {
		return nil, err
	}
	return handover.ParseSigningKey(value)
}

func absolutePath(path, working string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(working, path)
}

func exportDestination(directory, working string, forbidden ...string) (string, error) {
	path := absolutePath(directory, working)
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", handover.Fail(handover.CodeDestination, "the parent of the destination does not exist")
	}
	destination := filepath.Join(parent, filepath.Base(path))
	for _, root := range forbidden {
		if credential.Within(root, destination) {
			return "", handover.Fail(handover.CodeDestination,
				"the destination must be outside the deployment and the run storage")
		}
	}
	if _, err := os.Lstat(destination); !errors.Is(err, os.ErrNotExist) {
		return "", handover.Fail(handover.CodeDestination, "the destination already exists or cannot be inspected")
	}
	return destination, nil
}

// writeHandover makes the complete directory visible in one step.
func writeHandover(destination string, files handover.Files) (err error) {
	staging, err := os.MkdirTemp(filepath.Dir(destination), ".ainfra-handover-")
	if err != nil {
		return handover.Fail(handover.CodeDestination, "the parent of the destination is not a writable directory")
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(staging))
		}
	}()
	for _, file := range handoverFiles(&files) {
		if *file.contents == nil {
			continue
		}
		if err := runstate.WritePrivateFile(staging, file.name, *file.contents); err != nil {
			return fmt.Errorf("write %s: %w", file.name, err)
		}
	}
	if err := os.Rename(staging, destination); err != nil {
		return handover.Fail(handover.CodeDestination, "the destination cannot be created")
	}
	return nil
}

// VerifyTarget checks a handover against the policy of its consumer. It needs
// no deployment, run storage, network, or credential.
func VerifyTarget(request TargetVerifyRequest, options PlanHostOptions) (output.TargetVerification, error) {
	directory := absolutePath(request.Directory, options.WorkingDirectory)
	policy, err := readPolicy(absolutePath(request.Policy, options.WorkingDirectory), directory)
	if err != nil {
		return output.TargetVerification{}, err
	}
	files, err := readHandoverDirectory(directory)
	if err != nil {
		return output.TargetVerification{}, err
	}
	now := time.Now
	if options.Now != nil {
		now = options.Now
	}
	verdict, err := policy.Verify(files, now())
	if err != nil {
		return output.TargetVerification{}, err
	}
	document := verdict.Content.Target
	result := output.TargetVerification{URI: document.URI, Deployment: document.Deployment.Name,
		RunID: document.Run.ID, Trust: "unsigned", Signers: verdict.Signers,
		CompletedAt: document.Run.CompletedAt, Targets: []output.TargetSummary{}}
	if len(verdict.Signers) > 0 {
		result.Trust = "signed"
	}
	for _, name := range slices.Sorted(maps.Keys(document.Targets)) {
		result.Targets = append(result.Targets, output.TargetSummary{Name: name,
			Capabilities: document.Targets[name].Capabilities})
	}
	return result, nil
}

func readPolicy(path, directory string) (handover.Policy, error) {
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return handover.Policy{}, handover.Fail(handover.CodeInvalid, "the policy file does not exist")
	}
	if credential.Within(directory, canonical) || credential.Within(directory, path) {
		return handover.Policy{}, handover.Fail(handover.CodeInvalid, "the policy must not come from the handover")
	}
	contents, err := credential.ReadTrustedFile(canonical, policyFileLimit)
	if err != nil {
		return handover.Policy{}, handover.Fail(handover.CodeInvalid,
			"the policy must be a readable regular file of the current user or root that nobody else can write")
	}
	return handover.ParsePolicy(contents)
}

func readHandoverDirectory(directory string) (handover.Files, error) {
	invalid := func(format string, arguments ...any) (handover.Files, error) {
		return handover.Files{}, handover.Fail(handover.CodeInvalid, format, arguments...)
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return invalid("the handover directory cannot be read")
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return invalid("the handover directory cannot be read")
	}
	defer func() { _ = root.Close() }()
	var files handover.Files
	expected := handoverFiles(&files)
	for _, entry := range entries {
		if !slices.ContainsFunc(expected, func(file handoverFile) bool { return file.name == entry.Name() }) {
			return invalid("the handover contains an unexpected file")
		}
	}
	for _, file := range expected {
		if file.optional && !slices.ContainsFunc(entries, func(entry os.DirEntry) bool { return entry.Name() == file.name }) {
			continue
		}
		if *file.contents, err = readHandoverFile(root, file.name); err != nil {
			return invalid("%s is missing, not a regular file, or too large", file.name)
		}
	}
	return files, nil
}

func readHandoverFile(root *os.Root, name string) ([]byte, error) {
	listed, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !listed.Mode().IsRegular() || listed.Size() > handoverFileLimit {
		return nil, errors.New("unsupported file")
	}
	// The mode keeps a pipe that replaced the file from blocking.
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	opened, err := file.Stat()
	if err != nil || !os.SameFile(listed, opened) {
		return nil, errors.Join(errors.New("the file changed"), file.Close())
	}
	contents := make([]byte, opened.Size())
	_, readErr := io.ReadFull(file, contents)
	return contents, errors.Join(readErr, file.Close())
}
