---
title: Fill a cluster from Git
weight: 49
---

The template `templates/hetzner-kubernetes-gitops` builds the private K3s cluster
of the [Hetzner template](/docs/hetzner-k3s-template/), installs
[Flux](https://fluxcd.io/) once, and connects it to a Git repository that already
exists. The template is in development and has no live certification.

## Before you start

1. Create a repository with a directory for the cluster, for example
   `clusters/production`.
2. Create an SSH key without passphrase and register it as a read-only deploy
   key of this repository. ainfra cannot check that it is read-only.
3. Store the private key in SOPS or OpenBao and define a
   [credential profile](/docs/deployment-credentials/) for it.
4. Get the host key of the Git server on a trusted way.

## Deploy

Copy `examples/minimal/` of the template. Bind the profile and name the
repository:

```yaml
# ainfra.yaml
spec:
  credentialBindings:
    hcloud-api: hetzner-operator
    gitops-repository-key: cluster-repository
```

```yaml
# ansible-vars.yaml
gitops_cluster_name: production
gitops_repository_url: ssh://git@git.example.com/platform/clusters.git
gitops_repository_path: clusters/production
gitops_repository_known_hosts: |
  git.example.com ssh-ed25519 AAAA...
```

Then lock, plan, and deploy as usual. The deployment succeeds only after Flux
has applied the repository. If an input is wrong, configure fails, and the
servers stay as they are. Correct the input, then plan and deploy again. The
reason is in the Ansible output of the run, by default in
`~/.local/state/ainfra/runs/RUN/ansible-runner/configure/artifacts/*/stdout`.

## Who owns what

Until the first successful sync, the template installs and corrects Flux. After
it, Flux and the repository own the cluster content, including the version of
Flux. A later deployment only checks that Flux still reads the reviewed
repository, and keeps the key and the cluster facts current.

Everybody who can write to the branch controls the cluster, so protect it.

## Before you destroy

Content from Git can create load balancers and volumes that OpenTofu does not
know. `ainfra destroy` leaves them behind, and they keep costing money.

1. Set `gitops_state: teardown`, then plan and deploy. This suspends syncing and
   fails with a list of what may exist outside the cluster.
2. Delete those objects in the cluster, or name them in
   `gitops_retained_resources`. Plan and deploy again.
3. Plan and execute the destroy, then check the Hetzner project.

ainfra does not enforce this order. The README of the template describes key
rotation, the cluster facts, and recovery.
