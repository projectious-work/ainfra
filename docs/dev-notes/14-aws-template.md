# Phase 14: AWS template

Status: implemented against a simulated API; not certified. Bernhard approved the
freeze of `aws-kubernetes-baseline@v1` and the merge on 2026-12-25.

`templates/aws-kubernetes-baseline` builds the cluster of the Hetzner baseline
on Amazon EC2. The differences and the decisions of the owner are in the
[overview of the specification](../specs/aws-kubernetes-baseline/v1/overview.md).

## 2026-12-25 Selections

| Item | Selection | Reason |
|---|---|---|
| Provider | `hashicorp/aws` 6.75.0 | Newest release. The lock file has the digests of the build that OpenTofu publishes for its registry. |
| Simulated API | moto 5.2.7 (Apache-2.0), development only | Independent of our assumptions about AWS. LocalStack needs an account. |
| Image | exact ID, checked for publisher, version, and architecture | A lookup of the newest image would replace servers later. |
| Public address | set by the subnet, not by the server | A stopped server has no address, and the provider would plan to replace it. |

moto has no placement groups and ignores them on servers. `test/awsmock/server.py`
adds both. moto also keeps the network interface of a terminated server, so the
tests do not count interfaces.

## 2026-12-25 Pod DNS

The node firewall of the Hetzner baseline drops traffic from pods to the
private network. The DNS resolver of AWS has an address in this network, so pods
could not have resolved external names. The AWS template allows port 53 there.
`tests/firewall.sh` checks the rule; a real cluster has not confirmed it.

## 2026-12-25 Evidence

| Check | Result |
|---|---|
| `tests/validate.sh`: policy, format, 23 simulated plans, Ansible syntax, doctor | passed |
| `tests/firewall.sh` in network namespaces | passed |
| Lifecycle, partial failure, ARM64, withdrawn image, and four refusals against the simulated API | passed |
| Real AWS account, IAM policy, cloud-init, Ansible and K3s on EC2 | not tested |

The review of `AINFRA-DEV-009` followed on the same day, see below. A plan review
(`AINFRA-DEV-006`) did not happen.

## 2026-12-25 Security review

The steps of `SEC-020` were performed on the template, the simulated API, and
the tests, by the agent that wrote them.

| Rule | Location | Severity | Finding | Disposition |
|---|---|---|---|---|
| `SEC-020` step 5 (closest) | `templates/aws-kubernetes-baseline/docs/iam-policy.json` | low | The credentials can change every EC2 resource in the region, not only those of the deployment. | accepted by the specification; README demands a separate account |
| `SEC-020` step 2 (closest) | `templates/aws-kubernetes-baseline/tofu/servers.tf`, `metadata_options` | info | Pods in the host network can still read the instance metadata. It contains no credentials, because servers have no IAM role. | no change |
| `SEC-020` step 2 (closest) | `templates/aws-kubernetes-baseline/tofu/firewall.tf`, `nodes` | info | The bastion reaches every allowed port of the nodes, not only SSH, as in the Hetzner template. | specified in `AWSK-041` |

That a pod in its own network cannot read the metadata is a documented property
of AWS and was not tested.

## 2026-12-25 Independent implementation review

Reviewers without knowledge of the author's reasoning checked all three cloud
templates against their frozen specifications. The Azure and Google Cloud notes
record their own findings. For AWS there was no critical finding.

| Severity | Finding | Disposition |
|---|---|---|
| high | Without the image at Debian, destroy failed (`AWSK-014`). | fixed: destroy continues with a warning; lifecycle test withdraws the image |
| medium | The permission list lacked `DescribeVolumesModifications`. | fixed; the lifecycle test now also resizes servers |
| medium | Adding a zone replaces servers, but the documentation called only other changes dangerous. | documentation fixed |
| medium | Incomplete SSH keys and hostnames with empty labels were accepted. | fixed with refusal tests |
| medium | Tests passed without encryption, metadata limit, empty default group, or DNS over UDP. | fixed; the four changes now fail a test |
| low | Resizing a volume, reading host keys, own EBS key, stale names in `docs/variables.md` | fixed |
| low | Subnets could collide when the first zone is removed (not confirmed). | documentation says to destroy first |
| low | `ainfra_ssh_port` other than 22 locks out SSH. | documented; the shared role is unchanged |
| low | Overlapping pod and private networks are not refused. | open in all templates, because they share the role |

Security review of the fixes (SEC-020): no open finding. The two new permissions
in `docs/iam-policy.json` only read. An image ID is still accepted only from the
official Debian account; a withdrawn image can be destroyed, but not deployed.

The instructions for `known_hosts` could not work for a new deployment, because
the keys exist only after the first apply. They are corrected here; the Hetzner
template still has the old text.

## 2026-12-25 Comparability of the templates

Host configuration, `ainfra_inventory`, and the target are the same in all
templates. These differences remain and need new specification versions:

- Server size is `server_type`, but `machine_type` on Google Cloud. The region is
  `location` or `region`, the zones are `zones` or `availability_zones`.
- The disk size cannot be set on Azure.
- Azure and Google Cloud return an additional output for the scope of ownership.
- The suffix of the `template` tag follows no common rule.
