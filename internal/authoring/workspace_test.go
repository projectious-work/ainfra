package authoring_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/projectious-work/ainfra/internal/authoring"
	"github.com/projectious-work/ainfra/internal/security"
)

const mainFile = "templates/demo-template/tofu/main.tf"

func open(t *testing.T) (authoring.Workspace, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "workspace")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	workspace, err := authoring.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	return workspace, workspace.Root()
}

func allow(authoring.Plan) error { return nil }

func commit(t *testing.T, workspace authoring.Workspace, changes ...authoring.Change) {
	t.Helper()
	plan, err := workspace.Preview(changes)
	if err != nil {
		t.Fatal(err)
	}
	if _, written, err := workspace.Commit(plan.PlanID, changes, allow); err != nil || len(written) != len(changes) {
		t.Fatalf("written=%v err=%v", written, err)
	}
}

func TestCreateReadAndReviseRequireObservedContent(t *testing.T) {
	t.Parallel()
	workspace, root := open(t)
	create := authoring.Change{Path: mainFile, Content: "one\n", ExpectedDigest: authoring.Absent}
	commit(t, workspace, create)
	if _, err := workspace.Preview([]authoring.Change{create}); err == nil {
		t.Fatal("create replaced an existing file")
	}
	file, content, err := workspace.Read(mainFile)
	if err != nil || content != "one\n" {
		t.Fatalf("content=%q err=%v", content, err)
	}
	revise := []authoring.Change{{Path: mainFile, Content: "two\n", ExpectedDigest: file.Digest}}
	plan, err := workspace.Preview(revise)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, mainFile), []byte("concurrent\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := workspace.Commit(plan.PlanID, revise, allow); err == nil {
		t.Fatal("concurrent edit was replaced")
	}
	if _, content, _ := workspace.Read(mainFile); content != "concurrent\n" {
		t.Fatalf("content=%q", content)
	}
	entries, err := os.ReadDir(filepath.Dir(filepath.Join(root, mainFile)))
	if err != nil || len(entries) != 1 {
		t.Fatalf("temporary file retained: %v, %v", entries, err)
	}
}

func TestCommitBindsExactPlanAndHook(t *testing.T) {
	t.Parallel()
	workspace, root := open(t)
	changes := []authoring.Change{{Path: mainFile, Content: "reviewed", ExpectedDigest: authoring.Absent}}
	plan, err := workspace.Preview(changes)
	if err != nil {
		t.Fatal(err)
	}
	other := []authoring.Change{{Path: mainFile, Content: "other", ExpectedDigest: authoring.Absent}}
	if _, _, err := workspace.Commit(plan.PlanID, other, allow); err == nil {
		t.Fatal("different content accepted for reviewed plan")
	}
	denied := errors.New("denied")
	if _, _, err := workspace.Commit(plan.PlanID, changes, func(authoring.Plan) error { return denied }); !errors.Is(err, denied) {
		t.Fatalf("err=%v", err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("refused commit wrote files: %v, %v", entries, err)
	}
}

func TestUnsafePathsAndContentsAreRefused(t *testing.T) {
	t.Parallel()
	workspace, _ := open(t)
	for _, name := range []string{
		"", "/etc/passwd", "../outside/a/b", "templates/demo/../../x", "templates/demo-template/other/x",
		"templates/demo-template/tofu/.env", "templates/demo-template/tofu/.terraform/x",
		"templates/demo-template/tofu/terraform.tfstate", "templates/demo-template/tofu/a.tfstate.backup",
		"templates/demo-template/tofu/plan.tfplan", "templates/demo-template/tofu/id_ed25519",
		"templates/demo-template/tofu/tls.key", "deployments/demo-one/ainfra.lock", "deployments/demo-one/ainfra.config.yaml",
		"deployments/demo-one/.ainfra/run.json", "deployments/demo-one/nested/a.yaml",
		"templates/Bad_Name/README.md", `templates/demo-template/tofu\main.tf`,
	} {
		_, err := workspace.Preview([]authoring.Change{{Path: name, Content: "x", ExpectedDigest: authoring.Absent}})
		var refusal *security.Refusal
		if !errors.As(err, &refusal) {
			t.Errorf("path %q: err=%v", name, err)
		}
	}
	for name, content := range map[string]string{
		"binary": "a\x00b", "encoding": "\xff", "private key": "-----BEGIN OPENSSH " + "PRIVATE KEY-----",
		"too large": strings.Repeat("a", 1<<20+1),
	} {
		if _, err := workspace.Preview([]authoring.Change{{Path: mainFile, Content: content, ExpectedDigest: authoring.Absent}}); err == nil {
			t.Errorf("%s content accepted", name)
		}
	}
	twice := authoring.Change{Path: mainFile, Content: "x", ExpectedDigest: authoring.Absent}
	if _, err := workspace.Preview([]authoring.Change{twice, twice}); err == nil {
		t.Error("duplicate path accepted")
	}
}

func TestSymlinksAndProtectedFilesStayHidden(t *testing.T) {
	t.Parallel()
	workspace, root := open(t)
	commit(t, workspace, authoring.Change{Path: mainFile, Content: "x", ExpectedDigest: authoring.Absent})
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.tf"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(root, "templates/demo-template")
	for link, target := range map[string]string{
		"docs": outside, "tofu/link.tf": filepath.Join(outside, "secret.tf"), "tests": filepath.Join(base, "tofu"),
	} {
		if err := os.Symlink(target, filepath.Join(base, link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(base, "tofu/terraform.tfstate"), []byte("state"), 0o600); err != nil {
		t.Fatal(err)
	}
	files, omitted, err := workspace.List()
	if err != nil || len(files) != 1 || files[0].Path != mainFile || omitted != 4 {
		t.Fatalf("files=%v omitted=%d err=%v", files, omitted, err)
	}
	for _, name := range []string{"docs/secret.tf", "tofu/link.tf", "tests/main.tf", "tofu/terraform.tfstate"} {
		if _, _, err := workspace.Read("templates/demo-template/" + name); err == nil {
			t.Errorf("read %s succeeded", name)
		}
	}
	if _, err := workspace.Preview([]authoring.Change{{Path: "templates/demo-template/docs/new.md",
		Content: "x", ExpectedDigest: authoring.Absent}}); err == nil {
		t.Error("write through symlink accepted")
	}
}

func TestOpenRefusesDeploymentTemplateAndSymlink(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"ainfra.yaml", "ainfra-template.yaml"} {
		root := filepath.Join(t.TempDir(), "root")
		if err := os.Mkdir(root, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := authoring.Open(root); err == nil {
			t.Errorf("workspace containing %s accepted", name)
		}
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	if _, err := authoring.Open(link); err == nil {
		t.Error("symlink workspace accepted")
	}
}
