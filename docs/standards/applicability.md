# Company standards: applicability record

ainfra uses the [company standards](../../.standards/README.md). The installed
version is recorded in `.standards/lock.json`, the settings in
[`standards.toml`](../../standards.toml). This page records what the settings
file cannot express (`PRF-003`). Review it when the product boundary or the
distribution model changes.

Check the installation with `python3 .standards/standards.py check`.
`scripts/validate-all` runs it together with the specification and licence
checks.

## Profiles and components

| Profile | Components |
|---|---|
| CLI application | `ainfra` executable (`cmd/ainfra`, `internal/`) |
| Infrastructure or template product | `templates/` (OpenTofu, Ansible) |
| MCP server | `internal/mcpserver`, `internal/app/mcp*.go` |
| Schema package | `docs/specs/*/v*/schemas/`, embedded from `internal/contracts/schemas/` |
| Documentation | Hugo site in `docs/` |
| AI agent | `AGENTS.md`, `.claude/agents/` |

The host-gated release overlay applies: container validation, signing, and
publication run on the host (see [CONTRIBUTING.md](../../CONTRIBUTING.md)).

## Licences

`scripts/validate-licences` checks every Go, Python, and npm dependency against
[`licences.toml`](licences.toml), which records the reviews and approvals. The
release archives contain the licence texts of everything linked into the binary
as `THIRD_PARTY_NOTICES`.

These programs are outside the licence rules, because users and templates obtain
them from their producers and ainfra does not distribute them (`SSC-030`):
OpenTofu and its providers, Ansible, Git, K3s, and Cloudflare Tunnel.

## Agents that read untrusted content

- **Approvals (`ANI-072`):** met. ainfra contains no model. A mutation needs a
  signed approval or, on the command line, the operator.
- **Credentials (`SDC-024`):** remaining risk. An MCP client starts
  `ainfra mcp serve` as its own child process, so an agent on the same account
  can read the provider credentials in that environment. The
  [MCP guide](../content/docs/mcp.md#threats-to-consider) tells operators to
  separate the two or to use short-lived, limited credentials.
  `deployment-credentials@v1` adds other sources than the environment.
- **Agents that develop ainfra (`SDC-024`, `SDC-025`):** they work against the
  simulated Hetzner API and need no provider token. Signing and publication
  stay with the owner on the host. The Claude Code cloud environment limits
  the network to named hosts. The local devcontainer does not limit it; that
  risk remains.

## Open points

Installing the standards does not make the repository conform to them. The
points below are known gaps, not approved exceptions (`PRF-005`,
`PRF-006`). The code has not been audited against the standards.

| Rule | Gap |
|---|---|
| `GIT-001` | Development still runs on `v1.x-dev`, and `main` still holds v0. The other version branches are not deleted yet. `v1.x-release` stays until the published documentation, which installs from it, is deployed again. |
| `SSC-025` | Automated security updates are switched off in the GitHub settings. Only the owner can switch them on. |
| `SPL-003` | One `architecture` specification, `ainfra@v1`, covers the whole product. New features get their own `feature` specification or a new version. |
