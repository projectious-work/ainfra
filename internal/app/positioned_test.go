package app_test

import (
	"errors"
	"testing"

	"github.com/projectious-work/ainfra/internal/app"
	"github.com/projectious-work/ainfra/internal/credential"
	"github.com/projectious-work/ainfra/internal/diagnostic"
	"github.com/projectious-work/ainfra/internal/document"
)

// A refused file must not hide that a credential was not revoked.
func TestPositionsKeepTheOtherCauses(t *testing.T) {
	t.Parallel()
	located := &document.Error{Path: "/work/ainfra.yaml", Line: 4, Column: 9, Cause: errors.New("wrong name")}
	err := errors.Join(located, errors.New("record failed"), &credential.Failure{
		Code: credential.CodeCleanup, Message: "not revoked", Next: "Revoke it."})
	base := diagnostic.Diagnostic{Code: "AINFRA-E4301", Message: err.Error()}
	diagnostics, exit, baseApplies := app.FailureDiagnostics(err, base)
	if len(diagnostics) != 3 || exit != 1 || !baseApplies {
		t.Fatalf("%d diagnostics, exit %d, base %v: %+v", len(diagnostics), exit, baseApplies, diagnostics)
	}
	if diagnostics[0].Position() != "/work/ainfra.yaml:4:9" || diagnostics[0].Message != "wrong name" ||
		diagnostics[1].Message != "record failed" || diagnostics[1].Position() != "" ||
		diagnostics[2].Code != credential.CodeCleanup {
		t.Fatalf("diagnostics = %+v", diagnostics)
	}
}
