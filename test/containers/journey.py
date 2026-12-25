"""Run the lifecycle of the Hetzner template against container servers.

Runs inside the controller container of scripts/test-containers. The Hetzner
API is simulated. OpenTofu, its provider, OpenBao, Ansible Runner, SSH, and
K3s are real. The result is a report without credentials.

Usage: journey.py SERVERS WORKERS
"""

import base64
import contextlib
import json
import os
import platform
import secrets
import ssl
import subprocess
import sys
import time
import urllib.request
from datetime import UTC, datetime
from pathlib import Path

HOME = Path.home()
DEPLOYMENT = HOME / "deployment"
REPORT = HOME / "report"
LOGS = REPORT / "logs"
HANDOVER = HOME / "handover"
BAO = "https://127.0.0.1:8200"
ARCH = {"x86_64": "amd64", "aarch64": "arm64"}[platform.machine()]


class Failed(Exception):
    """A check did not hold."""


def require(condition, message):
    if not condition:
        raise Failed(message)


class Journey:
    """The steps and the values that later steps need."""

    template = "hetzner-kubernetes-baseline"
    # Slots other than hcloud-api, with the OpenBao path and field of each.
    credentials = {}

    def __init__(self, servers, workers):
        self.servers, self.workers = servers, workers
        self.steps, self.secrets, self.processes = [], [], []
        self.environment = {
            "HOME": str(HOME), "PATH": os.environ["PATH"],
            "LANG": "C.UTF-8",
        }
        self.run_id = ""
        # Values that ainfra obtains from OpenBao.
        self.delivered = []

    def secret(self, value):
        self.secrets.append(value)
        return value

    def redact(self, text):
        for value in self.secrets:
            text = text.replace(value, "[redacted]")
        return text

    def step(self, name, action, needs=()):
        """Run one step unless a step that it needs did not pass."""
        done = {step["name"]: step["status"] for step in self.steps}
        missing = [need for need in needs if done.get(need) != "passed"]
        started = time.monotonic()
        if missing:
            status, detail = "skipped", "needs " + ", ".join(missing)
        else:
            print(f"... {name}", flush=True)
            try:
                status, detail = "passed", action() or ""
            except (Failed, OSError, ValueError, KeyError, IndexError,
                    subprocess.SubprocessError) as error:
                status, detail = "failed", str(error) or repr(error)
        seconds = round(time.monotonic() - started, 1)
        self.steps.append({"name": name, "status": status, "seconds": seconds,
                           "detail": self.redact(detail)[-4000:]})
        print(f"{status:8}{name} ({seconds} s)", flush=True)

    def command(self, *arguments, timeout=1800, check=True, stdin=None):
        """Run a program and keep its output in the report."""
        result = subprocess.run(
            arguments, env=self.environment, cwd=HOME, timeout=timeout,
            input=stdin, capture_output=True, text=True, check=False)
        log = LOGS / f"{len(list(LOGS.iterdir())):03}-{arguments[0]}.txt"
        log.write_text(self.redact(
            f"$ {' '.join(arguments)}\nexit {result.returncode}\n"
            f"{result.stdout}\n{result.stderr}"))
        if check and result.returncode != 0:
            raise Failed(f"{' '.join(arguments[:4])}: exit "
                         f"{result.returncode}\n{result.stdout}"
                         f"\n{result.stderr}")
        return result

    def ainfra(self, *arguments, **options):
        result = self.command("ainfra", *arguments, "--format", "json",
                              **options)
        return json.loads(result.stdout)

    def deployed(self, *arguments, **options):
        """Run ainfra for the deployment."""
        return self.ainfra(*arguments, "--project", str(DEPLOYMENT), **options)

    def background(self, name, *arguments, **environment):
        log = (LOGS / f"{name}.txt").open("w")
        process = subprocess.Popen(
            arguments, env=self.environment | environment, cwd=HOME,
            stdout=log, stderr=subprocess.STDOUT)
        self.processes.append(process)

    # Steps

    def tools(self):
        versions = {
            "ainfra": self.ainfra("version")["result"]["version"],
            "opentofu": self.command("tofu", "version").stdout.split()[1],
            "openbao": self.command("bao", "version").stdout.split()[1],
            "ansible": self.command(
                "ansible", "--version").stdout.split()[2].rstrip("]"),
            "ansible-runner": self.command(
                "ansible-runner", "--version").stdout.strip(),
        }
        return ", ".join(f"{name} {value}" for name, value in versions.items())

    def bao(self, *arguments, stdin=None):
        return self.command("bao", *arguments, stdin=stdin).stdout

    def openbao(self):
        """Start a real OpenBao with TLS, a policy, and a JWT login."""
        root = self.secret(secrets.token_hex(16))
        certificates = HOME / "bao"
        certificates.mkdir(mode=0o700)
        self.background("openbao", "bao", "server", "-dev", "-dev-tls",
                        f"-dev-tls-cert-dir={certificates}",
                        f"-dev-root-token-id={root}")
        self.environment |= {
            "BAO_ADDR": BAO, "BAO_TOKEN": root,
            "BAO_CACERT": str(self.certificate(certificates))}
        self.wait(lambda: self.command(
            "bao", "status", check=False).returncode == 0, 30, "OpenBao")

        from cryptography.hazmat.primitives import hashes, serialization
        from cryptography.hazmat.primitives.asymmetric import ec, utils
        key = ec.generate_private_key(ec.SECP256R1())
        public = HOME / "jwt.pub"
        public.write_bytes(key.public_key().public_bytes(
            serialization.Encoding.PEM,
            serialization.PublicFormat.SubjectPublicKeyInfo))
        self.bao("auth", "enable", "jwt")
        self.bao("write", "auth/jwt/config",
                 f"jwt_validation_pubkeys=@{public}")
        paths = ["hetzner", "handover"] + [
            path for path, _ in self.credentials.values()]
        self.bao("policy", "write", "ainfra", "-", stdin="".join(
            f'path "secret/data/{path}" {{ capabilities = ["read"] }}\n'
            for path in paths))
        self.bao("write", "auth/jwt/role/deployer", "role_type=jwt",
                 "bound_audiences=ainfra", "user_claim=sub",
                 "token_policies=ainfra", "token_ttl=1h")

        def encode(value):
            return base64.urlsafe_b64encode(value).rstrip(b"=")
        now = int(time.time())
        message = b".".join(encode(json.dumps(part).encode()) for part in (
            {"alg": "ES256", "typ": "JWT"},
            {"sub": "operator", "aud": "ainfra", "iat": now,
             "exp": now + 4 * 3600}))
        signature = b"".join(number.to_bytes(32, "big") for number in
                             utils.decode_dss_signature(
                                 key.sign(message, ec.ECDSA(hashes.SHA256()))))
        token = HOME / "identity.jwt"
        token.write_bytes(message + b"." + encode(signature))
        token.chmod(0o600)
        self.secret(token.read_text())

        # The provider only checks that a token has 64 characters.
        token = self.secret(secrets.token_hex(32))
        self.delivered.append(token)
        self.bao("kv", "put", "secret/hetzner", f"token={token}")
        private = HOME / "handover-key.pem"
        self.command("openssl", "genpkey", "-algorithm", "ed25519",
                     "-out", str(private))
        self.public_key = self.command(
            "openssl", "pkey", "-in", str(private), "-pubout"
        ).stdout.split("\n")[1]
        self.bao("kv", "put", "secret/handover", f"key=@{private}")
        self.delivered.append(
            self.secret(private.read_text().split("\n")[1]))
        private.unlink()
        self.store_credentials()
        for name in ("BAO_ADDR", "BAO_TOKEN", "BAO_CACERT"):
            del self.environment[name]
        self.certificates = certificates

    def store_credentials(self):
        """Store the credentials that only this template needs."""

    @staticmethod
    def certificate(directory):
        found = []

        def exists():
            found.extend(directory.glob("*ca*.pem"))
            return found
        Journey.wait(exists, 30, "the certificate of OpenBao")
        return found[0]

    @staticmethod
    def wait(condition, seconds, name):
        end = time.monotonic() + seconds
        while not condition():
            require(time.monotonic() < end, f"{name} is not ready")
            time.sleep(1)

    def configure_operator(self):
        """Write the configuration and lock the deployment."""
        self.background("hetzner-api", "hcloud-mock")
        source = Path("/opt/templates") / self.template
        template = DEPLOYMENT / self.template
        self.command("cp", "-r", str(source), str(template))
        (template / "tofu/providers.tf").write_text(
            'provider "hcloud" {\n  endpoint = "http://127.0.0.1:8199/v1"\n}\n')
        (HOME / ".tofurc").write_text(
            'provider_installation {\n  filesystem_mirror {\n'
            '    path = "/opt/providers"\n  }\n}\n')
        (HOME / "state").mkdir(mode=0o700)
        (DEPLOYMENT / "backend.hcl").write_text(
            f'path = "{HOME}/state/terraform.tfstate"\n')
        public = (HOME / ".ssh/id_ed25519.pub").read_text().strip()
        (DEPLOYMENT / "terraform.tfvars").write_text(
            'environment = "containers"\n'
            'tunnel_hostname = "k3s.example.invalid"\n'
            f"control_plane_count = {self.servers}\n"
            f"worker_count = {self.workers}\n"
            f'server_type = "{"cax11" if ARCH == "arm64" else "cx23"}"\n'
            f"admin_ssh_public_keys = [{json.dumps(public)}]\n")
        versions = json.loads(Path("/opt/versions.json").read_text())
        variables = {
            "ainfra_private_cidr": "10.42.0.0/16",
            "k3s_version": "v1.36.1+k3s1",
            "k3s_binary_sha256": versions["k3s"][ARCH],
            "k3s_cluster_token": self.secret(secrets.token_hex(24)),
            "cloudflared_version": "2026.7.2",
            "cloudflared_binary_sha256": versions["cloudflared"][ARCH],
            # cloudflared refuses this token without contacting Cloudflare.
            "cloudflare_tunnel_token": self.secret(secrets.token_hex(24)),
        }
        self.variables = variables | self.more_variables()
        self.write_variables()
        bindings = "".join(f"    {slot}: {slot}\n" for slot in self.credentials)
        (DEPLOYMENT / "ainfra.yaml").write_text("""\
apiVersion: ainfra.projectious.work/v1
kind: Deployment
metadata:
  name: containers
spec:
  template:
    source: local:./TEMPLATE
  inputs:
    tofu:
      backendConfigFiles: [backend.hcl]
      variableFiles: [terraform.tfvars]
    ansible:
      variableFiles: [ansible-vars.yaml]
  credentialBindings:
    hcloud-api: hetzner
BINDINGS  ssh:
    knownHosts: known_hosts
""".replace("TEMPLATE", self.template).replace("BINDINGS", bindings))
        profile = """\
    provider: openbao
    address: {address}
    caFile: {ca}
    auth: {{method: jwt, role: deployer, jwtFile: {jwt}}}
    engine: kv-v2
    mount: secret
"""
        profile = profile.format(address=BAO, jwt=HOME / "identity.jwt",
                                 ca=self.certificate(self.certificates))
        directory = HOME / ".config/ainfra"
        directory.mkdir(parents=True, mode=0o700)
        (directory / "config.yaml").write_text(
            "apiVersion: ainfra.projectious.work/v1\nkind: CLIConfig\n"
            "credentialProfiles:\n"
            f"  hetzner:\n{profile}    path: hetzner\n    field: token\n"
            f"  handover:\n{profile}    path: handover\n    field: key\n"
            + "".join(
                f"  {slot}:\n{profile}    path: {path}\n    field: {field}\n"
                for slot, (path, field) in self.credentials.items()) +
            "targetHandover:\n  signingProfile: handover\n")
        self.ainfra("template", "lock", str(DEPLOYMENT))

    def more_variables(self):
        """Return the Ansible variables that only this template has."""
        return {}

    def write_variables(self, **changes):
        """Write the Ansible input with these changes."""
        self.variables |= changes
        private = DEPLOYMENT / "ansible-vars.yaml"
        private.write_text(json.dumps(self.variables))
        private.chmod(0o600)

    def reach_servers(self):
        """The inventory must name the servers that exist as containers."""
        addresses = (DEPLOYMENT / "known_hosts").read_text().split("\n")
        for address in [line.split()[0] for line in addresses if line]:
            self.wait(lambda host=address: self.command(
                "ssh", "-o", f"UserKnownHostsFile={DEPLOYMENT}/known_hosts",
                "-o", "ConnectTimeout=5", f"ainfra@{host}", "sudo", "true",
                check=False).returncode == 0, 60, address)

    def plan(self, *flags):
        return self.deployed("plan", *flags)["result"]["runId"]

    def deploy(self):
        self.run_id = self.plan()
        result = self.deployed("deploy", "--plan", self.run_id,
                               timeout=3600, check=False)
        self.keep_runner_output()
        require(result["ok"], json.dumps(result["diagnostics"]))
        stages = [f"{stage['operation']} {stage['status']}"
                  for stage in result["result"]["stages"]]
        return ", ".join(stages)

    def keep_runner_output(self):
        """Keep the Ansible output, which the template keeps free of secrets."""
        run = HOME / ".local/state/ainfra/runs" / self.run_id
        for index, path in enumerate(sorted(run.rglob("stdout"))):
            (LOGS / f"ansible-{index}.txt").write_text(
                self.redact(path.read_text(errors="replace")))

    def second_plan(self):
        run = self.plan()
        path = HOME / ".local/state/ainfra/runs" / run / "plan.json"
        summary = json.loads(path.read_text())
        changes = {name: value for name, value in summary.items()
                   if name in ("create", "update", "delete", "replace")}
        require(not any(changes.values()), f"changes: {changes}")

    def export(self):
        self.ainfra("target", "export", str(DEPLOYMENT), "--run", self.run_id,
                    "--to", str(HANDOVER))
        policy = HOME / "target-policy.yaml"
        policy.write_text(
            "apiVersion: ainfra.projectious.work/v1\nkind: TargetPolicy\n"
            "deployments: [containers]\nmaximumAge: 1h\n"
            "capabilities: [kubernetes]\nsigners:\n  - name: operator\n"
            f"    publicKey: {self.public_key}\n")
        policy.chmod(0o600)
        result = self.ainfra("target", "verify", str(HANDOVER),
                             "--policy", str(policy))["result"]
        require(result["trust"] == "signed", f"trust {result['trust']}")
        for name in ("target.json", "provenance.json"):
            (REPORT / name).write_bytes((HANDOVER / name).read_bytes())

    def server(self, *arguments, **options):
        """Run a command as root on the first server."""
        host = json.loads((HANDOVER / "target.json").read_text())["targets"][
            "cluster"]["endpoints"][0]["address"]
        return self.command(
            "ssh", "-o", f"UserKnownHostsFile={DEPLOYMENT}/known_hosts",
            f"ainfra@{host}", "sudo", *arguments, **options)

    def use_target(self):
        """Use the target as a workload tool does: address, CA, credential."""
        document = json.loads((HANDOVER / "target.json").read_text())
        endpoint = document["targets"]["cluster"]["endpoints"][0]
        config = self.server("cat", "/etc/rancher/k3s/k3s.yaml").stdout
        values = {}
        for line in config.splitlines():
            name, _, value = line.strip().partition(": ")
            if name.endswith("-data"):
                values[name] = base64.b64decode(value).decode()
        self.secret(values["client-key-data"])
        files = {}
        for name, value in values.items():
            files[name] = HOME / name
            files[name].write_text(value)
            files[name].chmod(0o600)
        context = ssl.create_default_context(
            cafile=files["certificate-authority-data"])
        context.load_cert_chain(files["client-certificate-data"],
                                files["client-key-data"])
        url = f"https://{endpoint['address']}:{endpoint['port']}/api/v1/nodes"
        opener = urllib.request.build_opener(
            urllib.request.ProxyHandler({}),
            urllib.request.HTTPSHandler(context=context))
        with opener.open(url, timeout=30) as response:
            nodes = json.load(response)["items"]
        require(len(nodes) == self.servers + self.workers,
                f"{len(nodes)} nodes")
        offered = {platform["architecture"] for platform in
                   document["targets"]["cluster"]["platforms"]}
        real = {node["status"]["nodeInfo"]["architecture"] for node in nodes}
        require(offered == real, f"target {offered}, servers {real}")
        return f"{len(nodes)} nodes, {', '.join(real)}"

    def workloads(self):
        """Run a pod on every server and connect them over the pod network."""
        kubectl = ("k3s", "kubectl")
        images = self.server("k3s", "ctr", "images", "ls", "-q").stdout.split()
        image = next(name for name in images
                     if "library-busybox:" in name)
        manifest = {
            "apiVersion": "apps/v1", "kind": "DaemonSet",
            "metadata": {"name": "probe"},
            "spec": {
                "selector": {"matchLabels": {"app": "probe"}},
                "template": {
                    "metadata": {"labels": {"app": "probe"}},
                    "spec": {"containers": [{
                        "name": "web", "image": image,
                        "imagePullPolicy": "IfNotPresent",
                        "command": ["sh", "-c",
                                    "hostname > /tmp/index.html && "
                                    "exec httpd -f -p 8080 -h /tmp"]}]}}}}
        service = {
            "apiVersion": "v1", "kind": "Service",
            "metadata": {"name": "probe"},
            "spec": {"selector": {"app": "probe"},
                     "ports": [{"port": 80, "targetPort": 8080}]}}
        for document in (manifest, service):
            self.server(*kubectl, "apply", "-f", "-",
                        stdin=json.dumps(document))
        self.server(*kubectl, "rollout", "status", "daemonset/probe",
                    "--timeout=180s")
        self.server(*kubectl, "-n", "kube-system", "rollout", "status",
                    "deployment/coredns", "--timeout=180s")
        pods = json.loads(self.server(
            *kubectl, "get", "pods", "-l", "app=probe", "-o", "json"
        ).stdout)["items"]
        require(len(pods) == self.servers + self.workers, f"{len(pods)} pods")
        for source in pods:
            urls = [f"http://{pod['status']['podIP']}:8080/" for pod in pods]
            urls.append("http://probe.default.svc.cluster.local/")
            for url in urls:
                self.server(*kubectl, "exec", source["metadata"]["name"], "--",
                            "wget", "-q", "-T", "10", "-O", "-", url)
        return f"{len(pods)} pods reach each other and the service by name"

    def firewall(self):
        """A pod reaches the Kubernetes API of a server, but not SSH."""
        kubectl = ("k3s", "kubectl")
        pod = self.server(*kubectl, "get", "pods", "-l", "app=probe",
                          "-o", "name").stdout.split()[0]
        document = json.loads((HANDOVER / "target.json").read_text())
        endpoint = document["targets"]["cluster"]["endpoints"][0]
        # This proves that a failure below comes from the firewall.
        self.server(*kubectl, "exec", pod, "--", "nc", "-w", "3", "-z",
                    endpoint["address"], str(endpoint["port"]))
        for line in (DEPLOYMENT / "known_hosts").read_text().splitlines():
            host = line.split()[0]
            result = self.server(*kubectl, "exec", pod, "--", "nc", "-w", "3",
                                 "-z", host, "22", check=False)
            require(result.returncode != 0, f"a pod reaches SSH of {host}")

    def destroy(self):
        run = self.plan("--destroy")
        self.deployed("destroy", "--plan", run)
        for kind in ("servers", "networks", "firewalls", "ssh_keys",
                     "placement_groups"):
            request = urllib.request.Request(
                f"http://127.0.0.1:8199/v1/{kind}",
                headers={"Authorization": "Bearer " + "x" * 64})
            with urllib.request.urlopen(request, timeout=10) as response:
                left = json.load(response)[kind]
            require(not left, f"{len(left)} {kind} remain")

    def export_after_destroy(self):
        result = self.ainfra(
            "target", "export", str(DEPLOYMENT), "--run", self.run_id,
            "--to", str(HOME / "late"), check=False)
        codes = [entry["code"] for entry in result["diagnostics"]]
        require(codes == ["AINFRA-E7002"], f"codes {codes}")

    def no_leak(self):
        """No credential from OpenBao may be in the run storage."""
        found = []
        for path in (HOME / ".local/state/ainfra/runs").rglob("*"):
            if not path.is_file() or "workspace" in path.parts:
                continue
            contents = path.read_bytes()
            found += [str(path.name) for value in self.delivered
                      if value.encode() in contents]
        require(not found, f"credentials in {sorted(set(found))}")

    def report(self):
        failed = [step for step in self.steps if step["status"] != "passed"]
        document = {
            "finishedAt": datetime.now(UTC).strftime("%Y-%m-%dT%H:%M:%SZ"),
            "architecture": ARCH, "kernel": platform.release(),
            "servers": self.servers, "workers": self.workers,
            "passed": not failed, "steps": self.steps}
        (REPORT / "report.json").write_text(json.dumps(document, indent=2))
        return 1 if failed else 0


def baseline(journey):
    step = journey.step
    step("tools", journey.tools)
    step("openbao", journey.openbao)
    step("lock", journey.configure_operator, ["openbao"])
    step("ssh", journey.reach_servers)
    step("deploy", journey.deploy, ["lock", "ssh"])
    step("second-plan", journey.second_plan, ["deploy"])
    step("handover", journey.export, ["deploy"])
    step("use-target", journey.use_target, ["handover"])
    step("workloads", journey.workloads, ["handover"])
    step("firewall", journey.firewall, ["workloads"])
    step("destroy", journey.destroy, ["lock"])
    step("replaced-run", journey.export_after_destroy,
         ["destroy", "handover"])
    step("no-leak", journey.no_leak, ["deploy"])


def main(kind=Journey, steps=baseline):
    servers, workers = (int(value) for value in sys.argv[1:])
    os.umask(0o077)
    LOGS.mkdir(parents=True)
    journey = kind(servers, workers)
    try:
        steps(journey)
    finally:
        code = journey.report()
        for process in journey.processes:
            process.terminate()
            with contextlib.suppress(subprocess.TimeoutExpired):
                process.wait(10)
    return code


if __name__ == "__main__":
    sys.exit(main())
