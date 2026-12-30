# Overview

This page is explanatory. The contract is in [requirements.md](requirements.md).

## Goal

After ainfra has built infrastructure, a workload tool such as aibox needs to
know where it can deploy: address, platform, and which credential to use.
Today a person copies this by hand. This version lets ainfra export it as files
that a workload tool can check: who produced them, for which run, and when.

## How it works

1. A template returns **targets** next to its hosts, for example a Kubernetes
   endpoint. It names credentials but never contains them.
2. `ainfra target export` writes the handover directory for one exact run.
3. If the operator configured a signing key, ainfra signs the statement of
   origin.
4. The consumer checks the directory against its own **policy**: trusted
   signers, allowed deployments, and maximum age. `ainfra target verify` does
   this, and any other program can do the same.

| File | Content |
|---|---|
| `result.json` | The result of the template, byte for byte |
| `target.json` | The targets with deployment and run |
| `provenance.json` | Origin: template, inputs, plan, tools, and times as digests |
| `provenance.dsse.json` | Signature over `provenance.json`, if configured |

## Decisions for the owner

1. **aibox comes later.** aibox cannot read a handover yet. This version covers
   ainfra completely and provides test cases for aibox. Phase 13 stays open on
   the roadmap until aibox passes them. The alternative is to extend aibox
   first.
2. **Agents cannot sign over MCP.** They can prepare and read a handover; the
   signature needs the command line of the operator.
3. **The signing key comes from a credential profile** (environment, SOPS, or
   OpenBao), like provider credentials. A path to a plaintext key is not
   offered.
4. **Unsigned handovers are refused by default.** For local development, a
   policy can allow them.
5. **Only deployments with hosts have targets.** A managed Kubernetes service
   without servers of its own needs a later version.

## Limits

A valid signature says what ainfra recorded at a time. It does not say that the
servers still exist. A handover cannot be recalled after a later change; the
maximum age in the policy limits this risk.

## Verification without external cost

All journeys use the simulated provider API, throwaway keys, and the simulated
OpenBao server. A real cluster in local containers follows in the collected
tests at the end.
