# Azure private K3s baseline

This template provisions a private-management cluster on Microsoft Azure,
bootstraps pinned K3s with native Ansible, and runs a connector for an
externally managed Cloudflare Tunnel. A public SSH bastion is an explicit,
temporary option and is disabled by default. Structure and output contract are
those of `hetzner-kubernetes-baseline`.

**It has never run on real Azure.** See [Validation status](#validation-status).

It stops after initial cluster membership verification. It does not install
workloads, operate upgrades or backups, manage Cloudflare Access policy, create
tunnel credentials, or provide day-two Kubernetes operations.

## Prerequisites and credentials

- OpenTofu `>=1.10.0,<2.0.0`, Ansible Core `>=2.18.0,<3.0.0`, and ainfra;
- an Azure subscription and a service principal for the credential slot
  `azure-client-secret` (see below);
- the resource providers `Microsoft.Compute` and `Microsoft.Network`, registered
  in the subscription. The template does not register them;
- enough vCPU quota for the server type in the region. The default needs 6
  vCPUs, and 2 more for the bastion;
- an existing Cloudflare Tunnel, DNS hostname, and Access policy;
- its connector token delivered only through a protected Ansible vars file;
- operator-owned Ed25519 public keys and independently verified host keys; and
- an operator-configured protected backend; the locked baseline uses local
  state for disposable certification only.

The template never generates private keys, passwords, K3s tokens, or tunnel
tokens. Do not commit credentials or state. Production operators should lock a
derivative that replaces the local backend declaration with a capability-tested
encrypted remote backend.

### Azure client secret

The template declares the credential slot `azure-client-secret`. ainfra gives
its value to `tofu plan`, `tofu show`, and `tofu apply` as `ARM_CLIENT_SECRET`,
and to no other process. Subscription, tenant, and client ID are not secret and
are ordinary OpenTofu variables. The provider ignores a login of the Azure CLI
and managed identities, so exactly this service principal acts.
ainfra passes no other `ARM_` variable of the operator to OpenTofu. If you run
`tofu` directly, unset them yourself.

- **Minimum scope:** the role *Contributor* on one subscription, because the
  template creates and deletes its own resource group. Use a separate
  subscription for each deployment. *Reader* is enough only for planning.
- **Source:** the deployment names a profile in `spec.credentialBindings`. The
  operator defines this profile in the user or system configuration, never in
  the deployment. The example uses `azure-operator`:

  ```yaml
  # ~/.config/ainfra/config.yaml
  apiVersion: ainfra.projectious.work/v1
  kind: CLIConfig
  credentialProfiles:
    azure-operator:
      provider: environment
      variable: ARM_CLIENT_SECRET
  ```

  SOPS and OpenBao are alternatives; see the ainfra documentation on
  [deployment credentials](https://github.com/projectious-work/ainfra/blob/main/docs/content/docs/deployment-credentials.md).
- **Direct-tool equivalent:** `ARM_CLIENT_SECRET=... tofu -chdir=tofu plan`.
- **Expiry:** client secrets expire at the date set in Microsoft Entra. Rotate
  before that date and update the source. With SOPS or OpenBao, create a new
  plan after a rotation, because ainfra compares the version.
- **Teardown:** destroying the deployment does not revoke the secret. Delete it
  in Microsoft Entra after the last destroy.

## Architecture

```text
Cloudflare Access -> external Tunnel -> cloudflared on K3s servers
                                           |
operator network -> temporary bastion -----+-> private node addresses
                                           |
                       Azure virtual network -> K3s server/agent nodes
                                           |
                                      NAT gateway -> outbound only
```

Everything is in one resource group, `ainfra-<environment>`. Nodes have no
public address. They reach package mirrors and the tunnel through a
zone-redundant NAT gateway, which accepts no connection from outside. The
network security group of the nodes allows only the K3s and SSH ports from the
private network. It replaces the default Azure rules, which would allow
everything inside the virtual network. The bastion has only explicitly
allowlisted TCP/22 ingress. Servers are distributed over the availability zones
and have no cloud identity, password, or virtual machine extension.

Differences from the Hetzner baseline:

| Topic | Hetzner | Azure |
|---|---|---|
| Outbound traffic | public IPv4 on every node | NAT gateway, nodes without public address |
| Distribution of servers | spread placement group | availability zones |
| Credential | one API token | client secret, and three IDs as variables |
| Bastion sources | IPv4 and IPv6 | IPv4 |
| SSH keys | `ssh-ed25519` and security keys (`sk-`) | `ssh-ed25519` only |
| Teardown boundary | labels | resource group and tags |

### Pod network access

The firewall on each node lets pods reach other pods, services, and external
addresses. On the nodes themselves, pods reach only the Kubernetes API (6443)
and the kubelet (10250), not SSH or etcd. The private network cannot open
connections to pods through a NodePort or load balancer service. Publish
applications through the tunnel, or add an explicit rule in a derivative.

Two platform addresses of Azure need care. Pods cannot reach the instance
metadata service at `169.254.169.254`. At `168.63.129.16` they reach only DNS,
not the interface of the Azure agent. Pods with `hostNetwork: true` share the
network of the node and are not limited by this.

## Variables and costs

The complete versioned native API is in
[`docs/variables.md`](docs/variables.md). Recurring costs include
virtual machines, one premium system disk per server, the NAT gateway with its
public IPv4 address and processed traffic, traffic between zones, and storage
for boot logs. The NAT gateway costs the same for one server as for many. The
temporary bastion adds a server, a disk, and an IPv4 charge only while enabled.
Cloudflare plan charges and the OpenTofu backend are externally owned.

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
```

ainfra binds `known_hosts` into the reviewed run and refuses SSH inventory
without it. A new server gets its host key at the first boot, so read the keys
after an apply. The boot log comes through the authenticated Azure API:

```sh
az vm boot-diagnostics get-boot-log --resource-group ainfra-<environment> --name <server>
```

Replace the placeholder in `known_hosts` with these keys and the private address
of each server. Then create and apply a new plan, which changes no server, and
configure that run. Do not use an unauthenticated `ssh-keyscan`.

The first boot upgrades and installs packages. Wait until
`cloud-init status --wait` succeeds on each server before you configure it.

```sh
ainfra plan
ainfra apply --plan <reviewed-run-id>
ainfra configure --run <applied-run-id>
```

Run configure again in check mode and require zero changes. Verify the tunnel,
node membership, and host fingerprints independently. If a bastion was used,
set `enable_temporary_bastion=false`, create and review a new apply plan, and
confirm through the Azure API that no resource with the tag `temporary=true` is
left.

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
plan, require an empty result of both commands and repeat the tunnel connection.
The disk of the bastion has no tags, so the second one looks for its name:

```sh
az resource list --tag temporary=true
az disk list --resource-group ainfra-<environment> --query "[?ends_with(name, '-temporary-bastion')].id"
```

Cluster nodes never permit direct public SSH.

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

Teardown requires a separately reviewed destroy plan and exact apply. When the
resource group contains resources that OpenTofu does not know, the destroy
deletes the servers, disks, and networks of the template first, and then fails
at the resource group. The unknown resources stay. After destroy, require
`false` from `az group exists --name ainfra-<environment>`.

Azure can create the resource group `NetworkWatcherRG` in the subscription by
itself when the first virtual network of a region is created. It does not belong
to the deployment, and a destroy does not remove it.

The external Cloudflare Tunnel is not owned or destroyed by this template; revoke
or retain it according to its separately documented lifecycle.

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

Azure can refuse a server when a region or zone has no capacity for its type
(`SkuNotAvailable`, `ZonalAllocationFailed`) or when the quota is used up. The
other resources stay. Create a new plan after the cause is gone, or with other
values for `zones` or `server_type`.

## Validation status

Tested without an Azure account, on 2026-12-25:

- formatting, validation, and plans with a mocked provider;
- the complete lifecycle with the real provider against a simulated API;
- the node firewall in network namespaces; and
- once, by hand, the Ansible roles of this template with real K3s in Debian 13
  containers, one server and one worker on AMD64. The infrastructure came from
  the Hetzner template, and the pod firewall rules changed slightly afterwards.

Not tested: real Azure, the Marketplace image and its cloud-init, the boot log,
availability of the sizes in a region, K3s and Ansible on Azure servers, more
than one K3s server, the tunnel, and Arm servers. The template is a draft until a separately
cost-approved disposable lifecycle has passed, including zero-change
convergence, bastion removal, and independent teardown evidence.
