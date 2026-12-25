# Requirements

The words **MUST**, **MUST NOT**, and **MAY** are normative requirement levels.
Inputs, outputs, names, and supported values are defined by
[interfaces.toml](interfaces.toml). The common rules for templates are those of
`ainfra@v1`.

Terms: A *node* is a K3s server or agent. The *bastion* is the temporary server
for SSH access. A *server* is a node or the bastion.

## Scope

- **GCK-001:** The template MUST build one K3s cluster on Google Compute Engine
  in one region of one existing project. It MUST NOT create projects, enable
  APIs, use Google Kubernetes Engine, or install workloads.
- **GCK-002:** The template MUST have exactly the inputs, Ansible variables, and
  outputs of the catalog. Their names and types equal those of the template
  `hetzner-kubernetes-baseline` 1.1.0 wherever the meaning is the same.
- **GCK-003:** Invalid inputs MUST be refused at plan time as `[[input]]`
  states.

## Infrastructure

- **GCK-010:** The template MUST create its own network with one subnetwork that
  has the range `private_cidr`.
- **GCK-011:** Nodes MUST NOT have a public address. Their outbound connections
  MUST use a NAT that belongs to the deployment.
- **GCK-012:** Nodes MUST accept inbound connections only from `private_cidr`
  and only on the ports in `[[ingress]]`.
- **GCK-013:** The bastion MUST exist only while `enable_temporary_bastion` is
  true. It MUST be the only server with a public address, and accept only TCP
  port 22 from `bastion_admin_cidrs`. Removing it MUST NOT change a node.
- **GCK-014:** Control-plane servers and workers MUST each be distributed over
  `zones` in turn, starting with the first zone.
- **GCK-015:** Servers MUST run the Debian 13 image of the project
  `debian-cloud` for the architecture of their machine type. A newer image MUST
  NOT replace an existing server. AMD64 servers MUST start with Secure Boot,
  virtual TPM, and integrity monitoring.
- **GCK-016:** Every server and disk MUST have the labels in `[ownership]`, and
  the bastion also `temporary=true`. The name of every resource MUST start with
  `ainfra-ENVIRONMENT-`.

## Access

- **GCK-020:** Servers MUST NOT have a service account.
- **GCK-021:** Only the user `ainfra` with the keys in `admin_ssh_public_keys`
  MUST have SSH access. Keys of the project and OS Login MUST be disabled.
  Passwords and root login MUST be refused.
- **GCK-022:** Servers MUST publish their SSH host keys as guest attributes, so
  that the operator can read them through the authenticated Google API.
- **GCK-023:** The firewall on each node MUST allow connections from pods only as
  `[[pod_access]]` states. It MUST refuse new connections from the private
  network to pods, and MUST NOT remove the rules of other programs.
- **GCK-024:** Ansible MUST install K3s and cloudflared only with the pinned
  versions and matching checksums, start the K3s cluster with every node as a
  member, and change nothing in a second run.

## Credential

- **GCK-030:** The template MUST declare the credential slot in `[credential]`
  and no other.
- **GCK-031:** The documentation MUST name the smallest set of roles, prefer
  configurations without a long-lived key, and state expiry and teardown.

## Result

- **GCK-040:** The output `ainfra_inventory` MUST be a version 2 result of
  `schemas/standard-output.schema.json` with
  every node under its private address and the target `cluster`: the Kubernetes
  API of the first control-plane server on port 6443. It MUST NOT contain the
  bastion or a public address.
- **GCK-041:** A second plan without changed inputs MUST be empty. A destroy
  MUST remove every resource of the deployment.
- **GCK-042:** After an apply that failed in part, a new plan and apply MUST
  complete the deployment without duplicates.

## Security and data

### Data

| Data | Class | Handling and retention |
|---|---|---|
| Google credential configuration | restricted | Source of the operator. ainfra delivers it as a private file and removes it after the phase. |
| K3s token, tunnel token | restricted | Protected Ansible variable file; root-only files on nodes until the servers are destroyed. Never in OpenTofu, metadata, or state. |
| OpenTofu state | confidential | Backend of the operator. It contains addresses and public keys, but no secret. The operator deletes it after the last destroy. |
| Server metadata | internal | Public keys and the startup script. Deleted with the server. |
| Errors of the NAT | internal | Cloud Logging of the project, with the retention of the project. |

The credential needs the roles in `[credential]` in one project. Access tokens
that Google issues for it live about an hour. A service account key does not
expire on its own.

### Trust boundaries and access

| Boundary | Authentication and authorization |
|---|---|
| OpenTofu to Google Cloud | TLS and OAuth 2.0; IAM roles of the project. |
| Internet to bastion | Firewall allowlist and Ed25519 keys. |
| Private network to nodes | Firewall ports; Ed25519 keys, K3s token, and Kubernetes authentication. |
| Pods to nodes and metadata server | Node firewall (`GCK-023`). |
| Nodes to Cloudflare | Tunnel token. |

Cryptography: TLS 1.2 or later, SHA-256 for downloaded binaries, and Ed25519
for SSH. Google encrypts disks at rest with its own keys.

Not applicable: tenant boundaries, because one deployment has one operator;
`SDC-005`, because no login with a password exists; and `SDC-021`, because the
template creates no key.

### Threats

| STRIDE | Threat | Control |
|---|---|---|
| Spoofing | A false server answers the first SSH connection | `GCK-022`; ainfra enforces `known_hosts` |
| Tampering | A manipulated boot loader or kernel starts | Secure Boot (`GCK-015`); not on Arm |
| Tampering | A process on a server publishes false host keys | Not prevented. Read them before workloads run. |
| Repudiation | Nobody knows who changed a resource | Audit logs of Google Cloud; plan and run evidence of ainfra |
| Information disclosure | A pod reads the metadata of its server | `GCK-020`, `GCK-023`; not for pods on the network of the host |
| Denial of service | A zone fails or has no capacity | `GCK-014`, `GCK-042` |
| Elevation of privilege | A key of the project opens the servers | `GCK-021` |
| Elevation of privilege | A line break in a key adds another user | Validation of `admin_ssh_public_keys` |
