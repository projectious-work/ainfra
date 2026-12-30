package credential

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/projectious-work/ainfra/internal/security"
	"github.com/projectious-work/ainfra/test/baomock"
)

func document(t *testing.T, text string) *yaml.Node {
	t.Helper()
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(text), &node); err != nil {
		t.Fatal(err)
	}
	return node.Content[0]
}

func TestCheckValue(t *testing.T) {
	t.Parallel()
	variable, file := Delivery{Environment: "API_TOKEN"}, Delivery{File: "API_TOKEN_FILE"}
	for _, test := range []struct {
		value    string
		delivery Delivery
		want     string
	}{
		{"12345678", variable, "12345678"},
		{"12345678\r\n", variable, "12345678"},
		{"12345678\n", file, "12345678\n"},
		{"first line\nsecond", file, "first line\nsecond"},
		{strings.Repeat("x", 64<<10), variable, strings.Repeat("x", 64<<10)},
		{"1234567", variable, ""},
		{"1234567\n", variable, ""},
		{"12345678\n\n", variable, ""},
		{"1234\x005678", file, ""},
		{strings.Repeat("x", 64<<10+1), file, ""},
	} {
		got, err := checkValue(test.value, test.delivery)
		if got != test.want || (err != nil) != (test.want == "") {
			t.Errorf("checkValue(%.20q, %+v) = %.20q, %v", test.value, test.delivery, got, err)
		}
	}
}

func TestOpenBaoAddresses(t *testing.T) {
	t.Parallel()
	for address, accepted := range map[string]bool{
		"https://bao.example.com": true, "https://bao.example.com:8200": true,
		"http://127.0.0.1:8200": true, "http://127.9.9.9": true, "http://[::1]:8200": true, "http://localhost": true,
		"http://bao.example.com": false, "http://10.0.0.1:8200": false, "http://localhost.example.com": false,
		"http://127.0.0.1.example.com": false, "https://user:pass@bao.example.com": false,
		"ftp://127.0.0.1": false, "https://bao.example.com/?token=x": false,
	} {
		_, err := ParseProfiles(document(t, "main: {provider: openbao, address: '"+address+
			"', auth: {method: token-file, tokenFile: /run/token}, engine: kv-v2, mount: secret, path: app, field: token}"))
		if accepted != (err == nil) {
			t.Errorf("%s: %v", address, err)
		}
		if err != nil && !Has(err, CodeProfile) {
			t.Errorf("%s: wrong code: %v", address, err)
		}
	}
}

// broker connects one dynamic slot with a simulated OpenBao on the loopback
// interface. The shortened margin makes the lifetime logic testable.
func broker(t *testing.T, server *baomock.Server, margin time.Duration) (*Broker, Host) {
	t.Helper()
	endpoint := httptest.NewServer(server)
	t.Cleanup(endpoint.Close)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	token := filepath.Join(root, "token")
	if err := os.WriteFile(token, []byte("static-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	host := Host{RunsRoot: filepath.Join(root, "runs"), DeploymentRoot: filepath.Join(root, "deployment"),
		Redactor: &security.Redactor{}, margin: margin}
	created, err := New([]Slot{{Name: "api", Engine: "tofu", Phases: []string{PhaseApply},
		Delivery: Delivery{File: "API_TOKEN_FILE"}}}, map[string]string{"api": "main"},
		map[string]Profile{"main": {Provider: ProviderOpenBao, Address: endpoint.URL, Engine: engineDynamic,
			Auth:  Auth{Method: authTokenFile, TokenFile: token},
			Mount: "database", Path: "creds/app", Field: "password", MinimumLifetime: time.Second}}, host)
	if err != nil {
		t.Fatal(err)
	}
	return created, host
}

func dynamicServer(lease, renewed time.Duration) *baomock.Server {
	server := baomock.New(map[string]baomock.Token{"static-token": {}})
	server.PutDynamic("database/creds/app", baomock.Dynamic{TTL: lease, RenewTTL: renewed})
	return server
}

func TestLeaseStaysAliveWhileTheServerRenewsIt(t *testing.T) {
	t.Parallel()
	server := dynamicServer(3*time.Second, 3*time.Second)
	connected, _ := broker(t, server, time.Second)
	lease, err := connected.Acquire(t.Context(), PhaseApply)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-lease.Context(t.Context()).Done():
		t.Fatal("the lease ended: ", lease.Lost())
	case <-time.After(4500 * time.Millisecond):
	}
	if err := errors.Join(lease.Lost(), lease.Close(), lease.Close()); err != nil {
		t.Error(err)
	}
	if server.Count("sys/leases/renew") < 2 || server.Leases() != 0 {
		t.Errorf("renewals=%d leases=%d", server.Count("sys/leases/renew"), server.Leases())
	}
}

func TestLeaseEndsWithTheTokenOfAnotherProgram(t *testing.T) {
	t.Parallel()
	server := dynamicServer(time.Hour, time.Hour)
	server.SetToken("static-token", baomock.Token{TTL: 3 * time.Second})
	connected, _ := broker(t, server, time.Second)
	lease, err := connected.Acquire(t.Context(), PhaseApply)
	if err != nil {
		t.Fatal(err)
	}
	server.Change(func(server *baomock.Server) {
		server.SetToken("static-token", baomock.Token{TTL: time.Second, Renewable: true})
	})
	select {
	case <-lease.Context(t.Context()).Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the lease did not end")
	}
	if !Has(lease.Lost(), CodeLost) {
		t.Errorf("lost: %v", lease.Lost())
	}
	if err := lease.Close(); err != nil {
		t.Error(err)
	}
	if server.Count("auth/token/renew-self") != 0 || server.Count("auth/token/revoke-self") != 0 {
		t.Error("ainfra changed a token that it does not own")
	}
}

func TestDeliveredFileFailuresAreReported(t *testing.T) {
	t.Parallel()
	server := dynamicServer(time.Hour, 0)
	connected, host := broker(t, server, time.Second)
	lease, err := connected.Acquire(t.Context(), PhaseApply)
	if err != nil {
		t.Fatal(err)
	}
	path := lease.Environment()["API_TOKEN_FILE"]
	if !strings.HasPrefix(path, filepath.Join(host.RunsRoot, ".credentials")) {
		t.Errorf("delivered to %s", path)
	}
	if stale := StaleDeliveries("", host.RunsRoot); len(stale) != 0 {
		t.Errorf("a used directory counts as stale: %v", stale)
	}
	lease.files.path = filepath.Join(path, "\x00") // The system cannot remove such a name.
	if err := lease.Close(); !Has(err, CodeCleanup) || !CleanupOnly(err) {
		t.Errorf("close: %v", err)
	}
	if server.Leases() != 0 {
		t.Error("the failed removal prevented the revocation")
	}
	if stale := StaleDeliveries("", host.RunsRoot); len(stale) != 1 || stale[0] != filepath.Dir(path) {
		t.Errorf("stale: %v", stale)
	}
	if err := RemoveStaleDeliveries("", host.RunsRoot); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the stale file remains: %v", err)
	}
}

func TestCancelledAcquisitionStillRevokes(t *testing.T) {
	t.Parallel()
	server := dynamicServer(time.Hour, 0)
	connected, _ := broker(t, server, time.Second)
	ctx, cancel := context.WithCancel(t.Context())
	lease, err := connected.Acquire(ctx, PhaseApply)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := lease.Close(); err != nil || server.Leases() != 0 {
		t.Errorf("close: %v, leases: %d", err, server.Leases())
	}
}

func TestHangingServerDoesNotDelayTheInterruption(t *testing.T) {
	t.Parallel()
	const margin = 2 * time.Second
	server := dynamicServer(9*time.Second, 9*time.Second)
	var hangs atomic.Bool
	endpoint := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if hangs.Load() {
			// The server notices a closed connection only after the body.
			_, _ = io.Copy(io.Discard, request.Body)
			<-request.Context().Done()
			return
		}
		server.ServeHTTP(writer, request)
	}))
	t.Cleanup(endpoint.Close)
	connected, _ := broker(t, server, margin)
	profile := connected.profiles["main"]
	profile.Address = endpoint.URL
	connected.profiles["main"] = profile
	started := time.Now()
	lease, err := connected.Acquire(t.Context(), PhaseApply)
	if err != nil {
		t.Fatal(err)
	}
	hangs.Store(true)
	select {
	case <-lease.Context(t.Context()).Done():
	case <-time.After(9*time.Second - time.Since(started)):
		t.Error("the credential ended before the engine was interrupted")
	}
	hangs.Store(false)
	if err := lease.Close(); err != nil {
		t.Error(err)
	}
	if !Has(lease.Lost(), CodeLost) {
		t.Errorf("lost: %v", lease.Lost())
	}
}
