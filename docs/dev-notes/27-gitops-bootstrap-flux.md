# Phase 27: GitOps bootstrap with Flux

Status: in progress. Baseline: `ainfra@v1`, `gitops-bootstrap@v1`.

| Requirement | Evidence |
|---|---|
| `GOB-001` | `scripts/sync-gitops-template --check`, part of `tests/validate.sh` of the template |
| `GOB-002`, `004`, `021`, `024`, `030`, `034`, `035` | `scripts/test-containers --flux`: steps `deploy` and `content` |
| `GOB-003` | No change below `cmd/` and `internal/` |
| `GOB-005`, `041`, `042` | `tests/outside.py` of the template |
| `GOB-007` | The deploy key of the test can only run `git-upload-pack` |
| `GOB-008` | Step `check-first`, for a server without K3s |
| `GOB-020`, `022` | `tests/policy.py` of the template; step `no-leak` |
| `GOB-023` | Step `rotate-key` |
| `GOB-031` | Step `wrong-host-key` |
| `GOB-032` | Step `self-upgrade` |
| `GOB-033` | Steps `other-source` and `broken-content` |
| `GOB-040`, `041` | Steps `refused-teardown` and `teardown` |
| `GOB-043`, `044`, `050` | README of the template |
| `GOB-045` | Step `destroy` |

## 2026-12-25 Decisions

- The Flux manifest comes from `flux install --export` of the official image and
  is part of the template, so the lock of ainfra covers it. Its images are
  pulled from `ghcr.io` by version.
- The state of the Kustomization `flux-system` shows whether Flux owns itself.
  An additional marker could contradict it.
- The service load balancer of K3s gives a service the addresses of the nodes.
  This separates it from load balancers of a provider.

## 2026-12-25 Findings

- OpenTofu 1.10.6 creates a destroy plan although a postcondition and a check
  block fail. A template can therefore not stop a destroy.
- Pods reach no other machine in the private network, so a Git server there
  does not work with the node firewall of the baseline.
- ainfra refuses credentials with line breaks for `environment` delivery. A
  private key therefore needs `file` delivery.

- `ainfra logs` does not show the output of Ansible, and the diagnostic of
  ainfra names only the failed stage. The reason of a failed sync is therefore
  only in the run directory. This concerns every template.

## 2026-12-25 Open

- ARM64, a real Hetzner lifecycle, and provider resources that Kubernetes
  creates were not tested.

## 2026-12-25 Security review

Self-review by the implementing agent of secrets, deployment, and the new
dependency. No open finding. Accepted and documented:

- The repository key lies unencrypted in the K3s database. The specification
  requires a key for one repository with read access.
- Flux has administrator rights in the cluster, so write access to the branch
  controls it.
- The Flux images are named by version and not pinned by digest.
