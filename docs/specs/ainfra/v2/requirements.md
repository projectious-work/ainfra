# Requirements

The normative requirements of ainfra v1. They are stated in the numbered
chapters of this version, each with a stable ID `AINFRA-<FAMILY>-<NNN>`. This
file states the concept and the security and data contract, and maps the
requirement families to their chapters.

The words **MUST**, **MUST NOT**, **SHOULD**, **SHOULD NOT**, and **MAY** are
normative requirement levels.

## Concept

- **Problem:** infrastructure changes made by people and AI agents carry
  privileged credentials, cost, and destructive consequences. Direct use of
  OpenTofu and Ansible leaves review, evidence, and teardown to discipline.
- **Users:** AI agents that operate for infrastructure-capable developers,
  consultants, and platform teams, and those people directly
  ([target users](01-product-boundary.md#target-users)).
- **Scope:** acquire and lock templates, plan, apply the reviewed plan,
  configure hosts, inspect, and destroy
  ([goals](01-product-boundary.md#goals)).
- **Non-goals:** stated in [non-goals](01-product-boundary.md#non-goals).

## Requirement families

| Chapter | Families (number of requirements) |
|---|---|
| [01-product-boundary](01-product-boundary.md) | `AINFRA-PROD` (10), `AINFRA-NONGOAL` (10) |
| [02-concepts-and-layouts](02-concepts-and-layouts.md) | `AINFRA-LAYOUT` (21) |
| [03-contracts-and-sources](03-contracts-and-sources.md) | `AINFRA-CONTRACT` (39), `AINFRA-SOURCE` (6), `AINFRA-LOCK` (6) |
| [04-cli-and-lifecycle](04-cli-and-lifecycle.md) | `AINFRA-CLI` (13), `AINFRA-INIT` (3), `AINFRA-DOCTOR` (11), `AINFRA-RECON` (4), `AINFRA-MIGRATE` (3), `AINFRA-PLAN` (4), `AINFRA-APPLY` (6), `AINFRA-INV` (6), `AINFRA-LOGS` (7), `AINFRA-ANS` (6), `AINFRA-DESTROY` (6), `AINFRA-STACK` (4) |
| [05-security-and-trust](05-security-and-trust.md) | `AINFRA-SEC` (36) |
| [08-template-authoring](08-template-authoring.md) | `AINFRA-TPL` (18) |
| [09-documentation-and-ai-agents](09-documentation-and-ai-agents.md) | `AINFRA-DOC` (13) |
| [12-cli-configuration-and-logging](12-cli-configuration-and-logging.md) | `AINFRA-OUTPUT` (14), `AINFRA-LOG` (5), `AINFRA-CONFIG` (10) |
| [13-testing-strategy](13-testing-strategy.md) | `AINFRA-TEST` (16) |
| [14-go-source-conventions](14-go-source-conventions.md) | `AINFRA-CODE` (7) |
| [15-mcp-server-mode](15-mcp-server-mode.md) | `AINFRA-MCP` (24) |
| [18-deployment-credentials](18-deployment-credentials.md) | `AINFRA-CRED` (16) |
| [19-agent-native-posture](19-agent-native-posture.md) | `AINFRA-AGENT` (15) |
| [overview](overview.md) | `AINFRA-SPEC` (2) |

Requirements of a later roadmap phase apply when that phase is implemented;
the text names the phase. Release, delivery, and market documents are not part
of this contract; they are in `docs/engineering/`.

## Security and data

The threat model, trust boundaries, and controls are normative in
[security and trust](05-security-and-trust.md); deployment credentials in
[deployment credentials](18-deployment-credentials.md); mutation authorization
in [MCP server mode](15-mcp-server-mode.md).

| Data | Class | Handling |
|---|---|---|
| Provider, backend, and SSH credentials | restricted | Never stored by ainfra, never in arguments, evidence, results, or logs; only the declared child process receives them. |
| OpenTofu state and saved plans | restricted | OpenTofu owns state. Saved plans stay in the ignored run directory with owner-only permissions. |
| Raw child output | confidential | Kept in owner-only run evidence, shown only on explicit request. |
| Run records, sanitized results, inventory | internal | Redacted before they are written; no secret values. |
| Schemas, templates, documentation | public | Published with the source. |

ainfra processes no personal data by design. Caller identities in approval
records are operator-chosen identifiers.
