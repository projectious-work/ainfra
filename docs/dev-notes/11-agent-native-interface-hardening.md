# Phase 11: Agent-native interface hardening

Status: in progress. Baseline: `ainfra@v1`.

| Requirement | Evidence |
|---|---|
| `AINFRA-MCP-016`, `AINFRA-SEC-054` | `docs/content/docs/mcp.md` leads with MCP and covers the named threats |
| `AINFRA-MCP-017`, `AINFRA-AGENT-012`, `AINFRA-AGENT-033`, `AINFRA-SEC-051` | `internal/run/operation.go`; the black-box journey reconnects after apply, reads the outcome, and is refused a repetition with the old and with a new approval |
| `AINFRA-MCP-018`, `AINFRA-AGENT-020` | `internal/mcpserver/policy.go`; `TestClassificationIsConsistent` |
| `AINFRA-MCP-019`, `AINFRA-SEC-050` | `TestRegistryMatchesReviewedDefinitions`, `TestDeploymentTextCannotChangeTheRegistry` |
| `AINFRA-MCP-020`, `AINFRA-AGENT-011`, `AINFRA-AGENT-021`, `AINFRA-SEC-052` | `guidance` in every result; `TestGuidanceFollowsTypedState` |
| `AINFRA-MCP-021`, `AINFRA-AGENT-023` | `ainfra.plan.explain` names its source plan and limits, and fails when the saved plan no longer matches its record |
| `AINFRA-AGENT-030`, `AINFRA-SEC-053` | Phase 7 approval tests; no change |
| `AINFRA-AGENT-031`, `AINFRA-AGENT-032` | Approvals, caller, issuer, and `correlationId` in `ainfra.operation.inspect` |
| `AINFRA-MCP-022`, `AINFRA-MCP-023` | No dependency on a model or conversation; stdio remains the only transport |

## 2026-12-24 Decisions

- The run ID, or the plan ID of a change without a run, is the operation
  identity. A separate idempotency key would add a second identity for the
  same guard.
- A registry snapshot makes every change of a published definition visible in
  review.
- `ainfra.plan.explain` returns counts, not resource addresses. Addresses can
  contain values from `for_each` keys.
- `ainfra.operation.inspect` and `ainfra.plan.explain` have no CLI command. The
  CLI already offers `status`, `logs`, `doctor run`, and the plan summary, and
  the frozen CLI contract lists no other command.

## 2026-12-24 Limits

- The credential-provider resource follows in Phase 12, together with the
  providers it describes.
- Names of the new tools, fields, and metadata keys need the owner's
  confirmation before the first beta.
