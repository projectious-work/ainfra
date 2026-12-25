package guide_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/projectious-work/ainfra/internal/guide"
	"github.com/projectious-work/ainfra/internal/project"
	"github.com/projectious-work/ainfra/internal/template"
)

func TestTopicsAreCompleteAndCannotImplyAuthorization(t *testing.T) {
	t.Parallel()
	want := []string{"create", "edit", "validate", "lock", "plan", "deploy", "handover", "destroy", "recover"}
	index := guide.Index()
	if len(index) != len(want) {
		t.Fatalf("index=%+v", index)
	}
	for position, name := range want {
		topic, found := guide.Lookup(name)
		if !found || index[position].Topic != name || topic.Summary == "" || topic.Session == "" ||
			len(topic.Prerequisites) == 0 || len(topic.Procedure) == 0 || len(topic.NextOperations) == 0 ||
			len(topic.Evidence) == 0 || len(topic.References) < 2 {
			t.Fatalf("incomplete topic %q: %+v", name, topic)
		}
		if !strings.Contains(topic.Markdown(), topic.Procedure[0]) {
			t.Fatalf("resource omits the procedure: %s", name)
		}
	}
}

func TestExampleSatisfiesPublicContracts(t *testing.T) {
	t.Parallel()
	files, err := guide.Example()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, file := range files {
		path := filepath.Join(root, filepath.FromSlash(file.Path))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(file.Content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := template.Load(filepath.Join(root, "templates", "minimal-template")); err != nil {
		t.Fatal(err)
	}
	if _, err := project.Load(project.ResolveOptions{ProjectPath: filepath.Join(root, "deployments", "minimal-deployment")}); err != nil {
		t.Fatal(err)
	}
}
