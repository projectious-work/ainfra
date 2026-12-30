package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/projectious-work/ainfra/internal/config"
	"github.com/projectious-work/ainfra/internal/credential"
	"github.com/projectious-work/ainfra/internal/evidenceexport"
	"github.com/projectious-work/ainfra/internal/handover"
	"github.com/projectious-work/ainfra/internal/output"
	"github.com/projectious-work/ainfra/internal/project"
	"github.com/projectious-work/ainfra/internal/reconcile"
	runstate "github.com/projectious-work/ainfra/internal/run"
)

// EvidenceExportRequest selects a deployment, a new directory, and optionally
// exact runs. Without runs, it selects all of them.
type EvidenceExportRequest struct {
	Target, ProjectPath, ConfigPath string
	RunIDs                          []string
	Directory                       string
}

// EvidenceVerifyRequest selects an export and the policy of its recipient.
type EvidenceVerifyRequest struct{ Directory, Policy string }

// Limits of evidence.json. A signature stores it in Base64, and an envelope
// must stay below documentFileLimit even with signatures of other tools.
const (
	evidenceLimit    = 12_000_000
	mcpEvidenceLimit = 1 << 20
	// namedRuns limits how many unreadable runs a refusal lists.
	namedRuns = 10
)

// ExportEvidence writes the sanitized evidence of recorded runs into a new
// directory. It changes neither the runs nor the deployment.
func ExportEvidence(ctx context.Context, request EvidenceExportRequest, options PlanHostOptions) (output.EvidenceExport, error) {
	deployment, settings, err := loadEvidenceDeployment(request, options)
	if err != nil {
		return output.EvidenceExport{}, evidenceFailure(evidenceexport.CodeContract, err)
	}
	destination, err := exportDestination(request.Directory, options.WorkingDirectory,
		settings.Paths.Runs, deployment.Target.Root)
	if err != nil {
		return output.EvidenceExport{}, evidenceexport.Translate(err)
	}
	statement, err := collectEvidence(ctx, deployment, settings.Paths.Runs, request.RunIDs, options)
	if err != nil {
		return output.EvidenceExport{}, err
	}
	var files evidenceexport.Files
	if files.Evidence, err = encodeEvidence(statement, evidenceLimit); err != nil {
		return output.EvidenceExport{}, err
	}
	// The key is the last thing to obtain, after every check that can refuse.
	err = writeDirectory(destination, ".ainfra-export-", evidenceFiles(&files), func() error {
		key, err := signingKey(ctx, settings.EvidenceSigningProfile, deployment, settings, options)
		if err != nil || key == nil {
			return err
		}
		files.Envelope, err = handover.Sign(files.Evidence, key)
		return errors.Join(err, ctx.Err())
	})
	if errors.Is(err, errDestination) {
		return output.EvidenceExport{}, evidenceexport.Fail(evidenceexport.CodeDestination, "%s", err)
	}
	if err != nil {
		return output.EvidenceExport{}, evidenceFailure(evidenceexport.CodeStorage, evidenceexport.Translate(err))
	}
	return output.EvidenceExport{Deployment: output.Deployment{Name: deployment.Metadata.Name,
		Root: deployment.Target.Root}, Directory: destination, Selection: statement.Predicate.Selection,
		Signed: files.Envelope != nil, Runs: evidenceCounts(statement.Predicate),
		Documents: exportedDocuments(evidenceFiles(&files))}, nil
}

func loadEvidenceDeployment(request EvidenceExportRequest, options PlanHostOptions) (project.Deployment, config.Settings, error) {
	environmentPath := options.Environment["AINFRA_PROJECT"]
	if request.Target != "" && (request.ProjectPath != "" || environmentPath != "") {
		return project.Deployment{}, config.Settings{}, errors.New("deployment TARGET conflicts with another project selection")
	}
	deployment, err := project.Load(project.ResolveOptions{WorkingDirectory: options.WorkingDirectory,
		ExplicitPath: request.Target, ProjectPath: request.ProjectPath, EnvironmentPath: environmentPath})
	if err != nil {
		return project.Deployment{}, config.Settings{}, fmt.Errorf("load deployment contract: %w", err)
	}
	settings, err := resolvePlanConfiguration(PlanRequest{ConfigPath: request.ConfigPath}, deployment.Target.Root, options)
	if err != nil {
		return project.Deployment{}, config.Settings{}, fmt.Errorf("resolve export configuration: %w", err)
	}
	return deployment, settings, nil
}

// evidenceFailure gives a failure without a code of its own this code.
func evidenceFailure(code string, err error) error {
	var refused refusal
	if failures, _ := credential.Failures(err); len(failures) > 0 || errors.As(err, &refused) {
		return err
	}
	return evidenceexport.Fail(code, "%s", err)
}

func encodeEvidence(statement evidenceexport.Statement, limit int) ([]byte, error) {
	contents, err := handover.Encode(statement)
	if err != nil {
		return nil, evidenceFailure(evidenceexport.CodeStorage, err)
	}
	if len(contents) > limit {
		return nil, evidenceexport.Fail(evidenceexport.CodeSize, "the evidence has %d bytes, more than the limit of %d",
			len(contents), limit)
	}
	return contents, nil
}

func evidenceFiles(files *evidenceexport.Files) []documentFile {
	return []documentFile{{evidenceexport.EvidenceFile, &files.Evidence, false},
		{evidenceexport.EnvelopeFile, &files.Envelope, true}}
}

func evidenceCounts(predicate evidenceexport.Predicate) output.EvidenceRuns {
	return output.EvidenceRuns{Planned: predicate.Count(evidenceexport.OutcomePlanned),
		Succeeded: predicate.Count(evidenceexport.OutcomeSucceeded),
		Failed:    predicate.Count(evidenceexport.OutcomeFailed),
		Unknown:   predicate.Count(evidenceexport.OutcomeUnknown), Unreadable: len(predicate.UnreadableRuns)}
}

// collectEvidence reads the runs under the operation lock of the deployment,
// so that no stage changes them meanwhile. Planning does not take that lock.
func collectEvidence(ctx context.Context, deployment project.Deployment, runsRoot string, selected []string,
	options PlanHostOptions,
) (statement evidenceexport.Statement, err error) {
	defer func() {
		if err != nil {
			err = evidenceFailure(evidenceexport.CodeStorage, err)
		}
	}()
	ids := slices.Sorted(slices.Values(selected))
	if len(slices.Compact(slices.Clone(ids))) != len(ids) {
		return statement, evidenceexport.Fail(evidenceexport.CodeRun, "a run is selected twice")
	}
	unlock, err := (reconcile.FileLocker{}).TryShared(deployment.Target.Root, project.ManifestName)
	if errors.Is(err, reconcile.ErrBusy) {
		return statement, evidenceexport.Fail(evidenceexport.CodeBusy, "%s", err)
	}
	if err != nil {
		return statement, fmt.Errorf("acquire deployment operation lock: %w", err)
	}
	defer func() { err = errors.Join(err, unlock()) }()
	exporter, err := runningProgram(options.AinfraVersion)
	if err != nil {
		return statement, err
	}
	now := time.Now
	if options.Now != nil {
		now = options.Now
	}
	predicate := evidenceexport.Predicate{Deployment: deployment.Metadata.Name,
		ExportedAt: handover.Timestamp(now()), Exporter: handover.Tool(exporter),
		Selection: evidenceexport.SelectionSelected, Runs: []evidenceexport.Run{},
		UnreadableRuns: []evidenceexport.UnreadableRun{}}
	stored, err := runIDs(runsRoot)
	if err != nil {
		return statement, err
	}
	if len(selected) == 0 {
		predicate.Selection, ids = evidenceexport.SelectionAll, stored
	}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return statement, fmt.Errorf("the export was interrupted: %w", err)
		}
		if err := addRun(&predicate, runsRoot, id); err != nil {
			return statement, err
		}
	}
	if len(predicate.Runs) == 0 {
		return statement, evidenceexport.Fail(evidenceexport.CodeRun,
			"the run storage has no readable run of this deployment%s", describeUnreadable(predicate.UnreadableRuns))
	}
	return evidenceexport.Attest(predicate), nil
}

// addRun describes one run. Only an exact selection refuses the whole export.
func addRun(predicate *evidenceexport.Predicate, runsRoot, id string) error {
	var run evidenceexport.Run
	err := runstate.ErrNoRun
	if evidenceexport.ValidRunID(id) {
		var recorded runstate.Recorded
		if recorded, err = runstate.LoadRecorded(runsRoot, id, predicate.Deployment); err == nil {
			run, err = evidenceexport.Describe(recorded)
		}
	}
	var unreadable *runstate.UnreadableError
	switch {
	case err == nil:
		predicate.Runs = append(predicate.Runs, run)
	case predicate.Selection == evidenceexport.SelectionSelected:
		return evidenceexport.Fail(evidenceexport.CodeRun, "the run %q cannot be exported: %s", id, err)
	case errors.As(err, &unreadable):
		predicate.UnreadableRuns = append(predicate.UnreadableRuns,
			evidenceexport.UnreadableRun{ID: id, Reason: unreadable.Reason})
	case !errors.Is(err, runstate.ErrOtherDeployment) && !errors.Is(err, runstate.ErrNoRun):
		return fmt.Errorf("read the run %q: %w", id, err)
	}
	return nil
}

func describeUnreadable(runs []evidenceexport.UnreadableRun) string {
	if len(runs) == 0 {
		return ""
	}
	named := make([]string, min(len(runs), namedRuns))
	for index := range named {
		named[index] = runs[index].ID + " " + runs[index].Reason
	}
	return fmt.Sprintf("; %d cannot be described: %s", len(runs), strings.Join(named, ", "))
}

func runIDs(runsRoot string) ([]string, error) {
	entries, err := os.ReadDir(runsRoot)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read retained runs: %w", err)
	}
	var ids []string
	for _, entry := range entries {
		if entry.IsDir() && evidenceexport.ValidRunID(entry.Name()) {
			ids = append(ids, entry.Name())
		}
	}
	return ids, nil
}

// VerifyEvidence checks an export against the policy of its recipient. It
// needs no deployment, run storage, network, or credential.
func VerifyEvidence(request EvidenceVerifyRequest, options PlanHostOptions) (output.EvidenceVerification, error) {
	directory := absolutePath(request.Directory, options.WorkingDirectory)
	policy, err := readPolicy(absolutePath(request.Policy, options.WorkingDirectory), directory)
	if err != nil {
		return output.EvidenceVerification{}, evidenceexport.Translate(err)
	}
	if policy.RequiresCapabilities() {
		return output.EvidenceVerification{}, evidenceexport.Fail(evidenceexport.CodeInvalid,
			"the policy is invalid: evidence has no capabilities")
	}
	var files evidenceexport.Files
	if err := readExport(directory, evidenceFiles(&files)); err != nil {
		return output.EvidenceVerification{}, evidenceexport.Translate(err)
	}
	now := time.Now
	if options.Now != nil {
		now = options.Now
	}
	verdict, err := evidenceexport.Verify(files, policy, now())
	if err != nil {
		return output.EvidenceVerification{}, err
	}
	result := output.EvidenceVerification{Deployment: verdict.Predicate.Deployment,
		ExportedAt: verdict.Predicate.ExportedAt, Selection: verdict.Predicate.Selection,
		Trust: "unsigned", Signers: verdict.Signers, Runs: evidenceCounts(verdict.Predicate)}
	if len(verdict.Signers) > 0 {
		result.Trust = "signed"
	}
	return result, nil
}

// MCPEvidenceExport is the evidence of one run. It has no signature, because
// an MCP request must never use the key of the operator.
type MCPEvidenceExport struct {
	Statement evidenceexport.Statement `json:"statement"`
}

// ExportEvidence describes one exact run of the startup project and writes
// nothing.
func (session MCPServeSession) ExportEvidence(ctx context.Context, runID string) (MCPEvidenceExport, error) {
	if runID == "" {
		return MCPEvidenceExport{}, evidenceexport.Fail(evidenceexport.CodeRun, "runId is required")
	}
	statement, err := collectEvidence(ctx, session.project, session.settings.Paths.Runs, []string{runID}, session.planOptions)
	if err != nil {
		return MCPEvidenceExport{}, err
	}
	if _, err := encodeEvidence(statement, mcpEvidenceLimit); err != nil {
		return MCPEvidenceExport{}, err
	}
	return MCPEvidenceExport{Statement: statement}, nil
}
