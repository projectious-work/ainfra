# Requirements

The words **MUST**, **MUST NOT**, and **MAY** are normative requirement levels.
File formats are defined by the schemas in [schemas/](schemas/). Commands,
codes, files, and cases are defined by [interfaces.toml](interfaces.toml).

Terms: A *contract file* is an `ainfra.yaml` or `ainfra-template.yaml`. The
*position* of a finding is its file, line, and column. The fields
`spec.credentials` and `spec.credentialBindings` and the credential codes come
from `deployment-credentials@v2`. The schemas here contain them completely, and
also the results of `target-handover@v1`, `policy-checks@v1`,
`template-catalog@v1`, and `template-upgrade@v1`.

## Contract

- **EDT-001:** The schemas of this version replace the schemas of the same name
  in earlier specifications. They only add descriptions, positions, commands,
  and help topics. A document that was valid before stays valid.
- **EDT-002:** The binary MUST embed these schemas and serve them at
  `ainfra://schemas/v1/NAME`.
- **EDT-003:** Nothing in this version adds a file format or a setting for
  templates or deployments. ainfra MUST NOT write editor settings.

## Positions

- **EDT-010:** A diagnostic MAY have `line` and `column`. Both count from 1, and
  `column` counts Unicode characters. A line ends with LF, CRLF, or CR. `path`
  is then the absolute path of the file. Positions are exact for UTF-8 files.
- **EDT-011:** When a doctor command refuses a contract file because of its
  content, every diagnostic for it MUST have `path` and `line`. `column` MUST be
  present unless the YAML syntax is wrong.
- **EDT-012:** The position MUST be:

  | Problem | Position |
  |---|---|
  | Wrong value, or a value of a wrong kind | The value |
  | Unknown or repeated field | The name of the field; for a repeated one, from its second use on |
  | Missing field | The name of the nearest parent that exists, or line 1, column 1 |
  | Wrong YAML syntax | The line after the longest beginning of the file that is valid YAML. ainfra MAY use the line of its YAML parser when a construct stays open over so many lines that the search exceeds 4 MiB of text. |

- **EDT-013:** All unknown fields, repeated fields, and values of a wrong kind,
  such as a list instead of a mapping, MUST be reported at once, one diagnostic
  for each, in the order of the file, up to 100. Those inside `spec.credentials`
  are reported in the same way once the rest of the file has none.
- **EDT-014:** Codes and exit codes of doctor do not change; the cases name
  them. When an operation also fails for a reason without a position, its diagnostics
  MUST follow. Text output MUST show each line number as `PATH:LINE:COLUMN`,
  without a missing column. A message about an unknown or repeated field MAY
  name it, except in `spec.credentials`, and MUST NOT quote its value.
- **EDT-015:** A doctor finding about the content of one existing file MUST name
  this file in `path`, not its directory.

## Schema bundle

- **EDT-020:** `ainfra schema export --to DIRECTORY` MUST create the directory
  with exactly the embedded schemas and `catalog.json`. The content MUST depend
  only on the ainfra version.
- **EDT-021:** `catalog.json` MUST have the bytes of
  [examples/catalog.json](examples/catalog.json). It names the files that
  belong to a schema; each `url` is relative to the catalog.
- **EDT-022:** The directory MUST appear complete or not at all. An existing
  destination, or a parent that does not exist, MUST be refused with
  `AINFRA-E8101`.
- **EDT-023:** The export MUST work without a deployment and without network.
  The result lists every file with its SHA-256 digest, sorted by name.
- **EDT-024:** In the schemas of `ainfra.yaml` and `ainfra-template.yaml`, every
  field MUST have a description.

## Shell completion

- **EDT-030:** `ainfra completion SHELL` MUST print a completion script for
  `bash`, `zsh`, or `fish`. Another name MUST be refused as an invalid
  invocation. In JSON format, `script` has the same text.
- **EDT-031:** The script MUST offer the commands, subcommands, and options that
  `ainfra help` lists, the fixed values of `[[values]]`, and file names where a
  path is expected, for `--option VALUE` and `--option=VALUE`. `ainfra help`
  MUST list `--config` and `--project` for every command that accepts them.
- **EDT-032:** Completing MUST NOT start ainfra or another program that reads a
  deployment, a configuration, or the run storage.

## Editor server

- **EDT-040:** `ainfra editor serve --stdio` MUST speak LSP 3.17 over standard
  input and output with the messages in `[lsp]`. `--stdio` is required, and
  output options are refused. Another request MUST get the error `-32601`, and
  another notification MUST be ignored. As LSP defines, a request before
  `initialize` gets `-32002`, and one after `shutdown` or a second `initialize`
  gets `-32600`. A message that is not valid JSON gets `-32700`, and the server
  continues.
- **EDT-041:** When a file is opened or saved, the server MUST check the
  contract directory it belongs to: the nearest directory, from the directory
  of the file up to its workspace folder, that contains a contract file. A file
  outside every workspace folder, or without such a directory, MUST NOT be
  checked. When the editor never named a workspace folder, only the directory
  of the file counts. When a folder is removed, the server MUST remove the
  findings of its directories.
- **EDT-042:** A directory with `ainfra-template.yaml` is checked like
  `ainfra doctor template DIRECTORY`, otherwise like
  `ainfra doctor deployment DIRECTORY`. The server MUST publish exactly the
  findings with the status `fail` or `warning`, and the diagnostics of a
  refused file, of the JSON result of that command.
- **EDT-043:** An LSP diagnostic has the source `ainfra`, the code, the message,
  and the next action on a line of its own. `error` and `warning` keep their
  severity. Its range starts at the position and ends at the end of the line.
  Without a line, it is the start of the file.
- **EDT-044:** A finding whose `path` is missing, is not a regular file, or lies
  outside the contract directory MUST be published for its contract file.
- **EDT-045:** Findings that no longer apply MUST be removed with the next check
  of the same directory. When a file is saved, every directory whose last check
  had a finding for this file, and which a workspace folder still contains, MUST
  be checked again too.
- **EDT-046:** The server MUST check the saved files, never the text that the
  editor sends. It MUST NOT change a file, reconcile, start OpenTofu or
  Ansible, obtain a credential, or use the network. As in the doctor command, a
  deployment that is bound to a SOPS profile makes ainfra ask the `sops`
  executable of the operator for its version.
- **EDT-047:** `AINFRA_PROJECT` MUST be ignored. `--config` selects the
  configuration as for other commands.
- **EDT-048:** A message over 16 MiB, or one that is not valid LSP framing, MUST
  end the server with `AINFRA-E8102`. After `shutdown` and `exit` the exit code
  is 0. After `exit` alone, and when the input ends, it is 1. Standard output
  MUST contain only LSP messages.
- **EDT-049:** The server is not offered through MCP. Agents use the doctor
  tools of `ainfra@v2`, whose results have the same positions.

## Documentation

- **EDT-050:** The documentation MUST show, with tested settings, how to use the
  schemas in VS Code and Neovim, the editor server in Neovim and Helix, and the
  completion in each shell. It MUST say that VS Code cannot start the editor
  server without an extension.

## Not supported in this version

An extension for an editor, a marketplace, or a schema registry; checks of
unsaved text by ainfra; completion of run IDs; PowerShell. Documentation MUST
NOT claim support for anything in this section.

## Security and data

### Data

| Data | Class | Handling and retention |
|---|---|---|
| Schema bundle | public | Content of the binary. The operator deletes it. |
| Contract files and other files of a template | internal | Read during a check. Only findings leave the process. A message can contain a name, a path, or another value that a rule refused, but no text of a credential slot except its name. |
| Text from the editor | internal | Received because LSP sends it, never used, stored, or logged. |

This version needs no secret, credential, or key and stores no other data.

### Trust boundaries and access

| Boundary | Authentication and authorization |
|---|---|
| Editor to ainfra | The editor starts the server as its own user over standard input and output. There is no network port. |
| Workspace to ainfra | None. Its files are untrusted input and are only read. A project file cannot select an executable, also not `sops`, as `ainfra@v2` defines. |

Cryptography: SHA-256 for digests, allowed by the company table. Not
applicable, because ainfra is a local program of one user without network
access here: tenant boundaries, TLS (`SDC-017`), and a key store (`SDC-021`).

### Threats

| STRIDE | Threat | Control |
|---|---|---|
| Spoofing | Another program poses as the editor | It already runs as the same user; the server gives it nothing more |
| Tampering | A project makes ainfra write or run something | `EDT-046` |
| Repudiation | Not applicable: the server changes nothing | `EDT-046` |
| Information disclosure | A finding shows files outside the workspace | `EDT-041`; the containment rules of `ainfra@v2` |
| Denial of service | A huge message | `EDT-048` |
| Denial of service | A contract file with many mistakes or nested references | At most 100 field diagnostics (`EDT-013`), a limited search (`EDT-012`), and each merged mapping is checked once |
| Elevation of privilege | Completion of a word runs a command | `EDT-032`; the script is fixed text of the binary |
