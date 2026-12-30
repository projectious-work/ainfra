"""Run the lifecycle of the GitOps template against container servers.

Runs like journey.py, with a real Flux and a separate local Git server.

Usage: flux_journey.py SERVERS WORKERS
"""

import json
import re
import sys
import time
from pathlib import Path

from journey import DEPLOYMENT, HOME, LOGS, Journey, main, require

REPOSITORY = HOME / "clusters"
URL = "ssh://git@192.0.2.10/srv/git/clusters.git"
PLAIN = ("k3s", "kubectl")
FLUX = (*PLAIN, "--namespace", "flux-system")
KEY_FIELD = "private"

APPLICATION = """\
apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: application
  namespace: flux-system
spec:
  interval: 1m
  path: ./application
  prune: true
  sourceRef:
    kind: GitRepository
    name: flux-system
  postBuild:
    substituteFrom:
      - kind: ConfigMap
        name: ainfra-cluster
"""
CONTENT = """\
apiVersion: v1
kind: ConfigMap
metadata:
  name: from-git
  namespace: default
data:
  cluster: ${cluster_name}
  api: ${cluster_api_server}
  pods: ${cluster_pod_cidr}
"""
# No controller in the test serves this class, as with a provider that is slow.
OUTSIDE = """\
apiVersion: v1
kind: Service
metadata:
  name: outside
  namespace: default
spec:
  type: LoadBalancer
  loadBalancerClass: example.invalid/none
  ports:
    - port: 80
"""


class FluxJourney(Journey):
    template = "hetzner-kubernetes-gitops"
    controller = "Flux"
    timeout = 90
    first_content = {"clusters/containers/application.yaml": APPLICATION,
                     "application/content.yaml": CONTENT}
    # The simulated API gives out addresses in the order of its requests, so the
    # first server is known only after the deployment.
    first = "10.42.0.2"
    credentials = {"gitops-repository-key": ("repository", KEY_FIELD)}

    def store_credentials(self):
        self.new_key("first")

    def new_key(self, name):
        """Create a deploy key that can only read, and store it in OpenBao."""
        private = HOME / name
        self.command("ssh-keygen", "-q", "-t", "ed25519", "-N", "",
                     "-C", name, "-f", str(private))
        lines = private.read_text().splitlines()[1:-1]
        # Every line of the key must stay out of the evidence.
        self.delivered += [self.secret(line) for line in lines
                           if len(line) > 20]
        self.bao("kv", "put", "secret/repository",
                 f"{KEY_FIELD}=@{private}")
        private.unlink()
        public = (HOME / f"{name}.pub").read_text()
        self.git_server(
            "cat >>.ssh/authorized_keys",
            stdin="restrict,command=\"git-upload-pack "
                  f"'/srv/git/clusters.git'\" {public}")

    def git_server(self, command, **options):
        return self.command(
            "ssh", "-o", f"UserKnownHostsFile={HOME}/git_known_hosts",
            "git@10.42.255.251", command, **options)

    def more_variables(self):
        wrong = (DEPLOYMENT / "known_hosts").read_text().splitlines()[0]
        return {
            "gitops_cluster_name": "containers",
            "gitops_repository_url": URL,
            "gitops_repository_path": "clusters/containers",
            # The key of another server: the first deployment must fail.
            "gitops_repository_known_hosts":
                "192.0.2.10 " + wrong.split(" ", 1)[1] + "\n",
            "gitops_sync_timeout": self.timeout,
        }

    def git(self, *arguments):
        self.environment["GIT_SSH_COMMAND"] = (
            f"ssh -o UserKnownHostsFile={HOME}/git_known_hosts")
        return self.command("git", "-C", str(REPOSITORY), *arguments)

    def commit(self, files, message):
        for name, contents in files.items():
            path = REPOSITORY / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(contents)
        self.git("add", "--all")
        self.git("-c", "user.name=test",
                 "-c", "user.email=test@example.invalid",
                 "commit", "--quiet", "--message", message)
        self.git("push", "--quiet", "origin", "main")

    def repository(self):
        REPOSITORY.mkdir()
        self.git("init", "--quiet", "--initial-branch", "main")
        self.git("remote", "add", "origin",
                 "git@10.42.255.251:/srv/git/clusters.git")
        self.commit(self.first_content, "First content")

    def server(self, *arguments, **options):
        """Run a command as root on the first server."""
        return self.command(
            "ssh", "-o", f"UserKnownHostsFile={DEPLOYMENT}/known_hosts",
            f"ainfra@{self.first}", "sudo", *arguments, **options)

    def refused(self, message):
        """Deploy, expect a failed configuration, and return its output."""
        self.run_id = self.plan()
        result = self.deployed("deploy", "--plan", self.run_id,
                               timeout=3600, check=False)
        self.keep_runner_output()
        require(not result["ok"], "the deployment succeeded")
        stages = {stage["operation"]: stage["status"]
                  for stage in result["result"]["stages"]}
        require(stages.get("configure") == "failed", str(stages))
        text = re.sub(r"\s+", " ", " ".join(
            path.read_text() for path in LOGS.glob("ansible-*.txt")))
        require(message in text, f"no message with: {message}")

    def check_first(self):
        """Check mode on a new server changes nothing and reports a change.

        Only the role runs: the other roles need packages in check mode that
        the server image does not have.
        """
        hosts = [line.split()[0] for line in
                 (DEPLOYMENT / "known_hosts").read_text().splitlines()]
        groups = {"k3s_servers": hosts[:self.servers],
                  "k3s_agents": hosts[self.servers:]}
        inventory = HOME / "inventory.json"
        inventory.write_text(json.dumps({"all": {"children": {
            "k3s_cluster": {"children": {
                group: {"hosts": {host: {"ansible_host": host,
                                         "ansible_user": "ainfra"}
                                  for host in members}}
                for group, members in groups.items()}}}}}))
        ansible = DEPLOYMENT / self.template / "ansible"
        self.environment |= {
            "ANSIBLE_CONFIG": str(ansible / "ansible.cfg"),
            "ANSIBLE_SSH_ARGS":
                f"-o UserKnownHostsFile={DEPLOYMENT}/known_hosts"}
        playbook = HOME / "gitops.json"
        playbook.write_text(json.dumps([{
            "hosts": "k3s_servers[0]", "become": True, "gather_facts": False,
            "roles": [str(ansible / "roles/gitops")]}]))
        output = self.command(
            "ansible-playbook", "--check", "-i", str(inventory),
            "-e", f"@{ansible}/group_vars/all.yml",
            "-e", f"@{DEPLOYMENT}/ansible-vars.yaml", str(playbook)).stdout
        for name in ("ANSIBLE_CONFIG", "ANSIBLE_SSH_ARGS"):
            del self.environment[name]
        require(f"{self.controller} would be installed" in output,
                output[-2000:])
        require(self.server("test", "-e", "/usr/local/bin/k3s",
                            check=False).returncode != 0, "K3s was installed")

    def wrong_host_key(self):
        self.refused(f"{self.controller} could not sync {URL}")
        path = HOME / ".local/state/ainfra/runs" / self.run_id / "output.json"
        hosts = json.loads(path.read_text())["hosts"]
        self.first = next(host["connection"]["address"]
                          for name, host in sorted(hosts.items())
                          if "k3s_servers" in host["groups"])
        self.server(*PLAIN, "get", "nodes")

    def correct_host_key(self):
        host = (HOME / "git_known_hosts").read_text().split(" ", 1)[1]
        self.write_variables(
            gitops_repository_known_hosts=f"192.0.2.10 {host}")
        return self.deploy()

    def read(self, *arguments):
        return json.loads(self.server(
            *PLAIN, "get", *arguments, "--ignore-not-found", "-o",
            "json").stdout or "null")

    def content(self):
        """The cluster has the content of Git with the published facts."""
        self.wait(lambda: self.read("configmap", "from-git"), 120, "content")
        data = self.read("configmap", "from-git")["data"]
        require(data == {"cluster": "containers",
                         "api": f"https://{self.first}:6443",
                         "pods": "10.52.0.0/16"}, str(data))

    def self_upgrade(self):
        """Flux changes itself from Git, and ainfra keeps that change."""
        manifest = Path(
            "/opt/templates") / self.template / (
            "ansible/roles/gitops/files/flux-v2.10.2.yaml")
        changed = manifest.read_text().replace(
            "- --log-level=info", "- --log-level=debug")
        self.commit({"clusters/containers/flux-system/flux.yaml": changed},
                    "Change Flux")

        def upgraded():
            deployment = self.read("-n", "flux-system", "deployment",
                                   "source-controller")
            containers = deployment["spec"]["template"]["spec"]["containers"]
            return "--log-level=debug" in containers[0]["args"]
        self.wait(upgraded, 180, "the changed Flux")
        self.server(*FLUX, "wait", "deployment", "--all",
                    "--for=condition=Available", "--timeout=120s")
        return self.unchanged(upgraded)

    def unchanged(self, upgraded):
        """Deploy again and require that nothing changes."""
        detail = self.deploy()
        require(upgraded(), f"ainfra reverted the change of {self.controller}")
        # A run without changes: every host reports changed=0.
        run = HOME / ".local/state/ainfra/runs" / self.run_id
        first = min(run.rglob("stdout"), key=lambda path: path.stat().st_mtime)
        recap = re.findall(r"changed=(\d+)", first.read_text())
        require(set(recap) == {"0"}, f"changes: {recap}")
        return detail

    def rotate(self):
        self.environment |= self.bao_environment
        self.new_key("second")
        for name in self.bao_environment:
            del self.environment[name]
        self.git_server("sed -i '/ first$/d' .ssh/authorized_keys")
        self.deploy()
        self.commit({"application/content.yaml": CONTENT.replace(
            "from-git", "after-rotation")}, "Change content")
        self.wait(lambda: self.read("configmap", "after-rotation"), 300,
                  "content after the rotation")

    def openbao(self):
        original = self.store_credentials

        def remember():
            self.bao_environment = {
                name: self.environment[name]
                for name in ("BAO_ADDR", "BAO_TOKEN", "BAO_CACERT")}
            original()
        self.store_credentials = remember
        super().openbao()

    def failed(self):
        """Tell whether the controller reports content that it cannot apply."""
        root = self.read("-n", "flux-system", "kustomizations.kustomize"
                         ".toolkit.fluxcd.io", "flux-system")
        return any(condition["type"] == "Ready"
                   and condition["status"] == "False"
                   for condition in root["status"]["conditions"])

    def broken_content(self):
        """A broken commit is a matter of the repository, not of ainfra."""
        broken = "clusters/containers/broken.yaml"
        self.commit({broken: "kind: Broken\n"}, "Break the content")

        self.wait(self.failed, 300, "the failed sync")
        self.deploy()
        require(self.failed(),
                "the content was not broken during the deployment")
        (REPOSITORY / broken).unlink()
        self.commit({}, "Repair the content")
        self.wait(lambda: not self.failed(), 300, "the repaired content")

    def other_source(self):
        self.write_variables(gitops_repository_branch="other")
        self.refused(
            f"{self.controller} owns this setting since its first sync")
        self.write_variables(gitops_repository_branch="main")

    def refused_teardown(self):
        self.commit({"application/outside.yaml": OUTSIDE}, "Add a service")
        self.wait(lambda: self.read("service", "outside"), 300, "service")
        self.write_variables(gitops_state="teardown")
        self.refused("would survive it: Service/default/outside.")

    def teardown(self):
        self.server(*PLAIN, "delete", "service", "outside")
        time.sleep(75)
        require(not self.read("service", "outside"),
                f"{self.controller} created the service again")
        return self.deploy()


def steps(journey, more=()):
    step = journey.step
    step("tools", journey.tools)
    step("openbao", journey.openbao)
    step("lock", journey.configure_operator, ["openbao"])
    step("repository", journey.repository)
    step("ssh", journey.reach_servers)
    step("check-first", journey.check_first, ["lock", "ssh"])
    step("wrong-host-key", journey.wrong_host_key,
         ["lock", "repository", "ssh"])
    step("deploy", journey.correct_host_key, ["wrong-host-key"])
    step("content", journey.content, ["deploy"])
    step("self-upgrade", journey.self_upgrade, ["content"])
    step("rotate-key", journey.rotate, ["deploy"])
    step("broken-content", journey.broken_content, ["rotate-key"])
    step("other-source", journey.other_source, ["deploy"])
    step("refused-teardown", journey.refused_teardown, ["rotate-key"])
    step("teardown", journey.teardown, ["refused-teardown"])
    for name, action, needs in more:
        step(name, action, needs)
    step("destroy", journey.destroy, ["lock"])
    step("no-leak", journey.no_leak, ["deploy"])


if __name__ == "__main__":
    sys.exit(main(FluxJourney, steps))
