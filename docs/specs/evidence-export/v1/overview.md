# Overview

This page is explanatory. The contract is in [requirements.md](requirements.md).

## Goal

An auditor asks: what was changed, when, with which tools, and who approved it?
A supporter asks: at which stage did this run stop? Today both need access to
the private run storage, which also holds plans, engine output, and addresses.
This version exports only the answers.

## How it works

1. `ainfra evidence export` reads the recorded runs of one deployment and writes
   a new directory. It covers every run: planned, failed, interrupted,
   replaced, and destroyed.
2. If the operator configured a signing key, ainfra signs the document.
3. The recipient checks it with `ainfra evidence verify` and a policy, or with
   any program that knows JSON, SHA-256, and Ed25519.

| File | Content |
|---|---|
| `evidence.json` | An in-toto statement: runs, stages, times, tools, approvals, and digests |
| `evidence.dsse.json` | Signature over `evidence.json`, if configured |

## Difference from a target handover

| | Target handover | Evidence export |
|---|---|---|
| Reader | Workload tool | Auditor, support |
| Question | Where can I deploy? | What happened? |
| Runs | One complete, current run | All runs, or selected ones, in any state |
| Contains addresses | Yes | No |

Both use the same envelope, the same policy format, and the same kinds of keys.

## Decisions for the owner

1. **An export names persons, so it is confidential.** It contains the caller
   and the issuer of each recorded approval, because an audit without them does
   not say who approved. The company standard requires confidential data to be
   encrypted at rest. ainfra protects the files with owner-only access but does
   not encrypt them; that is the duty of whoever stores the export. The
   alternative is to leave the names out.
2. **Some texts of the operator are included:** the name of the deployment, host
   and path of a Git template source, and the relative paths of inputs. Such a
   path can contain a name or an address that somebody put there. Digests of
   inputs are included too: they let an auditor compare inputs, but also let a
   reader test guesses about a small file.
3. **The command line does not record who ran it.** Only approvals over MCP are
   recorded today. An export says for each run whether an approval was recorded.
   Recording the account of the operating system would be a new kind of data
   and needs a later version.
4. **An export has its own signing setting.** It can name the same profile as
   the target handover. Switching on one signature does not switch on the other.
   A recipient who trusts a signer for handovers with the same policy trusts it
   for evidence too.
5. **Runs that ainfra cannot read are listed** with a reason instead of being
   skipped. If there is no readable run at all, export refuses and names them.
6. **ainfra 1.x keeps verifying this version**, so that archived exports stay
   useful.

## Limits

An export says what ainfra recorded, not that the infrastructure is in this
state now. Whoever controls the run storage could have removed runs before the
export; the signature does not detect that. ainfra sees only its own run
storage: runs on another machine are missing. It finds runs by the name of the
deployment: runs from before a rename are missing without a hint.

An unsigned export proves nothing about its origin. `evidence.json` can have up
to 12 MB, which is enough for thousands of usual runs. Above that, the operator
exports selected runs in several directories.

Export does not wait for a running operation. It fails at once, so that an agent
or a script is never blocked for the length of a deployment.

## Verification without external cost

All journeys use recording engines, throwaway keys, and the simulated OpenBao
server.
