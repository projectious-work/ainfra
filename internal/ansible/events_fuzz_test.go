package ansible_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/projectious-work/ainfra/internal/ansible"
)

// FuzzReadArtifacts feeds one Runner event file to both evidence readers.
func FuzzReadArtifacts(f *testing.F) {
	f.Add([]byte(`{"event":"runner_on_failed","uuid":"one","created":"2026-08-23T00:00:00Z"}`))
	f.Add([]byte(`{"event":"playbook_on_stats","uuid":"two","event_data":{"ok":{"node":1},"processed":{"node":1}}}`))
	f.Add([]byte(`{"event":["playbook_on_stats"]}{}`))
	f.Fuzz(func(t *testing.T, contents []byte) {
		root := t.TempDir()
		if err := os.Mkdir(filepath.Join(root, "artifacts"), 0o700); err != nil {
			t.Fatal(err)
		}
		writeEvent(t, filepath.Join(root, "artifacts", "1-event.json"), string(contents))
		if records, err := ansible.ReadEvents(root, "artifacts", "2.4.1"); err == nil && len(records) > 1 {
			t.Fatalf("one file became %d events", len(records))
		}
		_, _ = ansible.ReadStats(root, "artifacts")
	})
}
