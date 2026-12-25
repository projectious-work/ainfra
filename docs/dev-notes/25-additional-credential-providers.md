# Phase 25: Additional deployment credential providers

Status: in progress. Baseline: `ainfra@v1`, draft of
`deployment-credentials@v2`. The draft is not frozen; the implementation must
not be merged before the owner has approved the freeze.

| Requirement | Evidence |
|---|---|
| `DCRED-064` | `TestVaultProfileUsesTheSameOperations`; `TestRealVault` with a real Vault 2.2.3 |
| `DCRED-065` to `DCRED-067`, `DCRED-071`, `DCRED-072` | `internal/credential/aws.go`; `TestAWSSessionLifecycle`, `TestAWSCheckTakesTheShortestSession`, `TestAWSFailuresAndChangesStopApply`, `TestAWSProfiles`, `TestAWSSessionEndInterruptsTheEngine` |
| `DCRED-068` to `DCRED-071`, `DCRED-042` | `internal/credential/google.go`; `TestGoogleSecretLifecycle`, `TestGoogleFailuresAndChangesStopApply`, `TestGoogleProfiles` |
| `DCRED-021`, `DCRED-022` with a KMS | `TestSOPSWithManagedKeys` with the real `sops` |
| `DCRED-062` | `TestHetznerTokenFromSecretStores` |
| `DCRED-074` | `docs/content/docs/deployment-credentials.md` |

## 2026-12-25 Decisions

- The selection has one source of each kind in the roadmap and adds no
  dependency. AWS Secrets Manager needs signed requests, and `SDC-016` forbids
  an own implementation, so it would need the AWS library.
- The change is version 2 of the existing specification and not a new one: a
  feature specification cannot build on another feature specification
  (`SPL-026`), and the new sources change the shared schemas.
- `test/cloudmock/` follows the published descriptions: the discovery documents
  of the three Google services and the service model of AWS STS in botocore
  1.45.8.

## 2026-12-25 Limits

- AWS and Google are tested only against the simulation.
- `TestRealVault` is skipped without a `vault` executable in `PATH`. It
  covers a KV value with a token file and a dynamic secret with a JWT login, but
  no renewal.
- `internal/credential/web.go` repeats parts of the request code in
  `openbao.go`, because that file was under review at the same time. Join them
  afterwards.
- The MCP contract resource still links to version 1 of the specification.
  Change it with the freeze.
- The roadmap keeps the status `idea` until the freeze, because `RMP-017`
  allows `in_progress` only with a frozen specification.
