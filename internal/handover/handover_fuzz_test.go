package handover

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

const specification = "../../docs/specs/target-handover/v1/"

func readFixture(f *testing.F, name string) []byte {
	f.Helper()
	contents, err := os.ReadFile(filepath.Join(specification, name))
	if err != nil {
		f.Fatal(err)
	}
	return contents
}

// requireFailure checks that a refusal carries a stable diagnostic code.
func requireFailure(t *testing.T, err error) {
	t.Helper()
	var failure *Failure
	if !errors.As(err, &failure) || failure.Code == "" {
		t.Fatalf("refusal without a diagnostic code: %v", err)
	}
}

func FuzzParsePolicy(f *testing.F) {
	for _, name := range []string{"signed", "threshold-two", "expired-signer", "revoked", "unsigned-allowed"} {
		f.Add(readFixture(f, "fixtures/policies/"+name+".yaml"))
	}
	f.Add(readFixture(f, "fixtures/invalid/policy-other-key.yaml"))
	f.Fuzz(func(t *testing.T, contents []byte) {
		policy, err := ParsePolicy(contents)
		if err != nil {
			requireFailure(t, err)
			return
		}
		if len(policy.deployments) == 0 || policy.maximumAge <= 0 || policy.threshold < 1 ||
			!policy.allowUnsigned && len(policy.signers) < policy.threshold {
			t.Fatalf("accepted policy cannot decide: %#v", policy)
		}
	})
}

func FuzzReadFiles(f *testing.F) {
	const example = "examples/handover/"
	f.Add(readFixture(f, example+ResultFile), readFixture(f, example+TargetFile),
		readFixture(f, example+ProvenanceFile), readFixture(f, example+EnvelopeFile))
	f.Add([]byte("{}"), []byte("null"), []byte("[]"), []byte(`{"payload":"="}`))
	f.Fuzz(func(t *testing.T, result, target, provenance, envelope []byte) {
		_, err := Files{Result: result, Target: target, Provenance: provenance, Envelope: envelope}.Read()
		if err != nil {
			requireFailure(t, err)
		}
	})
}

func FuzzParseSigningKey(f *testing.F) {
	encoded, err := x509.MarshalPKCS8PrivateKey(ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize)))
	if err != nil {
		f.Fatal(err)
	}
	f.Add(string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encoded})))
	f.Add("-----BEGIN PRIVATE KEY-----\n-----END PRIVATE KEY-----")
	f.Fuzz(func(t *testing.T, contents string) {
		key, err := ParseSigningKey(contents)
		if err != nil {
			requireFailure(t, err)
			return
		}
		if len(key) != ed25519.PrivateKeySize {
			t.Fatalf("accepted key has %d bytes", len(key))
		}
	})
}
