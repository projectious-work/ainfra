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
| Schema package | `spec/schemas/`, `spec/examples/` |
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
| `GIT-001`, `MIG-001` | The repository still uses the version lines `v0.x-*` and `v1.x-*`. Until the owner approves the migration, `CONTRIBUTING.md` describes the flow in use. |
| `MIG-002` | Specifications are under `spec/`, not `docs/specs/`. |
| `MIG-005` | `spec/doc/v1/roadmap.yaml` uses the former status `shipped`. |
| `MIG-007` | Development notes are in `dev-notes/`, not `docs/dev-notes/`. |

The moves under `MIG-002` and `MIG-007` touch files changed by open pull
requests #108 to #113, so they follow once those are merged or closed.
