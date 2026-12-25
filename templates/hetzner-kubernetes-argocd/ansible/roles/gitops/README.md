# Role gitops

Installs Argo CD 3.6.7 once, connects it to an existing Git repository, and
checks the first sync. After that sync Argo CD owns itself; the role only checks
it and keeps the repository key, the host keys, and the cluster facts current.

The role runs on the first K3s server and needs the environment variable
`GITOPS_REPOSITORY_KEY_FILE` on the control machine. ainfra sets it from the
credential slot `gitops-repository-key`. The variables are defined in
[`meta/argument_specs.yml`](meta/argument_specs.yml) and explained in
[`docs/variables.md`](../../../docs/variables.md).

`files/argocd-v3.6.7.yaml` is the unchanged file `manifests/install.yaml` of the
tag `v3.6.7` (`803c55c4f03d8800ec228b9c24dd302c23df2ec1`) of
<https://github.com/argoproj/argo-cd>. Argo CD has the Apache-2.0 licence in
`files/LICENSE-argocd`.
