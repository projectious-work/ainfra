package handover

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"io"
	"regexp"
	"slices"
	"time"

	"go.yaml.in/yaml/v3"
)

const futureTolerance = 5 * time.Minute

var agePattern = regexp.MustCompile(`^[1-9][0-9]{0,5}[mh]$`)

// Policy is the decision of a consumer about whom and what it trusts.
type Policy struct {
	deployments, capabilities []string
	maximumAge                time.Duration
	allowUnsigned             bool
	threshold                 int
	signers                   []signer
}

type signer struct {
	name                string
	key                 ed25519.PublicKey
	notBefore, notAfter time.Time
	revoked             bool
}

type policyDocument struct {
	APIVersion   string           `yaml:"apiVersion"`
	Kind         string           `yaml:"kind"`
	Deployments  []string         `yaml:"deployments"`
	MaximumAge   string           `yaml:"maximumAge"`
	Unsigned     *string          `yaml:"unsigned"`
	Threshold    *int             `yaml:"threshold"`
	Signers      []signerDocument `yaml:"signers"`
	Capabilities []string         `yaml:"capabilities"`
}

type signerDocument struct {
	Name      string  `yaml:"name"`
	PublicKey string  `yaml:"publicKey"`
	NotBefore *string `yaml:"notBefore"`
	NotAfter  *string `yaml:"notAfter"`
	Revoked   bool    `yaml:"revoked"`
}

// ParsePolicy strictly decodes and validates a TargetPolicy.
func ParsePolicy(contents []byte) (Policy, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(contents, &root); err != nil || hasNull(&root) {
		return Policy{}, invalidPolicy("it is not a YAML document, or a field has no value")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(contents))
	decoder.KnownFields(true)
	var document policyDocument
	if err := decoder.Decode(&document); err != nil {
		return Policy{}, invalidPolicy("a field is unknown, repeated, or has the wrong type")
	}
	var trailing yaml.Node
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return Policy{}, invalidPolicy("it must contain exactly one document")
	}
	return document.policy()
}

func invalidPolicy(reason string) error {
	return Fail(CodeInvalid, "the policy is invalid: %s", reason)
}

func hasNull(node *yaml.Node) bool {
	return node.Tag == "!!null" || slices.ContainsFunc(node.Content, hasNull)
}

func (document policyDocument) policy() (Policy, error) {
	policy := Policy{deployments: document.Deployments, capabilities: document.Capabilities, threshold: 1}
	if document.APIVersion != "ainfra.projectious.work/v1" || document.Kind != "TargetPolicy" {
		return Policy{}, invalidPolicy("apiVersion or kind is not supported")
	}
	if len(document.Deployments) == 0 || len(document.Deployments) > 1000 || repeated(document.Deployments) ||
		slices.ContainsFunc(document.Deployments, func(name string) bool { return !namePattern.MatchString(name) }) {
		return Policy{}, invalidPolicy("deployments must list distinct deployment names")
	}
	age, err := time.ParseDuration(document.MaximumAge)
	if err != nil || !agePattern.MatchString(document.MaximumAge) {
		return Policy{}, invalidPolicy("maximumAge must be a number with the unit m or h")
	}
	policy.maximumAge = age
	if document.Capabilities != nil && (len(document.Capabilities) == 0 || repeated(document.Capabilities) ||
		slices.ContainsFunc(document.Capabilities, func(name string) bool {
			return !slices.Contains([]string{"docker", "kubernetes", "podman", "ssh"}, name)
		})) {
		return Policy{}, invalidPolicy("capabilities must list distinct supported capabilities")
	}
	if document.Unsigned != nil {
		if *document.Unsigned != "allow" && *document.Unsigned != "refuse" {
			return Policy{}, invalidPolicy("unsigned must be allow or refuse")
		}
		policy.allowUnsigned = *document.Unsigned == "allow"
	}
	if document.Threshold != nil {
		policy.threshold = *document.Threshold
	}
	if document.Signers != nil && len(document.Signers) == 0 || len(document.Signers) > 64 ||
		len(document.Signers) == 0 && !policy.allowUnsigned {
		return Policy{}, invalidPolicy("it needs 1 to 64 signers, or unsigned: allow")
	}
	if policy.threshold < 1 || policy.threshold > 16 ||
		(len(document.Signers) > 0 || document.Threshold != nil) && policy.threshold > len(document.Signers) {
		return Policy{}, invalidPolicy("threshold must be between 1 and the number of signers")
	}
	for _, value := range document.Signers {
		candidate, err := value.signer()
		if err != nil {
			return Policy{}, err
		}
		if slices.ContainsFunc(policy.signers, func(other signer) bool {
			return other.name == candidate.name || other.key.Equal(candidate.key)
		}) {
			return Policy{}, invalidPolicy("a signer name or public key occurs twice")
		}
		policy.signers = append(policy.signers, candidate)
	}
	return policy, nil
}

func (document signerDocument) signer() (signer, error) {
	result := signer{name: document.Name, revoked: document.Revoked}
	if !namePattern.MatchString(document.Name) {
		return signer{}, invalidPolicy("a signer has an invalid name")
	}
	encoded, err := base64.StdEncoding.Strict().DecodeString(document.PublicKey)
	if err != nil {
		return signer{}, invalidPolicy("a public key is not valid base64")
	}
	parsed, err := x509.ParsePKIXPublicKey(encoded)
	key, ok := parsed.(ed25519.PublicKey)
	if err != nil || !ok {
		return signer{}, invalidPolicy("a public key is not an Ed25519 key")
	}
	result.key = key
	for _, limit := range []struct {
		text  *string
		value *time.Time
	}{{document.NotBefore, &result.notBefore}, {document.NotAfter, &result.notAfter}} {
		if limit.text == nil {
			continue
		}
		if *limit.value, err = time.Parse(timeLayout, *limit.text); err != nil {
			return signer{}, invalidPolicy("notBefore and notAfter must be UTC times")
		}
	}
	if document.NotBefore != nil && document.NotAfter != nil && !result.notBefore.Before(result.notAfter) {
		return signer{}, invalidPolicy("notBefore must be before notAfter")
	}
	return result, nil
}

func (signer signer) active(at time.Time) bool {
	return !signer.revoked && !at.Before(signer.notBefore) &&
		(signer.notAfter.IsZero() || !at.After(signer.notAfter))
}

func repeated(values []string) bool {
	sorted := slices.Sorted(slices.Values(values))
	return len(slices.Compact(sorted)) != len(values)
}

// Verdict is a successful verification.
type Verdict struct {
	Content Content
	// Signers lists the counted signers. It is empty for an unsigned handover.
	Signers []string
}

// Verify checks a handover against the policy at the given time. The first
// failed check decides the diagnostic.
func (policy Policy) Verify(files Files, now time.Time) (Verdict, error) {
	content, err := files.Read()
	if err != nil {
		return Verdict{}, err
	}
	signers, err := policy.Trust(content.envelope, files.Provenance, now)
	if err != nil {
		return Verdict{}, err
	}
	predicate := content.Statement.Predicate
	if err := policy.Accept(predicate.Deployment.Name, predicate.Run.CompletedAt, now); err != nil {
		return Verdict{}, err
	}
	for _, capability := range policy.capabilities {
		offered := false
		for _, target := range content.Target.Targets {
			offered = offered || slices.Contains(target.Capabilities, capability)
		}
		if !offered {
			return Verdict{}, Fail(CodeCapability, "no target offers the capability %s", capability)
		}
	}
	return Verdict{Content: content, Signers: signers}, nil
}

// RequiresCapabilities reports whether the policy names capabilities of
// targets.
func (policy Policy) RequiresCapabilities() bool { return len(policy.capabilities) > 0 }

// Accept checks the deployment and the age of a document.
func (policy Policy) Accept(deployment, producedAt string, now time.Time) error {
	if !slices.Contains(policy.deployments, deployment) {
		return Fail(CodeDeployment, "the policy does not allow the deployment %q", deployment)
	}
	produced, err := time.Parse(timeLayout, producedAt)
	if err != nil {
		return Fail(CodeInvalid, "the statement has an invalid time")
	}
	switch age := now.Sub(produced); {
	case age > policy.maximumAge:
		return Fail(CodeAge, "the statement is older than the policy allows")
	case age < -futureTolerance:
		return Fail(CodeAge, "the time of the statement lies in the future")
	}
	return nil
}

// Trust returns the names of the counted signers of a statement. The list is
// empty when the policy accepts it unsigned. A nil envelope has no signature.
func (policy Policy) Trust(envelope *Envelope, statement []byte, now time.Time) ([]string, error) {
	if envelope == nil || len(policy.signers) == 0 {
		if !policy.allowUnsigned {
			return nil, Fail(CodeUntrusted, "there is no signature to check, and the policy requires one")
		}
		return []string{}, nil
	}
	if !bytes.Equal(envelope.payload, statement) {
		return nil, Fail(CodeUntrusted, "the signed statement differs from the statement in the directory")
	}
	names := []string{}
	for _, signer := range policy.signers {
		if signer.active(now) && envelope.signedBy(signer.key) {
			names = append(names, signer.name)
		}
	}
	if len(names) < policy.threshold {
		return nil, Fail(CodeUntrusted, "%d of %d required trusted signatures are valid", len(names), policy.threshold)
	}
	slices.Sort(names)
	return names, nil
}
