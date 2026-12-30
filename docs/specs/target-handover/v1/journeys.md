# Acceptance journeys

Every journey uses the compiled binary and the simulated provider API. The
cases in `[[case]]` of [interfaces.toml](interfaces.toml) run with the clock set
to 2026-12-24T21:00:00Z.

| # | Journey | Requirements |
|---|---|---|
| 1 | A template with a version 1 result deploys as before. Its export is not applicable and creates no directory, and so is the export of a template with inventory mode `none`. | `THO-001`, `002`, `010`, `024` |
| 2 | The same hosts in version 1 and version 2 give the same inventory. Each file in `fixtures/invalid/result-*` and `fixtures/refused/`, and a target with secret-shaped text, is refused when ainfra collects the result. | `THO-010` to `016` |
| 3 | A deployed run is exported unsigned. All files are valid against their schemas, the digests match, and every value of the statement equals the run evidence, for a template with and one without a playbook. The recording engines show that no child process started. | `THO-020`, `021`, `025`, `027`, `030` to `035` |
| 4 | A second export to another directory and an export through MCP give the same documents. A changed retained document, a changed input, lock, or template refuses the export. | `THO-021`, `026`, `060` |
| 5 | Refused: a run without apply, without output, with a failed configure or configure-check, without stage evidence, with a symbolic link in its evidence, one that requires inspection, and one followed by a later apply or destroy that started. An unknown run and a missing `--run` are refused. | `THO-020`, `022`, `023`, `035` |
| 6 | Refused: an existing destination, one without parent, one inside the deployment, and one inside the run storage. An export that is interrupted leaves no directory with the final name. | `THO-025` |
| 7 | With a signing profile from the environment, SOPS, and OpenBao KV, export is signed and an independent program verifies the signature. An RSA key, a damaged key, and a dynamic secret fail and create nothing. The key appears nowhere in arguments, output, logs, or run evidence. | `THO-040`, `042` to `044` |
| 8 | A signing profile in the project file is not used: doctor environment lists it as rejected, and export is refused. The same holds for a configuration file that others can write. `fixtures/invalid/config-inline-key.yaml` is refused. | `THO-041` |
| 9 | Every `[[case]]` gives its result, without a deployment and without network. An independent program in another language gives the same decision. | `THO-003`, `050` to `055`, `072` |
| 10 | Refused by verification: every `fixtures/invalid/policy-*`, a policy with a doubled key, a too high threshold, or a reversed period, a policy that others can write, a policy inside the handover, an additional file, a link instead of a file, a duplicate JSON member, and a time more than 5 minutes in the future. | `THO-051`, `052`, `054` |
| 11 | Through MCP, an agent deploys, exports, and receives target and digests, also when a signing profile is configured. No signature is created, a destination argument is refused, and without the capability `planning` the tool is not offered. | `THO-060`, `061` |
| 12 | The Hetzner baseline deploys against the simulated API and exports `cluster` with the platforms of AMD64 and of ARM64 server types. | `THO-070` |
| 13 | The exported files contain no plan, state, input content, credential name of a binding, or local path. | `THO-036` |
| 14 | The documentation contains the required statements and the same order for CLI and MCP. | `THO-023`, `055`, `062`, `071` |

## Outside this repository

`ainfra@v1` also asks that aibox verifies a handover, writes its own result,
and stays usable without ainfra. These journeys belong to aibox and use the
cases of this version. Phase 13 stays open on the roadmap until they passed.
