# Phase 18: Operational evidence export

Status: in progress. Baseline: `ainfra@v2` and `evidence-export@v1`, which the
owner approved on 2026-12-25, with the names of caller and issuer.

| Requirement | Evidence |
|---|---|
| `EVX-001`, `EVX-002`, `EVX-004` | `scripts/validate-specs`; `TestPublishedSchemaRegistryIsClosedAndValid` |
| `EVX-010` to `EVX-013`, `EVX-020` to `EVX-025` | `TestEvidenceCoversRunsInEveryState`, with the published schema and `sha256sum` |
| `EVX-013` (lock, planning), `EVX-017` | `TestEvidenceExportRefusals`, `TestEvidenceExportSurvivesFailingPlans`, `TestLargeEvidenceIsRefusedBeforeTheKeyIsObtained`, `TestClosedRunIsListed` (not as root) |
| `EVX-014` | `TestEvidenceDestinationsAreRefused` |
| `EVX-015`, `EVX-016` | `TestEvidenceListsUnreadableRuns` |
| `EVX-016`, `EVX-018`, `EVX-019`, `EVX-022` to `EVX-026` | `TestRecordedRunsOfTheSpecification` with `fixtures/run-storage` |
| `EVX-026`, `EVX-033`, `EVX-060`, `EVX-061` | `TestEvidenceNamesApprovals` |
| `EVX-030` to `EVX-032` | `TestEvidenceIsSanitized`, `TestPublicSourceHasNoPathOrCredential`, `TestRedactReplacesTheWholeText`, `TestSecretShapesEqualTheSpecification` |
| `EVX-040` to `EVX-043` | `TestSignedEvidence`, verified with OpenSSL |
| `EVX-003`, `EVX-050` to `EVX-056`, `EVX-071` | `TestEvidenceCases`, `TestInvalidEvidenceIsRefused`, `test/evidence_verifier_test.py` |
| `EVX-070` | `docs/content/docs/evidence-export.md` |

## 2026-12-25 Decisions

- Policy and signing key are shared with the target handover, envelope and
  export directories also with the template catalog. Only the codes differ.
- Decisions of policy checks (phase 21) are not part of an export yet.
- The export reads runs without the checks that authorize an operation. An
  audit must also describe runs that ainfra would refuse to continue.
- Documents with a member `null` are refused, also in a target handover. The
  published schemas never allowed them.

## 2026-12-25 Independent review of the draft

A reviewer who knew only the draft, the code, and the standards found 7 points
that blocked a freeze, 15 that should be fixed, and 12 minor ones. Each was
checked against the code. Most of them changed the text and the code: the class
of an export, the texts of the operator, exact shapes of secrets and replacement
of the whole text, the size limit before the key, no waiting for the lock, runs
that disappear while planning fails, the order and codes of all checks, exact
rules for verifiers, the recorded format with a run storage as fixture, and
approvals that belong to another plan.

A second reviewer checked the revised text and found 5 blocking points and 5
that should be fixed. All are resolved: runs that cannot be opened are listed,
records are decoded strictly, both verifiers decide the same on unusual bytes,
only names that ainfra gives count as runs, and approvals are bound to their
file. The standards allow no third round. The checks below repeat every finding.

Not changed, with the reason:

- An export without a readable run stays refused, because a statement needs a
  subject. The refusal now names the unreadable runs.
- Ignored directories are not counted. The documentation names the cases.
- An approved run without a stage stays `planned`. The approval shows the
  attempt, and no stage started.
- The policy has no purpose for each signer. It is the frozen format of
  `target-handover@v1`.
- Requirements stay in the wording of the other specifications here.
- `evidence export --to X --bogus` reports the option as a deployment. All
  commands parse their arguments this way.

## 2026-12-25 Limits

- The tests use recording stand-ins for the engines.
- The operation lock covers only ainfra itself.
- Renaming the finished directory replaces an empty directory that somebody
  creates at the destination during an export.
- No test covers a parent directory that is not writable, because the tests can
  run as root.
