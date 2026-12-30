package integration_test

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"maps"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/projectious-work/ainfra/test/gcemock"
)

const (
	googleTemplatePath = "../../templates/google-cloud-kubernetes-baseline"
	googleProject      = "mock-project"
)

// googleMirror prepares the provider only when a test needs it.
var googleMirror = sync.OnceValues(mirrorGoogleProvider)

// mirrorGoogleProvider downloads the provider build of OpenTofu that the
// template locks, unless it is cached, and verifies it against the lock file.
func mirrorGoogleProvider() (string, error) {
	lock, err := os.ReadFile(filepath.Join(googleTemplatePath, "tofu", ".terraform.lock.hcl"))
	if err != nil {
		return "", err
	}
	version := regexp.MustCompile(`(?m)^\s*version\s*=\s*"([^"]+)"`).FindSubmatch(lock)
	if version == nil {
		return "", errors.New("the template lock file names no provider version")
	}
	mirror, err := filepath.Abs(providerCache)
	if err != nil {
		return "", err
	}
	archive := fmt.Sprintf("terraform-provider-google_%s_%s_%s.zip", version[1], runtime.GOOS, runtime.GOARCH)
	target := filepath.Join(mirror, "registry.opentofu.org", "hashicorp", "google", archive)
	contents, err := os.ReadFile(target)
	if errors.Is(err, os.ErrNotExist) {
		contents, err = download(fmt.Sprintf(
			"https://github.com/opentofu/terraform-provider-google/releases/download/v%s/%s", version[1], archive))
	}
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(contents)
	if !bytes.Contains(lock, []byte(`"zh:`+hex.EncodeToString(digest[:])+`"`)) {
		return "", fmt.Errorf("%s does not match the template lock file", archive)
	}
	if _, err := zip.NewReader(bytes.NewReader(contents), int64(len(contents))); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return "", err
	}
	return mirror, os.WriteFile(target, contents, 0o600)
}

// googleDeployment is one isolated copy of the Google Cloud template with its
// own API. It shares the ainfra commands with the Hetzner deployment.
type googleDeployment struct {
	*deployment
	cloud *gcemock.API
}

func deployGoogle(t *testing.T) *googleDeployment {
	t.Helper()
	if os.Getenv(enableVariable) != "1" {
		t.Skipf("set %s=1 or run scripts/test-infra", enableVariable)
	}
	tofu, err := exec.LookPath("tofu")
	if err != nil {
		t.Fatal("OpenTofu is required: ", err)
	}
	mirror, err := googleMirror()
	if err != nil {
		t.Fatal("prepare the google provider: ", err)
	}
	cloud := gcemock.New(googleProject)
	server := httptest.NewServer(cloud)
	t.Cleanup(server.Close)

	home, root := temporary(t), temporary(t)
	if err := os.CopyFS(filepath.Join(root, "template"), os.DirFS(googleTemplatePath)); err != nil {
		t.Fatal(err)
	}
	provider := filepath.Join(root, "template", "tofu", "providers.tf")
	settings, err := os.ReadFile(provider) // #nosec G304 -- a path of this test.
	if err != nil {
		t.Fatal(err)
	}
	write(t, provider, strings.Replace(string(settings), "provider \"google\" {\n",
		fmt.Sprintf("provider \"google\" {\n  compute_custom_endpoint = %q\n", server.URL+"/compute/v1/"), 1))
	write(t, filepath.Join(home, ".tofurc"),
		fmt.Sprintf("provider_installation {\n  filesystem_mirror {\n    path = %q\n  }\n}\n", mirror))
	write(t, filepath.Join(root, "known_hosts"), "# no server is started\n")
	write(t, filepath.Join(root, "ainfra.yaml"), `apiVersion: ainfra.projectious.work/v1
kind: Deployment
metadata:
  name: google-mock
  description: Google Cloud baseline against the simulated API
spec:
  template:
    source: local:./template
  inputs:
    tofu:
      backendConfigFiles:
        - backend.hcl
      variableFiles:
        - terraform.tfvars
  credentialBindings:
    google-cloud-api: hetzner
  ssh:
    knownHosts: known_hosts
`)
	d := &googleDeployment{&deployment{root: root, publicKey: newPublicKey(t)}, cloud}
	// The shared harness names its only profile "hetzner".
	d.setCredentialProfile(t, home, "provider: environment\nvariable: OPERATOR_CREDENTIAL")
	write(t, filepath.Join(root, "backend.hcl"), fmt.Sprintf("path = %q\n", filepath.Join(home, "google.tfstate")))
	d.environment = []string{
		"HOME=" + home, "PATH=" + filepath.Dir(tofu) + string(os.PathListSeparator) + "/usr/bin:/bin",
		"XDG_CACHE_HOME=" + filepath.Join(home, "cache"), "XDG_CONFIG_HOME=" + filepath.Join(home, "config"),
		"OPERATOR_CREDENTIAL=" + serviceAccountKey(t, server.URL+gcemock.TokenPath),
	}
	d.setGoogleVariables(t)
	d.ainfra(t, "template", "lock")
	return d
}

// serviceAccountKey returns a throwaway key in the format of Google Cloud, with
// line breaks, that asks the simulated API for access tokens.
func serviceAccountKey(t *testing.T, tokenAddress string) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	contents, err := json.MarshalIndent(map[string]string{
		"type": "service_account", "project_id": googleProject, "private_key_id": "mock",
		"private_key":  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encoded})),
		"client_email": "deployer@mock-project.iam.gserviceaccount.com", "token_uri": tokenAddress,
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(contents)
}

func (d *googleDeployment) setGoogleVariables(t *testing.T, extra ...string) {
	t.Helper()
	d.setVariables(t, append([]string{fmt.Sprintf("project_id = %q", googleProject)}, extra...)...)
}

func (d *googleDeployment) requireCloud(t *testing.T, want map[string]int) {
	t.Helper()
	if got := d.cloud.Resources(); !maps.Equal(got, want) {
		t.Fatalf("resources at the provider = %v, want %v", got, want)
	}
}

func googleResources(instances, firewalls int) map[string]int {
	return map[string]int{
		"networks": 1, "subnetworks": 1, "routers": 1,
		"firewalls": firewalls, "instances": instances, "disks": instances,
	}
}

func TestGoogleLifecycleLeavesNothingBehind(t *testing.T) {
	t.Parallel()
	d := deployGoogle(t)

	d.setGoogleVariables(t, "worker_count = 1", "enable_temporary_bastion = true")
	applied := d.planAndApply(t)
	d.requireCloud(t, googleResources(5, 2))

	d.ainfra(t, "output", "--run", applied)
	d.ainfra(t, "inventory", "--run", applied)
	inventory := d.artifact(t, applied, "inventory.yaml")
	for _, host := range []string{"control-01", "control-02", "control-03", "worker-01"} {
		if !strings.Contains(inventory, "ainfra-mock-"+host) {
			t.Errorf("inventory misses %s:\n%s", host, inventory)
		}
	}
	if strings.Contains(inventory, "203.0.113.") {
		t.Errorf("inventory exposes a public address:\n%s", inventory)
	}

	// The host keys are known only after the first apply. A plan without
	// changes binds them.
	write(t, filepath.Join(d.root, "known_hosts"), "10.42.0.2 "+d.publicKey+"\n")
	repeated := d.plan(t)
	if summary := d.summary(t, repeated); summary.changes() != 0 {
		t.Errorf("second plan is not empty: %+v", summary)
	}
	d.ainfra(t, "apply", "--plan", repeated)

	d.setGoogleVariables(t, "worker_count = 1", "enable_temporary_bastion = false")
	d.planAndApply(t)
	d.requireCloud(t, googleResources(4, 1))

	d.planAndDestroy(t)
	d.requireCloud(t, map[string]int{})
}

func TestGoogleServersArePrivateAndHaveNoCloudIdentity(t *testing.T) {
	t.Parallel()
	d := deployGoogle(t)
	d.planAndApply(t)
	zones := map[any]bool{}
	for _, name := range []string{"control-01", "control-02", "control-03"} {
		server := d.cloud.Get("instances", "ainfra-mock-"+name)
		if accounts, _ := server["serviceAccounts"].([]any); len(accounts) != 0 {
			t.Errorf("%s has a service account: %v", name, accounts)
		}
		contents, err := json.Marshal(server)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(contents), "natIP") {
			t.Errorf("%s has a public address", name)
		}
		if !strings.Contains(string(contents), "ainfra:"+d.publicKey) {
			t.Errorf("%s does not get the key of the operator", name)
		}
		zones[server["zone"]] = true
	}
	rule := d.cloud.Get("firewalls", "ainfra-mock-nodes")
	var ports []string
	for _, allowed := range rule["allowed"].([]any) {
		ports = append(ports, fmt.Sprint(allowed.(map[string]any)["IPProtocol"], allowed.(map[string]any)["ports"]))
	}
	slices.Sort(ports)
	if got := fmt.Sprint(rule["sourceRanges"], ports); got != "[10.42.0.0/16] [icmp<nil> tcp[22 2379-2380 6443 10250] udp[8472]]" {
		t.Errorf("nodes accept %s", got)
	}
	if len(zones) != 3 {
		t.Errorf("the control plane uses the zones %v, want 3", zones)
	}
}

func TestGoogleServersSurviveANewImageAndANewKey(t *testing.T) {
	t.Parallel()
	d := deployGoogle(t)
	d.planAndApply(t)
	server := func() map[string]any { return d.cloud.Get("instances", "ainfra-mock-control-01") }
	before := server()["id"]

	d.cloud.PublishImage("debian-13", "debian-13-trixie-v20270101")
	if summary := d.summary(t, d.plan(t)); summary.changes() != 0 {
		t.Errorf("a new image changes existing servers: %+v", summary)
	}

	old := d.publicKey
	d.publicKey = newPublicKey(t)
	d.setGoogleVariables(t)
	run := d.plan(t)
	if summary := d.summary(t, run); summary != (planSummary{Update: 3}) {
		t.Errorf("a new key does more than update the servers: %+v", summary)
	}
	d.ainfra(t, "apply", "--plan", run)
	contents, err := json.Marshal(server()["metadata"])
	if err != nil {
		t.Fatal(err)
	}
	if server()["id"] != before || strings.Contains(string(contents), old) ||
		!strings.Contains(string(contents), "ainfra:"+d.publicKey) {
		t.Error("the key was not replaced on the existing server")
	}
}

func TestGoogleRateLimitIsRetried(t *testing.T) {
	t.Parallel()
	d := deployGoogle(t)
	// The provider recognizes the limit by this message.
	d.cloud.Inject(gcemock.Fault{
		Method: "POST", Path: "zones/*/instances", Times: 2, Status: 403, Code: "rateLimitExceeded",
		Message: "Quota exceeded for quota metric 'Queries' and limit 'Queries per minute' of service 'compute.googleapis.com'",
	})
	d.planAndApply(t)
	limited := slices.DeleteFunc(d.cloud.Requests(), func(r gcemock.Request) bool { return r.Status != 403 })
	if len(limited) != 2 {
		t.Errorf("rate-limited requests = %v, want 2", limited)
	}
	d.requireCloud(t, googleResources(3, 1))
}

func TestGooglePartialFailureIsReportedAndRecoverable(t *testing.T) {
	t.Parallel()
	for name, fault := range map[string]gcemock.Fault{
		"no capacity": {Code: "ZONE_RESOURCE_POOL_EXHAUSTED"},
		"no quota":    {Status: 403, Code: "quotaExceeded"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := deployGoogle(t)
			fault.Method, fault.Path, fault.Skip = "POST", "zones/*/instances", 1
			d.cloud.Inject(fault)
			output, err := d.run("apply", "--plan", d.plan(t), "--format", "json")
			if err == nil {
				t.Fatalf("apply succeeded despite the injected fault:\n%s", output)
			}
			if d.cloud.Resources()["instances"] == 0 {
				t.Fatal("the fault was meant to leave a partial deployment")
			}

			d.planAndApply(t)
			d.requireCloud(t, googleResources(3, 1))
			d.planAndDestroy(t)
			d.requireCloud(t, map[string]int{})
		})
	}
}
