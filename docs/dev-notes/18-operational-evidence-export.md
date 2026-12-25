# Phase 18: Operational evidence export

Status: draft. Baseline: `ainfra@v1` and the draft `evidence-export@v1`.
The owner has not approved the specification yet. `RMP-017` allows
`in_progress` in `roadmap.yaml` only after the freeze, so the item stays `idea`
until then.

| Requirement | Evidence |
|---|---|
| `EVX-001`, `EVX-002` | `scripts/validate-specs`; `TestPublishedSchemaRegistryIsClosedAndValid` |
| `EVX-010` to `EVX-013`, `EVX-020` to `EVX-025` | `TestEvidenceCoversRunsInEveryState`, with the published schema and `sha256sum` |
| `EVX-014` | `TestEvidenceDestinationsAreRefused` |
| `EVX-015`, `EVX-016` | `TestEvidenceListsUnreadableRuns` |
| `EVX-026`, `EVX-033`, `EVX-060`, `EVX-061` | `TestEvidenceNamesApprovals` |
| `EVX-030` to `EVX-032` | `TestEvidenceIsSanitized`, `TestPublicSourceHasNoPathOrCredential` |
| `EVX-040` to `EVX-043` | `TestSignedEvidence`, verified with OpenSSL |
| `EVX-003`, `EVX-050` to `EVX-056`, `EVX-071` | `TestEvidenceCases`, `TestInvalidEvidenceIsRefused`, `test/evidence_verifier_test.py` |
| `EVX-070` | `docs/content/docs/evidence-export.md` |

## 2026-12-25 Decisions

- Envelope, policy, signing key, and the handling of export directories are
  shared with the target handover. Only the codes differ.
- The export reads runs without the checks that authorize an operation. An
  audit must also describe runs that ainfra would refuse to continue.
- Documents with a member `null` are refused, also in a target handover. The
  published schemas never allowed them.

## 2026-12-25 Limits

- The tests use recording stand-ins for the engines.
- No test deletes a run during an export. The operation lock covers only
  ainfra itself.
