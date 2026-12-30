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

## Decisions

- The complete Argo CD with its web interface, reachable only over a port
  forward. The installation without interface was the alternative.
- The history of the Application `ainfra-cluster` shows whether Argo CD owns
  itself. It is empty until the first successful sync.
- `argocd repo get --core` inside the application controller checks the
  repository. The status of the Application reports an unreachable repository
  and invalid content as the same `ComparisonError`.
- The teardown stops two controllers instead of changing each Application,
  because an ApplicationSet restores its Applications.
- The manifest is the unchanged `manifests/install.yaml` of the release tag, so
  the lock of ainfra covers it. It has about 2 MB, mostly resource definitions.

## Findings

- Argo CD reads host keys from one ConfigMap that is also in its own manifest.
  `ignoreDifferences` with `RespectIgnoreDifferences` keeps the keys of the
  template when the repository contains that manifest.
- The resource definitions need `ServerSideApply`, also when Argo CD applies its
  own manifest from Git.
- Argo CD does not repeat a failed sync of the same commit. The template
  therefore requests a sync in each configure before the handover.
- Without a webhook, a commit arrived in the test cluster only after about six
  minutes: the interval of the Application and the cache of the repository
  server add up.
- The MCP authoring tools read files up to 1 MB, so they cannot show the
  manifest of Argo CD.

## Open

- ARM64, a real Hetzner lifecycle, and provider resources that Kubernetes
  creates were not tested.
- The registration of a cluster with a central Argo CD needs its own
  specification.

## Security review

Self-review by the implementing agent of secrets, deployment, and the new
dependency. No open finding. Accepted and documented:

- The repository key lies unencrypted in the K3s database. The specification
  requires a key for one repository with read access.
- Argo CD has administrator rights in the cluster, so write access to the branch
  controls it, and so does the user `admin` of the web interface. The initial
  password stays in the cluster until the operator deletes it.
- The Argo CD images are named by version and not pinned by digest.
- The manifest starts Redis 8, which has no permissive licence. ainfra does not
  distribute it (`SSC-030`).
