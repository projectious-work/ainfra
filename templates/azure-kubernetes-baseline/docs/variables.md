# Native variable reference

## OpenTofu variables

| Name | Type or shape | Required | Default | Valid values and constraints | Sensitive | Description |
|---|---|---|---|---|---|---|
| `subscription_id` | `string` | yes | — | Lowercase UUID | no | Subscription that owns and pays for the deployment. Never change it while the deployment exists. |
| `tenant_id` | `string` | yes | — | Lowercase UUID | no | Microsoft Entra tenant of the service principal. |
| `client_id` | `string` | yes | — | Lowercase UUID | no | Application ID of the service principal. Its secret is the credential slot `azure-client-secret`. |
| `environment` | `string` | yes | — | Lowercase DNS-style name, 2-31 characters | no | Names the resource group and tags every owned resource. Changing it replaces everything. |
| `location` | `string` | no | `germanywestcentral` | Region with the selected zones, StandardV2 NAT Gateway, and the server type | no | Azure region; changing it replaces everything. |
| `zones` | `list(string)` | no | `["1", "2", "3"]` | Distinct values of `1`, `2`, `3` | no | Nodes are assigned to these zones in order; changes replace servers. |
| `control_plane_count` | `number` | no | `3` | `1`, `3`, or `5` | no | Number of K3s server nodes and the primary cost driver. |
| `worker_count` | `number` | no | `0` | Integer from `0` through `20` | no | Optional K3s agent nodes; each adds a server and disk charge. |
| `image` | `string` | no | `debian-13` | Exactly `debian-13` | no | Marketplace offer of the publisher `Debian`. |
| `image_version` | `string` | no | `latest` | `latest` or an exact version | no | `latest` is resolved when a server is created and never replaces one. Set an exact version for repeatable servers; changes replace servers. |
| `server_type` | `string` | no | `Standard_B2s_v2` | Azure size with premium storage | no | Cluster-node size and recurring compute cost. A change within one architecture resizes the servers in place. Azure restarts them for this, possibly all at the same time, so the cluster is interrupted. A change between AMD64 and Arm replaces every server. |
| `bastion_server_type` | `string` | no | `Standard_B2s_v2` | Azure size with premium storage | no | Temporary bastion size and transient cost. The default has the size of a cluster node. |
| `private_cidr` | `string` | no | `10.42.0.0/16` | RFC1918 IPv4 network address, `/16` through `/24` | no | Private network of the servers. It must not overlap `k3s_cluster_cidr` and `k3s_service_cidr`; OpenTofu cannot check this. Never change it while the deployment exists: the plan shows an update in place, but Azure does not change the range of a subnet that is in use. Destroy the deployment first. |
| `admin_ssh_public_keys` | `list(string)` | yes | — | One or more `ssh-ed25519` public keys, each on one line | no | Public keys only; private keys stay external. Azure does not accept security-key types. Changes replace servers. |
| `enable_temporary_bastion` | `bool` | no | `false` | Boolean | no | Billable temporary SSH access; disable after tunnel verification. |
| `bastion_admin_cidrs` | `list(string)` | no | `[]` | IPv4 network addresses, `/24` and narrower | no | Bastion source allowlist; required when enabled. |
| `tunnel_hostname` | `string` | yes | — | Valid DNS hostname | no | External Cloudflare Access/Tunnel endpoint retained after bastion removal. |

## Ansible variables

| Name | Type or shape | Required | Default | Valid values and constraints | Sensitive | Description |
|---|---|---|---|---|---|---|
| `ainfra_admin_user` | `string` | no | `ainfra` | Existing non-root account | no | SSH administration account. |
| `ainfra_ssh_port` | `integer` | no | `22` | `1`-`65535` | no | Private SSH port allowed by nftables. Keep `22`: the template changes neither the port of the SSH service nor the network security group, so another value blocks SSH. |
| `ainfra_private_cidr` | `string` | no | `10.42.0.0/16` | Must equal OpenTofu `private_cidr` | no | Private SSH source network. |
| `ainfra_unattended_reboot` | `bool` | no | `false` | Boolean | no | Allows unattended-upgrades to reboot. |
| `ainfra_unattended_reboot_time` | `string` | no | `03:30` | 24-hour `HH:MM` | no | Automatic reboot time when enabled. |
| `k3s_version` | `string` | no | `v1.36.1+k3s1` | Exact documented release | no | Pinned initial K3s version. |
| `k3s_binary_sha256` | `string` | yes | `""` | 64 lowercase hex characters | no | Architecture-specific upstream checksum. |
| `k3s_cluster_cidr` | `string` | no | `10.52.0.0/16` | Must not overlap the Azure private CIDR | no | K3s pod network, also used by the node firewall. |
| `k3s_service_cidr` | `string` | no | `10.53.0.0/16` | Must not overlap the Azure private CIDR | no | K3s service network. |
| `k3s_cluster_token` | `string` | yes | `""` | External value, at least 32 characters | yes | Join token supplied in a protected native vars file. |
| `cloudflared_version` | `string` | no | `2026.7.2` | Exact documented release | no | Pinned connector version. |
| `cloudflared_binary_sha256` | `string` | yes | `""` | 64 lowercase hex characters | no | Architecture-specific upstream checksum. |
| `cloudflare_tunnel_token` | `string` | yes | `""` | Externally issued tunnel token | yes | Protected native input stored root-only. |

## Cross-variable rules

- `enable_temporary_bastion=true` requires at least one
  `bastion_admin_cidrs` entry. The bastion is not permanent management.
- `ainfra_private_cidr` must equal OpenTofu `private_cidr`; ainfra does not
  translate or synchronize native values.
- Verify the tunnel and host fingerprints before reviewing a plan that sets
  `enable_temporary_bastion=false`.
- All managed cluster nodes must use one architecture. Supply the checksum for
  the architecture selected by `server_type`; the tasks reject any host that
  is not `x86_64` or `aarch64`.
- Secrets belong in an untracked mode-`0600` Ansible variable file or an
  equivalent protected external delivery mechanism.

## Examples

Copy `examples/minimal/` outside the template, replace every `REPLACE_` value,
and keep secret-bearing files out of version control. The committed example is
non-secret and cannot configure live hosts unchanged.
