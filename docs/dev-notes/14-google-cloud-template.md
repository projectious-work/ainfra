# Phase 14: Google Cloud template

Status: draft template, never deployed to a real project.
Specification: `google-cloud-kubernetes-baseline@v1`.
AWS and Azure have their own notes.

## 2026-12-25 Evidence

| Requirement | Evidence |
|---|---|
| `GCK-002`, `003`, `012`, `014`, `015`, `016`, `020`, `021`, `030` | `tests/policy.py` and `tests/tofu/plan.tftest.hcl` of the template |
| `GCK-001`, `010`, `013`, `040`, `041` | `TestGoogleLifecycleLeavesNothingBehind` |
| `GCK-011`, `012`, `014`, `020`, `021` | `TestGoogleServersArePrivateAndHaveNoCloudIdentity` |
| `GCK-015`, `021` | `TestGoogleServersSurviveANewImageAndANewKey` |
| `GCK-042` | `TestGooglePartialFailureIsReportedAndRecoverable`, `TestGoogleRateLimitIsRetried` |
| `GCK-023` | `tests/firewall.sh`, run as root in network namespaces |
| `GCK-024` | pins in the Ansible roles; the same roles ran in `scripts/test-containers` for the Hetzner template |
| `GCK-022` | the setting is tested; reading the keys, and journey 7, need a real project |
| `GCK-031` | read by a person or agent, no test |

## 2026-12-25 Findings

- The Google images for Debian take users and SSH keys from the metadata server
  through the guest agent. A startup script does the hardening that cloud-init
  does in the Hetzner template.
- The DNS server of Google Cloud has the address of the metadata server,
  `169.254.169.254`. Blocking that address for pods completely would break the
  name resolution of the cluster, so port 53 stays open.
- The provider compares the image of a server with its family by name. A new
  Debian image therefore does not replace servers.
- The provider retries a request limit only if the message names a quota "per
  minute". It does not retry other errors with status 403.
- The template locks the provider build of the OpenTofu project. Its checksums
  come from the release on GitHub, because registry.opentofu.org was not
  reachable. `tofu init` against the registry was not tested.

## 2026-12-25 Limits of the tests

- The simulated API finishes every operation at once. The provider asks only
  every ten seconds for a running one, which would add minutes to each test.
- It checks references between networks and servers, but no roles, quotas,
  machine types, or disk types.
- The Ansible roles equal those of the Hetzner template except for the metadata
  rule; `tests/policy.py` compares them. `scripts/test-containers` does not run
  the Google Cloud template.

## 2026-12-25 Security review

The steps of `SEC-020` were performed on the template, the simulated API, and
the tests, by the agent that wrote them.

| Rule | Location | Severity | Verification | Finding | Disposition |
|---|---|---|---|---|---|
| `SEC-020` step 2 (closest) | `templates/google-cloud-kubernetes-baseline/tofu/firewall.tf`, rule `nodes` | info | static | The bastion is in the private network and reaches every allowed port of the nodes, not only SSH. The Hetzner template behaves the same. The specification allows it (`GCK-012`), and each service requires its own authentication. | false positive: specified behaviour |

`tests/firewall.sh` shows that a pod cannot read the metadata server. A mocked
plan shows that a key with a line break is refused.

## 2026-12-25 Independent review

Another agent reviewed the merged template. The author of the template checked
each finding.

| Finding | Severity | Disposition |
|---|---|---|
| `sshd -t` fails before the first start of SSH and stops the startup script, so nothing is installed. Reproduced with the script in a Debian 13 container. | high | fixed; the new script passed in the same container |
| Accelerator machine types G and CT are accepted (`GCK-003`). | medium | fixed |
| The package step can wait for an answer or fail at a lock. | medium | fixed |
| Changes to security settings keep the offline tests green. | medium | fixed; 12 such changes now fail |
| The firewall test covers DNS only over TCP. | medium | fixed |
| Networks with host bits, empty hostname labels, and incomplete keys are accepted. | low | fixed; the other templates still accept them |
| The role for impersonation is missing in the README. | low | fixed; confirmed in the provider documentation |
| The README advises another machine type after a capacity failure, which then fails. | low | fixed |
| The simulated API does not replace SSH keys. | low | fixed |
| Documented variables that no longer exist are not found. | low | fixed |
| The teardown filter also matches other deployments. | low | fixed |
| Another `ainfra_ssh_port` than 22 blocks SSH. | low | documented; the cause is in the roles that all templates share, and is open |
