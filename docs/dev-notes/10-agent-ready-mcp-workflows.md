# Phase 10: Agent-ready MCP workflows

Status: in progress. Baseline: `ainfra@v1`.

| Requirement | Evidence |
|---|---|
| `AINFRA-MCP-011` | `internal/authoring` opens one startup root; black-box tests refuse conflicting startup policy |
| `AINFRA-MCP-012` | Layout, link, protected-file, and precondition tests in `internal/authoring`; signed-approval journey in `test/blackbox/authoring_test.go` |
| `AINFRA-MCP-013` | Black-box tests for failed, skipped, OpenTofu, provider-lock, and Ansible checks |
| `AINFRA-MCP-014` | `internal/guide` tests; the journey starts from the guide |
| `AINFRA-MCP-015` | Provider-free journey passes with the compiled server, a real MCP client, and OpenTofu. The certified Hetzner template passes the same journey against the simulated API (`TestHetznerLifecycleThroughMCP`, `scripts/test-infra`). **Open:** a cost-approved lifecycle of the certified provider template |

## 2026-12-24 Decisions

- One approval covers one complete change set, so an agent does not need an
  approval per file.
- The specification does not name the authoring tools, their result fields, or
  the `authoring-write` operation. The names chosen here need the owner's
  confirmation before the first beta.
- Authoring cannot delete files. The specification asks only for creation and
  revision.
- `ainfra.config.yaml` is protected because it selects executables for later
  sessions.
