// Package handover describes, signs, and verifies the targets that one exact
// run offers to a workload tool. It implements target-handover@v1.
package handover

import "fmt"

// Stable diagnostic codes of target-handover@v1.
const (
	CodeEvidence    = "AINFRA-E7001"
	CodeReplaced    = "AINFRA-E7002"
	CodeKey         = "AINFRA-E7003"
	CodeDestination = "AINFRA-E7004"
	CodeInspection  = "AINFRA-E7005"
	CodeInvalid     = "AINFRA-E7010"
	CodeUntrusted   = "AINFRA-E7011"
	CodeAge         = "AINFRA-E7012"
	CodeDeployment  = "AINFRA-E7013"
	CodeCapability  = "AINFRA-E7014"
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

// ExitCode returns the process exit code the interface catalog assigns.
func (failure *Failure) ExitCode() int {
	switch failure.Code {
	case CodeDestination, CodeInvalid:
		return 2
	case CodeCapability:
		return 3
	case CodeKey, CodeUntrusted, CodeDeployment:
		return 4
	case CodeReplaced, CodeAge:
		return 5
	case CodeInspection:
		return 6
	default:
		return 1
	}
}

// Next names the action that resolves the refusal.
func (failure *Failure) Next() string {
	switch failure.Code {
	case CodeEvidence:
		return "Deploy a new plan completely with this ainfra version, then export that run."
	case CodeReplaced:
		return "Export the run that describes the current infrastructure."
	case CodeKey:
		return "Provide an Ed25519 key as PEM PKCS #8 through the signing profile."
	case CodeDestination:
		return "Choose a new directory outside the deployment and the run storage."
	case CodeInspection:
		return "Inspect the provider and the run evidence with 'ainfra doctor run'."
	case CodeInvalid:
		return "Correct the policy, or obtain the complete handover from its producer again."
	case CodeUntrusted, CodeDeployment:
		return "Do not use this handover. Obtain it from its producer again or review the policy."
	case CodeAge:
		return "Ask the producer to deploy and export a current run."
	default:
		return "Choose a target that offers every required capability."
	}
}
