package config_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/projectious-work/ainfra/internal/config"
)

// FuzzResolve checks that no config file content panics and that an accepted
// file still leads to a usable log level.
func FuzzResolve(f *testing.F) {
	for _, path := range []string{"ainfra/v1/examples/config.yaml", "ainfra/v1/examples/project-config.yaml",
		"deployment-credentials/v1/examples/config.yaml"} {
		contents, err := os.ReadFile(filepath.Join("../../docs/specs", path))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(contents)
	}
	f.Add([]byte("apiVersion: [\x00\xff\n---\nkind: CLIConfig\n"))
	f.Fuzz(func(t *testing.T, contents []byte) {
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, contents, 0o600); err != nil {
			t.Fatal(err)
		}
		for _, layer := range []config.Layer{config.LayerUser, config.LayerProject} {
			effective, err := config.Resolve(config.ResolveOptions{Defaults: config.Defaults("/cache", "/runs"),
				Files: []config.File{{Layer: layer, Path: path, Required: true}}})
			if err == nil && !slices.Contains([]string{"error", "warn", "info", "debug", "trace"},
				effective.Settings.Logging.Level) {
				t.Fatalf("accepted log level %q", effective.Settings.Logging.Level)
			}
		}
	})
}
