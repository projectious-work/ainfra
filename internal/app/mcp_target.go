package app

import (
	"errors"

	"github.com/projectious-work/ainfra/internal/handover"
	"github.com/projectious-work/ainfra/internal/output"
)

// MCPTargetExport is the target description of one run. It has no signature,
// because an MCP request must never use the key of the operator.
type MCPTargetExport struct {
	Applicability string                  `json:"applicability"`
	Reason        string                  `json:"reason,omitempty"`
	URI           string                  `json:"uri,omitempty"`
	Documents     []output.TargetDocument `json:"documents,omitempty"`
	Target        *handover.Document      `json:"target,omitempty"`
}

// ExportTarget describes the targets of one exact run of the startup project.
// It retains the documents in the run and writes nothing else.
func (session MCPServeSession) ExportTarget(runID string) (MCPTargetExport, error) {
	if runID == "" {
		return MCPTargetExport{}, errors.New("runId is required")
	}
	draft, unlock, err := prepareHandover(session.project, session.settings, runID)
	if err != nil {
		return MCPTargetExport{}, err
	}
	defer func() { _ = unlock() }()
	result := MCPTargetExport{Applicability: "applicable"}
	if draft.reason != "" {
		result.Applicability, result.Reason = "not-applicable", draft.reason
		return result, nil
	}
	if err := draft.retain(); err != nil {
		return MCPTargetExport{}, err
	}
	result.URI, result.Documents, result.Target = draft.document.URI, targetDocuments(draft.files), &draft.document
	return result, nil
}
