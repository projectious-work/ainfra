# Company standards: applicability record

ainfra uses the [company standards](../../.standards/README.md). The installed
version is recorded in `.standards/lock.json`, the settings in
[`standards.toml`](../../standards.toml). This page records what the settings
file cannot express (`PRF-003`). Review it when the product boundary or the
distribution model changes.

Check the installation with `python3 .standards/standards.py check`.

## Profiles and components

| Profile | Components |
|---|---|
| CLI application | `ainfra` executable (`cmd/ainfra`, `internal/`) |
| Infrastructure or template product | `templates/` (OpenTofu, Ansible) |
| MCP server | `internal/mcpserver`, `internal/app/mcp*.go` |
| Schema package | `docs/specs/ainfra/v1/schemas/`, embedded from `internal/contracts/schemas/` |
| Documentation | Hugo site in `docs/` |
| AI agent | `AGENTS.md`, `.claude/agents/` |

The host-gated release overlay applies: container validation, signing, and
publication run on the host (see [CONTRIBUTING.md](../../CONTRIBUTING.md)).

## Open points

Installing the standards does not make the repository conform to them. The
points below are known gaps, not approved exceptions (`PRF-005`,
`PRF-006`). The code has not been audited against the standards.

| Rule | Gap |
|---|---|
| `GIT-001` | `v1.x-release` stays until the published documentation, which installs from it, is deployed again. |
| `SPL-003` | One `architecture` specification, `ainfra@v1`, covers the whole product. New features get their own `feature` specification or a new version. |
| `RMP-017`, `SPL-037` | `ainfra@v1` is a draft although roadmap items that depend on it are done. Freezing it needs the owner's approval. |
