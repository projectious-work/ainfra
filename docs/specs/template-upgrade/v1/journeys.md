# Acceptance journeys

Every journey uses the compiled binary and a template with two versions, A
(locked) and B. The recording engines show that no child process started.

| # | Journey | Requirements |
|---|---|---|
| 1 | B declares a new slot. The preview reports `credential.unbound`, `ready: false`, and exit 0, and changes no file of the deployment. The update writes the lock and reports the same finding. The next plan refuses with `AINFRA-E6001`. | `TUP-002`, `010` to `012`, `020` |
| 2 | The same with `--bind` and an existing profile. The preview shows the patch and writes nothing. The update changes `ainfra.yaml` exactly like the patch, `ready` is `true`, and the next plan is accepted. Repeating the update changes nothing. | `TUP-030` to `032`, `034`, `035` |
| 3 | Every `[[binding_case]]` gives its file or its refusal. | `TUP-032`, `033` |
| 4 | A write that fails because of a file size limit restores `ainfra.yaml`. A slot that B does not declare, a slot with another binding, a malformed value, and a doubled slot are refused, and nothing changes. | `TUP-030`, `031`, `035` |
| 5 | The two files in `fixtures/variables/` give exactly the findings in `[[variable_case]]`. | `TUP-022` to `025` |
| 6 | Free text in a version range, an inventory output, and a field name of the template does not reach the terminal as control characters, or a finding at all. Each other finding of the catalog appears for a template that satisfies its condition, and does not appear for an unchanged template. | `TUP-015`, `020`, `021`, `025` to `027` |
| 7 | The cache was deleted or changed. The preview reports `candidate-only` and only the permitted findings. | `TUP-014` |
| 8 | A deployment without lock refuses the preview. | `TUP-013` |
| 9 | `ainfra template migrate` reports the unused parts of the contract and changes nothing, also with `--write`. Target `v2`, a link, an invalid template, another contract, and a cached template are refused. | `TUP-040` to `043` |
| 10 | Through MCP, the plan of an update contains the same findings as the command line and no path. After a binding was entered on the command line, the next plan of the same session no longer reports it. An argument for a binding is refused. | `TUP-036`, `050`, `051` |
| 11 | The Hetzner template is updated from its state before credential slots to version 1.1.0: a binding is required, the result format changes from 1 to 2, and with `--bind` the update is ready. | `TUP-060` |
| 12 | The documentation contains the required statements. | `TUP-060`, `061` |
