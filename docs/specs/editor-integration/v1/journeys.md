# Acceptance journeys

Every journey uses the compiled binary and works without network.

| # | Journey | Requirements |
|---|---|---|
| 1 | Every `[[case]]` of [interfaces.toml](interfaces.toml) gives exactly its positions, code, and exit code, in JSON and in text. The JSON is valid against the schema. | `EDT-001`, `010` to `014` |
| 2 | A template whose `README.md` or `docs/variables.md` lacks a section gets a finding that names this file. | `EDT-015` |
| 3 | The bundle is exported. It has exactly the files of `[bundle]`, the digests match, and a second export is equal. The schemas equal those that MCP serves. | `EDT-002`, `020`, `021`, `023` |
| 4 | An existing destination, also an empty directory, and a missing parent are refused and nothing is created. | `EDT-022` |
| 5 | A YAML language server that uses the bundle suggests the fields of an `ainfra-template.yaml` with their descriptions and marks an unknown field. | `EDT-003`, `021`, `024` |
| 6 | In each shell, completion offers the commands after `ainfra`, the subcommands of `doctor`, the options of `plan`, the values of `--format` in both forms, and file names after `--config`. A program named `ainfra` that records its calls is never started. | `EDT-030` to `032` |
| 7 | An editor opens a template with an error, gets it at the right place, saves the corrected file, and gets an empty list. The findings equal those of the command. | `EDT-040`, `042` to `045` |
| 8 | The editor sends text that differs from the saved file. The findings are those of the saved file. A line with characters outside the Basic Multilingual Plane gets the right UTF-16 position. | `EDT-043`, `046` |
| 9 | A file outside the workspace folder, and a contract file above it, are not checked. `AINFRA_PROJECT` has no effect. After its folder was removed, the findings of a file are removed and it is not checked again. | `EDT-041`, `047` |
| 10 | An unknown request gets `-32601`, and the server continues. A message that is too long and broken framing end it with `AINFRA-E8102`. `shutdown` and `exit` give 0, and `exit` alone gives 1. | `EDT-040`, `048` |
| 11 | A recording OpenTofu and Ansible in the path are not started during a check, and no file of the workspace changes. | `EDT-046` |
| 12 | The settings in the documentation work in the named editors, and the documentation names the limits. | `EDT-050` |
