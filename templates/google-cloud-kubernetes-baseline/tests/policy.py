#!/usr/bin/env python3
"""Offline policy and native-variable documentation checks."""

import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def require(condition: bool, message: str) -> None:
    if not condition:
        raise SystemExit(f"policy failed: {message}")


manifest = (ROOT / "ainfra-template.yaml").read_text()
variables = (ROOT / "tofu/variables.tf").read_text()
docs = (ROOT / "docs/variables.md").read_text()
terraform = "\n".join(path.read_text() for path in (ROOT / "tofu").glob("*.tf"))
ansible = "\n".join(path.read_text() for path in (ROOT / "ansible").rglob("*.*"))
deployment = (ROOT / "examples/minimal/ainfra.yaml").read_text()
backend = (ROOT / "examples/minimal/backend.hcl").read_text()

require("apiVersion: ainfra.projectious.work/v1" in manifest, "v1 manifest missing")
require("name: google-cloud-api" in manifest
        and "file: GOOGLE_APPLICATION_CREDENTIALS" in manifest,
        "API credential slot missing")
require("credentialBindings:\n    google-cloud-api: " in deployment,
        "API credential binding missing")
require('version = "8.12.0"' in terraform, "google provider is not exact-pinned")
require("service_account" not in terraform, "machines must have no cloud identity")
require(terraform.count("access_config {}") == 1, "only the bastion has a public address")
require("0.0.0.0/0" not in terraform, "ingress from everywhere is prohibited")
require('"block-project-ssh-keys"  = "TRUE"' in terraform,
        "SSH keys of the project must not reach the machines")
require((ROOT / "tofu/.terraform.lock.hcl").is_file(), "provider lockfile missing")
script = (ROOT / "tofu/startup-script.sh").read_text()
for line in ("PermitRootLogin no", "PasswordAuthentication no",
             "KbdInteractiveAuthentication no", "PubkeyAuthentication yes"):
    require(f"\n{line}\n" in script, f"startup script misses {line}")
require(script.index("mkdir -p /run/sshd") < script.index("sshd -t"),
        "sshd -t fails before the first start of SSH without its directory")
require("host_key_checking = True" in ansible, "host-key checking is not enabled")
require("AllowAgentForwarding no" in ansible, "agent forwarding is not disabled")
require("random_password" not in terraform, "password generation is prohibited")
require("tls_private_key" not in terraform, "private-key generation is prohibited")
require("ssh-keyscan" not in ansible.lower(), "ssh-keyscan cannot establish trust")
require('default     = false' in variables, "bastion must default to disabled")
require('temporary = "true"' in terraform, "temporary resources need labels")
for port in ("2379-2380", "6443", "10250", "8472"):
    require(port in terraform and port in ansible, f"private K3s port {port} missing")
firewall = (ROOT / "ansible/roles/firewall/templates/nftables.conf.j2").read_text()
require("flush ruleset" not in firewall, "firewall must not delete K3s rules")
require("k3s_cluster_cidr" in firewall, "firewall must allow pod traffic")
require("ip daddr 169.254.169.254 drop" in firewall,
        "pods must not reach the metadata server")
service = (ROOT / "ansible/roles/k3s/templates/k3s.service.j2").read_text()
require("set k3s_role_args = 'agent' %}" in service,
        "a K3s agent refuses to start with the network options of a server")
require("cloudflare_tunnel_token" in ansible, "external tunnel token is missing")
require("no_log: true" in ansible, "secret-bearing tasks must suppress logs")
require("ainfra_management_ingress_cidrs" not in ansible, "direct node SSH exception exists")
require("ProxyJump" in (ROOT / "README.md").read_text(), "bastion workflow missing")
require(
    "backendConfigFiles:\n        - backend.hcl" in deployment,
    "state backend binding missing",
)
require(
    re.search(r'^path = "/[^"]+"$', backend, re.MULTILINE) is not None,
    "example state path must be absolute",
)
require("knownHosts: known_hosts" in deployment, "known_hosts binding missing")
require(
    "Replace this file" in (ROOT / "examples/minimal/known_hosts").read_text(),
    "known_hosts placeholder warning missing",
)

headings = [
    docs.index("## OpenTofu variables"),
    docs.index("## Ansible variables"),
    docs.index("## Cross-variable rules"),
    docs.index("## Examples"),
]
require(headings == sorted(headings), "variable-reference headings are out of order")

for name in re.findall(r'variable "([a-z0-9_]+)"', variables):
    require(f"`{name}`" in docs, f"OpenTofu variable {name} is undocumented")

defaults = ROOT / "ansible/group_vars/all.yml"
known = {
    "OpenTofu": set(re.findall(r'variable "([a-z0-9_]+)"', variables)),
    "Ansible": set(re.findall(r"^([a-z][a-z0-9_]+):", defaults.read_text(), re.MULTILINE)),
}
for engine, names in known.items():
    section = docs.split(f"## {engine} variables")[1].split("\n## ")[0]
    stale = set(re.findall(r"^\| `([a-z0-9_]+)`", section, re.MULTILINE)) - names
    require(not stale, f"{engine} variables documented but not declared: {sorted(stale)}")
for name in re.findall(r"^([a-z][a-z0-9_]+):", defaults.read_text(), re.MULTILINE):
    require(f"`{name}`" in docs, f"Ansible variable {name} is undocumented")

# Everything on the hosts except the metadata rule is the same as in the Hetzner
# template. In the ainfra repository, this finds a fix made in only one of them.
common = ROOT.parent / "hetzner-kubernetes-baseline/ansible"
if common.is_dir():
    for path in sorted(common.rglob("*")):
        relative = path.relative_to(common)
        if path.is_file() and path.name != "nftables.conf.j2":
            require((ROOT / "ansible" / relative).read_bytes() == path.read_bytes(),
                    f"ansible/{relative} differs from the Hetzner template")

print("offline policy checks passed")
