package credential

import (
	"errors"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Stable diagnostic codes of deployment-credentials@v1.
const (
	CodeContract      = "AINFRA-E6001"
	CodeProfile       = "AINFRA-E6002"
	CodeUntrusted     = "AINFRA-E6003"
	CodeExecutable    = "AINFRA-E6004"
	CodeAcquisition   = "AINFRA-E6005"
	CodeAuthority     = "AINFRA-E6006"
	CodeLost          = "AINFRA-E6007"
	CodeCleanup       = "AINFRA-E6008"
	CodeStaleDelivery = "AINFRA-E6009"
)

// Failure is one refusal with exactly one stable diagnostic code. Its message
// may name the slot, the profile, and the provider, and nothing else of a
// profile.
type Failure struct {
	Code    string
	Message string
	Next    string

	line, column int
}

// Position returns the line and column of the cause in its file, or zeros.
func (failure *Failure) Position() (line, column int) { return failure.line, failure.column }

func (failure *Failure) at(node *yaml.Node) *Failure {
	failure.line, failure.column = node.Line, node.Column
	return failure
}

func (failure *Failure) Error() string { return failure.Message }

// ExitCode returns the process exit code the interface catalog assigns.
func (failure *Failure) ExitCode() int {
	switch failure.Code {
	case CodeContract, CodeProfile:
		return 2
	case CodeUntrusted:
		return 4
	case CodeExecutable:
		return 3
	case CodeAuthority:
		return 5
	case CodeLost:
		return 6
	default:
		return 1
	}
}

func fail(code, format string, arguments ...any) *Failure {
	return &Failure{Code: code, Message: fmt.Sprintf(format, arguments...), Next: nextAction(code)}
}

func nextAction(code string) string {
	switch code {
	case CodeContract:
		return "Correct spec.credentials of the template or spec.credentialBindings of the deployment."
	case CodeProfile:
		return "Correct credentialProfiles in the operator configuration."
	case CodeUntrusted:
		return "Move the file to a trusted place and remove write access for group and others."
	case CodeExecutable:
		return "Install sops 3.9.0 or later, or set executables.sops."
	case CodeAcquisition:
		return "Check that the credential source is available and that its value is usable, then retry."
	case CodeAuthority:
		return "Create and review a new plan."
	case CodeLost:
		return "Inspect the provider and the run evidence before any further change."
	case CodeCleanup:
		return "Revoke the credential at its source and run 'ainfra doctor environment'."
	default:
		return "Run 'ainfra doctor environment --reconcile'."
	}
}

// Failures collects every credential failure in an error tree. The second
// result reports whether the tree also has a cause that is not a credential
// failure.
func Failures(err error) ([]*Failure, bool) {
	if err == nil {
		return nil, false
	}
	if failure, ok := err.(*Failure); ok { //nolint:errorlint // the tree is walked explicitly
		return []*Failure{failure}, false
	}
	switch wrapped := err.(type) { //nolint:errorlint // the tree is walked explicitly
	case interface{ Unwrap() []error }:
		var failures []*Failure
		other := false
		for _, child := range wrapped.Unwrap() {
			found, foundOther := Failures(child)
			failures = append(failures, found...)
			other = other || foundOther
		}
		return failures, other
	case interface{ Unwrap() error }:
		if child := wrapped.Unwrap(); child != nil {
			return Failures(child)
		}
	}
	return nil, true
}

// Has reports whether the error tree contains a failure with the given code.
func Has(err error, code string) bool {
	failures, _ := Failures(err)
	for _, failure := range failures {
		if failure.Code == code {
			return true
		}
	}
	return false
}

// CleanupOnly reports whether the only causes are failed removals or
// revocations, so that the operation itself reached its outcome.
func CleanupOnly(err error) bool {
	failures, other := Failures(err)
	if other || len(failures) == 0 {
		return false
	}
	for _, failure := range failures {
		if failure.Code != CodeCleanup {
			return false
		}
	}
	return true
}

func acquisition(profile string, cause error) error {
	var failure *Failure
	if errors.As(cause, &failure) {
		return cause
	}
	return fail(CodeAcquisition, "credential profile %q: %s", profile, cause)
}

// PlanningLost maps a credential that ended while planning. Nothing was
// changed, so the run is discarded instead of inspected.
func PlanningLost(lost error) error {
	return fail(CodeAcquisition, "%s", strings.Replace(lost.Error(), "while the engine ran", "during planning", 1))
}
