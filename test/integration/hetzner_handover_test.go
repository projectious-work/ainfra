package integration_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeRunner stands in for Ansible Runner, because the simulated servers run
// no operating system. It reports every host of the inventory as unchanged.
const fakeRunner = `#!/bin/sh
if [ "$1" = "--version" ]; then echo 'ansible-runner 2.4.1'; exit 0; fi
while [ "$#" -gt 0 ]; do
  case "$1" in --artifact-dir) artifact="$2"; shift ;; --inventory) inventory="$2"; shift ;; esac
  shift
done
hosts=$(grep -o 'ainfra-mock-[a-z]*-[0-9]*' "$inventory" | sort -u | sed 's/.*/"&":1/' | paste -sd, -)
mkdir -p "$artifact/job_events"
printf '{"event":"playbook_on_stats","event_data":{"changed":{},"dark":{},"failures":{},"ok":{%s},"processed":{%s},"skipped":{}}}\n' "$hosts" "$hosts" > "$artifact/job_events/stats.json"
`

func TestHetznerClusterIsHandedOver(t *testing.T) {
	t.Parallel()
	for serverType, architecture := range map[string]string{"cx23": "amd64", "cax11": "arm64"} {
		t.Run(architecture, func(t *testing.T) {
			t.Parallel()
			d := deployHetzner(t)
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
			write(t, filepath.Join(d.root, "known_hosts"), "10.42.0.2 "+d.publicKey+"\n")
			d.setVariables(t, `server_type = "`+serverType+`"`)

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
						Protocol, Network, Address, Credential, Trust string
						Port                                          int
					}
				}
			}
			if err := json.Unmarshal(contents, &described); err != nil {
				t.Fatal(err)
			}
			cluster := described.Targets["cluster"]
			if len(described.Targets) != 1 || len(cluster.Platforms) != 1 || len(cluster.Endpoints) != 1 ||
				strings.Join(cluster.Capabilities, " ") != "kubernetes" {
				t.Fatalf("targets: %s", contents)
			}
			endpoint := cluster.Endpoints[0]
			var result struct {
				Hosts map[string]struct{ Connection struct{ Address string } }
			}
			if err := json.Unmarshal([]byte(d.artifact(t, run, "output.json")), &result); err != nil {
				t.Fatal(err)
			}
			first := result.Hosts["ainfra-mock-control-01"].Connection.Address
			if cluster.Platforms[0].OS != "linux" || cluster.Platforms[0].Architecture != architecture ||
				endpoint.Address != first || first == "" || endpoint.Port != 6443 || endpoint.Network != "private" ||
				endpoint.Credential != "cluster-admin" || endpoint.Trust != "cluster-ca" {
				t.Errorf("cluster: %+v", cluster)
			}
			policy := filepath.Join(tools, "policy.yaml")
			write(t, policy, "apiVersion: ainfra.projectious.work/v1\nkind: TargetPolicy\ndeployments: [hetzner-mock]\n"+
				"maximumAge: 1h\nunsigned: allow\ncapabilities: [kubernetes]\n")
			d.ainfra(t, "target", "verify", directory, "--policy", policy)
		})
	}
}
