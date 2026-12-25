# Phase 21: External policy checks

Status: planned until the specification is frozen. Baseline: `ainfra@v1`, `deployment-credentials@v1`, and the
draft `policy-checks@v1`. The specification still needs the approval of the
owner before it can be frozen.

| Requirement | Evidence |
|---|---|
| `POL-001`, `POL-002` | `scripts/validate-specs`; `TestDefaultRegistryIsTypedAndReadOnly` |
| `POL-010`, `POL-012`, `POL-013` | `TestDefinitionsOfSeveralFilesAreCombined`, `TestInvalidPolicyChecksAreRefused` |
| `POL-011`, `POL-014` | `TestProjectCannotConfigurePolicyChecks`, `TestPolicyChecksAreResolvedAndShown`, `TestProjectCannotChangePolicyChecks` |
| `POL-015`, `POL-016` | `TestUntrustedFilesStopEveryCheck` |
| `POL-020` to `POL-023`, `POL-030` to `POL-033` | `TestPolicyChecksDecideAtEveryGate` against the simulated provider API |
| `POL-024`, `POL-025`, `POL-051` | `TestChecksRunInOrderAndAllReport`, `TestInterruptionStartsNoFurtherCheck` |
| `POL-040`, `POL-041`, `POL-061` | `TestAllowedCheckReceivesOnlyTheDocument` |
| `POL-042` to `POL-044` | `TestEverythingButAllowStops`, `TestPublishedInvalidDecisionsAreRefused`, `TestTimeoutEndsTheProcessGroup` |
| `POL-050`, `POL-053` | `TestCredentialsAreRedacted`, `TestEverythingButAllowStops` |
| `POL-060` | `TestEvidenceIsRequired`, `TestPolicyChecksDecideAtEveryGate` |
| `POL-022` through MCP | `TestPolicyChecksKeepTheApprovalOverMCP` |
| `POL-070`, `POL-071` | `docs/content/docs/policy-checks.md`; `TestPolicyExamplesWithOPA` |

## 2026-12-25 Decisions

- The implementation started from the draft at the request of the owner, before
  the freeze. A change during approval can change the code.
- The codes `AINFRA-E8211` to `E8214` contain the number of the phase, because
  other phases were developed at the same time.
- An invalid setting is kept until a command reports it. Otherwise it would
  already stop the operational logging, with another code and without JSON.

## 2026-12-25 Limits

- `TestPolicyExamplesWithOPA` is skipped when `opa` is not installed. It passed
  with Open Policy Agent 1.4.2.
- The acceptance tests were not written by a separate author, as `SDD-034`
  asks. An independent agent reviewed the specification once.
- macOS was only compiled, not tested.
