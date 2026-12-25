package run

import (
	"os"
	"path/filepath"
	"testing"
)

// FuzzReadEvents checks that accepted lifecycle events all have the supported
// version, so that no foreign event decides about an unresolved run.
func FuzzReadEvents(f *testing.F) {
	f.Add([]byte("{\"schemaVersion\":1}\n{\"schemaVersion\":1}\n"))
	f.Add([]byte("{\"schemaVersion\":2}\n"))
	f.Add([]byte("\n\n{\x00"))
	f.Fuzz(func(t *testing.T, contents []byte) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "events.jsonl"), contents, 0o600); err != nil {
			t.Fatal(err)
		}
		events, err := ReadEvents(root)
		if err != nil {
			return
		}
		for _, event := range events {
			if event.SchemaVersion != 1 {
				t.Fatalf("accepted event version %d", event.SchemaVersion)
			}
		}
		_ = Unresolved(events)
	})
}
