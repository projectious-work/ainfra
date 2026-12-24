package run_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/projectious-work/ainfra/internal/run"
)

func TestLocalOperationConsumesApprovalDurably(t *testing.T) {
	t.Parallel()
	runs := filepath.Join(t.TempDir(), "runs")
	attempt := func(authorizationID string) run.LocalOperation {
		return run.LocalOperation{ProjectRoot: "/project", AuthorizationRecord: run.AuthorizationRecord{
			SchemaVersion: 1, AuthorizationID: authorizationID, Issuer: "operator-1", Caller: "agent-1",
			Operation: "template-lock", PlanID: "template-1"}}
	}
	outcome := func(project string) []string {
		operations, err := run.LocalOperations(runs, project, "template-1")
		if err != nil {
			t.Fatal(err)
		}
		var outcomes []string
		for _, operation := range operations {
			outcomes = append(outcomes, operation.Outcome)
		}
		return outcomes
	}
	if got := outcome("/project"); got != nil {
		t.Fatalf("operations before the first = %v", got)
	}
	finish, err := run.BeginLocalOperation(runs, attempt("approval-1"))
	if err != nil {
		t.Fatal(err)
	}
	if got := outcome("/project"); len(got) != 1 || got[0] != "" {
		t.Fatalf("running operation has outcomes %q", got)
	}
	if err := finish(errors.New("write failed")); err != nil {
		t.Fatal(err)
	}
	if got := outcome("/project"); len(got) != 1 || got[0] != "failed" {
		t.Fatalf("failed operation has outcomes %q", got)
	}
	if _, err := run.BeginLocalOperation(runs, attempt("approval-1")); err == nil ||
		!strings.Contains(err.Error(), "already consumed") {
		t.Fatalf("replayed approval: %v", err)
	}
	if _, err := run.BeginLocalOperation(runs, attempt("approval-2")); err != nil {
		t.Fatalf("fresh approval: %v", err)
	}
	if got := outcome("/other"); got != nil {
		t.Fatalf("another project sees %q", got)
	}
}
