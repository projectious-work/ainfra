package integration_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/projectious-work/ainfra/test/hcloudmock"
)

const (
	// enableVariable opts in, because these tests need OpenTofu and, on the
	// first run, network access to download the provider.
	enableVariable = "AINFRA_TEST_INFRA"
	templatePath   = "../../templates/hetzner-kubernetes-baseline"
	providerCache  = "../../tmp/test-infra/providers"
	commandTimeout = 2 * time.Minute
)

var (
	ainfraBinary   string
	providerMirror string
)

// runWithBinary prepares the shared read-only inputs of all tests.
func runWithBinary(m *testing.M) int {
	temporary, err := os.MkdirTemp("", "ainfra-integration-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(temporary) }()
	ainfraBinary = filepath.Join(temporary, "ainfra")
	if output, err := exec.Command("go", "build", "-o", ainfraBinary, "../../cmd/ainfra").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build ainfra: %v\n%s", err, output)
		return 1
	}
	if providerMirror, err = mirrorProvider(); err != nil {
		fmt.Fprintln(os.Stderr, "prepare the hcloud provider:", err)
		return 1
	}
	return m.Run()
}

// mirrorProvider downloads the provider release that the template locks, unless
// it is cached, and verifies it against the lock file. Using the GitHub release
// avoids a dependency on the OpenTofu registry.
func mirrorProvider() (string, error) {
	lock, err := os.ReadFile(filepath.Join(templatePath, "tofu", ".terraform.lock.hcl"))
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
	archive := fmt.Sprintf("terraform-provider-hcloud_%s_%s_%s.zip", version[1], runtime.GOOS, runtime.GOARCH)
	target := filepath.Join(mirror, "registry.opentofu.org", "hetznercloud", "hcloud", archive)
	contents, err := os.ReadFile(target)
	if errors.Is(err, os.ErrNotExist) {
		contents, err = download(fmt.Sprintf(
			"https://github.com/hetznercloud/terraform-provider-hcloud/releases/download/v%s/%s", version[1], archive))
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

func download(url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", url, response.Status)
	}
	return io.ReadAll(response.Body)
}

// deployment is one isolated copy of the Hetzner template with its own API.
type deployment struct {
	api         *hcloudmock.API
	root        string
	environment []string
	publicKey   string
}

// deployHetzner prepares and locks a deployment. The template is unchanged
// except for the provider endpoint, which ainfra deliberately does not take
// from the environment.
func deployHetzner(t *testing.T) *deployment {
	t.Helper()
	if os.Getenv(enableVariable) != "1" {
		t.Skipf("set %s=1 or run scripts/test-infra", enableVariable)
	}
	tofu, err := exec.LookPath("tofu")
	if err != nil {
		t.Fatal("OpenTofu is required: ", err)
	}
	api := hcloudmock.New(hcloudmock.Options{ActionPolls: 1})
	server := httptest.NewServer(api)
	t.Cleanup(server.Close)

	home, root := temporary(t), temporary(t)
	if err := os.CopyFS(filepath.Join(root, "template"), os.DirFS(templatePath)); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "template", "tofu", "providers.tf"),
		fmt.Sprintf("provider \"hcloud\" {\n  endpoint = %q\n}\n", server.URL+"/v1"))
	write(t, filepath.Join(home, ".tofurc"),
		fmt.Sprintf("provider_installation {\n  filesystem_mirror {\n    path = %q\n  }\n}\n", providerMirror))
	write(t, filepath.Join(root, "ainfra.yaml"), `apiVersion: ainfra.projectious.work/v1
kind: Deployment
metadata:
  name: hetzner-mock
  description: Hetzner baseline against the simulated API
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
    hcloud-api: hetzner
`)
	d := &deployment{root: root}
	d.setCredentialProfile(t, home, "provider: environment\nvariable: OPERATOR_TOKEN")
	// Each run has its own workspace, so the state needs a path outside it.
	write(t, filepath.Join(root, "backend.hcl"), fmt.Sprintf("path = %q\n", filepath.Join(home, "hetzner.tfstate")))

	d.api, d.publicKey = api, newPublicKey(t)
	d.environment = []string{
		"HOME=" + home, "PATH=" + filepath.Dir(tofu) + string(os.PathListSeparator) + "/usr/bin:/bin",
		"XDG_CACHE_HOME=" + filepath.Join(home, "cache"), "XDG_CONFIG_HOME=" + filepath.Join(home, "config"),
		// The provider only checks that a token has 64 characters.
		"OPERATOR_TOKEN=" + providerToken,
	}
	d.setVariables(t)
	d.ainfra(t, "template", "lock")
	return d
}

// providerToken satisfies the only check of the provider, the length.
var providerToken = strings.Repeat("mock", 16)

// setCredentialProfile writes the operator configuration.
func (d *deployment) setCredentialProfile(t *testing.T, home, profile string) {
	t.Helper()
	directory := filepath.Join(home, "config", "ainfra")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(directory, "config.yaml"), "apiVersion: ainfra.projectious.work/v1\nkind: CLIConfig\n"+
		"credentialProfiles:\n  hetzner:\n    "+strings.ReplaceAll(profile, "\n", "\n    ")+"\n")
}

// temporary returns a test directory without symbolic links, so that
// paths compare equal on macOS, where the temporary path contains one.
func temporary(t *testing.T) string {
	t.Helper()
	directory, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return directory
}

func newPublicKey(t *testing.T) string {
	t.Helper()
	key, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var blob []byte
	for _, field := range [][]byte{[]byte("ssh-ed25519"), key} {
		blob = binary.BigEndian.AppendUint32(blob, uint32(len(field)))
		blob = append(blob, field...)
	}
	return "ssh-ed25519 " + base64.StdEncoding.EncodeToString(blob) + " mock"
}

func write(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

// setVariables replaces the OpenTofu input with the minimum plus extra lines.
func (d *deployment) setVariables(t *testing.T, extra ...string) {
	t.Helper()
	lines := append([]string{
		`environment           = "mock"`,
		`tunnel_hostname       = "k3s-admin.example.invalid"`,
		`bastion_admin_cidrs   = ["198.51.100.0/24"]`,
		fmt.Sprintf(`admin_ssh_public_keys = [%q]`, d.publicKey),
	}, extra...)
	write(t, filepath.Join(d.root, "terraform.tfvars"), strings.Join(lines, "\n")+"\n")
}

func (d *deployment) inject(t *testing.T, fault hcloudmock.Fault) {
	t.Helper()
	if err := d.api.Inject(fault); err != nil {
		t.Fatal(err)
	}
}

// run executes ainfra in the deployment and returns its standard output.
func (d *deployment) run(arguments ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, ainfraBinary, arguments...)
	command.Dir, command.Env = d.root, d.environment
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		return stdout.String(), fmt.Errorf("ainfra %s: %w\n%s%s",
			strings.Join(arguments, " "), err, stdout.String(), stderr.String())
	}
	return stdout.String(), nil
}

func (d *deployment) ainfra(t *testing.T, arguments ...string) string {
	t.Helper()
	output, err := d.run(arguments...)
	if err != nil {
		t.Fatal(err)
	}
	return output
}

// plan creates a saved plan and returns its run ID.
func (d *deployment) plan(t *testing.T, flags ...string) string {
	t.Helper()
	output := d.ainfra(t, append([]string{"plan", "--format", "json"}, flags...)...)
	var envelope struct {
		Result struct {
			RunID string `json:"runId"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(output), &envelope); err != nil || envelope.Result.RunID == "" {
		t.Fatalf("plan result has no run ID (%v):\n%s", err, output)
	}
	return envelope.Result.RunID
}

func (d *deployment) planAndApply(t *testing.T) string {
	t.Helper()
	run := d.plan(t)
	d.ainfra(t, "apply", "--plan", run)
	return run
}

func (d *deployment) planAndDestroy(t *testing.T) {
	t.Helper()
	run := d.plan(t, "--destroy")
	if d.summary(t, run).Delete == 0 {
		t.Fatal("the destroy plan deletes nothing")
	}
	d.ainfra(t, "destroy", "--plan", run)
}

type planSummary struct{ Create, Update, Delete, Replace int }

func (s planSummary) changes() int { return s.Create + s.Update + s.Delete + s.Replace }

func (d *deployment) summary(t *testing.T, run string) planSummary {
	t.Helper()
	var summary planSummary
	if err := json.Unmarshal([]byte(d.artifact(t, run, "plan.json")), &summary); err != nil {
		t.Fatal(err)
	}
	return summary
}

func (d *deployment) artifact(t *testing.T, run, name string) string {
	t.Helper()
	home := strings.TrimPrefix(d.environment[0], "HOME=")
	contents, err := os.ReadFile(filepath.Join(home, ".local", "state", "ainfra", "runs", run, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(contents)
}

func (d *deployment) requireResources(t *testing.T, want map[string]int) {
	t.Helper()
	if got := d.api.Resources(); !maps.Equal(got, want) {
		t.Fatalf("resources at the provider = %v, want %v", got, want)
	}
}
