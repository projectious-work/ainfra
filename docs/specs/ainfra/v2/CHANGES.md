# Changes from ainfra@v1

The first beta no longer needs a paid run at the real provider. A simulated
provider API and local containers replace it. The paid run moves to the first
stable release, so that regular testing costs nothing.

- **Added:** `AINFRA-MCP-024`
- **Changed:** none; `AINFRA-MCP-015` keeps its text
- **Retired:** none

| File | Difference |
|---|---|
| `SPEC.toml` | Version, status, and `supersedes` |
| `CHANGES.md` | New |
| `15-mcp-server-mode.md` | `AINFRA-MCP-024`; completion of Phase 10 refers to it |
| `journeys.md` | Journey 20: what is repeated before beta and before stable |
| `requirements.md` | Number of `AINFRA-MCP` requirements |
