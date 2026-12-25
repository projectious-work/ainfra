# Google Cloud private K3s baseline

This template provisions a private-management cluster on Google Compute Engine,
bootstraps pinned K3s with native Ansible, and runs a connector for an
externally managed Cloudflare Tunnel. A public SSH bastion is an explicit,
temporary option and is disabled by default. It follows the
[Hetzner baseline](../hetzner-kubernetes-baseline/README.md) in structure,
variables, and outputs.

**Never deployed to a real Google Cloud project yet.** See
[Validation status](#validation-status).

It stops after initial cluster membership verification. It does not use Google
Kubernetes Engine, install workloads, operate upgrades or backups, create a
Google Cloud project, enable APIs, manage Cloudflare Access policy, create
tunnel credentials, or provide day-two Kubernetes operations.

## Prerequisites and credentials

- OpenTofu `>=1.10.0,<2.0.0`, Ansible Core `>=2.18.0,<3.0.0`, and ainfra;
- an existing Google Cloud project with billing and the enabled API
  `compute.googleapis.com`;
- a credential for the slot `google-cloud-api` (see below);
- an existing Cloudflare Tunnel, DNS hostname, and Access policy;
- its connector token delivered only through a protected Ansible vars file;
- operator-owned Ed25519 public keys and independently verified host keys; and
- an operator-configured protected backend; the locked baseline uses local
  state for disposable certification only.

The template never generates private keys, passwords, K3s tokens, or tunnel
tokens. Do not commit credentials or state. Production operators should lock a
derivative that replaces the local backend declaration with a capability-tested
encrypted remote backend.

### Google Cloud credential

The template declares the credential slot `google-cloud-api`. Its value is a
Google credential configuration in JSON. ainfra writes it to a private file for
`tofu plan`, `tofu show`, and `tofu apply`, gives them the path as
`GOOGLE_APPLICATION_CREDENTIALS`, and removes the file afterwards.

- **Which kind:** prefer a configuration without a long-lived key: workload
  identity federation, or impersonation of a service account. A service account
  key also works, but does not expire on its own. For a federation
  configuration, the file or address that it names must be readable by
  OpenTofu; a configuration that starts a program does not work.
- **Minimum scope:** a service account with these roles in one project. Use a
  separate project for each deployment.

  | Role | Needed for |
  |---|---|
  | `roles/compute.instanceAdmin.v1` | Servers and disks |
  | `roles/compute.networkAdmin` | Network, subnetwork, router, and NAT |
  | `roles/compute.securityAdmin` | Firewall rules |

  The servers have no service account, so `roles/iam.serviceAccountUser` is not
  needed.
- **Source:** the deployment names a profile in `spec.credentialBindings`. The
  operator defines this profile in the user or system configuration, never in
  the deployment. The example uses `google-cloud-operator`:

  ```yaml
  # ~/.config/ainfra/config.yaml
  apiVersion: ainfra.projectious.work/v1
  kind: CLIConfig
  credentialProfiles:
    google-cloud-operator:
      provider: environment
      variable: GOOGLE_CREDENTIAL_CONFIGURATION
  ```

  For impersonation, your own account needs the role
  `roles/iam.serviceAccountTokenCreator` on the service account:

  ```sh
  gcloud auth application-default login \
    --impersonate-service-account=<deployer>@<project-id>.iam.gserviceaccount.com
  export GOOGLE_CREDENTIAL_CONFIGURATION="$(cat ~/.config/gcloud/application_default_credentials.json)"
  ```

  SOPS and OpenBao are alternatives; see the ainfra documentation on
  [deployment credentials](https://github.com/projectious-work/ainfra/blob/main/docs/content/docs/deployment-credentials.md).
- **Direct-tool equivalent:**
  `GOOGLE_APPLICATION_CREDENTIALS=/path/to/credential.json tofu -chdir=tofu plan`.
- **Expiry:** OpenTofu exchanges the configuration for access tokens that live
  about an hour, and renews them itself. Rotate a service account key in Google
  Cloud and update its source. With SOPS or OpenBao, create a new plan after a
  rotation, because ainfra compares the version.
- **Teardown:** destroying the deployment does not revoke the credential. After
  the last destroy, delete the service account or its key, and run
  `gcloud auth application-default revoke` if you used it.

## Architecture

```text
Cloudflare Access -> external Tunnel -> cloudflared on K3s servers
                                           |
operator network -> temporary bastion -----+-> private node addresses
                                           |
        VPC subnetwork in one region -> K3s server/agent nodes in its zones
                                           |
                                  Cloud Router and NAT -> internet (outbound)
```

Nodes have no public address. They reach package sources and the tunnel through
Cloud NAT. The firewall accepts inbound traffic to nodes only from the private
network; generated inventory uses private addresses. The bastion has only
explicitly allowlisted TCP/22 ingress.

### Differences from the Hetzner baseline

| Topic | Hetzner | Google Cloud |
|---|---|---|
| Outbound traffic of nodes | Public IPv4 per node, no public ingress | No public address, Cloud NAT |
| Failure separation of servers | Placement group in one location | Distribution over zones |
| First boot | cloud-init | Google guest agent and a startup script |
| Host keys for verification | Hetzner console | Guest attributes through the Google API |
| Labels | Every resource | Servers and disks only; the rest by name |

### Metadata server

Every machine of Google Cloud can ask the address `169.254.169.254` for its
metadata. The servers have no service account, so no Google Cloud permission is
available there. The node firewall still lets pods reach only DNS on this
address, because it is also the DNS server. Pods on the network of the host are
not limited. The metadata contains public SSH keys and the startup script, and
no secret.

### Pod network access

The firewall on each node lets pods reach other pods, services, and external
addresses. On the nodes themselves, pods reach only the Kubernetes API (6443)
and the kubelet (10250), not SSH or etcd. The private network cannot open
connections to pods through a NodePort or load balancer service. Publish
applications through the tunnel, or add an explicit rule in a derivative.

## Variables and costs

The complete versioned native API is in
[`docs/variables.md`](docs/variables.md). Recurring costs include servers,
disks, Cloud NAT with its address and processed data, outbound traffic, traffic
between zones, and log storage for NAT errors. The temporary bastion adds a
server, a disk, and a public IPv4 charge only while enabled. Cloudflare plan
charges and the OpenTofu backend are externally owned.

## Lifecycle

From a deployment copied from `examples/minimal/`:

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

ainfra binds `known_hosts` into the reviewed run and refuses SSH inventory
without it. A new server gets its host key at the first boot, so read the keys
after an apply. The servers publish them through the authenticated Google API:

```sh
gcloud compute instances get-guest-attributes <server> \
  --project=<project-id> --zone=<zone> --query-path=hostkeys/
```

Put them into `known_hosts` with the private address of the server, then create
and apply a new plan, which changes no server, and configure that run. Do not
use an unauthenticated `ssh-keyscan`. Read the keys before workloads run:
every process on a server can overwrite its guest attributes.

The first boot upgrades and installs packages. Wait until
`/var/lib/ainfra-first-boot` exists on each server before you configure it.

Run configure again in check mode and require zero changes. Verify the tunnel,
node membership, and host keys independently. If a bastion was used, set
`enable_temporary_bastion=false`, create and review a new apply plan, and
confirm through the Google API that its `temporary=true` server is absent.

The temporary bastion workflow uses the private node address and OpenSSH
ProxyJump. First verify both host keys as above and add them to `known_hosts`.
Then connect:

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
plan, repeat the tunnel connection. Cluster nodes never permit direct public
SSH.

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

### Teardown

Teardown requires a separately reviewed destroy plan and exact apply. Remove
load balancers, disks, or firewall rules that others added to this network
first; Google Cloud does not delete a network that is in use. Afterwards,
require an empty result from each command. Networks, firewall rules, and
routers have no labels, so the name prefix of the output `ownership_scope`
identifies
them. The full names in the filters keep a deployment apart from another one
whose environment starts with the same text:

```sh
gcloud compute instances list --project=<project-id> --filter='labels.managed-by=ainfra AND labels.environment=<environment>'
gcloud compute disks list --project=<project-id> --filter='labels.managed-by=ainfra AND labels.environment=<environment>'
gcloud compute networks list --project=<project-id> --filter='name~^ainfra-<environment>-(private|nodes|egress|temporary-bastion)$'
gcloud compute networks subnets list --project=<project-id> --filter='name~^ainfra-<environment>-(private|nodes|egress|temporary-bastion)$'
gcloud compute firewall-rules list --project=<project-id> --filter='name~^ainfra-<environment>-(private|nodes|egress|temporary-bastion)$'
gcloud compute routers list --project=<project-id> --filter='name~^ainfra-<environment>-(private|nodes|egress|temporary-bastion)$'
```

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

| Failure | What to do |
|---|---|
| `ZONE_RESOURCE_POOL_EXHAUSTED` | The zone has no capacity. Create a new plan later. For another machine type or another order of `zones`, destroy the incomplete deployment first, because existing servers cannot be resized. |
| `QUOTA_EXCEEDED` | Request a higher quota for the region, then create a new plan. |
| `SERVICE_DISABLED` | Enable `compute.googleapis.com` in the project. |
| A server has no internet access | Check the errors of Cloud NAT in Cloud Logging. |

Breaking native-variable, output, access, or teardown changes require a new
template major version and migration guide. Additive optional inputs may use a
minor release. Versions below 1.0.0 may change until the first live
certification. Supported image and binary upgrades require a new disposable
lifecycle.

## Validation status

2026-12-25, offline and without cost: schema and policy checks, OpenTofu
validation and plans with a mocked provider, Ansible syntax, connection checks
of the node firewall in network namespaces, and the lifecycle of plan, apply,
repeated plan, bastion removal, and destroy with the real Google provider
against a simulated Compute Engine API.

Not tested: a real Google Cloud project, the listed roles, the first boot with
the Google guest agent, Secure Boot, Cloud NAT, the published host keys, Arm
servers, and Ansible with K3s on servers of Google Cloud. Until a separately
cost-approved disposable lifecycle passes, this is a draft, not a deployment
recommendation.
