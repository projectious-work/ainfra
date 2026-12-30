package policy

import "fmt"

// Stable diagnostic codes of policy-checks@v1.
const (
	CodeDenied    = "AINFRA-E8211"
	CodeFailed    = "AINFRA-E8212"
	CodeInvalid   = "AINFRA-E8213"
	CodeUntrusted = "AINFRA-E8214"
)

// Failure is one refusal with exactly one stable diagnostic code.
type Failure struct {
	Code    string
	Message string
}

func (failure *Failure) Error() string { return failure.Message }

// ExitCode returns the process exit code the interface catalog assigns.
func (failure *Failure) ExitCode() int {
	switch failure.Code {
	case CodeDenied, CodeUntrusted:
		return 4
	case CodeInvalid:
		return 2
	default:
		return 1
	}
}

// Next returns the action that resolves the failure.
func (failure *Failure) Next() string {
	switch failure.Code {
	case CodeDenied:
		return "Change the deployment and create a new plan, or ask the owner of the policy."
	case CodeInvalid:
		return "Correct policyChecks in the operator configuration."
	case CodeUntrusted:
		return "Move the file to a trusted place outside the deployment and remove write access for group and others."
	default:
		return "Run the program of the check by hand and correct it, then retry."
	}
}

func fail(code, format string, arguments ...any) *Failure {
	return &Failure{Code: code, Message: fmt.Sprintf(format, arguments...)}
}

// ErrProject refuses checks in the configuration of a project.
func ErrProject() error {
	return fail(CodeUntrusted, "policy checks must not come from the project configuration")
}

// Failures collects every policy failure in an error tree.
func Failures(err error) []*Failure {
	if err == nil {
		return nil
	}
	if failure, ok := err.(*Failure); ok { //nolint:errorlint // the tree is walked explicitly
		return []*Failure{failure}
	}
	switch wrapped := err.(type) { //nolint:errorlint // the tree is walked explicitly
	case interface{ Unwrap() []error }:
		var failures []*Failure
		for _, child := range wrapped.Unwrap() {
			failures = append(failures, Failures(child)...)
		}
		return failures
	case interface{ Unwrap() error }:
		return Failures(wrapped.Unwrap())
	}
	return nil
}
