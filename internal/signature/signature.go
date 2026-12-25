// Package signature signs documents with Ed25519 in DSSE v1 envelopes and
// decides which signers of a policy confirmed them.
package signature

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"

	"github.com/projectious-work/ainfra/internal/inventory"
)

// Envelope is a DSSE v1 envelope.
type Envelope struct {
	PayloadType string      `json:"payloadType"`
	Payload     string      `json:"payload"`
	Signatures  []Signature `json:"signatures"`

	payload    []byte
	signatures [][]byte
}

// Signature is one signature of an envelope. Its key ID is only a hint.
type Signature struct {
	KeyID *string `json:"keyid,omitempty"`
	Sig   string  `json:"sig"`
}

// ParseKey reads one PEM block with an Ed25519 key in PKCS #8.
func ParseKey(contents string) (ed25519.PrivateKey, error) {
	contents = strings.TrimSpace(contents)
	block, rest := pem.Decode([]byte(contents))
	if block == nil || !strings.HasPrefix(contents, "-----BEGIN ") || block.Type != "PRIVATE KEY" || len(block.Headers) != 0 || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errors.New("the signing key is not exactly one PEM block with a PKCS #8 key")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		// The cause could describe the key material.
		return nil, errors.New("the signing key is not a valid PKCS #8 key")
	}
	key, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("the signing key is not an Ed25519 key")
	}
	return key, nil
}

// Sign creates an envelope with one signature over the exact payload bytes.
// The payload type is signed too, so that a signature for one kind of document
// is never valid for another.
func Sign(payload []byte, payloadType string, key ed25519.PrivateKey) ([]byte, error) {
	public, err := x509.MarshalPKIXPublicKey(key.Public())
	if err != nil {
		return nil, errors.New("the signing key has no usable public key")
	}
	digest := sha256.Sum256(public)
	identity := "sha256:" + hex.EncodeToString(digest[:])
	contents, err := json.MarshalIndent(Envelope{PayloadType: payloadType,
		Payload: base64.StdEncoding.EncodeToString(payload),
		Signatures: []Signature{{KeyID: &identity,
			Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(key, preAuthentication(payloadType, payload)))}}}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(contents, '\n'), nil
}

// preAuthentication is the DSSE v1 pre-authentication encoding.
func preAuthentication(payloadType string, payload []byte) []byte {
	header := fmt.Sprintf("DSSEv1 %d %s %d ", len(payloadType), payloadType, len(payload))
	return append([]byte(header), payload...)
}

// Read decodes an envelope for one payload type. It does not decide about
// trust.
func Read(contents []byte, payloadType string) (*Envelope, error) {
	var envelope Envelope
	if err := inventory.DecodeClosed(contents, &envelope); err != nil {
		return nil, err
	}
	if envelope.PayloadType != payloadType || len(envelope.Signatures) == 0 || len(envelope.Signatures) > 16 {
		return nil, errors.New("the payload type or the number of signatures is not supported")
	}
	var err error
	if envelope.payload, err = decodeBase64(envelope.Payload); err != nil || len(envelope.payload) == 0 {
		return nil, errors.New("the payload is not valid base64")
	}
	for _, signature := range envelope.Signatures {
		if signature.KeyID != nil && len(*signature.KeyID) > 256 {
			return nil, errors.New("a key ID is too long")
		}
		decoded, err := decodeBase64(signature.Sig)
		if err != nil || len(decoded) == 0 {
			return nil, errors.New("a signature is not valid base64")
		}
		envelope.signatures = append(envelope.signatures, decoded)
	}
	return &envelope, nil
}

// decodeBase64 accepts only the canonical form. The decoder of the standard
// library skips line breaks.
func decodeBase64(text string) ([]byte, error) {
	if strings.ContainsAny(text, "\r\n") {
		return nil, errors.New("base64 contains a line break")
	}
	return base64.StdEncoding.Strict().DecodeString(text)
}

// Covers reports whether the envelope contains exactly this document.
func (envelope *Envelope) Covers(document []byte) bool {
	return bytes.Equal(envelope.payload, document)
}

func (envelope *Envelope) signedBy(key ed25519.PublicKey) bool {
	message := preAuthentication(envelope.PayloadType, envelope.payload)
	for _, signature := range envelope.signatures {
		if ed25519.Verify(key, message, signature) {
			return true
		}
	}
	return false
}
