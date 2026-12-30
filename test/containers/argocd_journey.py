"""Run the lifecycle of the Argo CD template against container servers.

Runs like flux_journey.py, with a real Argo CD instead of Flux.

Usage: argocd_journey.py SERVERS WORKERS
"""

import json
import sys

from flux_journey import REPOSITORY, URL, FluxJourney, steps
from journey import DEPLOYMENT, main, require

MANIFEST = "ansible/roles/gitops/files/argocd-v3.6.7.yaml"
HOST_KEYS = "argocd-ssh-known-hosts-cm"

# The facts of the cluster are annotations of its Secret in Argo CD.
APPLICATIONS = """\
apiVersion: argoproj.io/v1alpha1
kind: ApplicationSet
metadata:
  name: application
  namespace: argocd
spec:
  goTemplate: true
  goTemplateOptions: ["missingkey=error"]
  generators:
    - clusters:
        selector:
          matchLabels:
            argocd.argoproj.io/secret-type: cluster
  template:
    metadata:
      name: application
    spec:
      project: default
      source:
        repoURL: URL
        targetRevision: main
        path: application
        kustomize:
          patches:
            - target:
                kind: ConfigMap
              patch: |-
                - op: add
                  path: /data
                  value:
                    cluster: "{{ .metadata.annotations.cluster_name }}"
                    api: "{{ .metadata.annotations.cluster_api_server }}"
                    pods: "{{ .metadata.annotations.cluster_pod_cidr }}"
      destination:
        server: "{{ .server }}"
        namespace: default
      syncPolicy:
        automated:
          prune: true
          selfHeal: true
""".replace("repoURL: URL", f"repoURL: {URL}")
CONTENT = """\
apiVersion: v1
kind: ConfigMap
metadata:
  name: from-git
"""


# The part of Flux by which the template recognizes it.
FLUX = """\
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: kustomizations.kustomize.toolkit.fluxcd.io
spec:
  group: kustomize.toolkit.fluxcd.io
  names: {kind: Kustomization, plural: kustomizations}
  scope: Namespaced
  versions:
    - name: v1
      served: true
      storage: true
      schema: {openAPIV3Schema: {type: object}}
"""


class ArgoCDJourney(FluxJourney):
    template = "hetzner-kubernetes-argocd"
    controller = "Argo CD"
    # Argo CD has more and larger controllers to start.
    timeout = 240
    first_content = {
        "clusters/containers/application.yaml": APPLICATIONS,
        "application/content.yaml": CONTENT}

    def commit(self, files, message):
        """Commit, list all application files, and tell Argo CD about it.

        Argo CD looks for commits only every few minutes. A Git server would
        call its webhook, which this test replaces with a refresh.
        """
        index = "kustomization.yaml"
        names = {path.name for path in (REPOSITORY / "application").glob("*")}
        names |= {name.split("/")[1] for name in files
                  if name.startswith("application/")}
        super().commit(files | {f"application/{index}": json.dumps(
            {"resources": sorted(names - {index})})}, message)
        if self.run_id:
            self.server("k3s", "kubectl", "--namespace", "argocd", "annotate",
                        "applications.argoproj.io", "--all", "--overwrite",
                        "argocd.argoproj.io/refresh=normal")

    @staticmethod
    def local(manifest):
        """Use the images that the test already put on the servers."""
        return manifest.replace("imagePullPolicy: Always",
                                "imagePullPolicy: IfNotPresent")

    def configure_operator(self):
        copy = self.command

        def prepare(*arguments, **options):
            result = copy(*arguments, **options)
            if arguments[0] == "cp":
                path = DEPLOYMENT / self.template / MANIFEST
                path.write_text(self.local(path.read_text()))
            return result
        self.command = prepare
        try:
            super().configure_operator()
        finally:
            del self.command

    def content(self):
        super().content()
        services = self.read("-n", "argocd", "services")["items"]
        types = {service["spec"]["type"] for service in services}
        require(types == {"ClusterIP"}, f"services of type {types}")
        require(not (self.read("-n", "argocd", "ingresses") or {}).get("items"),
                "Argo CD has an ingress")

    def self_upgrade(self):
        """Argo CD changes itself from Git, and ainfra keeps that change."""
        manifest = (DEPLOYMENT / self.template / MANIFEST).read_text()
        server = "        - /usr/local/bin/argocd-repo-server\n"
        require(manifest.count(server) == 1, "the manifest changed its form")
        self.commit({"clusters/containers/argocd.yaml": manifest.replace(
            server, server + "        - --loglevel=debug\n")},
            "Change Argo CD")

        def upgraded():
            deployment = self.read("-n", "argocd", "deployment",
                                   "argocd-repo-server")
            containers = deployment["spec"]["template"]["spec"]["containers"]
            return "--loglevel=debug" in containers[0]["args"]
        self.wait(upgraded, 400, "the changed Argo CD")
        self.server("k3s", "kubectl", "--namespace", "argocd", "rollout",
                    "status", "deployment/argocd-repo-server",
                    "--timeout=180s")
        detail = self.unchanged(upgraded)
        # The manifest has other host keys, but those are not its matter.
        keys = self.read("-n", "argocd", "configmap", HOST_KEYS)["data"]
        require(list(keys) == ["ssh_known_hosts"]
                and keys["ssh_known_hosts"].startswith("192.0.2.10 ")
                and keys["ssh_known_hosts"].count("\n") <= 1,
                "Argo CD replaced the host keys")
        return detail

    def other_controller(self):
        """A cluster that has Flux is refused."""
        self.server("k3s", "kubectl", "apply", "-f", "-", stdin=FLUX)
        self.refused("This cluster already has Flux.")

    def failed(self):
        """Tell whether Argo CD reports content that it cannot apply."""
        root = self.read("-n", "argocd", "applications.argoproj.io",
                         "ainfra-cluster")
        return any(condition["type"] == "ComparisonError"
                   for condition in root["status"].get("conditions", []))


def argocd_steps(journey):
    steps(journey, [("other-controller", journey.other_controller,
                     ["teardown"])])


if __name__ == "__main__":
    sys.exit(main(ArgoCDJourney, argocd_steps))
