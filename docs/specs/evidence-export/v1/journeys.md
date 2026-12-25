# Acceptance journeys

Every journey uses the compiled binary and recording engines. The cases in
`[[case]]` of [interfaces.toml](interfaces.toml) run with the clock set to
2026-12-25T12:00:00Z.

| # | Journey | Requirements |
|---|---|---|
| 1 | A deployment has a planned, a failed, an interrupted, a successful, and a destroy run. One export describes all five with their outcomes, stages, tools, and exit codes. No engine starts, and the run storage and the deployment stay unchanged byte for byte. | `EVX-010`, `013`, `020` to `025` |
| 2 | The same runs are exported after the lock was removed and the template and an input changed. | `EVX-012` |
| 3 | `--run` exports exactly the named runs. A repeated ID, an unknown ID, `latest`, and a run of another deployment are refused. | `EVX-010`, `011`, `015` |
| 4 | The run storage also has a run of another deployment, one without a plan record, one with damaged events, and one with a symbolic link. The export lists the last three with their reasons and does not mention the first. Each of them is refused with `--run`. A deployment without runs is refused. | `EVX-015`, `016` |
| 5 | A saved plan that was changed gives `unchanged: false`. A run without evidence of its tools has stages without tools. | `EVX-023`, `025` |
| 6 | The digest of every run equals that of `sha256sum` over the files of the run. | `EVX-020`, `021` |
| 7 | Runs that were approved over MCP show ID, operation, caller, issuer, and times of the approval, but not the correlation ID. A run from the command line has none. | `EVX-026`, `033` |
| 8 | Refused: an existing destination, one without a parent, one inside the deployment, and one inside the run storage. | `EVX-014` |
| 9 | The export contains no address, host name, resource name, engine output, input content, credential binding, or local path. User information in a Git source and secret-shaped text are replaced. | `EVX-030` to `033` |
| 10 | With a signing profile, an independent program verifies the signature. An RSA key and a missing value fail and create nothing. The key appears nowhere. `targetHandover` alone does not sign an export. | `EVX-040`, `042`, `043` |
| 11 | A signing profile in the project file is not used: doctor environment lists it as rejected, and export is refused. | `EVX-041` |
| 12 | Every `[[case]]` gives its result, without a deployment and without network. An independent program in another language gives the same decision. | `EVX-003`, `050` to `055`, `071` |
| 13 | Refused by verification: a policy with capabilities, a policy inside the export, an additional file, a link instead of a file, a duplicate member, and a target handover. | `EVX-051` to `055` |
| 14 | Through MCP, an agent without any capability receives the statement of one run. A destination argument is refused, nothing is written, and no signature is created. | `EVX-060`, `061` |
| 15 | Text output and documentation contain the required statements. | `EVX-011`, `021`, `024`, `056`, `070` |
