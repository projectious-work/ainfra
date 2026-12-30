# Requirements

The words **MUST**, **MUST NOT**, and **MAY** are normative requirement levels.
Variables, outputs, credential slots, and versions are defined by
[interfaces.toml](interfaces.toml). The template rules of `ainfra@v2` apply.

## Contract

- **AWSK-001:** The template MUST be in `templates/aws-kubernetes-baseline` and
  have the engines and the playbook named in `interfaces.toml`.
- **AWSK-002:** The outputs MUST have the names and shapes in `[[output]]`.
  `ainfra_inventory` MUST be a result of version 2 with the groups
  `k3s_cluster`, `k3s_servers`, and `k3s_agents`, and the target `cluster`.
- **AWSK-003:** The inventory and the target MUST contain only private
  addresses. The inventory MUST NOT contain the bastion.
- **AWSK-004:** The target platform MUST be the architecture of `image_id`.
- **AWSK-005:** The variables MUST be those in `[[variable]]`. A value outside
  its constraint MUST be refused: for OpenTofu while planning, for the versions,
  checksums, and tokens of Ansible before the program is installed.

## Infrastructure

- **AWSK-010:** The template MUST create its own VPC with one subnet per
  availability zone. Subnet `n` is the `n`-th quarter of `private_cidr`.
- **AWSK-011:** Control-plane servers and workers MUST be distributed over the
  zones in the given order. Control-plane servers MUST be in a placement group
  with the strategy `spread`.
- **AWSK-012:** Every resource that the template declares and that supports tags
  MUST have the tags
  `managed-by`, `template`, and `environment`, also root volumes. Resources of
  the bastion MUST also have `temporary=true`.
- **AWSK-013:** A second plan without a changed input MUST be empty.
- **AWSK-014:** Destroy MUST remove everything that apply created, including
  what AWS created together with a resource of the template.
- **AWSK-015:** After a failed apply, a new plan and apply MUST complete the
  deployment without creating a resource twice.

## Checks before a change

- **AWSK-020:** Planning MUST fail when the credentials belong to another
  account than `account_id`.
- **AWSK-021:** Planning MUST fail when `image_id` is not an image of the
  Debian account `136693071363` with a name that starts with `debian-13-`, or
  when its architecture does not fit `server_type`, or `bastion_server_type`
  while the bastion is enabled.

## Hosts

- **AWSK-030:** The Ansible files MUST equal those of
  `templates/hetzner-kubernetes-baseline`, except for the rule of `AWSK-031`.
- **AWSK-031:** The node firewall MUST let pods reach port 53 over TCP and UDP
  in the private network, where the AWS resolver is. A node MUST NOT answer pods
  on this port.

## Security and data

The template handles AWS credentials, a K3s token, and a tunnel token. All are
restricted data and stay in the sources of the operator.

- **AWSK-040:** The template MUST declare the three slots in `[[credential]]`
  and MUST NOT accept credentials in a variable. It MUST NOT create private
  keys, passwords, or tokens. It MUST NOT need a credential source beyond those of
  `deployment-credentials@v1`, and its documentation MUST show how an operator
  gets temporary credentials into the `environment` source.
- **AWSK-041:** Nodes MUST NOT accept connections from outside `private_cidr`.
  Only the bastion accepts TCP port 22 from `bastion_admin_cidrs`, and it MUST
  NOT exist by default.
- **AWSK-042:** Servers MUST NOT have an IAM role. The instance metadata MUST
  need a session token and MUST limit its answer to one network hop.
- **AWSK-043:** Root volumes MUST be encrypted.
- **AWSK-044:** User data MUST contain only public keys and host settings.
- **AWSK-045:** The default security group of the VPC MUST have no rules.
- **AWSK-046:** The documentation MUST name the permissions of the credentials,
  their expiry, the direct-tool equivalent, all cost categories, and how to find
  leftover resources by tag. The permission list MUST contain every API action
  that the lifecycle uses.

| Boundary | Control |
|---|---|
| Internet to nodes | No ingress rule in security group and node firewall |
| Internet to bastion | Opt-in, named networks, public-key SSH only |
| Pods to nodes and AWS | Node firewall; metadata limited to one hop; no IAM role |
| Operator to AWS | Temporary credentials of `deployment-credentials@v1`; account guard |

Not covered: the credentials can change other resources in the same account,
because the permissions are not limited by tag. Use a separate account.
