package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

const (
	stagesFile    = "tools.jsonl"
	maxStageBytes = 4 << 20
)

// ToolIdentity is the exact program that took part in a stage.
type ToolIdentity struct {
	Name             string `json:"name,omitempty"`
	Version          string `json:"version"`
	ExecutableDigest string `json:"executableDigest"`
}

// StageRecord is private evidence of one ended stage and its tools. Every
// stage that started and ended has one, written before its terminal event.
type StageRecord struct {
	SchemaVersion int           `json:"schemaVersion"`
	Operation     string        `json:"operation"`
	State         string        `json:"state"`
	StartedAt     string        `json:"startedAt"`
	FinishedAt    string        `json:"finishedAt"`
	Ainfra        ToolIdentity  `json:"ainfra"`
	Engine        *ToolIdentity `json:"engine,omitempty"`
}

// recordStage writes the tools of a stage that ends now. Without a started
// event nothing ran, so there is nothing to record.
func recordStage(reviewed Reviewed, operation, state string, at time.Time) error {
	if reviewed.Ainfra.Version == "" {
		return nil
	}
	events, err := ReadEvents(reviewed.Root)
	if err != nil {
		return err
	}
	started := ""
	for _, event := range events {
		if event.Operation == operation && event.State == "started" {
			started = event.OccurredAt
		}
	}
	if started == "" {
		return nil
	}
	contents, err := json.Marshal(StageRecord{SchemaVersion: 1, Operation: operation, State: state,
		StartedAt: started, FinishedAt: at.UTC().Format(time.RFC3339Nano),
		Ainfra: reviewed.Ainfra, Engine: reviewed.Engine})
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(reviewed.Root)
	if err != nil {
		return err
	}
	file, err := root.OpenFile(stagesFile, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err := errors.Join(err, root.Close()); err != nil {
		return fmt.Errorf("open stage evidence: %w", err)
	}
	_, writeErr := file.Write(append(contents, '\n'))
	return errors.Join(writeErr, file.Sync(), file.Close())
}

// ReadStages strictly reads the stage evidence of a run in the order in which
// the stages ended. A run of an older ainfra version has none.
func ReadStages(root string) ([]StageRecord, error) {
	directory, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = directory.Close() }()
	information, err := directory.Lstat(stagesFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !information.Mode().IsRegular() || information.Mode().Perm()&0o077 != 0 ||
		information.Size() > maxStageBytes {
		return nil, errors.New("stage evidence is not a private regular file")
	}
	contents, err := directory.ReadFile(stagesFile)
	if err != nil {
		return nil, err
	}
	var stages []StageRecord
	decoder := json.NewDecoder(bytes.NewReader(contents))
	decoder.DisallowUnknownFields()
	for {
		var stage StageRecord
		err := decoder.Decode(&stage)
		if errors.Is(err, io.EOF) {
			return stages, nil
		}
		if err != nil || stage.SchemaVersion != 1 {
			return nil, errors.New("stage evidence is invalid")
		}
		stages = append(stages, stage)
	}
}
