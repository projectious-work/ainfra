# Requirements

The words **MUST**, **MUST NOT**, and **MAY** are normative requirement levels.
Variables, outputs, resources, ports, and versions are defined by
[interfaces.toml](interfaces.toml).

Terms: The *template* is `templates/azure-kubernetes-baseline`. A *node* is a
K3s server or worker. The *bastion* is the temporary SSH host.

## Contract

- **AZB-001:** The template MUST contain native OpenTofu and Ansible files and
  MUST be valid under the template rules of `ainfra@v2`. ainfra MUST NOT need
  code that knows Azure.
- **AZB-002:** The template MUST accept exactly the variables in `[[variable]]`
  and MUST refuse a value outside `allowed` before it contacts Azure.
- **AZB-003:** The template MUST return exactly the outputs in `[[output]]`,
  none of them with a secret.
- **AZB-004:** `ainfra_inventory` MUST be valid under
  [the result schema](schemas/standard-output.schema.json) with
  `schema_version` `"2"`. The schema is that of `target-handover@v1`. The result
  MUST contain every node with its private address, the user `ainfra`, port 22, and
  the groups in `[[node_group]]`. It MUST NOT contain the bastion or a public
  address.
- **AZB-005:** `ainfra_inventory` MUST contain exactly the target in `[target]`.
  Its address is the private address of the first control-plane server, its
  architecture that of `server_type`.

## Resources

- **AZB-010:** The template MUST create exactly the resources in `[[resource]]`,
  all in the resource group `ainfra-<environment>`.
- **AZB-011:** Every resource that supports tags MUST have the tags in `[tags]`,
  and the bastion resources also `temporary = "true"`. The system disk is
  created by Azure and has no tags of its own.
- **AZB-012:** Nodes MUST be assigned to `zones` in order: node *n* of a role is
  in zone *n* modulo the number of zones, starting with the first.
- **AZB-013:** The image MUST be Debian 13 for the architecture of the machine
  size.
- **AZB-014:** A machine MUST be created only after its network security group
  and the outbound route are in place.
- **AZB-015:** With `enable_temporary_bastion = false`, no bastion resource MUST
  exist, also after it was `true`.

## Network

- **AZB-020:** Nodes MUST NOT have a public address. Their outbound traffic MUST
  use only the NAT gateway.
- **AZB-021:** Nodes MUST accept only the traffic in `[[ingress]]`, and only
  from `private_cidr`. This includes traffic that the default rules of Azure
  allow. The security group and the firewall on the node MUST both enforce it,
  except that the node firewall also accepts ICMP from other sources.
- **AZB-022:** The bastion MUST accept only TCP port 22 and only from
  `bastion_admin_cidrs`.
- **AZB-023:** Pods MUST reach other pods, services, and external addresses. On
  nodes they MUST reach only the ports in `[pods]`.
- **AZB-024:** Pods MUST NOT reach `169.254.169.254`, and at `168.63.129.16`
  only port 53. Pods that use the network of the node are exempt.

## Host configuration

- **AZB-030:** Ansible MUST install the exact versions in `[versions]` and MUST
  verify the SHA-256 that the operator supplies. It MUST NOT resolve a moving
  version.
- **AZB-031:** Configuration MUST end only when every node is a member of the
  cluster. It MUST NOT install workloads.
- **AZB-032:** A second configuration without changed input MUST change nothing.

## Lifecycle

- **AZB-040:** A plan after an apply without changed input MUST be empty.
- **AZB-041:** After a failed apply, a new plan and apply MUST complete the
  deployment without duplicates.
- **AZB-042:** Destroy MUST remove the resource group with everything the
  template created. It MUST stop when the group contains a resource that is not
  in the state.

## Documentation

- **AZB-050:** The template README MUST describe rights, cost drivers,
  differences from the Hetzner baseline, teardown evidence, and what has not
  been tested on real Azure.
- **AZB-051:** The template MUST NOT be called certified before a cost-approved
  run on real Azure has passed journey 8.

## Security and data

### Data

| Data | Class | Handling and retention |
|---|---|---|
| Client secret | restricted | Only through the credential slot, in the environment of OpenTofu. Never in variables, state, results, or logs. |
| Cluster token and tunnel token | restricted | Protected Ansible variable file; on nodes in files readable only by root. |
| Subscription, tenant, and client ID | internal | OpenTofu variables. They identify, but grant nothing. |
| OpenTofu state | internal | Contains addresses and public keys. The operator protects it. |

- **AZB-060:** The client secret MUST be the only credential of the template
  and MUST be delivered as `ARM_CLIENT_SECRET`. The provider MUST NOT use
  another identity, such as a login of the Azure CLI.
- **AZB-061:** The template MUST NOT generate passwords or private keys.
- **AZB-062:** Machines MUST have no password login, no root login over SSH, no
  cloud identity, and MUST refuse virtual machine extensions.
- **AZB-063:** The template MUST NOT register resource providers.
- **AZB-064:** Host keys MUST be verified against `known_hosts` of the
  deployment. The boot log MUST be enabled as an independent source for them.

### Trust boundaries

| Boundary | Authentication and authorization |
|---|---|
| OpenTofu to Azure | TLS; service principal with the role Contributor on one subscription |
| Operator to node | SSH key and verified host key, through the tunnel or bastion |
| Node to node | Private network; K3s cluster token |
| Pod to node and platform | Node firewall (`AZB-023`, `AZB-024`) |

### Threats

| STRIDE | Threat | Control |
|---|---|---|
| Spoofing | A foreign host answers for a node | `AZB-064` |
| Tampering | A changed binary is installed | `AZB-030` |
| Repudiation | Nobody knows who changed the infrastructure | Separate service principal, Azure activity log, run evidence of ainfra |
| Information disclosure | A pod reads instance data or agent settings | `AZB-024` |
| Information disclosure | A node is reachable from the internet | `AZB-020`, `AZB-021` |
| Denial of service | One zone fails | `AZB-012`; needs three servers in three zones |
| Elevation of privilege | A compromised node acts in Azure | `AZB-062` |
| Elevation of privilege | A broader login of the operator is used by accident | `AZB-060` |
