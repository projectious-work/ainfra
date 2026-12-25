# Phase 13: Verifiable consumer target handover

Status: in progress. Baseline: `ainfra@v1`, `deployment-credentials@v1`,
`target-handover@v1`. The phase stays open until aibox passes the cases of the
specification.

| Requirement | Evidence |
|---|---|
| `THO-001` to `THO-003` | `scripts/validate-specs`; `TestVersionJSON`; `test/handover_verifier_test.py` |
| `THO-010` to `THO-016` | `internal/inventory/target.go`; `TestInvalidResultsAreRefusedWhenCollected`, `TestTargetsDoNotChangeTheInventory` |
| `THO-020` to `THO-024` | `TestIncompleteRunsAreRefused`, `TestEveryExportOfARunIsEqual`, `TestRunsWithoutTargetsAreNotApplicable` |
| `THO-025` | `TestUnsafeDestinationsAreRefused`, `TestUnsignedExportEqualsTheRunEvidence` |
| `THO-026`, `THO-027` | `TestEveryExportOfARunIsEqual`, `TestUnsignedExportEqualsTheRunEvidence` |
| `THO-030` to `THO-036` | `TestUnsignedExportEqualsTheRunEvidence` with the published schemas and `sha256sum` |
| `THO-040` to `THO-045` | `TestSignedExport` with the environment, the real `sops`, and the simulated OpenBao, verified with OpenSSL; `TestUnusableSigningKeysCreateNothing` |
| `THO-050` to `THO-055`, `THO-072` | `TestHandoverCases`, `TestInvalidPoliciesAndHandoversAreRefused`, `test/handover_verifier_test.py` |
| `THO-060` to `THO-062` | `TestEveryExportOfARunIsEqual`, `TestMCPKeepsTheApprovalWhenTheSourceFails` |
| `THO-070` | `TestHetznerClusterIsHandedOver` with AMD64 and ARM64 server types |
| `THO-071` | `docs/content/docs/target-handover.md` |

## 2026-12-25 Decisions

- An export verifies OpenTofu by the digest of its executable. The version in
  the plan record belongs to that digest, so ainfra does not start OpenTofu.
- ainfra records the tools of a stage before the terminal event of the stage.
  A stage with an outcome therefore has complete evidence.
- Collecting output or inventory again repeats a stage. The statement contains
  its last execution.
- A cancelled stage counts as an unknown outcome (`AINFRA-E7005`), as in
  `ainfra doctor run`.
- A retained run that cannot be read could be a later apply. An export is
  refused with `AINFRA-E7002` and names that run.

## 2026-12-25 Deviations from the specification

The frozen text contains three mistakes. The next version should correct them.

- `THO-002` names `ainfra doctor environment` for `standardOutputSchemaVersions`.
  This field exists only in `ainfra version`, which now lists `"1"` and `"2"`.
- `helpResult` in `machine-output.schema.json` does not list the help topics
  `target`, `target.export`, and `target.verify`. Their JSON help works, but
  does not validate. The topics `mcp` and `mcp.serve` have the same gap since
  `ainfra@v1`.
- Journey 3 asks for a run without a playbook. `ainfra@v1` requires inventory
  mode `none` for such a template, so its export is not applicable. This is
  tested instead.

The independent security review found three more open points:

- `THO-033` permits a template source such as `local:../template`, which is a
  local path. `THO-036` permits only the paths of the inputs.
- `THO-026` does not say whether a changed `ainfra.lock` prevents a later
  export. ainfra refuses changed template bindings, but not other changes.
- `plan.id` and `run.id` of the statement are equal, but verification does not
  require it.

The independent reader of aibox (projectious-work/aibox#623) found four more:

- The patterns for secret-shaped text (`THO-013`) exist only in the source of
  ainfra, so a consumer cannot apply `THO-052` in the same way.
- The text does not say which check refuses a contradictory `uri` in
  `target.json`. ainfra reports `AINFRA-E7010`.
- The text does not say whether a stage may occur twice. ainfra refuses it.
- The pattern of `inputs[].path` uses a look-ahead, which validators based on
  RE2, such as those of Go, cannot compile.

## 2026-12-25 Limits

- aibox does not read a handover yet.
- The tests use a recording stand-in for Ansible Runner and a simulated OpenBao.
- An interrupted export was not tested by killing the process. The directory
  appears through one rename; a crash can leave a private directory with the
  name `.ainfra-handover-*`.

## 2026-12-25 State of the aibox journeys

`main` of aibox (`8d50c387`) has the command `aibox target verify`. This
corrects the limit above that aibox does not read a handover. The aibox side
reported these results; they were not repeated here.

| Journey of `ainfra@v2` for Phase 13 | State |
|---|---|
| aibox verifies a handover | Met: all 16 cases of `target-handover@v1` pass, and the handover stays unchanged |
| aibox emits its own environment result | Open: it returns only the result of the check |
| aibox works without an ainfra result | Local use is met, with a simulated engine. A remote target is not possible, because aibox accepts only `unix://` endpoints |

The phase therefore stays in progress. Whether a local engine is enough for the
last journey is a decision of the owner. No handover of real servers was read.
