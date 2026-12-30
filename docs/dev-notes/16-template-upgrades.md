# Phase 16: Compatibility and migration experience

Status: in progress. Baseline: `ainfra@v2` and `template-upgrade@v1`,
which the owner approved on 2026-12-25.

| Requirement | Evidence |
|---|---|
| `TUP-001` | `scripts/validate-specs` |
| `TUP-002`, `TUP-010` to `TUP-012` | `TestUpgradeShowsAndEntersAMissingBinding`, `TestRefusedBindingsChangeNothing` |
| `TUP-013`, `TUP-014` | `TestUpgradeWithoutTheLockedTemplate` |
| `TUP-015`, `TUP-020`, `TUP-021`, `TUP-026` | `TestContractFindings`, `TestVersionFindings` |
| `TUP-022` to `TUP-025` | `TestVariableCasesOfTheSpecification`, `TestOversizedVariableReferenceIsUnreadable` |
| `TUP-025`, `TUP-027` | `TestFreeTextStaysOutOfFindings`, `TestRefusalsHaveNoControlCharacters` |
| `TUP-030`, `TUP-031` | `TestRefusedBindingsChangeNothing` |
| `TUP-032` to `TUP-035` | `TestBindingCasesOfTheSpecification`, `TestBindingsAreNeverChanged` |
| `TUP-036`, `TUP-050` | `TestUpgradeThroughMCP` |
| `TUP-040` to `TUP-043`, `TUP-051` | `TestTemplateMigrateReportsUnusedFeatures`; both adapters use `migration.Analyze` |
| `TUP-060`, `TUP-061` | `docs/content/docs/template-updates.md`; `TestHetznerUpgradeToCredentialSlots` |

## 2026-12-25 Decisions

- `ainfra template migrate` was specified and listed in the help, but the
  command line refused it. It is connected now. No automatic change exists,
  because the contract has only version `v1`; `--write` is accepted and changes
  nothing. There is no code for patches or backups until a second version needs
  it.
- ainfra writes `ainfra.yaml` in place, from the insertion on. A replacement
  by rename would give the file a new inode, and lifecycle operations hold their
  lock on the old one.
- The result of an edit is checked by parsing it again: every value outside
  `credentialBindings` must be equal. Forms that the insertion cannot handle
  are refused there.

## 2026-12-25 Validation

The Hetzner template of commit `f7b6c05` (version 1.0.0) was locked and updated
to the state of `3080f7e` (version 1.1.0). The preview reported the missing
binding `hcloud-api` and the change from result version 1 to 2.

## 2026-12-25 Limits

- A crash of the machine while ainfra writes `ainfra.yaml` can leave it damaged.
  An error of the write itself restores the file
  (`TestFailedWriteRestoresTheDeployment`).

## 2026-12-25 Independent review

One review round by a separate agent covered the draft and the code. It found
11 points. The main ones were a failed write that lost the end of `ainfra.yaml`,
free template text in two findings, stale bindings in an open MCP session, and
unclear rules for variable tables. All are corrected in the draft or the code.
The author read the corrections again. They had no second independent review.

## 2026-12-25 Open

- Container tests and the container gate on the computer of the owner.
