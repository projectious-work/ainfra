#!/usr/bin/env python3
"""Offline Azure policy and native-variable documentation checks."""

import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def require(condition: bool, message: str) -> None:
    if not condition:
        raise SystemExit(f"azure policy failed: {message}")


manifest = (ROOT / "ainfra-template.yaml").read_text()
variables = (ROOT / "tofu/variables.tf").read_text()
docs = (ROOT / "docs/variables.md").read_text()
terraform = "\n".join(path.read_text() for path in (ROOT / "tofu").glob("*.tf"))
ansible = "\n".join(path.read_text() for path in (ROOT / "ansible").rglob("*.*"))
deployment = (ROOT / "examples/minimal/ainfra.yaml").read_text()
backend = (ROOT / "examples/minimal/backend.hcl").read_text()

require("apiVersion: ainfra.projectious.work/v1" in manifest, "v1 manifest missing")
require("name: azure-client-secret" in manifest and "environment: ARM_CLIENT_SECRET" in manifest,
        "client secret slot missing")
require("credentialBindings:\n    azure-client-secret: " in deployment, "client secret binding missing")
require('version = "5.16.0"' in terraform, "azurerm provider is not exact-pinned")
require((ROOT / "tofu/.terraform.lock.hcl").is_file(), "provider lockfile missing")
require("host_key_checking = True" in ansible, "host-key checking is not enabled")
require("AllowAgentForwarding no" in ansible, "agent forwarding is not disabled")
require(re.search(r"client_secret\s*=", terraform) is None, "a secret must not be OpenTofu input")
for identity in ("use_cli", "use_msi", "use_oidc"):
    require(re.search(rf"{identity}\s*= false", terraform) is not None,
            f"{identity} must not add another identity")
require(re.search(r"^\s*identity \{", terraform, re.MULTILINE) is None,
        "servers must have no cloud identity")
require('"deny-other-inbound"' in terraform, "permissive Azure default rules remain")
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
for address in ("169.254.169.254", "168.63.129.16"):
    require(address in firewall, f"pods can reach the Azure platform address {address}")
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
for name in re.findall(r"^([a-z][a-z0-9_]+):", defaults.read_text(), re.MULTILINE):
    require(f"`{name}`" in docs, f"Ansible variable {name} is undocumented")

print("azure offline policy checks passed")
