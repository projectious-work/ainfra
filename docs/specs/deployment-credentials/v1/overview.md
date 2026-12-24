# Overview

This page is explanatory. The contract is in [requirements.md](requirements.md).

## Goal

An operator runs ainfra, or lets an agent run it, without giving the template,
the agent, or unrelated programs access to provider credentials. ainfra fetches
a credential when a step needs it, hands it to that step only, and removes it.

`ainfra@v1` fixes the principles in its chapter on deployment credentials
(`AINFRA-CRED-001` to `032`) and leaves the exact fields to this version.

## How the parts fit

| Who | Writes | Example |
|---|---|---|
| Template author | A **slot**: what a tool needs, when, and how it is delivered | `hcloud-api`, in `HCLOUD_TOKEN`, for plan, apply, output, and destroy |
| Deployment author | A **binding**: slot to profile name | `hcloud-api: operator-hcloud` |
| Operator | A **profile** in the ainfra configuration: where the value comes from | `operator-hcloud`: field `token` in OpenBao |

An agent that authors files over MCP cannot write profiles, so it cannot
redirect a slot to another secret. An agent that runs commands under the
operator's own account is not contained by this: it can change the operator's
configuration like the operator can.

## Decisions for the owner

1. **Native environment variables stay a source, but must be chosen.** The
   operator binds a profile of the provider `environment`. ainfra sees a
   variable, not whose credential it holds, so it records the source as
   `operator-managed` and cannot detect a swapped value. `ainfra@v1` requires
   this source. The alternative, refusing it for apply and destroy, needs a new
   version of `ainfra`.
2. **Delivery is limited to environment variables and private files.** Sockets,
   pipes, standard input, and direct provider APIs are not supported in this
   version. An SSH agent works through the variable `SSH_AUTH_SOCK`.
3. **OpenBao login supports a token file and JWT.** The token file is what an
   OpenBao agent writes; JWT covers Kubernetes and CI identities. Other methods
   work through the agent.

`ainfra@v1` already decides two related questions: a slot without a binding is
refused, and a changed SOPS file always needs a new plan, because SOPS offers no
verified identity. Only OpenBao can allow rotation without a new plan.

## Boundaries

- No cloud secret managers and no attestation-gated release. These belong to
  phases 25 and 26 of the roadmap.
- ainfra never writes, creates, or rotates a secret.
- OpenTofu may store values in its state. A slot can therefore not fill an
  OpenTofu input variable.

## Verification without external cost

SOPS is tested with a real `sops` binary and a throwaway age key. OpenBao is
tested against a simulated API, and once at the end against a local OpenBao
container on the owner's computer.
