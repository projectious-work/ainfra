package signature

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"regexp"
	"slices"
	"time"
)

const timeLayout = "2006-01-02T15:04:05Z"

var namePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,62}$`)

// Rules is the part of a policy that decides about signatures. Policies embed
// it in their YAML document.
type Rules struct {
	Unsigned  *string          `yaml:"unsigned"`
	Threshold *int             `yaml:"threshold"`
	Signers   []SignerDocument `yaml:"signers"`
}

// SignerDocument is one signer in a policy.
type SignerDocument struct {
	Name      string  `yaml:"name"`
	PublicKey string  `yaml:"publicKey"`
	NotBefore *string `yaml:"notBefore"`
	NotAfter  *string `yaml:"notAfter"`
	Revoked   bool    `yaml:"revoked"`
}

// Trust is a validated set of rules.
type Trust struct {
	allowUnsigned bool
	threshold     int
	signers       []signer
}

type signer struct {
	name                string
	key                 ed25519.PublicKey
	notBefore, notAfter time.Time
	revoked             bool
}

// Trust validates the rules.
func (rules Rules) Trust() (Trust, error) {
	trust := Trust{threshold: 1}
	if rules.Unsigned != nil {
		if *rules.Unsigned != "allow" && *rules.Unsigned != "refuse" {
			return Trust{}, errors.New("unsigned must be allow or refuse")
		}
		trust.allowUnsigned = *rules.Unsigned == "allow"
	}
	if rules.Threshold != nil {
		trust.threshold = *rules.Threshold
	}
	if rules.Signers != nil && len(rules.Signers) == 0 || len(rules.Signers) > 64 ||
		len(rules.Signers) == 0 && !trust.allowUnsigned {
		return Trust{}, errors.New("it needs 1 to 64 signers, or unsigned: allow")
	}
	if trust.threshold < 1 || trust.threshold > 16 ||
		(len(rules.Signers) > 0 || rules.Threshold != nil) && trust.threshold > len(rules.Signers) {
		return Trust{}, errors.New("threshold must be between 1 and the number of signers")
	}
	for _, value := range rules.Signers {
		candidate, err := value.signer()
		if err != nil {
			return Trust{}, err
		}
		if slices.ContainsFunc(trust.signers, func(other signer) bool {
			return other.name == candidate.name || other.key.Equal(candidate.key)
		}) {
			return Trust{}, errors.New("a signer name or public key occurs twice")
		}
		trust.signers = append(trust.signers, candidate)
	}
	return trust, nil
}

func (document SignerDocument) signer() (signer, error) {
	result := signer{name: document.Name, revoked: document.Revoked}
	if !namePattern.MatchString(document.Name) {
		return signer{}, errors.New("a signer has an invalid name")
	}
	encoded, err := base64.StdEncoding.Strict().DecodeString(document.PublicKey)
	if err != nil {
		return signer{}, errors.New("a public key is not valid base64")
	}
	parsed, err := x509.ParsePKIXPublicKey(encoded)
	key, ok := parsed.(ed25519.PublicKey)
	if err != nil || !ok {
		return signer{}, errors.New("a public key is not an Ed25519 key")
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
			return signer{}, errors.New("notBefore and notAfter must be UTC times")
		}
	}
	if document.NotBefore != nil && document.NotAfter != nil && !result.notBefore.Before(result.notAfter) {
		return signer{}, errors.New("notBefore must be before notAfter")
	}
	return result, nil
}

func (signer signer) active(at time.Time) bool {
	return !signer.revoked && !at.Before(signer.notBefore) &&
		(signer.notAfter.IsZero() || !at.After(signer.notAfter))
}

// Failure states why signatures do not satisfy the rules.
type Failure struct {
	// Unsigned reports a missing envelope or rules without signers.
	Unsigned        bool
	Counted, Needed int
	// Different reports an envelope for another document.
	Different bool
}

func (failure *Failure) Error() string { return "the signatures do not satisfy the policy" }

// Verify returns the names of the counted signers. They are empty when the
// rules accept an unsigned document. A signer counts once.
func (trust Trust) Verify(envelope *Envelope, document []byte, now time.Time) ([]string, *Failure) {
	names := []string{}
	if envelope == nil || len(trust.signers) == 0 {
		if !trust.allowUnsigned {
			return nil, &Failure{Unsigned: true}
		}
		return names, nil
	}
	if !envelope.Covers(document) {
		return nil, &Failure{Different: true}
	}
	for _, signer := range trust.signers {
		if signer.active(now) && envelope.signedBy(signer.key) {
			names = append(names, signer.name)
		}
	}
	if len(names) < trust.threshold {
		return nil, &Failure{Counted: len(names), Needed: trust.threshold}
	}
	slices.Sort(names)
	return names, nil
}
