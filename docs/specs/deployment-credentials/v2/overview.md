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

An agent that authors files over MCP cannot write profiles, so it cannot
redirect a slot to another secret. An agent that runs commands under the
operator's own account is not contained by this: it can change the operator's
configuration like the operator can.

## Sources

| Provider | Kind | New in v2 | Identity that the plan binds |
|---|---|---|---|
| `environment` | Variable of the operator | no | None; `operator-managed` |
| `sops` | Encrypted file; the key can come from a KMS | KMS tested | File and executable |
| `openbao` | Vault service | no | Entity and policies |
| `vault` | Vault service | yes | Entity and policies |
| `aws-sts` | OIDC credential broker | yes | Role ID, issuer, audience, subject |
| `google-secret-manager` | Cloud secret manager | yes | Issuer, subject, service account, secret |

## Decisions for the owner

1. **The first selection has one source of each kind** that the roadmap names:
   `vault`, `aws-sts`, `google-secret-manager`, and SOPS with a KMS. AWS Secrets
   Manager needs signed requests. The company standards forbid an own
   implementation of a signature protocol, so it would add the AWS library as a
   dependency. Azure Key Vault needs none and can follow in a later version.
2. **AWS sessions outlive the phase.** AWS cannot revoke them one by one. They
   end after `duration`, by default one hour. The alternative is to refuse this
   source.
3. **Cloud sources accept only an OIDC identity**, such as the token of a CI job
   or a Kubernetes service account. Long-lived access keys and service account
   key files are not offered. They still work through `environment` or `sops`.
4. **Another job identity needs a new plan.** The plan binds the subject of the
   JWT. A CI system that gives the plan job and the apply job different subjects
   needs one common identity for both.

Decisions of version 1 that stay: native variables must be chosen with a
profile, delivery is limited to variables and private files, and OpenBao login
supports a token file and JWT.

## Boundaries

- No attestation-gated release. This belongs to phase 26 of the roadmap.
- A similar interface is no promise: every provider name has its own tests.
- ainfra never writes, creates, or rotates a secret.
- OpenTofu may store values in its state. A slot can therefore not fill an
  OpenTofu input variable.

## Verification without external cost

SOPS is tested with a real `sops` binary, a throwaway age key, and simulated key
services. OpenBao is tested against a simulated API and in local containers,
Vault against the same simulation and a real Vault in development mode. AWS and
Google are tested only against a simulation that follows their published API
descriptions. A test with a real account needs the approval of the owner.
