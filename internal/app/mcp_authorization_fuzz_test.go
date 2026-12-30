package app

import (
	"context"
	"crypto/ed25519"
	"testing"
)

// FuzzVerifyMCPApproval checks that no approval passes without a signature of
// the trusted issuer.
func FuzzVerifyMCPApproval(f *testing.F) {
	key := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	provider := ed25519MCPAuthorizationProvider{issuers: map[string]ed25519.PublicKey{
		"operator-1": key.Public().(ed25519.PublicKey)}}
	f.Add(`{"schemaVersion":1,"grant":{"issuer":"operator-1"},"signature":"AAAA"}`)
	f.Add(`{"schemaVersion":1,"grant":null,"signature":""}{}`)
	f.Fuzz(func(t *testing.T, approval string) {
		if grant, err := provider.Verify(context.Background(), approval); err == nil {
			t.Fatalf("unsigned approval accepted: %#v", grant)
		}
	})
}
