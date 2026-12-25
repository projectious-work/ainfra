// Package evidenceexport describes, signs, and verifies what ainfra recorded
// about the runs of a deployment. It implements the draft evidence-export@v1.
package evidenceexport

import (
	"errors"
	"fmt"

	"github.com/projectious-work/ainfra/internal/handover"
)

// Stable diagnostic codes of evidence-export@v1.
const (
	CodeRun         = "AINFRA-E7101"
	CodeDestination = "AINFRA-E7102"
	CodeKey         = "AINFRA-E7103"
	CodeContract    = "AINFRA-E7104"
	CodeBusy        = "AINFRA-E7105"
	CodeSize        = "AINFRA-E7106"
	CodeStorage     = "AINFRA-E7107"
	CodeInvalid     = "AINFRA-E7110"
	CodeUntrusted   = "AINFRA-E7111"
	CodeAge         = "AINFRA-E7112"
	CodeDeployment  = "AINFRA-E7113"
)

// Failure is one refusal with exactly one stable diagnostic code.
type Failure struct{ Code, Message string }

func (failure *Failure) Error() string { return failure.Message }

// DiagnosticCode returns the stable code.
func (failure *Failure) DiagnosticCode() string { return failure.Code }

// Fail creates a refusal.
func Fail(code, format string, arguments ...any) error {
	return &Failure{Code: code, Message: fmt.Sprintf(format, arguments...)}
}

// Translate gives a refusal of the shared envelope, policy, and directory
// checks the code that this contract assigns to it.
func Translate(err error) error {
	var shared *handover.Failure
	if !errors.As(err, &shared) {
		return err
	}
	code, known := map[string]string{handover.CodeDestination: CodeDestination, handover.CodeKey: CodeKey,
		handover.CodeInvalid: CodeInvalid, handover.CodeUntrusted: CodeUntrusted,
		handover.CodeAge: CodeAge, handover.CodeDeployment: CodeDeployment}[shared.Code]
	if !known {
		return err
	}
	return &Failure{Code: code, Message: shared.Message}
}

// ExitCode returns the process exit code the interface catalog assigns.
func (failure *Failure) ExitCode() int {
	switch failure.Code {
	case CodeDestination, CodeContract, CodeInvalid:
		return 2
	case CodeKey, CodeUntrusted, CodeDeployment:
		return 4
	case CodeAge:
		return 5
	default:
		return 1
	}
}

// Next names the action that resolves the refusal.
func (failure *Failure) Next() string {
	switch failure.Code {
	case CodeRun:
		return "List the runs with 'ainfra status', and check the run storage of this deployment."
	case CodeDestination:
		return "Choose a new directory outside the deployment and the run storage."
	case CodeKey:
		return "Provide an Ed25519 key as PEM PKCS #8 through the signing profile."
	case CodeContract:
		return "Correct ainfra.yaml, the configuration, or the selection of the deployment."
	case CodeBusy:
		return "Wait until the running operation of this deployment ends, then export again."
	case CodeSize:
		return "Select fewer runs with --run, and create several exports."
	case CodeStorage:
		return "Check the run storage, the free space, and their permissions, then export again."
	case CodeInvalid:
		return "Correct the policy, or obtain the complete export from its producer again."
	case CodeAge:
		return "Ask the producer for a current export, or review maximumAge."
	default:
		return "Do not use this export. Obtain it from its producer again or review the policy."
	}
}
