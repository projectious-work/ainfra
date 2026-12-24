---
title: GitOps bootstrap and handover to Flux or Argo CD
status: adopted
recorded: 2026-12-24
source: Owner request, project session on 2026-12-24
roadmap: "27"
---

# GitOps bootstrap and handover to Flux or Argo CD

Adopted as roadmap phases 27 (Flux) and 28 (Argo CD).

## Problem or opportunity

ainfra builds everything below the cluster and stops once the K3s nodes have
joined. The operator then installs a GitOps controller by hand, creates its Git
credential, and copies facts such as network ranges into the cluster
repository. ainfra could close this gap, so that one reviewed deployment leads
to a cluster that fills itself from Git.

### What already fits

- `AINFRA-NONGOAL-005` allows workload installation in a separately identified
  template.
- Templates own their Ansible content. Installing a controller needs no new
  engine and no change to the ainfra core.
- Phase 12 adds credential slots, which can deliver the Git credential.
- Phase 13 adds a non-secret target description, which a central Argo CD needs
  to reach a new cluster.

### What is missing

1. **Pod networking in the Hetzner template.** The host firewall drops all
   forwarded traffic and accepts the Kubernetes API only from the node network.
   Loaded into a simplified node, router, and pod setup on 2026-12-24, the
   rendered rules blocked a pod's outbound connection and its connection to the
   node's API port. Both worked without the rules. A controller could then
   reach neither Git nor the API. K3s documents that the
   [pod and service ranges must be allowed](https://docs.k3s.io/installation/requirements?os=debian).
   This was not tested on a real cluster. It affects any workload, so it should
   be fixed independently of GitOps.
2. **Safe teardown.** Controllers can lead to load balancers and volumes that
   OpenTofu does not know. Destroying the servers leaves them behind, and they
   keep costing money. The `hetzner-k3s` project
   [documents this effect](https://vitobotta.github.io/hetzner-k3s/Deleting_a_cluster).
3. **A Git source.** See the next section.

## Proposal

### Division of work

| Owner | Responsibility |
|---|---|
| ainfra and its template | Install a pinned controller once, deliver its first credential, point it at one source, check that the first sync succeeded |
| Flux or Argo CD | Everything in the cluster afterwards, including its own upgrades |
| Git repository | Desired state of the cluster |

ainfra installs the reconciler and never becomes one. The template creates the
controller only if it is missing. A later `ainfra configure` checks it but does
not overwrite what the controller now manages.

### Git is configured separately, not built in

The deployment names an existing repository: URL, branch or revision, path, and
a credential reference. ainfra neither hosts Git nor pushes to it.

- A Git server inside the same cluster would be needed to rebuild the cluster
  that hosts it.
- Read access is enough for syncing. The `flux bootstrap` command is therefore
  unsuitable, because it
  [pushes to the repository](https://fluxcd.io/flux/installation).
- An OCI registry can be a source instead of Git and may follow later.

### Just-in-time credentials alone are not enough

ainfra can fetch the first Git credential just in time. The controller keeps
reading Git after ainfra has exited, so it needs lasting access of its own:

1. a read-only deploy key for one repository, as the simple default; or
2. a GitHub App, whose private key stays in the cluster while the access tokens
   derived from it are short-lived.

Workload secrets stay outside ainfra. They come from SOPS files in Git or from
an external secret store.

### Infrastructure facts for the cluster

The template writes a small, closed, non-secret ConfigMap, for example with the
deployment name, region, and network ranges. Flux can insert such values into
manifests. This lets cluster content follow infrastructure changes without
copying values by hand.

### Installation path

| Option | Assessment |
|---|---|
| Template-owned Ansible role | **Recommended.** Works over the existing private SSH path, needs no public Kubernetes API and no core change |
| OpenTofu module | The [Flux Operator module](https://fluxcd.io/blog/2026/04/terraform-flux-operator-bootstrap/) hands over cleanly, but OpenTofu would need access to the private Kubernetes API, and K3s exists only after the Ansible step |
| K3s manifest directory | Simple, but K3s re-applies the files at every start and could overwrite the controller's own changes |
| New ainfra command | Would put Kubernetes knowledge into the core, against the product boundary |

### Flux first, then Argo CD

| Topic | Flux | Argo CD |
|---|---|---|
| Fit for K3s 1.36 | [Supported by 2.10](https://fluxcd.io/flux/installation) | [Tested with 3.5 and 3.6](https://argo-cd.readthedocs.io/en/stable/operator-manual/installation/) |
| SOPS secrets | Built in | Needs a plugin or an external secret store |
| Web interface | Not part of the core | Yes, or leave it out with the core install |
| Several clusters | Usually one controller per cluster | One central instance can manage many |

Flux comes first because it needs no exposed interface and can decrypt SOPS
files, a format phase 12 also supports. Argo CD follows for teams that want its interface or one
central instance. A cluster uses one of the two, not both.

### Order of work

1. Fix pod networking in the Hetzner template, independently of these phases.
2. Phase 27, after phase 12: Flux in one cluster, including safe teardown.
3. Phase 28, after phases 13 and 27: Argo CD in the cluster, or registration
   with a central Argo CD.

The frozen `ainfra@v1` stays unchanged. Each phase needs its own specification
and the owner's approval of it. The bootstrap boundary in
`docs/engineering/market-positioning.md` currently stops before continuous
reconciliation. Phase 27 has to refine it to "install the reconciler, do not
operate it".

### Acceptance outline

- A new cluster shows a test application from Git without a manual step.
- A second `configure` run reports no change after the controller has upgraded
  itself.
- No Git credential appears in state, plans, logs, results, or evidence.
- A wrong URL, credential, or host key fails with a clear message and leaves
  the infrastructure intact.
- Destroy suspends syncing, lists provider resources created from inside the
  cluster, and stops until they are removed or explicitly retained.

The Git, sync, and handover steps can be tested without cost in a local K3s
container with a local Git server. Provider resources need the simulated API or
a paid run.

## Open questions

- Is the controller an option of the Hetzner template or a separate template?
- Install Flux from its plain release manifests or through the Flux Operator?
  The operator simplifies upgrades, but is a separate project
  [under AGPL-3.0](https://github.com/controlplaneio-fluxcd/flux-operator).
- How does ainfra find provider resources created from inside the cluster when
  they lack its ownership labels?
- Should ainfra offer a starter layout for the cluster repository?
