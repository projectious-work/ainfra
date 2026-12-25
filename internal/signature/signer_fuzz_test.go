package signature

import (
	"testing"

	"go.yaml.in/yaml/v3"
)

// FuzzRulesTrust checks that accepted rules can be met by their signers.
func FuzzRulesTrust(f *testing.F) {
	const key = "MCowBQYDK2VwAyEAO2onvM62pC1io6jQKm8Nc2UyFXcd4kOmOsBIoYtZ2ik="
	f.Add([]byte("signers:\n- {name: release, publicKey: \"" + key + "\"}\n"))
	f.Add([]byte("unsigned: allow\n"))
	f.Add([]byte("unsigned: refuse\nthreshold: 0\nsigners: []\n"))
	f.Fuzz(func(t *testing.T, contents []byte) {
		var rules Rules
		if yaml.Unmarshal(contents, &rules) != nil {
			return
		}
		trust, err := rules.Trust()
		if err == nil && (trust.threshold < 1 || !trust.allowUnsigned && len(trust.signers) < trust.threshold) {
			t.Fatalf("accepted rules cannot be met: %#v", trust)
		}
	})
}
