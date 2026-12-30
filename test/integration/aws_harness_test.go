package integration_test

import (
	"archive/zip"
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
)

const (
	awsTemplatePath = "../../templates/aws-kubernetes-baseline"
	awsServerPath   = "../awsmock/server.py"
	awsAccount      = "123456789012"
	// The simulated image catalog is in test/awsmock/server.py.
	awsImageAMD64    = "ami-0123456789abcdef0"
	awsImageARM64    = "ami-0123456789abcdef1"
	awsImageDebian12 = "ami-0123456789abcdef2"
)

// awsDeployment is one isolated copy of the AWS template with its own API.
type awsDeployment struct {
	*deployment
	endpoint string
}

type awsState struct {
	Actions   []string                                `json:"actions"`
	Resources map[string]map[string]map[string]string `json:"resources"`
}

type awsFault struct {
	Action string `json:"action"`
	Skip   int    `json:"skip"`
	Times  int    `json:"times"`
	Status int    `json:"status"`
	Code   string `json:"code"`
}

// awsProvider unpacks the locked provider once for all tests. OpenTofu links to
// an unpacked provider, but would copy 800 MB out of an archive for each run.
var awsProvider = sync.OnceValues(func() (string, error) {
	lock, err := os.ReadFile(filepath.Join(awsTemplatePath, "tofu", ".terraform.lock.hcl"))
	if err != nil {
		return "", err
	}
	match := regexp.MustCompile(`(?m)^\s*version\s*=\s*"([^"]+)"`).FindSubmatch(lock)
	if match == nil {
		return "", errors.New("the AWS lock file names no provider version")
	}
	version := string(match[1])
	mirror, err := filepath.Abs(providerCache + "-aws")
	if err != nil {
		return "", err
	}
	target := filepath.Join(mirror, "registry.opentofu.org", "hashicorp", "aws", version, runtime.GOOS+"_"+runtime.GOARCH)
	if _, err := os.Stat(target); err == nil {
		return mirror, nil
	}
	name := fmt.Sprintf("terraform-provider-aws_%s_%s_%s.zip", version, runtime.GOOS, runtime.GOARCH)
	contents, err := download(fmt.Sprintf(
		"https://github.com/opentofu/terraform-provider-aws/releases/download/v%s/%s", version, name))
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(contents)
	if !bytes.Contains(lock, []byte(`"zh:`+hex.EncodeToString(digest[:])+`"`)) {
		return "", fmt.Errorf("%s does not match the template lock file", name)
	}
	return mirror, unpack(contents, target)
})

// unpack writes the regular files of an archive to a new directory.
func unpack(archive []byte, target string) error {
	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return err
	}
	partial, err := os.MkdirTemp(filepath.Dir(target), "partial-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(partial) }()
	for _, entry := range reader.File {
		if err := extract(entry, filepath.Join(partial, filepath.Base(entry.Name))); err != nil {
			return err
		}
	}
	return os.Rename(partial, target)
}

func extract(entry *zip.File, path string) error {
	source, err := entry.Open()
	if err != nil {
		return err
	}
	defer func() { _ = source.Close() }()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, entry.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(file, source); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

// awsPython returns the interpreter of the development environment.
var awsPython = sync.OnceValues(func() (string, error) {
	output, err := exec.Command("uv", "run", "--frozen", "python", "-c", "import sys; print(sys.executable)").Output()
	return strings.TrimSpace(string(output)), err
})

func startAWS(t *testing.T) string {
	t.Helper()
	python, err := awsPython()
	if err != nil {
		t.Fatal("uv is required: ", err)
	}
	command := exec.Command(python, awsServerPath)
	command.Stderr = os.Stderr
	input, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = input.Close()
		_ = command.Wait()
	})
	address, err := bufio.NewReader(output).ReadString('\n')
	if err != nil {
		t.Fatal("the simulated AWS API did not start: ", err)
	}
	return strings.TrimSpace(address)
}

// deployAWS prepares and locks a deployment. The template is unchanged except
// for an override file with the provider endpoints.
func deployAWS(t *testing.T, variables ...string) *awsDeployment {
	t.Helper()
	if os.Getenv(enableVariable) != "1" {
		t.Skipf("set %s=1 or run scripts/test-infra", enableVariable)
	}
	tofu, err := exec.LookPath("tofu")
	if err != nil {
		t.Fatal("OpenTofu is required: ", err)
	}
	mirror, err := awsProvider()
	if err != nil {
		t.Fatal("prepare the AWS provider: ", err)
	}
	d := &awsDeployment{deployment: &deployment{publicKey: newPublicKey(t)}, endpoint: startAWS(t)}
	home, root := temporary(t), temporary(t)
	d.root = root
	if err := os.CopyFS(filepath.Join(root, "template"), os.DirFS(awsTemplatePath)); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "template", "tofu", "providers_override.tf"), fmt.Sprintf(
		"provider \"aws\" {\n  max_retries = 3\n  endpoints {\n    ec2 = %[1]q\n    sts = %[1]q\n  }\n}\n", d.endpoint))
	write(t, filepath.Join(home, ".tofurc"),
		fmt.Sprintf("provider_installation {\n  filesystem_mirror {\n    path = %q\n  }\n}\n", mirror))
	write(t, filepath.Join(root, "ainfra.yaml"), `apiVersion: ainfra.projectious.work/v1
kind: Deployment
metadata:
  name: aws-mock
  description: AWS baseline against the simulated API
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
    aws-access-key-id: key-id
    aws-secret-access-key: secret-key
    aws-session-token: session-token
`)
	configuration := filepath.Join(home, "config", "ainfra")
	if err := os.MkdirAll(configuration, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(configuration, "config.yaml"), `apiVersion: ainfra.projectious.work/v1
kind: CLIConfig
credentialProfiles:
  key-id: {provider: environment, variable: OPERATOR_KEY_ID}
  secret-key: {provider: environment, variable: OPERATOR_SECRET_KEY}
  session-token: {provider: environment, variable: OPERATOR_SESSION_TOKEN}
`)
	write(t, filepath.Join(root, "backend.hcl"), fmt.Sprintf("path = %q\n", filepath.Join(home, "aws.tfstate")))
	d.environment = []string{
		"HOME=" + home, "PATH=" + filepath.Dir(tofu) + string(os.PathListSeparator) + "/usr/bin:/bin",
		"XDG_CACHE_HOME=" + filepath.Join(home, "cache"), "XDG_CONFIG_HOME=" + filepath.Join(home, "config"),
		"OPERATOR_KEY_ID=ASIAMOCKMOCKMOCKMOCK", "OPERATOR_SECRET_KEY=mock-secret-access-key",
		"OPERATOR_SESSION_TOKEN=mock-session-token",
	}
	d.setAWSVariables(t, variables...)
	d.ainfra(t, "template", "lock")
	return d
}

// setAWSVariables replaces the OpenTofu input with the defaults of the tests
// and the given assignments, which take precedence.
func (d *awsDeployment) setAWSVariables(t *testing.T, assignments ...string) {
	t.Helper()
	values := map[string]string{
		"environment": `"mock"`, "account_id": fmt.Sprintf("%q", awsAccount), "image_id": fmt.Sprintf("%q", awsImageAMD64),
		"tunnel_hostname": `"k3s-admin.example.invalid"`, "bastion_admin_cidrs": `["198.51.100.0/24"]`,
		"admin_ssh_public_keys": fmt.Sprintf("[%q]", d.publicKey),
	}
	for _, assignment := range assignments {
		name, value, _ := strings.Cut(assignment, "=")
		values[strings.TrimSpace(name)] = value
	}
	var file strings.Builder
	for name, value := range values {
		fmt.Fprintf(&file, "%s = %s\n", name, value)
	}
	write(t, filepath.Join(d.root, "terraform.tfvars"), file.String())
}

func (d *awsDeployment) state(t *testing.T) awsState {
	t.Helper()
	response, err := http.Get(d.endpoint + "/_mock/state")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	var state awsState
	if err := json.NewDecoder(response.Body).Decode(&state); err != nil {
		t.Fatal(err)
	}
	return state
}

func (d *awsDeployment) injectAWS(t *testing.T, fault awsFault) {
	t.Helper()
	d.control(t, "faults", fault)
}

// control sends a command to the simulated API itself.
func (d *awsDeployment) control(t *testing.T, command string, argument any) {
	t.Helper()
	body, err := json.Marshal(argument)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.Post(d.endpoint+"/_mock/"+command, "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatal("the simulated API refused the command: ", response.Status)
	}
}

func (d *awsDeployment) requireAWS(t *testing.T, want map[string]int) {
	t.Helper()
	got := map[string]int{}
	for kind, items := range d.state(t).Resources {
		if len(items) > 0 {
			got[kind] = len(items)
		}
	}
	if !maps.Equal(got, want) {
		t.Fatalf("resources at the provider = %v, want %v", got, want)
	}
}

// nativePlanError plans without ainfra and returns the error of OpenTofu
// without line breaks and frames.
func (d *awsDeployment) nativePlanError(t *testing.T) string {
	t.Helper()
	run := func(arguments ...string) (string, error) {
		command := exec.Command("tofu", append([]string{"-chdir=" + filepath.Join(d.root, "template", "tofu")}, arguments...)...)
		command.Env = append([]string{
			"AWS_ACCESS_KEY_ID=ASIAMOCKMOCKMOCKMOCK", "AWS_SECRET_ACCESS_KEY=mock-secret-access-key",
			"AWS_SESSION_TOKEN=mock-session-token",
		}, d.environment...)
		output, err := command.CombinedOutput()
		return string(output), err
	}
	if output, err := run("init", "-input=false", "-backend-config="+filepath.Join(d.root, "backend.hcl")); err != nil {
		t.Fatalf("tofu init: %v\n%s", err, output)
	}
	output, err := run("plan", "-input=false", "-no-color", "-var-file="+filepath.Join(d.root, "terraform.tfvars"))
	if err == nil {
		t.Fatalf("the direct plan succeeded:\n%s", output)
	}
	return strings.Join(strings.Fields(strings.ReplaceAll(output, "│", " ")), " ")
}
