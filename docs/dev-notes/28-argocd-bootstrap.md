# Phase 28: Argo CD bootstrap

Status: in progress. Baseline: `ainfra@v2`, `argocd-bootstrap@v1`. The
registration of a cluster with a central Argo CD is not part of this
specification and stays open in this phase.

| Requirement | Evidence |
|---|---|
| `ACD-001` | `scripts/sync-gitops-template --check`, part of `tests/validate.sh` of the template |
| `ACD-002`, `004`, `021`, `024`, `030`, `034`, `035` | `scripts/test-containers --argocd`: steps `deploy` and `content` |
| `ACD-003` | No change below `cmd/` and `internal/` |
| `ACD-005`, `041`, `042` | `tests/outside.py` of the template |
| `ACD-006` | Step `other-controller` |
| `ACD-007` | The deploy key of the test can only run `git-upload-pack` |
| `ACD-008` | Step `check-first`, for a server without K3s |
| `ACD-009` | Step `content` checks the services and ingresses |
| `ACD-020`, `022` | `tests/policy.py` of the template; step `no-leak` |
| `ACD-023` | Step `rotate-key` |
| `ACD-025`, `032` | Step `self-upgrade` |
| `ACD-031` | Step `wrong-host-key` |
| `ACD-033` | Steps `other-source` and `broken-content` |
| `ACD-040`, `041` | Steps `refused-teardown` and `teardown` |
| `ACD-043`, `044`, `050` | README of the template |
| `ACD-045` | Step `destroy` |
