package integration_test

import (
	"encoding/pem"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/projectious-work/ainfra/test/baomock"
	"github.com/projectious-work/ainfra/test/cloudmock"
)

// TestHetznerTokenFromSecretStores repeats the lifecycle with the provider
// token in an encrypted file and in every supported secret store.
func TestHetznerTokenFromSecretStores(t *testing.T) {
	t.Parallel()
	for name, prepare := range map[string]func(*testing.T, *deployment, string) string{
		"sops": sopsProfile, "openbao": openBaoProfile, "vault": vaultProfile, "google-secret-manager": googleProfile,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := deployHetzner(t)
			home := strings.TrimPrefix(d.environment[0], "HOME=")
			d.environment = d.environment[:len(d.environment)-1] // OPERATOR_TOKEN
			d.setCredentialProfile(t, home, prepare(t, d, home))
			d.planAndApply(t)
			d.requireResources(t, map[string]int{"firewalls": 1, "networks": 1, "placement_groups": 1, "servers": 3, "ssh_keys": 1})
			d.planAndDestroy(t)
			d.requireResources(t, map[string]int{})
		})
	}
}

func sopsProfile(t *testing.T, d *deployment, home string) string {
	t.Helper()
	sops, err := exec.LookPath("sops")
	if err != nil {
		t.Fatal("sops is required: ", err)
	}
	keys := filepath.Join(home, "config", "sops", "age", "keys.txt")
	if err := os.MkdirAll(filepath.Dir(keys), 0o700); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("age-keygen", "-o", keys).CombinedOutput(); err != nil {
		t.Fatalf("age-keygen: %v\n%s", err, output)
	}
	recipient, err := exec.Command("age-keygen", "-y", keys).Output()
	if err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(home, "plain.yaml")
	write(t, plain, "hcloud:\n  token: "+providerToken+"\n")
	encrypted, err := exec.Command(sops, "encrypt", "--age", strings.TrimSpace(string(recipient)), plain).Output()
	if err != nil {
		t.Fatal("sops encrypt: ", err)
	}
	file := filepath.Join(home, "hetzner.enc.yaml")
	write(t, file, string(encrypted))
	d.environment = append(d.environment, "AINFRA_SOPS_PATH="+sops)
	return fmt.Sprintf("provider: sops\nfile: %s\nkey: [hcloud, token]", file)
}

func openBaoProfile(t *testing.T, _ *deployment, home string) string {
	t.Helper()
	server := baomock.New(nil)
	server.PutKV("infrastructure", "hetzner/mock", map[string]any{"token": providerToken})
	endpoint := httptest.NewTLSServer(server)
	t.Cleanup(endpoint.Close)
	authority, jwt := filepath.Join(home, "ca.pem"), filepath.Join(home, "identity.jwt")
	write(t, authority, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: endpoint.Certificate().Raw})))
	write(t, jwt, "header.payload.signature")
	return fmt.Sprintf("provider: openbao\naddress: %s\ncaFile: %s\nauth: {method: jwt, role: ainfra-deployer, jwtFile: %s}\n"+
		"engine: kv-v2\nmount: infrastructure\npath: hetzner/mock\nfield: token", endpoint.URL, authority, jwt)
}

func vaultProfile(t *testing.T, d *deployment, home string) string {
	t.Helper()
	return strings.Replace(openBaoProfile(t, d, home), "provider: openbao", "provider: vault", 1)
}

func googleProfile(t *testing.T, _ *deployment, home string) string {
	t.Helper()
	endpoint := httptest.NewTLSServer(cloudmock.New(providerToken))
	t.Cleanup(endpoint.Close)
	authority, jwt := filepath.Join(home, "ca.pem"), filepath.Join(home, "identity.jwt")
	write(t, authority, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: endpoint.Certificate().Raw})))
	write(t, jwt, cloudmock.Token("job:infrastructure"))
	return fmt.Sprintf("provider: google-secret-manager\nproject: example-project\nsecret: api-token\nidentityProvider: %s\n"+
		"serviceAccount: %s\njwtFile: %s\ncaFile: %s\nendpoints: {sts: %q, iamCredentials: %q, secretManager: %q}",
		cloudmock.IdentityProvider, cloudmock.ServiceAccount, jwt, authority, endpoint.URL, endpoint.URL, endpoint.URL)
}
