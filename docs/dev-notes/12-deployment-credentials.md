# Phase 12: Deployment credentials

Status: in progress. Baseline: `ainfra@v1`, `deployment-credentials@v1`.

| Requirement | Evidence |
|---|---|
| `DCRED-001` to `DCRED-011` | `internal/credential/contract.go`; `TestTemplateWithoutSlotsKeepsItsBehavior`, `TestInvalidContractsAreRefusedBeforeAnyChild`, `TestInvalidBindingsAndProfilesAreRefused` |
| `DCRED-012` to `DCRED-015`, `DCRED-029` | `TestProfilesFromUntrustedPlacesAreRefused`, `TestHigherLayerReplacesAProfileCompletely`, `TestUnsafeProfileFilesAreRefused` |
| `DCRED-020` to `DCRED-023`, `DCRED-028`, `DCRED-045` | `TestEnvironmentCredentialReachesOnlyDeclaredChildren`, `TestUnusableValuesAreRefused`, `TestSOPSLifecycle` with the real `sops`, `TestHangingSOPSIsStopped` |
| `DCRED-024` to `DCRED-027`, `DCRED-050` | `TestOpenBaoKVLifecycle`, `TestOpenBaoFailuresLeaveThePlanUsable`, `TestOpenBaoAddresses` |
| `DCRED-030` to `DCRED-035` | `TestDeployWithTwoEngines`, `TestDeploySourceFailsAfterApply`, `TestMCPKeepsTheApprovalWhenTheSourceFails` |
| `DCRED-036` to `DCRED-038` | `TestDeliveredFileIsPrivateAndTemporary` with `SIGINT`, `SIGTERM`, and `SIGKILL`; `TestFileDeliveryWithoutRuntimeDirectory` |
| `DCRED-039` | `TestRedactorCoversEncodedForms`, `TestEncodedCredentialInEngineOutputIsRedacted`; every journey searches the persisted files |
| `DCRED-040` to `DCRED-044` | `TestOpenBaoAuthorityChangeStopsApply`, `TestPlanRecordWithoutCredentialsIsRefusedForSlots` |
| `DCRED-051` to `DCRED-056` | `TestDynamicCredentialsShareOneLease`, `TestDynamicCredentialIsRenewed`, `TestLostCredentialInterruptsTheEngine`, `TestShortLeaseStopsBeforeTheEngine`, `TestFailedRevocation` |
| `DCRED-059` to `DCRED-061` | The refusal tests compare lifecycle commands with `ainfra doctor`; the MCP test compares the resource with the specification |
| `DCRED-062`, `DCRED-063` | `TestHetznerTokenFromSecretStores`; `docs/content/docs/deployment-credentials.md` and the template README |

## 2026-12-24 Decisions

- `tofu init` runs before the credentials of `plan` are acquired. A failing
  source therefore stops a plan after `init`, but before the first process that
  needs the credential.
- The simulated OpenBao in `test/baomock/` implements only the operations that
  ainfra uses. Tests with a real OpenBao follow with the container tests.
- MCP approvals are consumed inside the last hook before the first
  engine. Before, `configure` consumed them earlier.

## 2026-12-24 Limits

- Only age keys are tested with SOPS.
- The integration tests use a recording stand-in for Ansible Runner.
- Five implemented diagnostics are missing in the catalog of `ainfra@v1`:
  `AINFRA-E4602`, `AINFRA-E4603`, `AINFRA-E5101`, `AINFRA-E5201`, and
  `AINFRA-E5202`. The next version of that specification should add them.

## 2026-12-25 Independent security review

- Ansible Runner 2.4.1 writes its complete environment to
  `artifacts/<job>/command` and has no option against it. ainfra deletes this
  file when Runner ends. After `SIGKILL` of ainfra, the file stays in the
  private run directory. Delete it by hand and replace the credential.
- Runs with an Ansible slot that an earlier development version executed can
  still contain this file. No release had credential slots.
- When OpenBao hangs during the last lookup before the interruption, the engine
  is interrupted up to 15 seconds later than one minute before the end.
  `DCRED-052` requires that lookup and `DCRED-053` the full minute. The next
  version of the specification should say which one has priority.
- `SIGHUP` ends ainfra without cleanup, like `SIGKILL`.
- An approval binds the digest of the saved plan, not that of the plan record
  with its credential bindings. The next version of the specification should
  consider binding both.
