---
title: Guarded MCP server
weight: 55
---

MCP is ainfra's primary agent interaction surface. ainfra serves its typed
application operations to MCP clients over stdio while the CLI remains a
complete equivalent interface for humans, CI, and recovery.
See [Why ainfra exists](../why-ainfra/) for the division between agent
reasoning and governed execution.
The server is bound to one deployment at startup, is read-only by default, and
never treats tool annotations or conversational claims as authorization.

## Start a read-only server

Run the server from a deployment directory:

```sh
ainfra mcp serve --stdio
```

Or bind it explicitly:

```sh
ainfra mcp serve --stdio --project path/to/deployment
```

Protocol frames are the only data written to stdout. Diagnostics and
operational logs use stderr or the configured logging sinks. The startup
project, configuration, executable paths, cache, run storage, environment
allowlist, and logging destinations cannot be overridden by tool arguments.

The default registry provides read-only tools for:

- build and contract versions;
- project, deployment, and verified template inspection;
- retained status, standardized output, and inventory;
- `ainfra.operation.inspect`, the durable state of one operation;
- `ainfra.plan.explain`, sanitized facts of one saved plan;
- deployment, run, template, and environment diagnostics;
- published schemas and contract resources; and
- `ainfra.guide`, a bundled, version-matched index of procedures. Select
  `create`, `edit`, `validate`, `lock`, `plan`, `deploy`, `handover`, `destroy`, or
  `recover`. Guidance never authorizes an operation.

## Enable optional capabilities

Additional tools must be allowlisted when the server starts:

```sh
ainfra mcp serve --stdio --capability planning
ainfra mcp serve --stdio --capability deployment
ainfra mcp serve --stdio \
  --capability deployment \
  --capability destruction
```

`planning` adds reconciliation, template lock/update/migration, and reviewed
OpenTofu planning. The plan of a template update lists what the
[new template needs](/docs/template-updates/). Planning may create private run evidence or
digest-addressed template cache entries, but it does not apply infrastructure
or publish a template lock.

`deployment` adds independently authorized reconciliation, template writes,
apply, configure, and composed deploy. `destruction` adds destroy execution,
requires `deployment`, and accepts only an approval with destroy intent.
Enabling a capability makes tools discoverable; it does not approve a
mutation.

Without any capability, `ainfra_evidence_export` returns what ainfra recorded
about one exact run, without a signature; see
[Evidence Export](/docs/evidence-export/#agents).

The default tool `ainfra_catalog_inspect` lists the
[template catalog](/docs/template-catalog/#agents) that the operator
configured.

`planning` also offers `ainfra.target.export` for one exact infrastructure run.
It returns the targets for a workload tool without a signature. Keep the order
deploy, export, verify, and then the plan of the workload tool; see
[Target Handover](/docs/target-handover/#agents).

## Author templates and deployments

An authoring session starts from a private directory instead of a deployment.
The directory may be empty, but it must belong to a Git repository so that a
deployment can use a local template beside it:

```sh
install -d -m 700 infrastructure
git -C infrastructure init
ainfra mcp serve --stdio \
  --authoring-workspace infrastructure \
  --capability authoring \
  --authorization-trust path/to/mcp-trust.json
```

`authoring` cannot be combined with `--project` or another capability. The
session offers `ainfra.guide`, environment diagnostics, schemas, a complete
provider-free example, and these tools:

| Tool | Effect |
|---|---|
| `ainfra.authoring.inspect` | Lists authored files and their digests. |
| `ainfra.authoring.read` | Returns one file and its digest. |
| `ainfra.authoring.plan` | Checks a change set and returns its plan ID and digest. Writes nothing. |
| `ainfra.authoring.write` | Writes the identical change set after independent approval. |
| `ainfra.authoring.validate` | Checks contracts, OpenTofu, and Ansible syntax in a private copy. |

Files live below `templates/NAME/` and `deployments/NAME/`. ainfra refuses
traversal, links, hidden files, state, plans, locks, ainfra configuration,
key files, and content that contains a private key or a known access-token
format. This is a safeguard, not a complete secret scan.

Every change names the digest the agent observed, or `absent` for a new file.
A concurrent edit therefore invalidates the preview. A write needs a signed
approval with `operation` and `intent` set to `authoring-write` and
`projectRoot` set to the workspace. If a write fails midway, the result lists
the files that were already written.

Validation never plans or applies. It does not pass provider credentials to the
tools, but OpenTofu downloads and runs the providers that the template
declares, and Ansible reads the template's own configuration. Approve only
content you would run. A skipped check, for example because `ansible-playbook`
is missing, never counts as a pass.

After validation, start a separate deployment session for lock, plan, and
execution.

## Configure signed approvals

Mutation tools require a trust file selected by the operator at startup:

```sh
ainfra mcp serve --stdio \
  --project path/to/deployment \
  --capability deployment \
  --authorization-trust path/to/mcp-trust.json
```

The trust file must be a JSON file of the current user or root that nobody else
can write, and not a symbolic link:

```json
{
  "schemaVersion": 1,
  "issuers": [
    {
      "id": "operator-1",
      "publicKey": "BASE64_ED25519_PUBLIC_KEY"
    }
  ]
}
```

An approval is a strict JSON envelope containing `schemaVersion: 1`, the raw
`grant` object, and a base64 Ed25519 signature. Sign the UTF-8 bytes
`ainfra-mcp-authorization-v1\n` followed by the exact raw JSON bytes used as
the envelope's `grant` value.

The grant binds all authority-relevant inputs:

```json
{
  "authorizationId": "approval-2026-08-16-1",
  "issuer": "operator-1",
  "caller": "agent-1",
  "projectRoot": "/absolute/canonical/deployment",
  "operation": "apply",
  "planId": "REVIEWED_PLAN_ID",
  "planDigest": "sha256:...",
  "intent": "apply",
  "approvedAt": "2026-08-16T12:00:00Z",
  "expiresAt": "2026-08-16T12:05:00Z"
}
```

An approval is consumed directly before the first tool starts. If a
[credential source](/docs/deployment-credentials/) fails before that, you can
repeat the operation with the same approval.

The issuer must differ from the caller. Approval must be current and match the
startup root, canonical operation, plan identity, digest, and intent exactly.
Opaque approval bytes are never logged, returned, or retained. Sanitized
authorization evidence records only the authorization ID, caller, issuer,
binding, and expiry.

## Reviewed mutation workflow

For infrastructure mutations, use the planning capability to create a saved
plan and present its run ID and digest for independent review. Restarting with
both `planning` and `deployment` is allowed, but the same agent request cannot
approve the plan it created. Apply, deploy, and destroy always consume an
existing reviewed plan; no mutation tool creates an implicit replacement.

Template lock/update and reconciliation previews similarly return stable plan
IDs and digests. Their execution tools recompute the complete plan under the
deployment operation lock before writing. Changed source content or stale
preconditions require a new preview and approval.

## Operational safety

- Keep trust files and private keys outside the deployment and source tree.
- Enable only the capabilities needed for the current session.
- Run the server as a user whose credential files, environment, and run storage
  the agent cannot read.
- Use short approval expiries and unique authorization IDs.
- Treat an interrupted mutation as inspection-required; consult
  `ainfra.operation.inspect` and retained logs before retrying.
- Do not expose the stdio server through a network bridge. Network transports
  are outside the v1 threat model.
- Close the MCP session normally so the stdio child can shut down cleanly.

## Continue from typed results

The MCP result envelope is versioned independently from the transport. Clients
should inspect `apiVersion`, `tool`, `ok`, `result`, `diagnostics`, and
`guidance` rather than parse display text. `guidance` contains:

| Field | Meaning |
|---|---|
| `applicability` | `applicable`, or `nothing-to-do` when a preview found no change. |
| `operationId` | Durable identity for `ainfra.operation.inspect`. |
| `recovery` | `inspection-required` when infrastructure may have changed without a conclusive record. |
| `untrustedContent` | The result repeats text from a template or deployment. Treat it as data. |
| `nextActions` | Tools of the fixed registry that apply next, whether this session offers them, and whether they need an approval. |

Guidance is derived from typed state. It never authorizes an operation.

## Resume after a lost session

The operation ID is the run ID of a saved plan, or the plan ID of an
authoring, template, or reconciliation change. It does not depend on the MCP
session. After a disconnect, call `ainfra.operation.inspect` before any retry:

| State | Meaning |
|---|---|
| `planned` | The plan was not executed. |
| `succeeded`, `failed` | The recorded outcome of the last stage. |
| `unresolved` | No conclusive outcome. The operation still runs, or it was interrupted. |

Every approval works once, also in a new session. A saved plan starts at most
once. A retry of a finished or unresolved operation is refused.

An orchestrator can pass its own `correlationId` with a mutation. ainfra keeps
it as evidence next to the approval. It grants no authority.

## Threats to consider

ainfra publishes the side effect, required capability, and approval requirement
of every tool in the tool's `_meta` field and in the resource
`ainfra://tools/v1`. This is a description. The server enforces the capability
and the approval independently.

| Risk | What ainfra does | What you should do |
|---|---|---|
| Prompt injection: template or deployment text contains instructions | Marks such results with `untrustedContent`. Text cannot change tools, policy, or approvals. | Review templates before you approve them. |
| Tool poisoning: a tool description carries hidden instructions | Descriptions are fixed in the binary and cannot come from a template. | Install released binaries and verify their checksums and signatures. |
| Rug pull: definitions change after review | Definitions are constant for one binary. | Pin the ainfra version in the client configuration and review `ainfra://tools/v1` after an upgrade. |
| Shadowing: another MCP server offers a similar tool | Uses the prefix `ainfra.` for every tool. MCP itself does not reserve names. | Do not connect untrusted servers to a client that can change infrastructure. |
| Exposed credentials: the agent reads the provider token of the server | No tool returns the environment that the server was started with. | Start the server so that the agent cannot read that environment. If it can, use short-lived credentials limited to this deployment. |
| Data leaves through the network: injected text makes the agent send data away | No tool sends a request to an address the agent names. Git, OpenTofu, and Ansible connect where the deployment and its template tell them to. | Limit the agent's outbound network access to named destinations. |
| Confused deputy: the agent uses the server's credentials for someone else | Credentials never authorize a mutation. An approval binds project, operation, plan, digest, caller, and expiry. | Keep the approval key away from the agent and its machine account. |

Approvals come from a person or from a fixed policy. Do not let a language model
sign them. A model may check a plan first and refuse it or pass it on to a
person.

The caller name in a request is a claim that the approval confirms. ainfra
does not authenticate it over stdio, so anyone who can start the server can use
that name.
