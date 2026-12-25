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
| `tests/validate.sh`: policy, format, 11 simulated plans, Ansible syntax, doctor | passed |
| `tests/firewall.sh` in network namespaces | passed |
| Lifecycle, partial failure, ARM64, and four refusals against the simulated API | passed |
| Real AWS account, IAM policy, cloud-init, Ansible and K3s on EC2 | not tested |

The independent reviews of `AINFRA-DEV-006` and `AINFRA-DEV-009` have not
happened.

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
