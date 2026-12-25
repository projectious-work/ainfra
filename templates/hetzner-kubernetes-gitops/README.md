# Hetzner private K3s cluster with Flux

This template builds the same private K3s cluster as
`hetzner-kubernetes-baseline`. It then installs Flux 2.10.2 once and connects it
to an existing Git repository. From the first successful sync on, Flux applies
the content of the repository and owns its own upgrades.

ainfra installs the reconciler and does not operate it. The template does not
host or write to Git, manage workload secrets, upgrade or back up the cluster,
manage Cloudflare Access policy, or create tunnel credentials.

**Status: development.** The specification `gitops-bootstrap` is a draft. The
template was tested in local containers, not on Hetzner servers.

## Prerequisites and credentials

- OpenTofu `>=1.10.0,<2.0.0`, Ansible Core `>=2.18.0,<3.0.0`, and ainfra;
- a Hetzner API token for the credential slot `hcloud-api` (see below);
- an existing Git repository with SSH access, and a read-only deploy key for the
  credential slot `gitops-repository-key` (see below);
- an existing Cloudflare Tunnel, DNS hostname, and Access policy;
- its connector token delivered only through a protected Ansible vars file;
- operator-owned Ed25519 public keys and independently verified host keys; and
- an operator-configured protected backend; the locked baseline uses local
  state for disposable certification only.

The template never generates private keys, passwords, K3s tokens, or tunnel
tokens. Do not commit credentials or state. Production operators should lock a
derivative that replaces the local backend declaration with a capability-tested
encrypted remote backend.

### Hetzner API token

The template declares the credential slot `hcloud-api`. ainfra gives its value
to `tofu plan`, `tofu show`, and `tofu apply` as `HCLOUD_TOKEN`, and to no other
process.

- **Minimum scope:** a project token with *Read & Write*. Hetzner has no finer
  scope, so use a separate project for each deployment. A *Read* token is
  enough only for planning.
- **Source:** the deployment names a profile in `spec.credentialBindings`. The
  operator defines this profile in the user or system configuration, never in
  the deployment. The example uses `hetzner-operator`:

  ```yaml
  # ~/.config/ainfra/config.yaml
  apiVersion: ainfra.projectious.work/v1
  kind: CLIConfig
  credentialProfiles:
    hetzner-operator:
      provider: environment
      variable: HCLOUD_TOKEN
  ```

  SOPS and OpenBao are alternatives; see the ainfra documentation on
  [deployment credentials](https://github.com/projectious-work/ainfra/blob/main/docs/content/docs/deployment-credentials.md).
- **Direct-tool equivalent:** `HCLOUD_TOKEN=... tofu -chdir=tofu plan`.
- **Expiry:** Hetzner tokens do not expire. Rotate the token in the Hetzner
  console and update its source. With SOPS or OpenBao, create a new plan after
  a rotation, because ainfra compares the version.
- **Teardown:** destroying the deployment does not revoke the token. Delete it
  in the Hetzner console after the last destroy.

### Repository key

Flux reads the repository long after ainfra has ended, so it needs a key of its
own. The template declares the credential slot `gitops-repository-key`. ainfra
gives Ansible the path of a private temporary file in
`GITOPS_REPOSITORY_KEY_FILE`. The key then stays in the cluster as the Secret
`flux-system/ainfra-repository`.

- **Minimum scope:** an SSH deploy key that can only read this one repository.
  ainfra cannot check this, so check it at the Git provider. The key must have
  no passphrase.
- **Source:** a profile of the operator, for example with SOPS:

  ```yaml
  credentialProfiles:
    cluster-repository:
      provider: sops
      file: /home/operator/secrets/clusters.yaml
      key: [repository-key]
  ```

- **Direct-tool equivalent:** set `GITOPS_REPOSITORY_KEY_FILE` to the path of a
  private key file before `ansible-playbook`.
- **Expiry:** as the Git provider defines. To rotate, add the new key at the
  provider, update the source, then plan and deploy. Remove the old key last.
- **Teardown:** delete the deploy key at the Git provider after the last destroy.
- **Who can read it:** everybody who can read Secrets in `flux-system`, and
  everybody with root access to a control-plane server.

## Architecture

```text
Cloudflare Access -> external Tunnel -> cloudflared on K3s servers
                                           |
operator network -> temporary bastion -----+-> private node addresses
                                           |
                         Hetzner private network -> K3s server/agent nodes
                                                          |
                         Git server <- SSH, read only - Flux
```

Nodes have public IPv4 only for outbound package and tunnel connectivity. The
node firewall has no public inbound TCP rule; generated inventory uses private
addresses. The bastion has only explicitly allowlisted TCP/22 ingress.

### Pod network access

The firewall on each node lets pods reach other pods, services, and external
addresses. On the nodes themselves, pods reach only the Kubernetes API (6443)
and the kubelet (10250), not SSH or etcd. The private network cannot open
connections to pods through a NodePort or load balancer service. Publish
applications through the tunnel, or add an explicit rule in a derivative.

The Git server must have an address outside `ainfra_private_cidr`, because pods
reach no other machine inside the private network.

### Who owns what

| Object in the cluster | Owner |
|---|---|
| Flux controllers, `GitRepository` and `Kustomization` `flux-system` | The template until the first successful sync, then the repository |
| Secret `flux-system/ainfra-repository` | The template, for good |
| ConfigMap `flux-system/ainfra-cluster` | The template, for good |
| Everything else | The repository |

After the first sync, configure checks that Flux reads the reviewed repository,
branch, and path, and changes nothing that Flux owns. To start over, delete the
`Kustomization` `flux-system`. This also deletes what Flux applied through it.

To let Flux upgrade itself, commit the output of `flux install --export` below
the path of the cluster. Without that, Flux keeps its version.

### Use the cluster facts in Git

The ConfigMap `ainfra-cluster` contains `cluster_name`, `cluster_api_server`,
`cluster_node_cidr`, `cluster_pod_cidr`, and `cluster_service_cidr`. A
`Kustomization` in the repository can insert them, for example as
`${cluster_name}`:

```yaml
apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: application
  namespace: flux-system
spec:
  interval: 10m
  path: ./application
  prune: true
  sourceRef:
    kind: GitRepository
    name: flux-system
  postBuild:
    substituteFrom:
      - kind: ConfigMap
        name: ainfra-cluster
```

## Variables and costs

The complete versioned native API is in
[`docs/variables.md`](docs/variables.md). Recurring costs include Hetzner
servers and provider-billed IPv4/network services. The temporary bastion adds
a server and IPv4 charge only while enabled. Cloudflare plan charges and the
OpenTofu backend are externally owned.

## Lifecycle

From a deployment copied from `examples/minimal/`:

Replace the placeholder `known_hosts` beside `ainfra.yaml` before locking.
Populate it only from fingerprints verified through the Hetzner console or
another independent channel; do not use an unauthenticated `ssh-keyscan`. The
deployment binds this file into the reviewed run, and ainfra refuses SSH
inventory without it.

Set `path` in `backend.hcl` to an absolute path in a private, backed-up
directory. Every ainfra run uses a fresh workspace. Without this file, or with a
relative path, OpenTofu keeps the state inside a single run: a later apply plan
would create the resources again, and a destroy plan would find nothing.
ainfra refuses such an empty destroy plan. Never change the path while the
deployment exists.

```sh
ainfra doctor
ainfra template lock
ainfra plan
ainfra apply --plan <reviewed-run-id>
ainfra configure --run <applied-run-id>
```

The last command waits until Flux has synced the repository, 10 minutes by
default. If the address, branch, path, key, or host key is wrong, it fails, and
the servers stay as they are. Correct the input, then plan and deploy again.
The reason from Flux is in the Ansible output of the run, by default in
`~/.local/state/ainfra/runs/RUN/ansible-runner/configure/artifacts/*/stdout`.
`ainfra logs` does not show this output.

Run configure again in check mode and require zero changes. Verify the tunnel,
node membership, and host fingerprints independently. If a bastion was used,
set `enable_temporary_bastion=false`, create and review a new apply plan, and
confirm through the Hetzner API that its `temporary=true` resource is absent.

The temporary bastion workflow uses the private node address and OpenSSH
ProxyJump. First verify both fingerprints through the Hetzner console and add
them to `known_hosts`; do not derive trust with `ssh-keyscan`. Then connect:

```sh
ssh -J ainfra@<bastion-public-ip> ainfra@<node-private-ip>
```

For `ainfra configure`, put the equivalent route in the operator's native SSH
configuration. Ansible uses the route while ainfra independently forces strict
host-key checking against the bound `known_hosts` file:

```sshconfig
Host 10.42.*
  User ainfra
  ProxyJump ainfra@<bastion-public-ip>
  IdentityFile /absolute/operator-owned/path/id_ed25519
```

Before bastion removal, prove the Cloudflare Access hostname reaches the same
private SSH service with host-key checking enabled. After applying the removal
plan, require an empty ownership-scoped provider query for `temporary=true` and
repeat the tunnel connection. Cluster nodes never permit direct public SSH.

### Deploy workloads on the cluster

The template returns one target, `cluster`: the Kubernetes API at the private
address of the first control-plane server, port 6443. After configure and its
check succeeded, export it for a workload tool:

```sh
ainfra target export --run <applied-run-id> --to ./handover
ainfra target verify ./handover --policy target-policy.yaml
```

The target names two things that the operator gives to the workload tool on a
separate, protected way:

- `cluster-admin`: a kubeconfig. K3s writes one to `/etc/rancher/k3s/k3s.yaml`
  on each control-plane server. Replace its server address with the target.
- `cluster-ca`: the certificate authority inside that kubeconfig.

The address is reachable only inside the private network or through the tunnel.
With several control-plane servers it still names only the first one: the
template creates no load balancer. If this server fails, use another one by hand.
See the ainfra documentation on
[target handover](https://github.com/projectious-work/ainfra/blob/main/docs/content/docs/target-handover.md).

### Prepare the teardown

Content from Git can create load balancers, volumes, and servers that OpenTofu
does not know. Destroying the cluster would leave them behind, and they would
keep costing money. Therefore, before every destroy:

1. Set `gitops_state: teardown` in the Ansible variables, then plan and deploy.
   The template suspends every `Kustomization` and `HelmRelease`. It fails and
   lists each load balancer service, persistent volume, and node that may exist
   outside the cluster.
2. Delete the listed objects in the cluster, or name them in
   `gitops_retained_resources` to keep them. Plan and deploy again.
3. Create, review, and execute the destroy plan.

`ainfra destroy` does not enforce the first two steps. The list also cannot
contain what other operators create through their own resource types. Check the
Hetzner project afterwards.

To cancel a teardown, set `gitops_state: active` and resume with
`flux resume kustomization --all -n flux-system`.

Teardown requires a separately reviewed destroy plan and exact apply. After
destroy, query every paginated Hetzner resource collection using the ownership
labels printed by the template and wait a bounded interval for an empty result.
The external Cloudflare Tunnel is not owned or destroyed by this template;
revoke or retain it according to its separately documented lifecycle.

## Direct native diagnosis

```sh
tofu -chdir=tofu fmt -check
tofu -chdir=tofu init -backend-config=../backend.hcl
tofu -chdir=tofu validate
tofu -chdir=tofu plan -var-file=../terraform.tfvars -out=plan.tfplan
tofu -chdir=tofu apply plan.tfplan
tofu -chdir=tofu output -json ainfra_inventory
ansible-playbook -i inventory.yaml -e @ansible-vars.yaml ansible/site.yml
tofu -chdir=tofu plan -destroy -var-file=../terraform.tfvars -out=destroy.tfplan
tofu -chdir=tofu apply destroy.tfplan
```

ainfra uses Ansible Runner for structured evidence; `ansible-playbook` is the
direct recovery equivalent. Never disable host-key checking or use
`ssh-keyscan` as the trust source.

## Failure, recovery, and compatibility

Inspect the owning engine and `ainfra status` after any interruption; never
blindly repeat apply or destroy. Loss of `.ainfra/` removes local evidence, not
provider resources. Recover state through the configured backend and verify
provider inventory before continuing.

Breaking native-variable, output, access, or teardown changes require a new
template major version and migration guide. Additive optional inputs may use a
minor release. Supported image and binary upgrades require a new disposable
lifecycle.

## Validation status

Offline checks and the container test `scripts/test-containers --flux` with real
Ansible, K3s, Flux, and a local Git server passed on 2026-12-25 on AMD64. Not
tested: real Hetzner servers, ARM64, and provider resources that Kubernetes
creates. Until a live certification this is no production recommendation.
