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

## Security tests

The [security test plan](security-test-plan.md) names the check for each
vulnerability class.

## Open points

On 2026-12-25 the code, scripts, template, and documentation were audited
against the installed standards. The points below are known gaps, not approved
exceptions (`PRF-005`, `PRF-006`). Points marked **owner** need a decision of
the owner before anyone changes them.

The audit did not cover in depth: the credential and handover code, the colors
of the terminal output, the checks of the host gate, and the wording of the
end-user documentation.

### Repository and process

| Rule | Gap |
|---|---|
| `GIT-001` | Development still runs on `v1.x-dev`, and `main` still holds v0. The other version branches are not deleted yet. `v1.x-release` stays until the published documentation, which installs from it, is deployed again. |
| `GIT-069` | **Owner.** GitHub also allows merge and rebase merges, not only squash merges. |
| `DOC-022` | **Owner.** `CODE_OF_CONDUCT.md` is missing. It needs a private contact address. |
| `SPL-003` | One `architecture` specification, `ainfra@v1`, covers the whole product. New features get their own `feature` specification or a new version. |
| `ARC-048`, `ASD-001`, `CLI-001` | There are no architecture decision records, for example for the architecture style and the command line style. |
| `ABL-013`, `ABL-014` | There is no agent inventory. |
| `SEC-002`, `SEC-037` | Nobody has compared the threat model in `ainfra@v1` with these rules. |

### MCP server

| Rule | Gap |
|---|---|
| `ANI-054` | **Owner.** Tool names contain dots, such as `ainfra.plan.create`. A change breaks clients and needs a new specification version. |
| `ANI-055`, `ANI-056` | Descriptions do not say when not to use a tool. The fields `intent`, `operation`, and `topic` do not list their values in the schema. |
| `ANI-060` | Long operations send no progress notifications. |
| `ANI-052`, `ANI-068` | There is no corpus of injected instructions and no evaluation with an agent. |
| `ANI-064` | The MCP library is the prerelease `v1.7.0-pre.3`. |
| `ANI-070` | The tool reference in the documentation is written by hand. |

### Command line and code

| Rule | Gap |
|---|---|
| `CLI-004` | Help has no examples. The help schema is closed, so this needs a new specification version. |
| `CLI-011` | `ainfra destroy` has no `--dry-run`. `ainfra plan --destroy` is the preview. |
| `ARC-027` | `ainfra status` skips a damaged run record without a warning. The result needs a new field for it. |
| `LNG-GO-007` | Six functions are longer than the limit and carry a `nolint` with its reason. The longest is `newServer` in `internal/mcpserver`. |

### Scripts, template, and tests

| Rule | Gap |
|---|---|
| `LNG-SH-004`, `LNG-SH-015` | Several shell scripts are longer than 100 lines, and seven are not formatted with `shfmt`. The host gate script changes only with the owner's permission. |
| `LNG-PY-004` to `LNG-PY-006` | Python files have no type checker, are not all formatted with `ruff format`, and use a smaller `ruff` rule set than the standard. |
| `LNG-ANS-002`, `LNG-ANS-006`, `LNG-TF-006`, `LNG-TF-008` | The Hetzner template has no role documentation, no Molecule tests, no `tofu test`, and no TFLint. |
| `LNG-DKR-002` | The test images have no OCI labels, and no tool lints the container files. |
