# Overview

This page is explanatory. The contract is in [requirements.md](requirements.md).

## Goal

One reviewed deployment leads to a cluster that fills itself from Git, with
Argo CD instead of Flux. ainfra builds the servers and K3s, installs Argo CD
once, and connects it to a repository that already exists. After the first
successful sync, Argo CD and the repository own the cluster content, including
the upgrades of Argo CD.

## How the parts fit

| Who | Does what |
|---|---|
| Operator | Creates the repository and a read-only key, names both in the deployment, reviews the plan |
| ainfra | Runs the template as before; it learns nothing about Kubernetes or Git content |
| Template | Installs the controller, delivers the key, publishes the cluster facts, checks the first sync |
| Controller | Applies the repository, and upgrades itself from it |

## Relation to Flux

`gitops-bootstrap@v1` describes the same journey with Flux. Its rules for the
handover, the credential, and the teardown are repeated here, because a
specification must be complete without another feature specification. Variables
and the credential slot have the same names, so a deployment changes only its
template. A cluster cannot change from one controller to the other.

Argo CD differs in four points:

- **Host keys.** Argo CD reads them from one ConfigMap for all repositories,
  which is also part of its own manifest. The template keeps this ConfigMap for
  good, and the Application ignores differences in it.
- **Facts.** Argo CD cannot insert values from a ConfigMap. It describes each
  cluster in a Secret, and an ApplicationSet can insert the annotations of that
  Secret. The template therefore publishes the facts there.
- **Reading and applying.** An Application reports an unreachable repository and
  invalid content in the same field. The template therefore asks Argo CD to
  connect to the repository.
- **Teardown.** An ApplicationSet would undo a change of its Applications. The
  template therefore stops the two controllers that apply content.

## Decisions for the owner

1. **The complete Argo CD with its web interface.** It is the main reason to
   prefer Argo CD. The interface has no address outside the cluster; a user
   reaches it over a port forward. The smaller installation without interface
   would save about three pods.
2. **A separate template**, `hetzner-kubernetes-argocd`, as with Flux. The price
   is another copy of the shared files, which a check keeps identical.
3. **The manifest of Argo CD stays unchanged.** It also starts Redis 8, which
   has no permissive licence (AGPL-3.0, RSALv2, or SSPLv1). ainfra does not
   distribute it: the cluster gets it from its producer (`SSC-030`). Another
   cache would be a change that the Argo CD project does not test.

## Boundaries

- One Argo CD in each new cluster. Registering a cluster with an existing
  central Argo CD, the second part of roadmap phase 28, needs its own feature
  specification, because it needs access to another cluster.
- Only SSH deploy keys, no starter repository, and no high-availability
  installation.
- Secrets of workloads come from a secret store or a plugin. Argo CD cannot
  decrypt SOPS files itself.
- The images are named by version, as in the Argo CD release, and not pinned by
  digest.

## Verification without external cost

A local container test uses real Ansible, K3s, Argo CD, and a local Git server.
Provider resources are represented by a load balancer service that no
controller serves. A real provider run stays part of the live certification.
