package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
)

const maxEventBytes = 4 << 20

// ReadEvents strictly reads the private lifecycle events of one run. A run
// that was only planned has none.
func ReadEvents(root string) ([]ExecutionEvent, error) {
	directory, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = directory.Close() }()
	information, err := directory.Lstat("events.jsonl")
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !information.Mode().IsRegular() || information.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("run events are not a private regular file")
	}
	file, err := directory.Open("events.jsonl")
	if err != nil {
		return nil, err
	}
	contents, readErr := io.ReadAll(io.LimitReader(file, maxEventBytes+1))
	if err := errors.Join(readErr, file.Close()); err != nil {
		return nil, err
	}
	if len(contents) > maxEventBytes {
		return nil, errors.New("run events exceed size limit")
	}
	var events []ExecutionEvent
	for _, line := range bytes.Split(bytes.TrimSpace(contents), []byte{'\n'}) {
		var event ExecutionEvent
		decoder := json.NewDecoder(bytes.NewReader(line))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&event); err != nil || event.SchemaVersion != 1 {
			return nil, errors.New("run events are invalid")
		}
		events = append(events, event)
	}
	return events, nil
}

// Unresolved reports whether the last event leaves the real outcome open:
// the operation still runs, or it ended without a conclusive record.
func Unresolved(events []ExecutionEvent) bool {
	if len(events) == 0 {
		return false
	}
	switch events[len(events)-1].State {
	case "succeeded", "failed":
		return false
	default:
		return true
	}
}
