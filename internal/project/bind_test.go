package project_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/projectious-work/ainfra/internal/project"
)

const bindingFixtures = "../../docs/specs/template-upgrade/v1/fixtures/bindings"

func TestBindingCasesOfTheSpecification(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob(filepath.Join(bindingFixtures, "*.yaml"))
	if err != nil || len(paths) == 0 {
		t.Fatal("no fixtures", err)
	}
	for _, path := range paths {
		if strings.HasSuffix(path, ".expected.yaml") {
			continue
		}
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			want, wantErr := os.ReadFile(strings.TrimSuffix(path, ".yaml") + ".expected.yaml")
			edit, err := project.PlanBindings(before, map[string]string{"api": "main"})
			if wantErr != nil {
				if !errors.Is(err, project.ErrUnsafeEdit) {
					t.Fatalf("unsafe edit: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if string(edit.Contents()) != string(want) {
				t.Errorf("got\n%s\nwant\n%s", edit.Contents(), want)
			}
			root := t.TempDir()
			manifest := filepath.Join(root, "ainfra.yaml")
			reset := func(mode os.FileMode) {
				if err := os.WriteFile(manifest, before, mode); err != nil {
					t.Fatal(err)
				}
			}
			requireResult := func(source string) {
				t.Helper()
				contents, err := os.ReadFile(manifest)
				if err != nil || string(contents) != string(want) {
					t.Errorf("%s: %v\n%s", source, err, contents)
				}
			}
			reset(0o640)
			if err := edit.Write(root); err != nil {
				t.Fatal(err)
			}
			requireResult("write")
			if info, err := os.Stat(manifest); err != nil || info.Mode().Perm() != 0o640 {
				t.Errorf("the mode changed: %v %v", info, err)
			}
			if again, err := project.PlanBindings(want, map[string]string{"api": "main"}); again != nil || err != nil {
				t.Errorf("a second insertion is planned: %v %v", again, err)
			}
			if err := edit.Write(root); !errors.Is(err, project.ErrUnsafeEdit) {
				t.Errorf("a changed file was edited: %v", err)
			}
			reset(0o640)
			apply := exec.Command("git", "apply", "-")
			apply.Dir, apply.Stdin = root, strings.NewReader(edit.Patch())
			if output, err := apply.CombinedOutput(); err != nil {
				t.Fatalf("git apply: %v\n%s\n%s", err, output, edit.Patch())
			}
			requireResult("patch")
		})
	}
}

func TestNamesThatLookLikeOtherValuesAreQuoted(t *testing.T) {
	t.Parallel()
	before, err := os.ReadFile(filepath.Join(bindingFixtures, "no-bindings.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	edit, err := project.PlanBindings(before, map[string]string{"null": "yes"})
	if err != nil || !strings.HasSuffix(string(edit.Contents()), "    \"null\": \"yes\"\n") {
		t.Errorf("unexpected edit: %v %v", edit, err)
	}
}

func TestBindingsAreNeverChanged(t *testing.T) {
	t.Parallel()
	const manifest = `apiVersion: ainfra.projectious.work/v1
kind: Deployment
metadata: {name: example}
spec:
  template: {source: "local:../template"}
`
	for name, contents := range map[string]string{
		"another profile":   manifest + "  credentialBindings:\n    api: second\n",
		"empty mapping":     manifest + "  credentialBindings:\n",
		"multi-line value":  manifest + "  ssh:\n    knownHosts: \"known\n\n      hosts\"\n",
		"several documents": manifest + "---\n" + manifest,
	} {
		if edit, err := project.PlanBindings([]byte(contents), map[string]string{"api": "main"}); err == nil {
			t.Errorf("%s: accepted\n%s", name, edit.Contents())
		}
	}
}
