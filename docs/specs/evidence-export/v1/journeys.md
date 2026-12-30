# Acceptance journeys

Every journey uses the compiled binary and recording engines. The cases in
`[[case]]` of [interfaces.toml](interfaces.toml) run with the clock set to
2026-12-25T12:00:00Z. Requirements with "conformance" are checked by the
repository checks of schemas, catalog, and embedded files.

| # | Journey | Requirements |
|---|---|---|
| 1 | A deployment has a planned, a failed, an interrupted, a successful, and a destroy run. One export describes all five with their outcomes, stages, tools, and exit codes. No engine starts, and the run storage and the deployment stay unchanged byte for byte. | `EVX-010`, `013`, `020` to `025` |
| 2 | The same runs are exported after the lock was removed and the template and an input changed. | `EVX-012` |
| 3 | `--run` exports exactly the named runs. A repeated ID, an unknown ID, `latest`, and a run of another deployment are refused. | `EVX-010`, `011`, `015` |
| 4 | The run storage also has a run of another deployment, one without a plan record, one without a run record, one with damaged events, and one with a symbolic link. A run directory that cannot be opened is listed as `invalid-record`. The export lists all but the first with their reasons. The first is not mentioned, also when its record has an unknown member. Each of them is refused with `--run`. A deployment without runs, or with unreadable runs only, is refused; the message names the unreadable ones. | `EVX-011`, `015`, `016` |
| 5 | A saved plan that was changed or removed gives `unchanged: false`. A run without evidence of its tools has stages without tools. | `EVX-023`, `025` |
| 6 | The digest of every run equals that of `sha256sum` over the files of the run. | `EVX-020`, `021` |
| 7 | Runs that were approved over MCP show ID, operation, caller, issuer, and times of the approval, but not the correlation ID. A run from the command line has none. An approval with another plan ID, digest, version, or intent makes the run `invalid-record`. | `EVX-018`, `026`, `033` |
| 8 | Refused: an existing destination, one without a parent, one inside the deployment, and one inside the run storage. The new directory has mode 0700 and its files 0600. A refused export leaves nothing behind. | `EVX-014`, `017` |
| 9 | The export contains no address, host name, resource name, engine output, input content, credential binding, or local path. User information, query, and fragment of a Git source are missing. For every pattern in `[redaction]`, a text with a match is replaced completely. | `EVX-030` to `033` |
| 10 | With a signing profile, an independent program verifies the signature. An RSA key, a dynamic secret, and a missing value fail with their codes and create nothing. The key appears nowhere. `targetHandover` alone does not sign an export. | `EVX-040`, `042`, `043` |
| 11 | A signing profile in the project file is not used: doctor environment lists it as rejected, and export is refused. | `EVX-041` |
| 12 | Every `[[case]]` gives its result, without a deployment and without network. An independent program in another language gives the same decision. | `EVX-003`, `050` to `055`, `071` |
| 13 | Refused by verification: a policy with capabilities, a policy inside the export, an additional file, a link instead of a file, a duplicate member, and a target handover. | `EVX-051` to `055` |
| 14 | Through MCP, an agent without any capability receives the statement of one run. A destination argument is refused, nothing is written, and no signature is created. | `EVX-060`, `061` |
| 15 | While an operation holds the lock, export and the MCP tool fail at once with `AINFRA-E7105`. Two exports can run together. | `EVX-013`, `017`, `060` |
| 16 | The runs of `fixtures/run-storage` give `expected.json`. They include a stage that failed before it began, an interrupted stage with two events, a repeated stage, unsupported records, and texts to redact. | `EVX-016`, `018`, `019`, `022` to `026`, `032`, `071` |
| 17 | An invalid `ainfra.yaml` gives `AINFRA-E7104`. Evidence above the limit gives `AINFRA-E7106` before the key is obtained. An interruption, and a run storage that cannot be read, give `AINFRA-E7107`, also with `--run`. | `EVX-017` |
| 18 | Schemas are embedded and served, and older documents stay valid. A statement with an unknown predicate type is refused. | `EVX-001`, `002`, `004`; conformance |
| 19 | Text output and documentation contain the required statements. | `EVX-011`, `021`, `024`, `056`, `070` |
