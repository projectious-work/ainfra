# Phase 16: Compatibility and migration experience

Status: in progress. Baseline: `ainfra@v1` and the draft `template-upgrade@v1`.
The draft needs the approval of the owner before it is frozen.

| Requirement | Evidence |
|---|---|
| `TUP-001` | `scripts/validate-specs` |
| `TUP-002`, `TUP-010` to `TUP-012` | `TestUpgradeShowsAndEntersAMissingBinding`, `TestRefusedBindingsChangeNothing` |
| `TUP-013`, `TUP-014` | `TestUpgradeWithoutTheLockedTemplate` |
| `TUP-015`, `TUP-020`, `TUP-021`, `TUP-026` | `TestContractFindings`, `TestVersionFindings` |
| `TUP-022` to `TUP-025` | `TestVariableCasesOfTheSpecification`, `TestOversizedVariableReferenceIsUnreadable` |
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

- The Hetzner template added the slot `hcloud-api` in a minor version. By
  `TUP-061` this needs a major version; the owner decides about the number.
- A crash during the single write to `ainfra.yaml` was not tested.
