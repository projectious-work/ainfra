# Phase 25: Additional deployment credential providers

Status: in progress. Baseline: `ainfra@v2`, `deployment-credentials@v2`.

| Requirement | Evidence |
|---|---|
| `DCRED-064` | `TestVaultProfileUsesTheSameOperations`; `TestRealVault` with a real Vault 2.2.3 |
| `DCRED-065` to `DCRED-071`, `DCRED-042` | `internal/credential/google.go`; `TestGoogleSecretLifecycle`, `TestGoogleFailuresAndChangesStopApply`, `TestGoogleProfiles` |
| `DCRED-021`, `DCRED-022` with a KMS | `TestSOPSWithManagedKeys` with the real `sops` |
| `DCRED-062` | `TestHetznerTokenFromSecretStores` |
| `DCRED-071` | `docs/content/docs/deployment-credentials.md` |

## 2026-12-25 Decisions

- The owner chose HashiCorp Vault and Google Secret Manager. AWS STS was built
  and left out again, because its sessions cannot be revoked and outlive the
  phase. An OIDC credential broker is therefore still missing.
- No dependency was added. AWS Secrets Manager needs signed requests, and `SDC-016` forbids
  an own implementation, so it would need the AWS library.
- The change is version 2 of the existing specification and not a new one: a
  feature specification cannot build on another feature specification
  (`SPL-026`), and the new sources change the shared schemas.
- `test/cloudmock/` follows the published descriptions: the discovery documents
  of the three Google services.

## 2026-12-25 Limits

- Google is tested only against the simulation.
- `TestRealVault` is skipped without a `vault` executable in `PATH`. It
  covers a KV value with a token file and a dynamic secret with a JWT login, but
  no renewal.
- `internal/credential/web.go` repeats parts of the request code in
  `openbao.go`, because that file was under review at the same time. Join them
  afterwards.
