# Phase 19: Authoring and editor integration

Status: proposal. Baseline: `ainfra@v1`, draft `editor-integration@v1`. The
draft needs the approval of the owner before it is frozen. The roadmap item
stays `idea` until then (`RMP-017`).

| Requirement | Evidence |
|---|---|
| `EDT-001`, `EDT-002` | `scripts/validate-specs`, `scripts/validate-cli-contracts` |
| `EDT-003` | No new file format; `docs/content/docs/editor.md` |
| `EDT-010` to `EDT-014` | `TestDoctorNamesThePositionOfEveryCase` |
| `EDT-015` | `TestDoctorNamesTheFileOfATemplateFinding` |
| `EDT-020` to `EDT-023` | `TestSchemaExport` |
| `EDT-024` | `TestAuthoringSchemasDescribeEveryField` |
| `EDT-030` to `EDT-032` | `TestShellCompletion` with Bash, Zsh, and Fish; a missing shell is skipped |
| `EDT-040` to `EDT-048` | `TestEditorServer*` |
| `EDT-049` | `internal/mcpserver/testdata/registry.json` has no such tool |
| `EDT-050` | Manual run on 2026-12-25, see below |

## 2026-12-25 Decisions

- The editor server runs the doctor command in its own process and reads its
  JSON result. Both can therefore never differ.
- Positions come from the nodes of the YAML parser. The parser names the start
  of an unfinished block for a syntax error, so ainfra looks for the longest
  valid beginning of the file instead. Rules and codes are unchanged.
- `ainfra help` did not list `--config` and `--project`, although the commands
  accept them. Completion needs them, so help now lists them.
- A refused `ainfra doctor all` reported the scope `all`, which the published
  schema does not know. It now reports `deployment`.
- `helpResult` now lists the topics `target` and `mcp`, whose absence phase 13
  recorded as a deviation.

## 2026-12-25 Independent review

A reviewer without the reasoning of the author checked the draft and the code
and reported 11 findings. All were corrected, in the specification, the code,
or both. The most important ones:

- A refused file hid other causes, such as a credential that was not revoked
  (`TestPositionsKeepTheOtherCauses`).
- A repeated field hid later mistakes, and syntax errors named a wrong line
  (`TestDecodeFindsEveryFieldProblem`, new cases in the specification).
- Findings of a removed workspace folder stayed in the editor
  (`TestEditorServerStaysInsideTheWorkspace`).
- Many mistakes in one file made the server slow
  (`TestDecodeLimitsTheWork`).

The corrections had no second review yet.

## 2026-12-25 Manual check of the editors

| Tool | Result |
|---|---|
| Neovim 0.11.5 | Shows the finding at its position and removes it after saving |
| Helix 25.07.1 | Shows one finding for the same file |
| `yaml-language-server` from npm, which the YAML extension of VS Code uses | Suggests fields with descriptions, explains `inventory`, and marks an unknown field, with the relative paths of the documentation |
| Zsh with `compinit` | Completes commands, values, and options |

VS Code itself was not started, and the completion was not tried on macOS.
