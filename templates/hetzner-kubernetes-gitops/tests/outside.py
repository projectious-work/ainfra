#!/usr/bin/env python3
"""Check which cluster objects the teardown reports, and refused inputs.

Needs ansible-playbook in PATH. Runs on this computer and changes nothing.
"""

import json
import subprocess
import tempfile
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
ROLE = ROOT / "ansible/roles/gitops"


def balancer(name, *addresses):
    return {"kind": "Service",
            "metadata": {"name": name, "namespace": "default"},
            "spec": {"type": "LoadBalancer"},
            "status": {"loadBalancer": {"ingress": [
                {"hostname" if address[0].isalpha() else "ip": address}
                for address in addresses]}}}


def volume(name, **source):
    return {"kind": "PersistentVolume", "metadata": {"name": name},
            "spec": source}


def node(name, address):
    return {"kind": "Node", "metadata": {"name": name},
            "status": {"addresses": [
                {"type": "InternalIP", "address": address},
                {"type": "Hostname", "address": name}]}}


OBJECTS = [
    node("control-01", "10.42.0.2"),
    node("autoscaled", "10.42.0.9"),
    balancer("traefik", "10.42.0.2"),
    balancer("pending"),
    balancer("provider", "203.0.113.7"),
    balancer("mixed", "10.42.0.2", "lb.example.invalid"),
    {"kind": "Service", "metadata": {"name": "plain", "namespace": "default"},
     "spec": {"type": "ClusterIP"}, "status": {"loadBalancer": {}}},
    volume("local-path", hostPath={"path": "/data"}),
    volume("local", local={"path": "/data"}),
    volume("block", csi={"driver": "csi.hetzner.cloud"}),
]
EXPECTED = ["Node/autoscaled", "PersistentVolume/block",
            "Service/default/mixed", "Service/default/pending",
            "Service/default/provider"]
VALID = {
    "gitops_cluster_name": "test",
    "gitops_repository_url": "ssh://git@git.example.invalid:2222/a/b.git",
    "gitops_repository_path": "clusters/test",
    "gitops_repository_known_hosts":
        "[git.example.invalid]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAA\n",
}
INVALID = {
    "gitops_cluster_name": ["", "Upper", "a b"],
    "gitops_repository_url": [
        "https://git.example.invalid/a/b.git", "git@git.example.invalid:a/b",
        "ssh://git.example.invalid/a/b", "ssh://git@host/a b"],
    "gitops_repository_branch": ["", "-x", "a b"],
    "gitops_repository_path": ["", "/absolute", "a/../../b", "../b"],
    "gitops_repository_known_hosts": [
        "", "REPLACE_ME", "# host ssh-ed25519 AA"],
    "gitops_sync_timeout": [5, "soon"],
    "gitops_state": ["paused"],
}


def main():
    inputs = [VALID] + [VALID | {name: value} for name, values in
                        INVALID.items() for value in values]
    inputs += [{key: value for key, value in VALID.items() if key != name}
               for name in VALID]
    hosts = {f"case-{index}": {"ansible_connection": "local",
                               "ansible_host": "10.42.0.2", **values}
             for index, values in enumerate(inputs)}
    with tempfile.TemporaryDirectory() as directory:
        work = Path(directory)
        (work / "inventory.json").write_text(json.dumps(
            {"all": {"children": {"k3s_cluster": {"hosts": hosts}}}}))
        (work / "play.json").write_text(json.dumps([{
            "hosts": "all", "gather_facts": False, "tasks": [
                {"block": [
                    {"ansible.builtin.include_role": {
                        "name": str(ROLE), "tasks_from": "validate"}},
                    {"ansible.builtin.set_fact": {"accepted": True}}],
                 "rescue": [{"ansible.builtin.set_fact": {"accepted": False}}]},
                {"ansible.builtin.copy": {
                    "dest": str(work) + "/{{ inventory_hostname }}",
                    "content": "{{ accepted | to_json }}", "mode": "0600"}},
                {"ansible.builtin.copy": {
                    "dest": str(work / "outside"), "mode": "0600",
                    "content": "{{ lookup('ansible.builtin.template', '"
                               f"{ROLE}/templates/outside.json.j2') }}}}"},
                 "vars": {"gitops_objects": {
                     "stdout": json.dumps({"items": OBJECTS})}},
                 "run_once": True}]}]))
        result = subprocess.run(
            ["ansible-playbook", "--forks", "8", "-i",
             str(work / "inventory.json"), str(work / "play.json")],
            capture_output=True, text=True, check=False)
        if not (work / "outside").exists():
            raise SystemExit(result.stdout + result.stderr)
        found = json.loads((work / "outside").read_text())
        if found != EXPECTED:
            raise SystemExit(f"outside the cluster: {found}, not {EXPECTED}")
        for index, values in enumerate(inputs):
            accepted = json.loads((work / f"case-{index}").read_text())
            if accepted != (index == 0):
                raise SystemExit(f"accepted {accepted}: {values}")
    print(f"gitops teardown list and {len(inputs)} inputs passed")


if __name__ == "__main__":
    main()
