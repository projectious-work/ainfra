# Phase 14: Azure template

Status: draft template, never deployed to a real subscription.
Specification: `azure-kubernetes-baseline@v1`. AWS and Google Cloud have their
own notes.

| Requirement | Evidence |
|---|---|
| `AZB-001` to `AZB-003` | `tests/validate.sh` with `tests/policy.py` and `tests/tofu/plan.tftest.hcl` |
| `AZB-004`, `AZB-005` | `result_names_hosts_and_target`; `TestAzureLifecycleLeavesNothingBehind`, `TestAzureClusterIsHandedOver` |
| `AZB-010` to `AZB-015` | `plan.tftest.hcl`; `TestAzureLifecycleLeavesNothingBehind` |
| `AZB-020` to `AZB-022` | `defaults_are_private`, `bastion_has_narrow_ingress` |
| `AZB-023`, `AZB-024` | `tests/firewall.sh` |
| `AZB-030` to `AZB-032` | One manual run in containers, see below. The roles equal those of the Hetzner template except for the firewall rules. |
| `AZB-040` to `AZB-042` | `TestAzureLifecycleLeavesNothingBehind`, `TestAzureRateLimitIsRetried`, `TestAzureCapacityShortageIsReportedAndRecoverable`, `TestAzureLateFailureIsRecoverable`, `TestAzureDestroyKeepsForeignResources` |
| `AZB-060` | `TestAzureRefusesAWrongSecret`, `tests/policy.py` |
| `AZB-061` to `AZB-064` | `tests/policy.py`, `defaults_are_private` |

## 2026-12-25 Decisions

- The azurerm provider is locked at 5.16.0. The hashes come from the metadata
  of the OpenTofu registry on GitHub, because the registry itself was not
  reachable. The archive for Linux on AMD64 was downloaded and matched.
- The NAT gateway uses the SKU StandardV2, because it spans all zones and,
  according to Microsoft, costs the same as Standard. Four regions do not offer
  it: Canada East, India South Central, Sweden South, and West India.
- `test/azuremock` answers any request for the resource types of the template
  from one generic store, because all Azure resources share one protocol.
  Unknown types get status 501.

## 2026-12-25 Container run

`scripts/test-containers --small` ran in a temporary copy of the repository in
which the Ansible directory of the Hetzner template was replaced by the one of
this template. All steps passed on AMD64 with one server and one worker,
including the second plan, pods, the firewall checks, and destroy. The
infrastructure in this run was the simulated Hetzner API. The script does not
support the Azure template itself yet.

## 2026-12-25 Assumptions to check on real Azure

- The Marketplace names of the image: publisher `Debian`, offer `debian-13`,
  SKU `13-gen2` and `13-arm64`. They follow the names for Debian 12; no source
  for Debian 13 could be opened.
- cloud-init creates the user `ainfra` together with the Azure agent, and the
  boot log shows the host keys.
- Azure leaves out `additionalCapabilities` when nothing is enabled. Otherwise
  every second plan would show a change. The simulated API assumes it.
- `Standard_B2s_v2` is available in all three zones of `germanywestcentral`.

## 2026-12-25 Independent review: late failures

An independent review found that the template did not meet `AZB-041` and
`AZB-042` when Azure accepts a resource and fails to provision it afterwards,
for example for lack of capacity. By default the provider stores a resource
only after its operation succeeded. The next apply then stopped because the
resource already existed, and a destroy did not know it.

The simulated API can now fail an accepted change. The test failed in this way
for virtual machines, network interfaces, public addresses, the NAT gateway,
the security group, the virtual network, and the subnet. The provider option
`persist_id_on_create_before_polling_for_completion` stores every resource
before its operation ends. The next apply replaces a failed resource, and a
destroy removes it.

The provider documentation warns that Azure can, in rare cases, refuse to
delete a failed resource. Such a resource stays in the state and needs manual
cleanup. The simulated API does not cover this case.

## 2026-12-25 Independent review: other findings

| Finding | Disposition |
|---|---|
| Several weakened security settings passed all tests | fixed: `plan.tftest.hcl` compares all rules of both security groups and checks workers and the bastion like servers. `policy.py` checks the security group associations and the order of creation. `firewall.sh` also tests UDP. Eight such changes now fail. |
| The README asked for host keys before the servers exist | fixed |
| The effect of changing `private_cidr` and `server_type` was wrong or missing | fixed. Plans against the simulated API showed updates in place for another range and another size of the same architecture, and a replacement for the other architecture. |
| Copied Ansible files could drift from the Hetzner template | fixed: `validate.sh` compares them |
| Host addresses as networks, empty hostname labels, and incomplete keys were accepted | fixed |
| `private_cidr` may overlap the pod network | documented. OpenTofu does not know the pod network, which is an Ansible variable. |
| `Standard_DS2_v2` and `Standard_NC24ads_A100_v4` were refused | fixed |
| `NetworkWatcherRG`, the state after a stopped destroy, and the untagged bastion disk were not documented | fixed |
| With direct `tofu`, variables for a client certificate or AKS identity could win over the secret | fixed in the provider settings. ainfra itself never passed them on. |
| The README did not say that the container run used the infrastructure of the Hetzner template | fixed |
| `ssh-ed25519` only was missing in the list of differences | fixed |
| The bastion size was missing in the list of differences | false positive: the Hetzner template also uses the node size |
| The disk size cannot be chosen, unlike on AWS and Google Cloud | for the next version of the specification |
| The tag `template` ends in `-v0`, elsewhere in `-v1` | for the next version of the specification, which fixes this value |

## 2026-12-25 Security review

The steps of `SEC-020` were performed on the template, the simulated API, and
the tests, by the agent that wrote them.

| Rule | Location | Severity | Verification | Finding | Disposition |
|---|---|---|---|---|---|
| `SEC-020` step 2 (closest) | `templates/azure-kubernetes-baseline/tofu/firewall.tf`, group `nodes` | info | static | The bastion is in the private network and reaches every allowed port of the nodes, not only SSH. The Hetzner template behaves the same. The specification allows it (`AZB-021`), and each service requires its own authentication. | false positive: specified behaviour |
| `SEC-020` step 5 (closest) | role *Contributor* on the subscription, template README | info | static | The service principal can change everything in its subscription. The template creates its own resource group, which needs rights at this level. The README asks for a separate subscription for each deployment. | accepted with the specification |

`tests/firewall.sh` shows that a pod cannot read the metadata service or the
interface of the Azure agent. A lifecycle test shows that a wrong client secret
does not appear in the output.
