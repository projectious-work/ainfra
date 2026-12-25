package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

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

// ExportEvidence writes the sanitized evidence of recorded runs into a new
// directory. It changes neither the runs nor the deployment.
func ExportEvidence(ctx context.Context, request EvidenceExportRequest, options PlanHostOptions) (output.EvidenceExport, error) {
	environmentPath := options.Environment["AINFRA_PROJECT"]
	if request.Target != "" && (request.ProjectPath != "" || environmentPath != "") {
		return output.EvidenceExport{}, errors.New("deployment TARGET conflicts with another project selection")
	}
	deployment, err := project.Load(project.ResolveOptions{WorkingDirectory: options.WorkingDirectory,
		ExplicitPath: request.Target, ProjectPath: request.ProjectPath, EnvironmentPath: environmentPath})
	if err != nil {
		return output.EvidenceExport{}, fmt.Errorf("load deployment contract: %w", err)
	}
	settings, err := resolvePlanConfiguration(PlanRequest{ConfigPath: request.ConfigPath}, deployment.Target.Root, options)
	if err != nil {
		return output.EvidenceExport{}, fmt.Errorf("resolve export configuration: %w", err)
	}
	destination, err := exportDestination(request.Directory, options.WorkingDirectory,
		settings.Paths.Runs, deployment.Target.Root)
	if err != nil {
		return output.EvidenceExport{}, evidenceexport.Translate(err)
	}
	statement, err := collectEvidence(deployment, settings.Paths.Runs, request.RunIDs, options)
	if err != nil {
		return output.EvidenceExport{}, err
	}
	var files evidenceexport.Files
	if files.Evidence, err = handover.Encode(statement); err != nil {
		return output.EvidenceExport{}, err
	}
	// The key is the last thing to obtain, after every check that can refuse.
	key, err := signingKey(ctx, settings.EvidenceSigningProfile, deployment, settings, options)
	if err != nil {
		return output.EvidenceExport{}, evidenceexport.Translate(err)
	}
	if key != nil {
		if files.Envelope, err = handover.Sign(files.Evidence, key); err != nil {
			return output.EvidenceExport{}, evidenceexport.Translate(err)
		}
	}
	for _, contents := range [][]byte{files.Evidence, files.Envelope} {
		if len(contents) > exportFileLimit {
			return output.EvidenceExport{}, evidenceexport.Fail(evidenceexport.CodeRun,
				"the evidence is larger than 16 MiB; select fewer runs with --run")
		}
	}
	if err := writeExport(destination, evidenceFiles(&files)); err != nil {
		return output.EvidenceExport{}, evidenceexport.Translate(err)
	}
	return output.EvidenceExport{Deployment: output.Deployment{Name: deployment.Metadata.Name,
		Root: deployment.Target.Root}, Directory: destination, Selection: statement.Predicate.Selection,
		Signed: key != nil, Runs: evidenceCounts(statement.Predicate),
		Documents: exportedDocuments(evidenceFiles(&files))}, nil
}

func evidenceFiles(files *evidenceexport.Files) []exportFile {
	return []exportFile{{evidenceexport.EvidenceFile, &files.Evidence, false},
		{evidenceexport.EnvelopeFile, &files.Envelope, true}}
}

func evidenceCounts(predicate evidenceexport.Predicate) output.EvidenceRuns {
	return output.EvidenceRuns{Planned: predicate.Count(evidenceexport.OutcomePlanned),
		Succeeded: predicate.Count(evidenceexport.OutcomeSucceeded),
		Failed:    predicate.Count(evidenceexport.OutcomeFailed),
		Unknown:   predicate.Count(evidenceexport.OutcomeUnknown), Unreadable: len(predicate.UnreadableRuns)}
}

// collectEvidence reads the runs under the operation lock of the deployment,
// so that no stage changes them meanwhile.
func collectEvidence(deployment project.Deployment, runsRoot string, selected []string,
	options PlanHostOptions,
) (statement evidenceexport.Statement, err error) {
	unlock, err := (reconcile.FileLocker{}).Lock(deployment.Target.Root, project.ManifestName)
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
		Selection: evidenceexport.SelectionAll, Runs: []evidenceexport.Run{},
		UnreadableRuns: []evidenceexport.UnreadableRun{}}
	ids := slices.Sorted(slices.Values(selected))
	if len(selected) > 0 {
		predicate.Selection = evidenceexport.SelectionSelected
		if len(slices.Compact(slices.Clone(ids))) != len(ids) {
			return statement, evidenceexport.Fail(evidenceexport.CodeRun, "a run is selected twice")
		}
	} else if ids, err = runIDs(runsRoot); err != nil {
		return statement, err
	}
	for _, id := range ids {
		run, err := describeRun(runsRoot, id, deployment.Metadata.Name)
		if err == nil {
			predicate.Runs = append(predicate.Runs, run)
			continue
		}
		var unreadable *runstate.UnreadableError
		switch {
		case len(selected) > 0:
			return statement, evidenceexport.Fail(evidenceexport.CodeRun, "the run %q cannot be exported: %s", id, err)
		case errors.Is(err, runstate.ErrOtherDeployment):
		case errors.As(err, &unreadable):
			predicate.UnreadableRuns = append(predicate.UnreadableRuns,
				evidenceexport.UnreadableRun{ID: id, Reason: unreadable.Reason})
		default:
			return statement, fmt.Errorf("read the run %q: %w", id, err)
		}
	}
	if len(predicate.Runs) == 0 {
		return statement, evidenceexport.Fail(evidenceexport.CodeRun,
			"the run storage has no readable run of this deployment")
	}
	return evidenceexport.Attest(predicate), nil
}

func describeRun(runsRoot, id, deployment string) (evidenceexport.Run, error) {
	recorded, err := runstate.LoadRecorded(runsRoot, id, deployment)
	if err != nil {
		return evidenceexport.Run{}, err
	}
	run, err := evidenceexport.Describe(recorded)
	if err != nil {
		// The records decode, but contain a value that no ainfra version wrote.
		return evidenceexport.Run{}, &runstate.UnreadableError{Reason: runstate.UnreadableRecord}
	}
	return run, nil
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
func (session MCPServeSession) ExportEvidence(runID string) (MCPEvidenceExport, error) {
	if runID == "" {
		return MCPEvidenceExport{}, errors.New("runId is required")
	}
	statement, err := collectEvidence(session.project, session.settings.Paths.Runs, []string{runID}, session.planOptions)
	return MCPEvidenceExport{Statement: statement}, err
}
