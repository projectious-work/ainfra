package handover

import (
	"crypto/ed25519"

	"github.com/projectious-work/ainfra/internal/signature"
)

const payloadType = "application/vnd.in-toto+json"

// ParseSigningKey reads one PEM block with an Ed25519 key in PKCS #8.
func ParseSigningKey(contents string) (ed25519.PrivateKey, error) {
	key, err := signature.ParseKey(contents)
	if err != nil {
		return nil, Fail(CodeKey, "%s", err)
	}
	return key, nil
}

// Sign creates an envelope with one signature over the exact statement bytes.
func Sign(statement []byte, key ed25519.PrivateKey) ([]byte, error) {
	envelope, err := signature.Sign(statement, payloadType, key)
	if err != nil {
		return nil, Fail(CodeKey, "%s", err)
	}
	return envelope, nil
}

// ReadEnvelope decodes an envelope without a decision about its signatures.
func ReadEnvelope(contents []byte) (*signature.Envelope, error) {
	return signature.Read(contents, payloadType)
}
