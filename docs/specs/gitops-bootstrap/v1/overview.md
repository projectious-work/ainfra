# Overview

This page is explanatory. The contract is in [requirements.md](requirements.md).

## Goal

One reviewed deployment leads to a cluster that fills itself from Git. ainfra
builds the servers and K3s, installs Flux once, and connects it to a repository
that already exists. After the first successful sync, Flux and the repository
own the cluster content, including the upgrades of Flux.

## How the parts fit

| Who | Does what |
|---|---|
| Operator | Creates the repository and a read-only key, names both in the deployment, reviews the plan |
| ainfra | Runs the template as before; it learns nothing about Kubernetes or Git content |
| Template | Installs the controller, delivers the key, publishes the cluster facts, checks the first sync |
| Controller | Applies the repository, and upgrades itself from it |

## The handover rule

The first successful sync is the handover. Before it, the template may install
and correct everything, so a wrong address or key can be fixed with a second
deployment. After it, the template only checks. The state of the controller
itself shows whether the handover has happened, so no additional marker exists.

Argo CD (roadmap phase 28) can use the same rules: `GOB-001` to `GOB-008`,
`GOB-020` to `GOB-024`, `GOB-030` to `GOB-033`, and `GOB-040` to `GOB-045` name
the *controller*, and only the table in `[controller]` of
[interfaces.toml](interfaces.toml) is specific to Flux. Phase 28 needs its own
table and its own template.

## Decisions for the owner

1. **A separate template.** `hetzner-kubernetes-gitops` builds the same cluster
   as the baseline and adds Flux. `ainfra@v1` places workload installation in a
   separately identified template (`AINFRA-NONGOAL-005`). As an option of the
   baseline, the repository key would also have to be bound by everybody who
   does not want Flux, because every declared credential slot is mandatory. The
   price is a copy of the shared files, which a check keeps identical.
2. **Plain Flux without the Flux Operator.** Flux has the Apache-2.0 licence.
   The operator simplifies upgrades, but has the AGPL-3.0 licence.
3. **Teardown is a step before destroy, and destroy does not enforce it.**
   `ainfra destroy` runs only OpenTofu, which cannot look into the cluster. A
   failing condition in OpenTofu does not stop a destroy plan either (tested
   with OpenTofu 1.10.6). Enforcement would need a new step in the lifecycle
   of ainfra and thus a new version of `ainfra`.

## Boundaries

- Only SSH deploy keys. HTTPS tokens, GitHub Apps, and OCI registries as a
  source can follow in a later version.
- No starter repository. The template documentation shows an example.
- Secrets of workloads come from SOPS files in Git or from a secret store.
- The controller images are named by version, as in the Flux release, and not
  pinned by digest.

## Verification without external cost

A local container test uses real Ansible, K3s, Flux, and a local Git server.
Provider resources are represented by a load balancer service that no
controller serves. A real provider run stays part of the live certification.
