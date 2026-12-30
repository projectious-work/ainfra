package lock_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/projectious-work/ainfra/internal/lock"
)

// FuzzRead checks that every accepted lockfile survives writing and reading.
func FuzzRead(f *testing.F) {
	example, err := os.ReadFile("../../docs/specs/ainfra/v1/examples/deployment/ainfra.lock")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(example)
	f.Add([]byte("apiVersion: [\x00\xff\n---\nkind: TemplateLock\n"))
	f.Fuzz(func(t *testing.T, contents []byte) {
		path := filepath.Join(t.TempDir(), "ainfra.lock")
		if err := os.WriteFile(path, contents, 0o600); err != nil {
			t.Fatal(err)
		}
		document, err := lock.Read(path)
		if err != nil {
			return
		}
		if err := lock.Write(path, document); err != nil {
			t.Fatalf("write accepted lock: %v", err)
		}
		again, err := lock.Read(path)
		if err != nil || !lock.Equivalent(document, again) {
			t.Fatalf("lock changed: %#v, %#v, %v", document, again, err)
		}
	})
}
