# Phase 9: Initial production template

Status: shipped in v1.0.0-alpha.9; live certification complete

Phase 9 adds `templates/hetzner-kubernetes-baseline`, the first provider-backed
ainfra v1 production candidate. It provisions ownership-labelled Hetzner
resources, emits private-address inventory, bootstraps pinned K3s through
template-owned Ansible, runs a checksum-pinned connector for an externally
managed Cloudflare Tunnel, and makes public SSH available only through an
explicit temporary bastion.

## 2026-08-21 Requirement disposition

| Requirement | Evidence |
|---|---|
| V1 template contract and native inputs | `ainfra-template.yaml`, `tofu/`, `ansible/`, and `examples/minimal/` |
| Private management and narrow ingress | Private inventory output, node firewall without public TCP rules, opt-in bastion CIDRs |
| External secrets and no key generation | Native secret variables, root-only files, `no_log`, and policy tests prohibiting generated credentials |
| Pinned dependencies | hcloud 1.64.0 lockfile, K3s v1.36.1+k3s1, cloudflared 2026.7.2, exact runtime checksums |
| Kubernetes bootstrap boundary | Initial K3s services and membership verification; no workloads or day-two operations |
| Documentation and variable drift | Complete README, four-section native reference, doctor checks, and permanent Go/Python tests |
| Offline engine validation | OpenTofu fmt/init/validate and Ansible syntax in `tests/validate.sh` |
| Live certification | Cost-approved disposable lifecycle passed: zero-change convergence, tunnel-only administration after bastion removal, exact destruction, and independent provider-side leak check |

## 2026-08-21 Implementation-time selections

The accepted dependency decision is
`DEC-20260821_0208-FreshMoss-pin-phase-9-provider-and-bootstrap`. The selected
Hetzner provider is 1.64.0, K3s is v1.36.1+k3s1, and cloudflared is 2026.7.2.
The provider is locked through OpenTofu. Runtime binaries require documented
architecture-specific SHA-256 inputs and never resolve a mutable channel.

## 2026-08-21 Review outcome

Independent requirements, implementation, and documentation audits identified
the current contract, historical-baseline mismatch, and evidence boundary. The
implementation removed the historical v1alpha1 manifest, direct node ingress,
and unsupported provider-variable layer. It added the current v1 manifest,
standard inventory output, tunnel/bastion semantics, initial K3s bootstrap,
complete variable documentation, and offline conformance tests.

Offline evidence alone did not establish certification. The subsequent
cost-approved disposable lifecycle recorded reviewed apply, configure,
zero-change check, bastion removal, exact destroy, and independent
ownership-scoped Hetzner teardown evidence. Phase 9 shipped in
`v1.0.0-alpha.9`; see the Phase 9 changelog and release notes for the
certification outcome and published artifacts.

## 2026-12-24 Pod traffic in the node firewall

The node firewall dropped all forwarded packets and accepted the Kubernetes API
only from the private network. Nodes joined, but no pod could use DNS, the API,
other nodes, or the internet. The live certification checked nodes, not pods,
so it did not notice. Every reload also ran `flush ruleset`, which deletes the
rules K3s manages.

The rules now accept traffic from the pod network on the K3s interfaces `cni0`
and `flannel.1`, and replace only their own table. K3s documentation suggests
accepting everything from pods. The template is narrower: on nodes, pods reach
only ports 6443 and 10250. Access from the private network to pods stays closed
as before.

Evidence from 2026-12-24, K3s v1.36.1+k3s1 with one server and one agent in
separate network namespaces of one Linux machine:

| Check | Old rules | New rules |
|---|---|---|
| CoreDNS and metrics-server ready | no | yes |
| Pod to pod on another node, service by DNS, API, external address | blocked | open |
| Pod to SSH and etcd on both nodes | blocked | blocked |
| K3s rules after loading the firewall twice | not checked | unchanged |

`tests/firewall.sh` keeps the connection checks without K3s. Not tested: real
Hetzner servers, Debian 13, the Ansible role on a host, and more than one
server node.

## 2026-12-25 Container tests

`scripts/test-containers` runs the template with real Ansible Runner, K3s,
OpenBao, SSH, and nftables in Debian 13 containers. The Hetzner API is
simulated. It passed in a cloud container on AMD64 with one server and one
worker, and with three servers and one worker. ARM64 and other computers were
not tested.

Its first run found that K3s workers never started: the service gave
`--cluster-cidr` and `--service-cidr` to `k3s agent`, which refuses them. Only
servers get these options now. The simulated tests could not find this, because
they replace Ansible.

The servers differ from real ones in these points:

- chrony runs without control of the clock, and a stand-in replaces auditd,
  because both would act on the kernel of the host.
- The tunnel token is random, so cloudflared starts and fails in a loop.
- cloud-init does not run; the image has its result.
- On a host with cgroup v1, or one that restricts `oom_score_adj`, the script
  sets the K3s options for it.

## 2026-12-25 Security review of the container tests

The steps of `SEC-020` were performed on the script, the images, and the
template change.

| Rule | Location | Severity | Finding | Disposition |
|---|---|---|---|---|
| `OPS-003` (closest) | `scripts/test-containers`, start of the servers | info | The servers are privileged containers and could change the host. systemd, containerd, and nftables need this. They run only pinned images and programs. `CONTRIBUTING.md` warns about it. | no change |

Images and downloaded programs are pinned by digest. The direct Python packages
are pinned by version; their dependencies and the Debian packages are not. All credentials are random and are
created for one run. The report contained no private key, token, or signed
identity.

## 2026-12-25 Container tests on ARM64

The owner ran `scripts/test-containers` with three servers and one worker on
ARM64 (OrbStack, Docker 29.8.2). All 13 steps passed on commit `a16c617`. The
archive did not name the commit; it was found by the digest of the binary.

The archive also held kernel messages of the computer, because a privileged
container can read them. The script now leaves them out and records the commit.
