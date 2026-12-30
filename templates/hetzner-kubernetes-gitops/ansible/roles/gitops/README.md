# Role gitops

Installs Flux 2.10.2 once, connects it to an existing Git repository, and
checks the first sync. After that sync Flux owns itself; the role only checks
it and keeps the repository key and the cluster facts current.

The role runs on the first K3s server and needs the environment variable
`GITOPS_REPOSITORY_KEY_FILE` on the control machine. ainfra sets it from the
credential slot `gitops-repository-key`. The variables are defined in
[`meta/argument_specs.yml`](meta/argument_specs.yml) and explained in
[`docs/variables.md`](../../../docs/variables.md).

`files/flux-v2.10.2.yaml` is the unchanged output of `flux install --export` of
the image `ghcr.io/fluxcd/flux-cli:v2.10.2`
(`sha256:93ea80c999baa0638323fda24a74780ec74ae28c2866f8a1c8dfb39d0466122f`).
Flux has the Apache-2.0 licence in `files/LICENSE-flux`.
