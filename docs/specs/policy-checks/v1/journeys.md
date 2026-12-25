# Acceptance journeys

Every journey uses the compiled binary and the simulated provider API.

| # | Journey | Requirements |
|---|---|---|
| 1 | Without a check, plan, apply, and destroy work as before, and the run has no `policy.jsonl`. | `POL-001`, `003` |
| 2 | A check at all gates allows. Plan, deploy, a destroy plan, and destroy succeed. The program received a valid document at each gate, with the resource types and counts of the Hetzner template, and each run has the evidence lines. | `POL-010`, `020`, `021`, `030` to `032`, `060`, `061` |
| 3 | A check denies at `plan` with two violations. Both appear as `AINFRA-E8211`, the exit code is 4, and no run exists. The same holds for a destroy plan. | `POL-020`, `050` |
| 4 | A check denies at `apply`. The API received no change, no credential was obtained, and the run was not started. After the policy changed, the same plan is applied. The same holds for `destroy`. | `POL-021` to `023` |
| 5 | Through MCP, a denied deployment does not consume the approval; the same approval works after the policy changed. | `POL-021`, `022`, `052` |
| 6 | Not allowed with `AINFRA-E8212`: exit code 1, no output, `allow` with a violation, `deny` without one, an unknown field, a duplicate member, a second document, more than 1 MiB, and a timeout. | `POL-042` to `044` |
| 7 | Two checks run in the order of their names. One denies and one fails; both are reported with exit code 4. | `POL-024`, `025`, `051` |
| 8 | A check in the project file is refused, and doctor environment lists it as rejected. Refused with `AINFRA-E8214`: a program, a policy file, or a configuration file in the deployment, writable by others, or missing. | `POL-011`, `015` |
| 9 | Checks of the user file and the selected file apply together. A changed definition is refused, an equal one is one check. Doctor environment shows the checks. | `POL-012`, `014` |
| 10 | Every file in `fixtures/invalid/config-*` is refused with `AINFRA-E8213`. | `POL-013` |
| 11 | Secret-shaped values in variables, outputs, and resources appear nowhere in the document. The program sees only the allowed variables and an empty directory. | `POL-033`, `040`, `041` |
| 12 | Open Policy Agent decides with each example policy and the documented command. | `POL-004`, `070`, `071` |
| 13 | The MCP resources contain the schemas. | `POL-002` |
