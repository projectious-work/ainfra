---
title: Evidence Export
weight: 48
description: Give auditors and support the recorded facts about your runs.
---

ainfra records every run in its private run storage. An *evidence export*
contains the facts that an auditor or a supporter needs, and leaves the
sensitive rest where it is.

> The contract of this feature is a draft. Files and codes can still change.

## Export

```sh
ainfra evidence export ./deployments/production --to ./evidence
```

This describes every run of the deployment: planned, failed, interrupted,
replaced, and destroyed. To export single runs, name each one:

```sh
ainfra evidence export ./deployments/production --to ./evidence \
  --run RUN_ID --run OTHER_RUN_ID
```

The directory must not exist, and it must be outside the deployment and the run
storage. The export starts no engine, contacts no infrastructure provider, and
changes no run. It also works when the template or the inputs changed since the
run. While another operation of this deployment runs, the export does not wait:
it fails with `AINFRA-E7105`.

| File | Content |
|---|---|
| `evidence.json` | An in-toto statement about the runs |
| `evidence.dsse.json` | The signed statement, only with a signing key |

## Content

| For each run | Not in the export |
|---|---|
| Intent, time of the plan, outcome | The plan, the state, and the names of resources |
| Host and path of a Git template | User, query, and fragment of its URL, or the path of a local template |
| Digests of deployment, template, inputs, and plan; relative paths of inputs | Content of inputs and local paths |
| Number of planned changes | Addresses, hosts, and users of the infrastructure |
| Every stage with times, state, and exit code | Output and error messages of the engines |
| Versions and digests of ainfra, OpenTofu, and Ansible Runner | Credentials and their sources |
| Recorded approvals: who asked, who approved, and when | The correlation ID of the caller |

**Treat an export as confidential.** The names in approvals can be personal
data. ainfra creates the files with access only for you, but does not encrypt
them. Store them on an encrypted disk, send them over an encrypted channel only
to people who need them, and delete them when the audit or the support case ends.

Some texts are yours, and the export contains them as you wrote them: the name
of the deployment, the address of a Git template, the paths of inputs, and the
caller, issuer, and ID of an approval. Check them before you hand over an export.
ainfra replaces a text with `<redacted>` when it has the shape of a known secret,
such as a private key, a GitHub token, or a password in a URL. It does not
recognize other shapes.

The digest of an input lets a reader test guesses about its content. This
matters for small files with few possible values.

`outcome` has one of these values:

| Outcome | Meaning |
|---|---|
| `planned` | No stage started. With an approval, it was an approved attempt that ended before its first stage. |
| `succeeded` | Every stage that ran succeeded. These can be fewer stages than a complete deployment has; see `stages`. |
| `failed` | At least one stage failed. |
| `unknown` | A stage has no known result. Inspect the infrastructure. |

An empty list of approvals means that none was recorded. ainfra records
approvals only for operations over MCP. It does not record who used the command
line.

`unreadableRuns` lists runs that ainfra found but cannot describe:

| Reason | Meaning |
|---|---|
| `incomplete-plan` | Planning failed, was interrupted, or still runs. The run could belong to another deployment. |
| `invalid-record` | The run cannot be opened, a record is damaged, or another ainfra version wrote it. |
| `invalid-events` | The record of the stages is damaged. |
| `invalid-evidence` | The files cannot be listed, for example because of a symbolic link. |

**Limits:** an export shows what ainfra recorded in its own run storage. Runs on
other machines are missing. Nobody can see in an export that a run was deleted
before. ainfra finds runs by the name of the deployment: after you rename it,
earlier runs are missing without a hint, and two deployments with the same name
appear together. ainfra ignores everything in the run storage that is not a
directory with the name it gave a run, for example a link to a run that you
moved elsewhere. Approved writes without a run, such as template locks, and decisions
of [policy checks](/docs/policy-checks/) are not included.

## Sign

Create an Ed25519 key as described for the
[target handover](/docs/target-handover/#sign), store it in SOPS or OpenBao, and
name its credential profile in your user configuration:

```yaml
evidenceExport:
  signingProfile: evidence-key
```

From then on, ainfra signs every export on the command line. If it cannot use
the key, it exports nothing. This setting is independent of `targetHandover`,
but both can name the same profile.

## Verify with ainfra

The recipient writes a policy in the same format as for a target handover,
without `capabilities`. A policy trusts its signers for both kinds of documents.
To separate them, use different keys and different policies.

```yaml
# evidence-policy.yaml
apiVersion: ainfra.projectious.work/v1
kind: TargetPolicy
deployments: [production]
maximumAge: 2160h
signers:
  - name: platform-team
    publicKey: MCowBQYDK2VwAyEAU9B33ULPEvWghMwOPnafhNQvzNqu9UmkRqz6XNdq+8Y=
```

```sh
ainfra evidence verify ./evidence --policy evidence-policy.yaml
```

This needs no deployment, network, or credential. It confirms what ainfra
recorded. It does not prove that the record is complete, or that the
infrastructure is in this state now.

To verify an export that you archived, set `maximumAge` long enough. A signer
with a `notAfter` in the past no longer counts, so keep a separate policy for
the archive.

## Verify without ainfra

1. Validate `evidence.json` against its schema
   (`ainfra://schemas/v1/operational-evidence.schema.json`).
2. Check the rules that a schema cannot express, such as duplicate members, the
   order of the runs, and that each entry in `subject` equals `evidence.digest`
   of its run. The specification lists them in `EVX-053`.
3. Verify the signature as described for the
   [target handover](/docs/target-handover/#verify-without-ainfra), with
   `evidence.json` in place of `provenance.json`.
4. Check deployment and age.

[`test/evidence_verifier_test.py`](https://github.com/projectious-work/ainfra/blob/main/test/evidence_verifier_test.py)
contains these steps in Python.

## Compare with the original files

An auditor with access to the run storage can check that a run did not change
since the export. The result must equal `evidence.digest` of the run:

```sh
cd RUN_STORAGE/RUN_ID
find . -type f -not -path './workspace/*' -not -path './handover/*' \
  -not -path '*/.*' | sed 's|^\./||' | LC_ALL=C sort \
  | xargs -d '\n' sha256sum | sha256sum
```

An input whose name starts with a dot is not part of this digest; its own digest
is in `inputs`. The digest also changes when you run a later stage of the same
run, for example
`ainfra output`.

## Agents

An MCP client can call `ainfra_evidence_export` with one exact `runId`. The tool
only reads and needs no capability. It returns the statement, creates no
directory, and never signs. The result also names who approved the run.

## Diagnostics

| Code | Meaning | What to do |
|---|---|---|
| `AINFRA-E7101` | A selected run cannot be described, or there is none | Check the run ID with `ainfra status`. |
| `AINFRA-E7102` | The destination is not allowed | Choose a new directory. |
| `AINFRA-E7103` | The signing key cannot be used | Provide an Ed25519 key in PKCS #8 format. |
| `AINFRA-E7104` | The deployment or its settings are invalid | Correct `ainfra.yaml` or the selection. |
| `AINFRA-E7105` | Another operation of the deployment is running | Export again when it has ended. |
| `AINFRA-E7106` | The evidence is larger than 12 MB, or 1 MiB over MCP | Export fewer runs with `--run`. |
| `AINFRA-E7107` | Files cannot be read or written, or the export was interrupted | Check the run storage and the free space. A hidden directory `.ainfra-export-…` that a crash left behind can be deleted. |
| `AINFRA-E7110` | The policy or a document is invalid | Correct the policy or obtain the export again. |
| `AINFRA-E7111` | The signatures do not satisfy the policy | Do not use the export. |
| `AINFRA-E7112` | The export is too old or lies in the future | Ask for a current export. |
| `AINFRA-E7113` | The policy does not list the deployment | Review the policy. |
