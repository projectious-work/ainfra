# Acceptance journeys

Every journey uses the compiled binary and the simulated provider API.

| # | Journey | Requirements |
|---|---|---|
| 1 | The configuration examples of earlier versions stay valid. Without a check, plan, apply, and destroy work as before, the run has no `policy.jsonl`, and doctor environment shows no value `policyChecks`. | `POL-001`, `003`, `014` |
| 2 | A check at all gates allows. Plan, deploy, a destroy plan, and destroy succeed. The program received a valid document at each gate, with the resource types and counts of the Hetzner template, and each run has the evidence lines. | `POL-010`, `020`, `021`, `030` to `032`, `060`, `061` |
| 3 | A check denies at `plan` with two violations. Both appear as `AINFRA-E8211`, the exit code is 4, and no run exists. The same holds for a destroy plan. | `POL-020`, `050` |
| 4 | A check denies at `apply`. The API received no change, no credential was obtained, and the run was not started. After the policy changed, the same plan is applied. The same holds for `destroy`. The deny line is in the evidence. | `POL-021` to `023`, `060` |
| 5 | Through MCP, a denied deployment does not consume the approval; the same approval works after the policy changed. The text of the program appears only in diagnostics, and no tool has an argument for checks. | `POL-017`, `021`, `022`, `025`, `052` |
| 6 | Not allowed with `AINFRA-E8212`: exit code 1, no output, every file in `fixtures/invalid/decision-*`, a duplicate member, a second document, more than 1 MiB, a timeout, a child process that keeps the output open, an interruption, and evidence that cannot be written. | `POL-024`, `042` to `044`, `060` |
| 7 | Two checks run in the order of their names. One denies and one fails; both are reported with exit code 4. | `POL-024`, `025`, `051` |
| 8 | A check in the project file is refused, and doctor environment lists it as rejected. Refused with `AINFRA-E8214`: a program, a policy file, or a configuration file in the deployment, writable by others, or missing, a link that passes through the deployment, and an argument with the path of the deployment. No check runs. | `POL-011`, `015`, `016` |
| 9 | Checks of the user file and the selected file apply together. A changed definition is refused, an equal one is one check, and a 17th check is refused. Doctor environment shows the checks. | `POL-005`, `012`, `014` |
| 10 | Every file in `fixtures/invalid/config-*` is refused with `AINFRA-E8213`. | `POL-013` |
| 11 | Secret-shaped values in variables, outputs, and resources appear nowhere in the document. The program sees only the allowed variables and an empty directory. A credential in a message or in standard error is redacted in diagnostics and evidence. `fixtures/invalid/input-*` violates the schema. | `POL-033`, `040`, `041`, `053` |
| 12 | Open Policy Agent decides with each example policy and the documented command, also about a destroy plan. The documentation has the required statements. | `POL-004`, `070`, `071` |
| 13 | The MCP resources contain the schemas. | `POL-002` |
