# Native variable reference

## OpenTofu variables

| Name | Type or shape | Required | Default | Valid values and constraints | Sensitive | Description |
|---|---|---|---|---|---|---|
| `environment` | `string` | yes | — | Lowercase DNS-style name, 2-31 characters | no | Names and tags every owned resource. Changing it replaces everything. |
| `account_id` | `string` | yes | — | 12 digits | no | The only account that may be changed. Planning stops when the credentials belong to another one. |
| `region` | `string` | no | `eu-central-1` | AWS region name | no | Region of all resources. Never change it while the deployment exists: destroy first. |
| `availability_zones` | `list(string)` | no | `["eu-central-1a", "eu-central-1b", "eu-central-1c"]` | One to three different zones of `region` | no | Nodes are distributed over the zones in this order. Any change, also adding a zone, replaces servers and can destroy the cluster; destroy the deployment first. Traffic between zones is billed. |
| `control_plane_count` | `number` | no | `3` | `1`, `3`, or `5` | no | Number of K3s server nodes and the primary cost driver. |
| `worker_count` | `number` | no | `0` | Integer from `0` through `20` | no | Optional K3s agent nodes; each adds a server charge. |
| `image_id` | `string` | yes | — | ID of an official Debian 13 image in `region` | no | Exact image of all servers; its architecture must fit both server types. Changes replace all servers. |
| `server_type` | `string` | no | `t3.medium` | EC2 instance type | no | Cluster-node size and recurring compute cost. Changing it stops and restarts the servers, all at once. |
| `bastion_server_type` | `string` | no | `t3.micro` | EC2 instance type with the same architecture | no | Temporary bastion size and transient cost. |
| `root_volume_size` | `number` | no | `40` | Integer GiB from `20` through `1000` | no | Encrypted root volume of each cluster node. A larger value extends the volume; restart the server afterwards so that the file system grows. A smaller one is refused by AWS. |
| `private_cidr` | `string` | no | `10.42.0.0/16` | RFC1918 IPv4, `/16` through `/24` | no | Private management network, split into four equal parts of which each zone gets one. Changes replace everything. |
| `admin_ssh_public_keys` | `list(string)` | yes | — | One or more complete Ed25519 public keys | no | Installed when a server is created; private keys stay external. Changes replace all servers. |
| `enable_temporary_bastion` | `bool` | no | `false` | Boolean | no | Billable temporary SSH access; disable after tunnel verification. |
| `bastion_admin_cidrs` | `list(string)` | no | `[]` | IPv4 `/24` and narrower | no | Bastion source allowlist; required when enabled. The network has no IPv6. |
| `tunnel_hostname` | `string` | yes | — | Valid DNS hostname | no | External Cloudflare Access/Tunnel endpoint retained after bastion removal. |

## Ansible variables

| Name | Type or shape | Required | Default | Valid values and constraints | Sensitive | Description |
|---|---|---|---|---|---|---|
| `ainfra_admin_user` | `string` | no | `ainfra` | Existing non-root account | no | SSH administration account. |
| `ainfra_ssh_port` | `integer` | no | `22` | `1`-`65535` | no | Port that nftables allows for SSH. Only `22` works: no role changes the port of sshd, and the inventory and the security group use 22. |
| `ainfra_private_cidr` | `string` | no | `10.42.0.0/16` | Must equal OpenTofu `private_cidr` | no | Private SSH source network. |
| `ainfra_unattended_reboot` | `bool` | no | `false` | Boolean | no | Allows unattended-upgrades to reboot. |
| `ainfra_unattended_reboot_time` | `string` | no | `03:30` | 24-hour `HH:MM` | no | Automatic reboot time when enabled. |
| `k3s_version` | `string` | no | `v1.36.1+k3s1` | Exact documented release | no | Pinned initial K3s version. |
| `k3s_binary_sha256` | `string` | yes | `""` | 64 lowercase hex characters | no | Architecture-specific upstream checksum. |
| `k3s_cluster_cidr` | `string` | no | `10.52.0.0/16` | Must not overlap the private network | no | K3s pod network, also used by the node firewall. |
| `k3s_service_cidr` | `string` | no | `10.53.0.0/16` | Must not overlap the private network | no | K3s service network. |
| `k3s_cluster_token` | `string` | yes | `""` | External value, at least 32 characters | yes | Join token supplied in a protected native vars file. |
| `cloudflared_version` | `string` | no | `2026.7.2` | Exact documented release | no | Pinned connector version. |
| `cloudflared_binary_sha256` | `string` | yes | `""` | 64 lowercase hex characters | no | Architecture-specific upstream checksum. |
| `cloudflare_tunnel_token` | `string` | yes | `""` | Externally issued tunnel token | yes | Protected native input stored root-only. |

## Cross-variable rules

- `enable_temporary_bastion=true` requires at least one
  `bastion_admin_cidrs` entry. The bastion is not permanent management.
- `ainfra_private_cidr` must equal OpenTofu `private_cidr`; ainfra does not
  translate or synchronize native values.
- Every entry in `availability_zones` must belong to `region`.
- The architecture of `image_id` must fit `server_type` and
  `bastion_server_type`. Planning checks this.
- Verify the tunnel and host fingerprints before reviewing a plan that sets
  `enable_temporary_bastion=false`.
- All managed cluster nodes must use one architecture. Supply the checksum for
  the architecture selected by `image_id`; the tasks reject any host that
  is not `x86_64` or `aarch64`.
- Secrets belong in an untracked mode-`0600` Ansible variable file or an
  equivalent protected external delivery mechanism.

## Examples

Copy `examples/minimal/` outside the template, replace every `REPLACE_` value,
and keep secret-bearing files out of version control. The committed example is
non-secret and cannot configure live hosts unchanged.
