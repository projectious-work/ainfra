package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/projectious-work/ainfra/internal/diagnostic"
	"github.com/projectious-work/ainfra/internal/output"
	"github.com/projectious-work/ainfra/internal/project"
	runstate "github.com/projectious-work/ainfra/internal/run"
	"github.com/projectious-work/ainfra/internal/security"
)

// DoctorRunRequest identifies the deployment whose latest retained run is read.
type DoctorRunRequest = DoctorDeploymentRequest

// DoctorRun validates only the retained local run layout owned by a deployment.
func DoctorRun(
	request DoctorRunRequest,
	options DoctorEnvironmentOptions,
) (DoctorEnvironmentResponse, error) {
	if request.Target != "" && request.ProjectPath != "" {
		return DoctorEnvironmentResponse{}, errors.New("run TARGET conflicts with --project")
	}
	deployment, err := project.Load(project.ResolveOptions{
		WorkingDirectory: options.WorkingDirectory, ExplicitPath: request.Target,
		ProjectPath:     request.ProjectPath,
		EnvironmentPath: options.Environment["AINFRA_PROJECT"],
	})
	if err != nil {
		return DoctorEnvironmentResponse{}, classifyDoctorLoad("deployment", err)
	}
	effective, err := resolveDoctorConfiguration(
		DoctorEnvironmentRequest{
			ConfigPath: request.ConfigPath, Format: request.Format,
			OutputStyle: request.OutputStyle, Color: request.Color,
		}, options, deployment.Target.Root,
	)
	if err != nil {
		return DoctorEnvironmentResponse{}, err
	}
	result := diagnoseLatestRun(effective.Settings.Paths.Runs, deployment.Metadata.Name)
	return DoctorEnvironmentResponse{
		Result: result, Format: effective.Settings.UI.Format,
		OutputStyle: effective.Settings.UI.OutputStyle,
		Color:       effective.Settings.UI.Color,
	}, nil
}

func diagnoseLatestRun(runsRoot, deploymentName string) output.Doctor {
	finding := latestRunFinding(runsRoot, deploymentName)
	summary := output.DoctorSummary{}
	switch finding.Status {
	case "pass":
		summary.Pass = 1
	case "skip":
		summary.Skip = 1
	case "warning":
		summary.Warning = 1
	case "fail":
		summary.Fail = 1
	}
	return output.Doctor{Scope: "run", Summary: summary,
		Findings: []diagnostic.Diagnostic{finding}}
}

// latestRunFinding checks the newest run that the shared runs directory holds
// for one deployment. Paths in the finding are relative to that directory.
func latestRunFinding(runsRoot, deploymentName string) diagnostic.Diagnostic {
	finding := func(severity diagnostic.Severity, status, path, message, next string) diagnostic.Diagnostic {
		return diagnostic.Diagnostic{Code: "AINFRA-E2501", Check: "run.latest-evidence", Scope: "run",
			Component: "run", Reconciliation: "not_available", Severity: severity, Status: status,
			Path: path, Message: message, NextAction: next}
	}
	entries, err := os.ReadDir(runsRoot)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return finding(diagnostic.SeverityError, "fail", "", "retained run directory is unreadable",
			"Correct local run-directory permissions.")
	}
	// Run IDs start with their UTC creation time, so the last entry is the newest.
	for _, entry := range slices.Backward(entries) {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		id := entry.Name()
		root := filepath.Join(runsRoot, id)
		information, err := os.Lstat(root)
		if err != nil || information.Mode().Perm()&0o077 != 0 {
			return finding(diagnostic.SeverityError, "fail", id, "retained run directory is not owner-only",
				"Restrict the retained run directory before reading evidence.")
		}
		var plan runstate.PlanRecord
		if contents, err := readPrivateArtifact(root, "plan-record.json", 1<<20); err != nil ||
			json.Unmarshal(contents, &plan) != nil || plan.Deployment.Name != deploymentName {
			// Planning failed before it could bind the run to a deployment.
			continue
		}
		const preserve = "Preserve the run directory and inspect the interrupted evidence manually."
		if _, err := readPrivateArtifact(root, "run.json", 1<<20); err != nil {
			return finding(diagnostic.SeverityError, "fail", id+"/run.json",
				"latest retained run has missing, invalid, or non-owner-only run.json", preserve)
		}
		events, err := runstate.ReadEvents(root)
		if err != nil {
			return finding(diagnostic.SeverityError, "fail", id+"/events.jsonl",
				"latest retained run has invalid or non-owner-only events.jsonl", preserve)
		}
		if runstate.Unresolved(events) {
			return finding(diagnostic.SeverityWarning, "warning", id,
				"latest retained run did not record a conclusive outcome; infrastructure may have changed",
				"Compare the provider and the OpenTofu backend with the expected result, then create a new plan.")
		}
		return finding(diagnostic.SeverityInfo, "pass", id,
			"latest retained run has the required local evidence files", "")
	}
	return finding(diagnostic.SeverityInfo, "skip", "", "no retained run is available",
		"Run a lifecycle command before diagnosing retained run evidence.")
}

func classifyDoctorLoad(subject string, err error) error {
	kind := "input"
	var refusal *security.Refusal
	if errors.As(err, &refusal) {
		kind = "security"
	}
	return &DoctorError{Kind: kind, Message: fmt.Sprintf("load %s contract: %s", subject, err), Cause: err}
}
