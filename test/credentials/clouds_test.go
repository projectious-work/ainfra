package credentials_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/projectious-work/ainfra/test/baomock"
	"github.com/projectious-work/ainfra/test/cloudmock"
)

// These tests cover the sources that version 2 of deployment-credentials adds.

const awsSlots = `
    - name: key
      engine: tofu
      phases: [plan, apply, destroy]
      delivery: {environment: AWS_ACCESS_KEY_ID}
    - name: secret
      engine: tofu
      phases: [plan, apply, destroy]
      delivery: {environment: AWS_SECRET_ACCESS_KEY}
    - name: session
      engine: tofu
      phases: [plan, apply, destroy]
      delivery: {environment: AWS_SESSION_TOKEN}`

const awsBindings = "\n    key: key\n    secret: secret\n    session: session"

// cloud starts a simulated cloud with a trusted certificate and an identity
// token.
func (f *fixture) cloud() (*cloudmock.Server, string) {
	f.t.Helper()
	server := cloudmock.New(secret)
	endpoint := httptest.NewTLSServer(server)
	f.t.Cleanup(endpoint.Close)
	f.write(f.path("ca.pem"), string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE",
		Bytes: endpoint.Certificate().Raw})), 0o644)
	f.identify("job:infrastructure")
	return server, endpoint.URL
}

func (f *fixture) identify(subject string) {
	f.t.Helper()
	f.write(f.path("identity.jwt"), cloudmock.Token(subject)+"\n", 0o600)
}

func (f *fixture) awsProfile(address string) string {
	profiles := ""
	for name, field := range map[string]string{"key": "accessKeyId", "secret": "secretAccessKey", "session": "sessionToken"} {
		profiles += "\n  " + name + ":\n    provider: aws-sts\n    region: eu-central-1\n    endpoint: " + address +
			"\n    caFile: " + f.path("ca.pem") + "\n    roleArn: " + cloudmock.RoleARN +
			"\n    jwtFile: " + f.path("identity.jwt") + "\n    field: " + field
	}
	return profiles
}

func (f *fixture) googleProfile(address string) string {
	return "\n  main:\n    provider: google-secret-manager\n    project: example-project\n    secret: api-token" +
		"\n    identityProvider: " + cloudmock.IdentityProvider + "\n    jwtFile: " + f.path("identity.jwt") +
		"\n    caFile: " + f.path("ca.pem") + "\n    endpoints: {sts: '" + address + "', iamCredentials: '" + address +
		"', secretManager: '" + address + "'}"
}

func TestAWSSessionLifecycle(t *testing.T) {
	t.Parallel()
	f := start(t, awsSlots, "", "")
	server, address := f.cloud()
	f.setBindings(awsBindings)
	f.setProfiles(f.awsProfile(address))
	run := f.plan()
	if got := server.Count("assume"); got != 1 {
		t.Errorf("planning assumed the role %d times", got)
	}
	for _, text := range []string{"AWS_ACCESS_KEY_ID=ASIATESTKEY1", "AWS_SECRET_ACCESS_KEY=secret-access-key-1", "AWS_SESSION_TOKEN=session-token-1"} {
		if got := f.children(text); got != "plan show" {
			t.Errorf("children with %s: %s", text, got)
		}
	}
	bindings := f.credentials(run)
	want := map[string]any{"endpoint": address, "region": "eu-central-1", "roleArn": cloudmock.RoleARN,
		"roleId": "AROATESTROLE12345678", "sessionName": "ainfra", "issuer": "https://ci.example.com",
		"audience": "test-audience", "subject": "job:infrastructure", "field": "accessKeyId"}
	if len(bindings) != 3 || fmt.Sprint(bindings[0]["authority"]) != fmt.Sprint(want) || bindings[0]["version"] != nil {
		t.Errorf("credentials in the plan record: %v", bindings)
	}
	f.ok("apply", "--plan", run)
	f.ok("destroy", "--plan", f.plan("--destroy"))
	for _, request := range server.Requests() {
		if request.Seconds != 3600 {
			t.Errorf("requested lifetime: %d", request.Seconds)
		}
	}
	f.requireNowhere("ASIATESTKEY1", "secret-access-key-1", "session-token-1", "secret-access-key-2",
		"session-token-2", cloudmock.Token("job:infrastructure"))
}

func TestAWSCheckTakesTheShortestSession(t *testing.T) {
	t.Parallel()
	f := start(t, strings.ReplaceAll(awsSlots, "[plan, apply, destroy]", "[apply]"), "", "")
	server, address := f.cloud()
	f.setBindings(awsBindings)
	f.setProfiles(f.awsProfile(address))
	f.plan()
	requests := server.Requests()
	if len(requests) != 1 || requests[0].Seconds != 900 {
		t.Errorf("requests: %+v", requests)
	}
	if f.children("ASIATESTKEY") != "" {
		t.Error("a check delivered the credential")
	}
}

func TestAWSFailuresAndChangesStopApply(t *testing.T) {
	t.Parallel()
	f := start(t, awsSlots, "", "")
	server, address := f.cloud()
	f.setBindings(awsBindings)
	profile := f.awsProfile(address)
	f.setProfiles(profile)
	run := f.plan()
	f.forget()
	fail := func(status int) func() {
		return func() {
			server.Change(func(s *cloudmock.Server) { s.Fail = func(string) int { return status } })
		}
	}
	for name, test := range map[string]struct {
		change func()
		code   string
		exit   int
	}{
		"other subject": {func() { f.identify("job:other") }, "E6006", 5},
		"new role with the same name": {func() {
			server.Change(func(s *cloudmock.Server) { s.RoleID = "AROAOTHERROLE1234567" })
		}, "E6006", 5},
		"other session name": {func() {
			f.setProfiles(strings.ReplaceAll(profile, "region:", "sessionName: other\n    region:"))
		}, "E6006", 5},
		"unknown role":  {func() { f.setProfiles(strings.ReplaceAll(profile, "ci/deployer", "admin")) }, "E6005", 1},
		"denied":        {fail(http.StatusForbidden), "E6005", 1},
		"server error":  {fail(http.StatusServiceUnavailable), "E6005", 1},
		"redirect":      {fail(http.StatusTemporaryRedirect), "E6005", 1},
		"empty answer":  {fail(http.StatusOK), "E6005", 1},
		"short session": {func() { server.Change(func(s *cloudmock.Server) { s.Lifetime = 14 * time.Minute }) }, "E6005", 1},
		"missing token": {func() { _ = os.Remove(f.path("identity.jwt")) }, "E6005", 1},
		"unsafe token": {func() {
			if err := os.Chmod(f.path("identity.jwt"), 0o666); err != nil {
				t.Fatal(err)
			}
		}, "E6003", 4},
		"untrusted certificate": {func() {
			f.setProfiles(strings.ReplaceAll(profile, f.path("ca.pem"), "/etc/ssl/certs/ca-certificates.crt"))
		}, "E6005", 1},
	} {
		test.change()
		if done := f.run("apply", "--plan", run); done.exit != test.exit || done.codes() != test.code {
			t.Errorf("%s: exit=%d %s", name, done.exit, done.text)
		}
		f.setProfiles(profile)
		f.identify("job:infrastructure")
		server.Change(func(s *cloudmock.Server) { s.Fail, s.Lifetime, s.RoleID = nil, 0, "AROATESTROLE12345678" })
	}
	if f.engines() != "" {
		t.Errorf("started engines: %s", f.engines())
	}
	f.ok("apply", "--plan", run)
}

func TestGoogleSecretLifecycle(t *testing.T) {
	t.Parallel()
	for _, account := range []string{"", cloudmock.ServiceAccount} {
		t.Run("account="+account, func(t *testing.T) {
			t.Parallel()
			f := start(t, tofuSlot, apiBinding, "")
			server, address := f.cloud()
			profile := f.googleProfile(address)
			if account != "" {
				profile += "\n    serviceAccount: " + account
			}
			f.setProfiles(profile)
			run := f.plan()
			f.ok("deploy", "--plan", run)
			f.ok("destroy", "--plan", f.plan("--destroy"))
			if got := f.children("API_TOKEN=" + secret); got != "plan show apply plan show apply" {
				t.Errorf("children with the credential: %s", got)
			}
			if used := server.Count("impersonate") > 0; used != (account != "") {
				t.Errorf("impersonation: %v", used)
			}
			binding := f.credentials(run)[0]
			authority, _ := binding["authority"].(map[string]any)
			if binding["version"] != "1" || authority["secret"] != "projects/123456789012/secrets/api-token" ||
				authority["subject"] != "job:infrastructure" || authority["issuer"] != "https://ci.example.com" ||
				authority["serviceAccount"] != account || authority["requestedVersion"] != "latest" {
				t.Errorf("credentials in the plan record: %v", binding)
			}
			f.requireNowhere("google-access-token", cloudmock.Token("job:infrastructure"))
		})
	}
}

func TestGoogleFailuresAndChangesStopApply(t *testing.T) {
	t.Parallel()
	f := start(t, tofuSlot, apiBinding, "")
	server, address := f.cloud()
	profile := f.googleProfile(address) + "\n    serviceAccount: " + cloudmock.ServiceAccount
	f.setProfiles(profile)
	run := f.plan()
	f.forget()
	fail := func(operation string, status int) func() {
		return func() {
			server.Change(func(s *cloudmock.Server) {
				s.Fail = func(received string) int {
					if received == operation {
						return status
					}
					return 0
				}
			})
		}
	}
	for name, test := range map[string]struct {
		change func()
		code   string
		exit   int
	}{
		"other subject": {func() { f.identify("job:other") }, "E6006", 5},
		"no service account": {func() {
			f.setProfiles(f.googleProfile(address))
		}, "E6006", 5},
		"pinned version":  {func() { f.setProfiles(profile + "\n    version: \"1\"") }, "E6006", 5},
		"unknown version": {func() { f.setProfiles(profile + "\n    version: \"9\"") }, "E6005", 1},
		"unknown secret":  {func() { f.setProfiles(strings.Replace(profile, "secret: api-token", "secret: other", 1)) }, "E6005", 1},
		"damaged secret":  {func() { server.Change(func(s *cloudmock.Server) { s.Damaged = true }) }, "E6005", 1},
		"login denied":    {fail("exchange", http.StatusBadRequest), "E6005", 1},
		"account denied":  {fail("impersonate", http.StatusForbidden), "E6005", 1},
		"secret denied":   {fail("access", http.StatusForbidden), "E6005", 1},
		"server error":    {fail("access", http.StatusBadGateway), "E6005", 1},
		"redirect":        {fail("access", http.StatusFound), "E6005", 1},
		"no JWT":          {func() { f.write(f.path("identity.jwt"), "opaque-token", 0o600) }, "E6005", 1},
	} {
		test.change()
		if done := f.run("apply", "--plan", run); done.exit != test.exit || done.codes() != test.code {
			t.Errorf("%s: exit=%d %s", name, done.exit, done.text)
		}
		f.setProfiles(profile)
		f.identify("job:infrastructure")
		server.Change(func(s *cloudmock.Server) { s.Fail, s.Damaged = nil, false })
	}
	if f.engines() != "" {
		t.Errorf("started engines: %s", f.engines())
	}
	f.ok("apply", "--plan", run)

	run = f.plan()
	server.Change(func(s *cloudmock.Server) { s.AddVersion(secret) })
	f.refused("E6006", 5, "apply", "--plan", run)
	f.setProfiles(profile + "\n    allowRotation: true")
	run = f.plan()
	server.Change(func(s *cloudmock.Server) { s.AddVersion(secret) })
	f.identify("job:other")
	f.refused("E6006", 5, "apply", "--plan", run)
	f.identify("job:infrastructure")
	f.ok("apply", "--plan", run)
	server.Change(func(s *cloudmock.Server) { s.AddVersion("short") })
	f.refused("E6005", 1, "plan")
}

// TestVaultProfileUsesTheSameOperations proves that the provider names stay
// apart although the operations are equal.
func TestVaultProfileUsesTheSameOperations(t *testing.T) {
	t.Parallel()
	f := start(t, tofuSlot, apiBinding, "")
	server, bao := f.bao("jwt", kvBody)
	storeSecret(server)
	profile := strings.Replace(bao, "provider: openbao", "provider: vault", 1)
	f.setProfiles(profile + "\n    allowRotation: true")
	run := f.plan()
	if binding := f.credentials(run)[0]; binding["provider"] != "vault" || binding["version"] != "1" {
		t.Errorf("credentials in the plan record: %v", binding)
	}
	f.setProfiles(bao + "\n    allowRotation: true")
	f.refused("E6006", 5, "apply", "--plan", run)
	f.setProfiles(profile + "\n    allowRotation: true")
	storeSecret(server)
	f.ok("apply", "--plan", run)
	if server.Count("auth/token/revoke-self") != server.Count("auth/jwt/login") {
		t.Error("an obtained token was not revoked")
	}

	server.Change(func(s *baomock.Server) {
		s.PutDynamic("database/creds/app", baomock.Dynamic{TTL: time.Hour, RenewTTL: time.Hour})
	})
	f.setProfiles(strings.Replace(profile, kvBody, dynamicBody+"password", 1))
	f.ok("apply", "--plan", f.plan())
	if server.Leases() != 0 {
		t.Errorf("leases=%d", server.Leases())
	}
}

// TestRealVault runs against a real HashiCorp Vault in development mode. Vault
// is no dependency of ainfra, so the test needs an installed executable.
func TestRealVault(t *testing.T) {
	t.Parallel()
	vault, err := exec.LookPath("vault")
	if err != nil {
		t.Skip("vault is not installed")
	}
	f := start(t, tofuSlot, apiBinding, "")
	listener := httptest.NewServer(nil)
	address := strings.TrimPrefix(listener.URL, "http://")
	listener.Close()
	server := exec.Command(vault, "server", "-dev", "-dev-root-token-id=root-token", "-dev-listen-address="+address)
	server.Env = []string{"HOME=" + f.home, "PATH=/usr/bin:/bin"}
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Process.Kill(); _ = server.Wait() })
	command := func(arguments ...string) (string, error) {
		child := exec.Command(vault, arguments...)
		child.Env = []string{"HOME=" + f.home, "VAULT_ADDR=http://" + address, "VAULT_TOKEN=root-token"}
		output, err := child.CombinedOutput()
		return string(output), err
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		if output, err := command("token", "lookup"); err == nil {
			break
		} else if time.Now().After(deadline) {
			t.Fatal("vault did not start: ", output)
		}
	}
	f.write(f.path("policy.hcl"), `path "secret/data/app/token" { capabilities = ["read"] }`, 0o600)
	for _, arguments := range [][]string{
		{"kv", "put", "secret/app/token", "token=" + secret},
		{"policy", "write", "reader", f.path("policy.hcl")},
		{"token", "create", "-id=reader-token", "-policy=reader", "-ttl=1h"},
	} {
		if output, err := command(arguments...); err != nil {
			t.Fatalf("vault %s: %v\n%s", arguments[0], err, output)
		}
	}
	f.write(f.path("token"), "reader-token", 0o600)
	f.setProfiles("\n  main:\n    provider: vault\n    address: http://" + address +
		"\n    auth: {method: token-file, tokenFile: " + f.path("token") + "}" + kvBody)
	run := f.plan()
	f.ok("apply", "--plan", run)
	if got := f.children("API_TOKEN=" + secret); got != "plan show apply" {
		t.Errorf("children with the credential: %s", got)
	}
	run = f.plan()
	if output, err := command("kv", "put", "secret/app/token", "token="+secret); err != nil {
		t.Fatal(output)
	}
	f.refused("E6006", 5, "apply", "--plan", run)
	f.requireNowhere("reader-token")

	// A JWT login with a dynamic secret. Vault issues tokens of a simulated
	// Consul, because that engine needs no further service.
	var mu sync.Mutex
	issued, revoked := 0, 0
	consul := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, received *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if received.Method == http.MethodDelete {
			revoked++
			_, _ = writer.Write([]byte("true"))
			return
		}
		issued++
		_, _ = fmt.Fprintf(writer, `{"AccessorID": "accessor-%d", "SecretID": "consul-token-%d"}`, issued, issued)
	}))
	t.Cleanup(consul.Close)
	key, jwt := signedToken(t)
	f.write(f.path("key.pem"), key, 0o600)
	f.write(f.path("identity.jwt"), jwt, 0o600)
	f.write(f.path("policy.hcl"), `path "consul/creds/app" { capabilities = ["read"] }`, 0o600)
	for _, arguments := range [][]string{
		{"secrets", "enable", "consul"},
		{"write", "consul/config/access", "address=" + strings.TrimPrefix(consul.URL, "http://"), "token=management"},
		{"write", "consul/roles/app", "consul_policies=app", "ttl=1h"},
		{"policy", "write", "consul-reader", f.path("policy.hcl")},
		{"auth", "enable", "jwt"},
		{"write", "auth/jwt/config", "jwt_validation_pubkeys=@" + f.path("key.pem")},
		{"write", "auth/jwt/role/deployer", "role_type=jwt", "user_claim=sub", "bound_audiences=vault", "policies=consul-reader", "ttl=1h"},
	} {
		if output, err := command(arguments...); err != nil {
			t.Fatalf("vault %v: %v\n%s", arguments, err, output)
		}
	}
	f.setProfiles("\n  main:\n    provider: vault\n    address: http://" + address +
		"\n    auth: {method: jwt, role: deployer, jwtFile: " + f.path("identity.jwt") + "}" +
		"\n    engine: dynamic\n    mount: consul\n    path: creds/app\n    field: token")
	f.forget()
	run = f.plan()
	f.ok("apply", "--plan", run)
	if got := f.children("API_TOKEN=consul-token-"); got != "plan show apply" {
		t.Errorf("children with the dynamic credential: %s", got)
	}
	authority, _ := f.credentials(run)[0]["authority"].(map[string]any)
	if authority["entityId"] == "" || fmt.Sprint(authority["policies"]) != "[consul-reader default]" {
		t.Errorf("authority: %v", authority)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		mu.Lock()
		done := issued == 2 && revoked == 2
		mu.Unlock()
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Vault did not revoke every credential")
		}
	}
	f.requireNowhere("consul-token-1", "consul-token-2", jwt)
}

// signedToken returns a public key and a token that it verifies.
func signedToken(t *testing.T) (string, string) {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	public, err := x509.MarshalPKIXPublicKey(&private.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	text := encode([]byte(`{"alg":"ES256","typ":"JWT"}`)) + "." + encode([]byte(fmt.Sprintf(
		`{"sub":"job","aud":"vault","iat":%d,"exp":%d}`, time.Now().Unix(), time.Now().Add(time.Hour).Unix())))
	digest := sha256.Sum256([]byte(text))
	first, second, err := ecdsa.Sign(rand.Reader, private, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	signature := append(first.FillBytes(make([]byte, 32)), second.FillBytes(make([]byte, 32))...)
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: public})), text + "." + encode(signature)
}

// TestSOPSWithManagedKeys decrypts files whose key belongs to a key service.
func TestSOPSWithManagedKeys(t *testing.T) {
	t.Parallel()
	sops := tool(t, "sops")
	for name, test := range map[string]struct {
		flags   []string
		pass    string
		values  map[string]string
		decrypt string
	}{
		"AWS KMS": {[]string{"--kms", "arn:aws:kms:eu-central-1:123456789012:key/11111111-2222-3333-4444-555555555555"},
			"AWS_ENDPOINT_URL_KMS, AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY",
			map[string]string{"AWS_ACCESS_KEY_ID": "ASIATESTKEY", "AWS_SECRET_ACCESS_KEY": "kms-secret-key"}, "Decrypt"},
		"Vault transit": {[]string{"--hc-vault-transit", "%ADDRESS%/v1/transit/keys/ainfra"}, "VAULT_TOKEN",
			map[string]string{"VAULT_TOKEN": "transit-token"}, "transit-decrypt"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := start(t, tofuSlot, apiBinding, "")
			server := cloudmock.New("")
			endpoint := httptest.NewServer(server)
			t.Cleanup(endpoint.Close)
			f.environment["AINFRA_SOPS_PATH"] = sops
			f.environment["AWS_ENDPOINT_URL_KMS"] = endpoint.URL
			for key, value := range test.values {
				f.environment[key] = value
			}
			f.write(f.path("plain.yaml"), plainSecrets, 0o600)
			arguments := []string{"encrypt"}
			for _, flag := range test.flags {
				arguments = append(arguments, strings.Replace(flag, "%ADDRESS%", endpoint.URL, 1))
			}
			command := exec.Command(sops, append(arguments, f.path("plain.yaml"))...)
			for key, value := range f.environment {
				command.Env = append(command.Env, key+"="+value)
			}
			encrypted, err := command.Output()
			if err != nil {
				t.Fatalf("sops encrypt: %v\n%s", err, command.Stderr)
			}
			f.write(f.path("secrets.yaml"), string(encrypted), 0o600)
			profile := "\n  main:\n    provider: sops\n    file: " + f.path("secrets.yaml") + "\n    key: [tokens, 0, value]"
			f.setProfiles(profile)
			f.refused("E6005", 1, "plan") // sops does not receive undeclared variables.
			f.setProfiles(profile + "\n    passEnvironment: [" + test.pass + "]")
			f.forget()
			f.ok("apply", "--plan", f.plan())
			if got := f.children("API_TOKEN=" + secret); got != "plan show apply" {
				t.Errorf("children with the credential: %s", got)
			}
			if server.Count(test.decrypt) != 2 {
				t.Errorf("requests: %+v", server.Requests())
			}
			for _, value := range test.values {
				if f.children(value) != "" {
					t.Error("an engine received the credential of the key service")
				}
			}
			server.Change(func(s *cloudmock.Server) { s.Fail = func(string) int { return http.StatusForbidden } })
			f.refused("E6005", 1, "plan")
			if _, err := os.Stat(filepath.Join(f.project, "plain.yaml")); err == nil {
				t.Error("plaintext in the deployment")
			}
		})
	}
}
