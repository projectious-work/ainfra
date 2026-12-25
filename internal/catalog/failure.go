// Package catalog describes, signs, and verifies lists of template versions
// that a publisher recommends or revokes. It implements template-catalog@v1.
package catalog

import "fmt"

// Stable diagnostic codes of template-catalog@v1.
const (
	CodeInvalid     = "AINFRA-E7801"
	CodeUntrusted   = "AINFRA-E7802"
	CodeAge         = "AINFRA-E7803"
	CodeUnlisted    = "AINFRA-E7804"
	CodeRevoked     = "AINFRA-E7805"
	CodeAttestation = "AINFRA-E7806"
	CodeKey         = "AINFRA-E7807"
	CodeDestination = "AINFRA-E7808"
	CodeConflict    = "AINFRA-E7809"
)

// Failure is one refusal with exactly one stable diagnostic code.
type Failure struct{ Code, Message string }

func (failure *Failure) Error() string { return failure.Message }

// Fail creates a refusal.
func Fail(code, format string, arguments ...any) error {
	return &Failure{Code: code, Message: fmt.Sprintf(format, arguments...)}
}

// ExitCode returns the process exit code the interface catalog assigns.
func (failure *Failure) ExitCode() int {
	switch failure.Code {
	case CodeInvalid, CodeDestination:
		return 2
	case CodeAge, CodeConflict:
		return 5
	default:
		return 4
	}
}

// Next names the action that resolves the refusal.
func (failure *Failure) Next() string {
	switch failure.Code {
	case CodeInvalid:
		return "Correct the file or setting that the message names."
	case CodeUntrusted:
		return "Do not use this catalog. Obtain it from its publisher again or review the policy."
	case CodeAge:
		return "Update the local copy of the catalog from its publisher."
	case CodeUnlisted:
		return "Choose a version that 'ainfra catalog verify' lists, or ask the publisher to add this one."
	case CodeRevoked:
		return "Change to a version that is not revoked. 'ainfra plan --destroy' and 'ainfra destroy' still work."
	case CodeAttestation:
		return "Choose a version with the required attestation, or review the policy."
	case CodeKey:
		return "Provide an Ed25519 key as PEM PKCS #8 through the signing profile."
	case CodeDestination:
		return "Choose a new directory whose parent exists."
	default:
		return "Correct the source file. A published version never changes; publish a new one instead."
	}
}
