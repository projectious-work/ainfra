package tofu_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	childexec "github.com/projectious-work/ainfra/internal/exec"
	"github.com/projectious-work/ainfra/internal/tofu"
)

func FuzzShowSummary(f *testing.F) {
	root := f.TempDir()
	if err := os.Mkdir(filepath.Join(root, "tofu"), 0o700); err != nil {
		f.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "plan.tfplan"), []byte("plan"), 0o600); err != nil {
		f.Fatal(err)
	}
	f.Add([]byte(`{"resource_changes":[{"change":{"actions":["create"]}},{"change":{"actions":["delete","create"]}}]}`))
	f.Add([]byte(`{"resource_changes":[{"change":{"actions":["forget"]}}]}`))
	f.Fuzz(func(t *testing.T, contents []byte) {
		adapter := tofu.Adapter{Run: func(_ context.Context, request childexec.Request) (childexec.Result, error) {
			_, err := request.IO.Stdout.Write(contents)
			return childexec.Result{Started: true}, err
		}}
		summary, _, err := adapter.ShowSummary(context.Background(), root, "tofu", "../plan.tfplan")
		if err != nil && summary != (tofu.Summary{}) {
			t.Fatalf("refused plan returned counts: %#v", summary)
		}
	})
}
