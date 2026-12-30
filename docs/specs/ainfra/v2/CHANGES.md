# Changes from ainfra@v1

The first beta no longer needs a paid run at the real provider. A simulated
provider API and local containers replace it. The paid run moves to the first
stable release, so that regular testing costs nothing. The interface catalog
now also lists what Phases 10 and 11 made observable. MCP tool names use `_`
instead of `.`, because the company standards (`ANI-054`) and some clients
refuse dots, and a later renaming would break clients of the beta.

- **Added:** `AINFRA-MCP-024`, `AINFRA-MCP-025`
- **Changed:** `AINFRA-MCP-014`: tool name only
- **Retired:** none

| File | Difference |
|---|---|
| `SPEC.toml` | Version, status, and `supersedes` |
| `CHANGES.md` | New |
| `15-mcp-server-mode.md` | `AINFRA-MCP-024`, `AINFRA-MCP-025`, name of the guide tool; completion of Phase 10 refers to it |
| `journeys.md` | Journey 20: what is repeated before beta and before stable |
| `requirements.md` | Number of `AINFRA-MCP` requirements |
| `interfaces.toml` | Seven MCP tools, four MCP resources, and five diagnostics that v1 did not list; tool names with `_` |
