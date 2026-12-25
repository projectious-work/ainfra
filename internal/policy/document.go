package policy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/projectious-work/ainfra/internal/tofu"
)

const (
	maximumViolations = 100
	maximumMessage    = 1000
)

var rulePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,127}$`)

// Input is the closed document that a check receives. It names and counts
// what a plan does, and it never contains a value.
type Input struct {
	SchemaVersion   int         `json:"schemaVersion"`
	Gate            string      `json:"gate"`
	Intent          string      `json:"intent"`
	RunID           string      `json:"runId"`
	Deployment      Deployment  `json:"deployment"`
	Template        Template    `json:"template"`
	Inputs          []InputFile `json:"inputs"`
	Engine          Engine      `json:"engine"`
	Plan            Plan        `json:"plan"`
	CredentialSlots []string    `json:"credentialSlots"`
}

// Deployment identifies the deployment by name and manifest digest.
type Deployment struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
}

// Template identifies the locked template.
type Template struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Source  string `json:"source"`
	Commit  string `json:"commit,omitempty"`
	Digest  string `json:"digest"`
}

// InputFile identifies one input file by its path in the deployment.
type InputFile struct {
	Path   string `json:"path"`
	Digest string `json:"digest"`
}

// Engine identifies the program that created the plan.
type Engine struct {
	Name             string `json:"name"`
	Version          string `json:"version"`
	ExecutableDigest string `json:"executableDigest"`
}

// Plan describes the effect of the saved plan.
type Plan struct {
	Digest    string                `json:"digest"`
	Summary   tofu.Summary          `json:"summary"`
	Resources []tofu.ResourceChange `json:"resources"`
}

// Violation is one violated rule in the words of the policy.
type Violation struct {
	Rule    string `json:"rule"`
	Message string `json:"message"`
}

type decision struct {
	SchemaVersion int         `json:"schemaVersion"`
	Decision      string      `json:"decision"`
	Violations    []Violation `json:"violations"`
}

// parseDecision returns the violations of a denial and nothing for an allowed
// operation. Everything but one complete valid document is an error.
func parseDecision(contents []byte) ([]Violation, error) {
	if len(bytes.TrimSpace(contents)) == 0 {
		return nil, errors.New("the program returned no decision")
	}
	if !utf8.Valid(contents) {
		return nil, errors.New("the decision is not valid JSON")
	}
	if err := exactMembers(contents); err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(contents))
	decoder.DisallowUnknownFields()
	var value decision
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("the decision is invalid: %w", err)
	}
	if value.SchemaVersion != 1 {
		return nil, errors.New("the decision has an unsupported schemaVersion")
	}
	if value.Violations == nil || len(value.Violations) > maximumViolations {
		return nil, fmt.Errorf("the decision needs a list of at most %d violations", maximumViolations)
	}
	for _, violation := range value.Violations {
		if !rulePattern.MatchString(violation.Rule) {
			return nil, errors.New("the decision has an invalid rule name")
		}
		if violation.Message == "" || utf8.RuneCountInString(violation.Message) > maximumMessage ||
			strings.ContainsFunc(violation.Message, unicode.IsControl) {
			return nil, fmt.Errorf("the message of rule %q is empty, too long, or has control characters", violation.Rule)
		}
	}
	switch {
	case value.Decision == "allow" && len(value.Violations) == 0:
		return nil, nil
	case value.Decision == "deny" && len(value.Violations) > 0:
		return value.Violations, nil
	case value.Decision == "allow":
		return nil, errors.New("the decision allows the operation but names a violation")
	case value.Decision == "deny":
		return nil, errors.New("the decision denies the operation without a violation")
	default:
		return nil, errors.New("the decision is neither allow nor deny")
	}
}

// exactMembers refuses duplicate members, trailing data, and names that differ
// from the schema only in case, all of which encoding/json accepts.
func exactMembers(contents []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(contents))
	if err := exactValue(decoder); err != nil {
		return err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return errors.New("the decision must be exactly one JSON document")
	}
	return nil
}

func exactValue(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return errors.New("the decision is not valid JSON")
	}
	delimiter, nested := token.(json.Delim)
	if !nested {
		return nil
	}
	seen := map[string]bool{}
	for decoder.More() {
		if delimiter == '{' {
			token, err := decoder.Token()
			if err != nil {
				return errors.New("the decision is not valid JSON")
			}
			name, _ := token.(string)
			switch name {
			case "schemaVersion", "decision", "violations", "rule", "message":
			default:
				return errors.New("the decision has an unknown field")
			}
			if seen[name] {
				return fmt.Errorf("the decision has the field %q twice", name)
			}
			seen[name] = true
		}
		if err := exactValue(decoder); err != nil {
			return err
		}
	}
	if _, err := decoder.Token(); err != nil {
		return errors.New("the decision is not valid JSON")
	}
	return nil
}
