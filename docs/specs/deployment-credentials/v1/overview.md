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
| Template author | A **slot**: what a tool needs, when, and how it is delivered | `hcloud-api`, in `HCLOUD_TOKEN`, for plan, apply, and destroy |
| Deployment author | A **binding**: slot to profile name | `hcloud-api: operator-hcloud` |
| Operator | A **profile** in the ainfra configuration: where the value comes from | `operator-hcloud`: field `token` in OpenBao |

An agent can write templates and deployments. It cannot write profiles, so it
cannot redirect a slot to another secret.

## Decisions for the owner

1. **Native environment variables cannot be verified.** ainfra sees a variable,
   not whose credential it holds. This version keeps the source as the
   compatible default, records it as `operator-managed`, and does not detect a
   swapped value. The alternative is to refuse it for apply and destroy, which
   would force every user to run SOPS or OpenBao.
2. **Rotation invalidates a plan by default.** A profile can allow it with
   `allowRotation: true`. The alternative is to allow it by default, which is
   more convenient but lets a plan run with a secret version nobody reviewed.
3. **OpenBao login** supports a token file, as written by an OpenBao agent, and
   JWT, which covers Kubernetes and CI identities. Other methods work through
   the agent.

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
