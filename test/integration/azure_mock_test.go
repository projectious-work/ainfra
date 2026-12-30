package integration_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/projectious-work/ainfra/test/azuremock"
)

const (
	azureTemplatePath   = "../../templates/azure-kubernetes-baseline"
	azureSubscriptionID = "00000000-0000-0000-0000-000000000001"
	azureTenantID       = "00000000-0000-0000-0000-000000000002"
	azureClientID       = "00000000-0000-0000-0000-000000000003"
	azureClientSecret   = "mock-client-secret-that-must-stay-private"
)

// azureProvider prepares the provider release that the template locks. It is
// unpacked, because OpenTofu links to an unpacked mirror instead of writing
// about 250 MB into every run.
var azureProvider = sync.OnceValues(func() (string, error) {
	lock, err := os.ReadFile(filepath.Join(azureTemplatePath, "tofu", ".terraform.lock.hcl"))
	if err != nil {
		return "", err
	}
	version := regexp.MustCompile(`(?m)^\s*version\s*=\s*"([^"]+)"`).FindSubmatch(lock)
	if version == nil {
		return "", errors.New("the template lock file names no provider version")
	}
	mirror, err := filepath.Abs(providerCache + "-azure")
	if err != nil {
		return "", err
	}
	platform := runtime.GOOS + "_" + runtime.GOARCH
	target := filepath.Join(mirror, "registry.opentofu.org", "hashicorp", "azurerm", string(version[1]), platform)
	if _, err := os.Stat(target); err == nil {
		return mirror, nil // OpenTofu compares the content with the lock file.
	}
	archive := fmt.Sprintf("terraform-provider-azurerm_%s_%s.zip", version[1], platform)
	contents, err := download(fmt.Sprintf(
		"https://github.com/opentofu/terraform-provider-azurerm/releases/download/v%s/%s", version[1], archive))
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(contents)
	if !bytes.Contains(lock, []byte(`"zh:`+hex.EncodeToString(digest[:])+`"`)) {
		return "", fmt.Errorf("%s does not match the template lock file", archive)
	}
	reader, err := zip.NewReader(bytes.NewReader(contents), int64(len(contents)))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return "", err
	}
	unpacked, err := os.MkdirTemp(filepath.Dir(target), ".unpack-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(unpacked) }()
	if err := os.CopyFS(unpacked, reader); err != nil {
		return "", err
	}
	return mirror, os.Rename(unpacked, target)
})

// azureDeployment is one isolated copy of the Azure template with its own API.
type azureDeployment struct {
	*deployment
	cloud *azuremock.API
}

// deployAzure prepares and locks a deployment. The template is unchanged
// except for the address of the Azure environment.
func deployAzure(t *testing.T) *azureDeployment {
	t.Helper()
	if os.Getenv(enableVariable) != "1" {
		t.Skipf("set %s=1 or run scripts/test-infra", enableVariable)
	}
	tofu, err := exec.LookPath("tofu")
	if err != nil {
		t.Fatal("OpenTofu is required: ", err)
	}
	mirror, err := azureProvider()
	if err != nil {
		t.Fatal("prepare the azurerm provider: ", err)
	}
	cloud := azuremock.NewServer(azuremock.Options{
		SubscriptionID: azureSubscriptionID, TenantID: azureTenantID,
		ClientID: azureClientID, ClientSecret: azureClientSecret,
	})
	t.Cleanup(cloud.Close)

	home, root := temporary(t), temporary(t)
	if err := os.CopyFS(filepath.Join(root, "template"), os.DirFS(azureTemplatePath)); err != nil {
		t.Fatal(err)
	}
	providers := filepath.Join(root, "template", "tofu", "providers.tf")
	original, err := os.ReadFile(providers)
	if err != nil {
		t.Fatal(err)
	}
	write(t, providers, strings.Replace(string(original), "provider \"azurerm\" {\n",
		fmt.Sprintf("provider \"azurerm\" {\n  metadata_host = %q\n  environment = \"AzureCloud\"\n", cloud.Host()), 1))
	certificate := filepath.Join(home, "azure-mock.pem")
	write(t, certificate, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cloud.Certificate()})))
	write(t, filepath.Join(home, ".tofurc"),
		fmt.Sprintf("provider_installation {\n  filesystem_mirror {\n    path = %q\n  }\n}\n", mirror))
	write(t, filepath.Join(root, "backend.hcl"), fmt.Sprintf("path = %q\n", filepath.Join(home, "azure.tfstate")))
	write(t, filepath.Join(root, "ainfra.yaml"), `apiVersion: ainfra.projectious.work/v1
kind: Deployment
metadata:
  name: azure-mock
  description: Azure baseline against the simulated API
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
    azure-client-secret: azure
`)
	configuration := filepath.Join(home, "config", "ainfra")
	if err := os.MkdirAll(configuration, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(configuration, "config.yaml"), `apiVersion: ainfra.projectious.work/v1
kind: CLIConfig
credentialProfiles:
  azure:
    provider: environment
    variable: OPERATOR_SECRET
`)
	d := &azureDeployment{cloud: cloud, deployment: &deployment{root: root, publicKey: newPublicKey(t)}}
	d.environment = []string{
		"HOME=" + home, "PATH=" + filepath.Dir(tofu) + string(os.PathListSeparator) + "/usr/bin:/bin",
		"XDG_CACHE_HOME=" + filepath.Join(home, "cache"), "XDG_CONFIG_HOME=" + filepath.Join(home, "config"),
		"SSL_CERT_FILE=" + certificate, "OPERATOR_SECRET=" + azureClientSecret,
	}
	d.configure(t)
	d.ainfra(t, "template", "lock")
	return d
}

// configure writes the minimum OpenTofu input plus extra lines.
func (d *azureDeployment) configure(t *testing.T, extra ...string) {
	t.Helper()
	d.setVariables(t, append([]string{
		fmt.Sprintf("subscription_id = %q", azureSubscriptionID),
		fmt.Sprintf("tenant_id = %q", azureTenantID),
		fmt.Sprintf("client_id = %q", azureClientID),
	}, extra...)...)
}

func (d *azureDeployment) requireCloud(t *testing.T, machines, bastions int) {
	t.Helper()
	want := map[string]int{
		"resourceGroups":                            1,
		"Microsoft.Network/virtualNetworks":         1,
		"Microsoft.Network/virtualNetworks/subnets": 1,
		"Microsoft.Network/natGateways":             1,
		"Microsoft.Network/publicIPAddresses":       1 + bastions,
		"Microsoft.Network/networkSecurityGroups":   1 + bastions,
		"Microsoft.Network/networkInterfaces":       machines + bastions,
		"Microsoft.Compute/virtualMachines":         machines + bastions,
		"Microsoft.Compute/disks":                   machines + bastions,
	}
	if got := d.cloud.Resources(); !maps.Equal(got, want) {
		t.Fatalf("resources at the provider = %v, want %v", got, want)
	}
}

func (d *azureDeployment) requireEmptyCloud(t *testing.T) {
	t.Helper()
	if got := d.cloud.Resources(); len(got) != 0 {
		t.Fatalf("resources left at the provider: %v", got)
	}
}

func TestAzureLifecycleLeavesNothingBehind(t *testing.T) {
	t.Parallel()
	d := deployAzure(t)

	d.configure(t, "worker_count = 1", "enable_temporary_bastion = true")
	applied := d.planAndApply(t)
	d.requireCloud(t, 4, 1)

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

	if summary := d.summary(t, d.plan(t)); summary.changes() != 0 {
		t.Errorf("second plan is not empty: %+v", summary)
	}

	d.configure(t, "worker_count = 1", "enable_temporary_bastion = false")
	d.planAndApply(t)
	d.requireCloud(t, 4, 0)

	d.planAndDestroy(t)
	d.requireEmptyCloud(t)
}

func TestAzureRateLimitIsRetried(t *testing.T) {
	t.Parallel()
	d := deployAzure(t)
	d.cloud.Inject(azuremock.Fault{
		Method: "PUT", Path: "/virtualMachines/", Times: 2, Status: 429, Code: "TooManyRequests",
	})
	d.planAndApply(t)
	limited := slices.DeleteFunc(d.cloud.Requests(), func(r azuremock.Request) bool { return r.Status != 429 })
	if len(limited) != 2 {
		t.Errorf("rate-limited requests = %v, want 2", limited)
	}
	d.requireCloud(t, 3, 0)
}

func TestAzureCapacityShortageIsReportedAndRecoverable(t *testing.T) {
	t.Parallel()
	d := deployAzure(t)
	d.cloud.Inject(azuremock.Fault{
		Method: "PUT", Path: "/virtualMachines/", Skip: 1, Times: 1, Status: 409, Code: "SkuNotAvailable",
	})
	output, err := d.run("apply", "--plan", d.plan(t), "--format", "json")
	if err == nil {
		t.Fatalf("apply succeeded despite the injected fault:\n%s", output)
	}
	if got := d.cloud.Resources()["Microsoft.Compute/virtualMachines"]; got == 0 || got == 3 {
		t.Fatalf("%d machines exist, but the fault was meant to leave a partial deployment", got)
	}

	d.planAndApply(t)
	d.requireCloud(t, 3, 0)
	d.planAndDestroy(t)
	d.requireEmptyCloud(t)
}

// Azure accepts a resource first and may give up on it later. The resource then
// exists, so the deployment must know it to replace or destroy it.
func TestAzureLateFailureIsRecoverable(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{
		"virtualMachines", "networkInterfaces", "natGateways", "publicIPAddresses", "networkSecurityGroups",
		"virtualNetworks", "subnets",
	} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			d := deployAzure(t)
			d.configure(t, "control_plane_count = 1")
			d.failLate(t, kind)
			d.planAndApply(t)
			d.requireCloud(t, 1, 0)
			if summary := d.summary(t, d.plan(t)); summary.changes() != 0 {
				t.Errorf("the plan after the recovery is not empty: %+v", summary)
			}

			d.configure(t, "control_plane_count = 1", "enable_temporary_bastion = true")
			switch kind {
			case "virtualMachines", "networkInterfaces", "publicIPAddresses", "networkSecurityGroups":
				d.failLate(t, kind) // The bastion adds one of each.
			}
			d.planAndDestroy(t)
			d.requireEmptyCloud(t)
		})
	}
}

// failLate applies while the operation of the next created resource fails.
func (d *azureDeployment) failLate(t *testing.T, kind string) {
	t.Helper()
	d.cloud.Inject(azuremock.Fault{Late: true, Method: "PUT", Path: "/" + kind + "/", Times: 1, Code: "AllocationFailed"})
	output, err := d.run("apply", "--plan", d.plan(t), "--format", "json")
	if err == nil {
		t.Fatalf("apply succeeded despite the injected fault:\n%s", output)
	}
}

func TestAzureClusterIsHandedOver(t *testing.T) {
	t.Parallel()
	for serverType, architecture := range map[string]string{"Standard_B2s_v2": "amd64", "Standard_B2ps_v2": "arm64"} {
		t.Run(architecture, func(t *testing.T) {
			t.Parallel()
			d := deployAzure(t)
			tools := temporary(t)
			write(t, filepath.Join(tools, "ansible-runner"), fakeRunner)
			if err := os.Chmod(filepath.Join(tools, "ansible-runner"), 0o700); err != nil { // #nosec G302 -- a test program.
				t.Fatal(err)
			}
			for index, entry := range d.environment {
				if path, found := strings.CutPrefix(entry, "PATH="); found {
					d.environment[index] = "PATH=" + tools + string(os.PathListSeparator) + path
				}
			}
			manifest, err := os.ReadFile(filepath.Join(d.root, "ainfra.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(d.root, "ainfra.yaml"), string(manifest)+"  ssh:\n    knownHosts: known_hosts\n")
			write(t, filepath.Join(d.root, "known_hosts"), "10.42.0.4 "+d.publicKey+"\n")
			d.configure(t, fmt.Sprintf("server_type = %q", serverType))

			run, directory := d.plan(t), filepath.Join(tools, "handover")
			d.ainfra(t, "deploy", "--plan", run)
			d.ainfra(t, "target", "export", "--run", run, "--to", directory)
			contents, err := os.ReadFile(filepath.Join(directory, "target.json"))
			if err != nil {
				t.Fatal(err)
			}
			var described struct {
				Targets map[string]struct {
					Capabilities []string
					Platforms    []struct{ OS, Architecture string }
					Endpoints    []struct {
						Address, Network string
						Port             int
					}
				}
			}
			if err := json.Unmarshal(contents, &described); err != nil {
				t.Fatal(err)
			}
			cluster := described.Targets["cluster"]
			if len(described.Targets) != 1 || len(cluster.Platforms) != 1 || len(cluster.Endpoints) != 1 ||
				!slices.Equal(cluster.Capabilities, []string{"kubernetes"}) {
				t.Fatalf("targets: %s", contents)
			}
			var result struct {
				Hosts map[string]struct{ Connection struct{ Address string } }
			}
			if err := json.Unmarshal([]byte(d.artifact(t, run, "output.json")), &result); err != nil {
				t.Fatal(err)
			}
			first := result.Hosts["ainfra-mock-control-01"].Connection.Address
			endpoint := cluster.Endpoints[0]
			if cluster.Platforms[0].OS != "linux" || cluster.Platforms[0].Architecture != architecture ||
				first == "" || endpoint.Address != first || endpoint.Network != "private" || endpoint.Port != 6443 {
				t.Errorf("cluster: %+v, first server at %s", cluster, first)
			}
		})
	}
}

func TestAzureDestroyKeepsForeignResources(t *testing.T) {
	if testing.Short() {
		t.Skip("the provider repeats its check for more than two minutes")
	}
	t.Parallel()
	d := deployAzure(t)
	d.configure(t, "control_plane_count = 1")
	d.planAndApply(t)
	d.cloud.AddDisk("ainfra-mock", "foreign")

	if output, err := d.run("destroy", "--plan", d.plan(t, "--destroy")); err == nil {
		t.Fatalf("destroy succeeded with a foreign resource in the group:\n%s", output)
	}
	want := map[string]int{"resourceGroups": 1, "Microsoft.Compute/disks": 1}
	if got := d.cloud.Resources(); !maps.Equal(got, want) {
		t.Errorf("resources at the provider = %v, want %v", got, want)
	}
}

func TestAzureRefusesAWrongSecret(t *testing.T) {
	t.Parallel()
	d := deployAzure(t)
	for index, entry := range d.environment {
		if strings.HasPrefix(entry, "OPERATOR_SECRET=") {
			d.environment[index] = "OPERATOR_SECRET=an-expired-client-secret"
		}
	}
	output, err := d.run("plan")
	if err == nil {
		t.Fatalf("plan succeeded with a wrong secret:\n%s", output)
	}
	if strings.Contains(err.Error(), "an-expired-client-secret") {
		t.Error("the error shows the secret")
	}
	d.requireEmptyCloud(t)
}
