package catalog

import (
	"bytes"
	"errors"
	"io"
	"regexp"
	"slices"
	"time"

	"github.com/projectious-work/ainfra/internal/signature"
	"go.yaml.in/yaml/v3"
)

const futureTolerance = 5 * time.Minute

var agePattern = regexp.MustCompile(`^[1-9][0-9]{0,5}[mh]$`)

// Causes why a policy does not accept an entry.
const (
	RefusalRevoked     = "revoked"
	RefusalAttestation = "attestation-missing"
)

// Policy is the decision of an operator about whom and what to trust.
type Policy struct {
	catalogs, attestations []string
	maximumAge             time.Duration
	minimumSequence        int
	trust                  signature.Trust
}

type policyDocument struct {
	APIVersion      string   `yaml:"apiVersion"`
	Kind            string   `yaml:"kind"`
	Catalogs        []string `yaml:"catalogs"`
	MaximumAge      string   `yaml:"maximumAge"`
	MinimumSequence *int     `yaml:"minimumSequence"`
	Attestations    []string `yaml:"attestations"`

	signature.Rules `yaml:",inline"`
}

// decodeYAML accepts exactly one document without unknown or empty fields.
func decodeYAML(contents []byte, target any) error {
	var root yaml.Node
	if err := yaml.Unmarshal(contents, &root); err != nil || root.IsZero() || hasNull(&root) {
		return errors.New("it is not a YAML document, or a field has no value")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(contents))
	decoder.KnownFields(true)
	if err := decoder.Decode(target); err != nil {
		return errors.New("a field is unknown, repeated, or has the wrong type")
	}
	var trailing yaml.Node
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return errors.New("it must contain exactly one document")
	}
	return nil
}

func hasNull(node *yaml.Node) bool {
	return node.Tag == "!!null" || slices.ContainsFunc(node.Content, hasNull)
}

// ParsePolicy strictly decodes and validates a CatalogPolicy.
func ParsePolicy(contents []byte) (Policy, error) {
	var document policyDocument
	if err := decodeYAML(contents, &document); err != nil {
		return Policy{}, invalidPolicy(err.Error())
	}
	policy := Policy{catalogs: document.Catalogs, attestations: document.Attestations, minimumSequence: 1}
	if document.APIVersion != documentAPIVersion || document.Kind != "CatalogPolicy" {
		return Policy{}, invalidPolicy("apiVersion or kind is not supported")
	}
	if len(document.Catalogs) == 0 || len(document.Catalogs) > 1000 || repeated(document.Catalogs) ||
		slices.ContainsFunc(document.Catalogs, func(name string) bool { return !namePattern.MatchString(name) }) {
		return Policy{}, invalidPolicy("catalogs must list distinct catalog names")
	}
	age, err := time.ParseDuration(document.MaximumAge)
	if err != nil || !agePattern.MatchString(document.MaximumAge) {
		return Policy{}, invalidPolicy("maximumAge must be a number with the unit m or h")
	}
	policy.maximumAge = age
	if document.MinimumSequence != nil {
		policy.minimumSequence = *document.MinimumSequence
	}
	if policy.minimumSequence < 1 || policy.minimumSequence > maximumSequence {
		return Policy{}, invalidPolicy("minimumSequence must be a positive number")
	}
	if document.Attestations != nil && (len(document.Attestations) == 0 ||
		len(document.Attestations) > maximumAttesting || repeated(document.Attestations) ||
		slices.ContainsFunc(document.Attestations, func(value string) bool { return !validLocation(value, httpsPattern) })) {
		return Policy{}, invalidPolicy("attestations must list distinct HTTPS predicate types")
	}
	if policy.trust, err = document.Trust(); err != nil {
		return Policy{}, invalidPolicy(err.Error())
	}
	return policy, nil
}

func invalidPolicy(reason string) error {
	return Fail(CodeInvalid, "the catalog policy is invalid: %s", reason)
}

func repeated(values []string) bool {
	return len(slices.Compact(slices.Sorted(slices.Values(values)))) != len(values)
}

// Verified is a catalog that satisfies a policy.
type Verified struct {
	Document Document
	// Signers lists the counted signers. It is empty for an unsigned catalog.
	Signers []string
	policy  Policy
}

// Verify checks a catalog at the given time. The first failed check decides
// the diagnostic.
func (policy Policy) Verify(files Files, now time.Time) (Verified, error) {
	document, envelope, err := files.Read()
	if err != nil {
		return Verified{}, err
	}
	signers, failure := policy.trust.Verify(envelope, files.Document, now)
	switch {
	case failure == nil:
	case failure.Unsigned:
		return Verified{}, Fail(CodeUntrusted, "the catalog has no signature, and the policy requires one")
	case failure.Different:
		return Verified{}, Fail(CodeUntrusted, "the signed catalog differs from %s", DocumentFile)
	default:
		return Verified{}, Fail(CodeUntrusted, "the catalog has %d of %d required trusted signatures", failure.Counted, failure.Needed)
	}
	if !slices.Contains(policy.catalogs, document.Name) {
		return Verified{}, Fail(CodeUntrusted, "the policy does not allow the catalog %q", document.Name)
	}
	issued, err := time.Parse(timeLayout, document.IssuedAt)
	if err != nil {
		return Verified{}, Fail(CodeInvalid, "%s has an invalid time", DocumentFile)
	}
	switch age := now.Sub(issued); {
	case age > policy.maximumAge:
		return Verified{}, Fail(CodeAge, "the catalog is older than the policy allows")
	case age < -futureTolerance:
		return Verified{}, Fail(CodeAge, "the catalog was issued in the future")
	case document.Sequence < policy.minimumSequence:
		return Verified{}, Fail(CodeAge, "the catalog has sequence %d, and the policy requires at least %d",
			document.Sequence, policy.minimumSequence)
	}
	return Verified{Document: document, Signers: signers, policy: policy}, nil
}

// Refusals names every cause why the policy does not accept an entry.
func (verified Verified) Refusals(entry Entry) []string {
	refusals := []string{}
	if entry.Status.State == StateRevoked {
		refusals = append(refusals, RefusalRevoked)
	}
	if len(verified.missing(entry)) > 0 {
		refusals = append(refusals, RefusalAttestation)
	}
	return refusals
}

func (verified Verified) missing(entry Entry) []string {
	var missing []string
	types := entry.Types()
	for _, required := range verified.policy.attestations {
		if !slices.Contains(types, required) {
			missing = append(missing, required)
		}
	}
	return missing
}

// Allow decides whether the template content with this digest may be used.
func (verified Verified) Allow(digest string) error {
	index := slices.IndexFunc(verified.Document.Templates, func(entry Entry) bool { return entry.Digest == digest })
	if index < 0 {
		return Fail(CodeUnlisted, "the catalog %s does not list the template content %s", verified.Document.Name, digest)
	}
	entry := verified.Document.Templates[index]
	if entry.Status.State == StateRevoked {
		replacement := ""
		if entry.Status.Replacement != "" {
			replacement = "; its replacement is version " + entry.Status.Replacement
		}
		return Fail(CodeRevoked, "the publisher revoked %s %s%s", entry.Name, entry.Version, replacement)
	}
	if missing := verified.missing(entry); len(missing) > 0 {
		return Fail(CodeAttestation, "%s %s has no attestation of the type %s", entry.Name, entry.Version, missing[0])
	}
	return nil
}
