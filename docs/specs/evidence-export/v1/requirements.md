# Requirements

The words **MUST**, **MUST NOT**, and **MAY** are normative requirement levels.
File formats are defined by the schemas in [schemas/](schemas/). Commands,
codes, files, and the MCP tool are defined by
[interfaces.toml](interfaces.toml).

Terms: A *run* is one directory in the run storage whose name is a run ID. The
*export* is the directory that ainfra writes. The *evidence* is
`evidence.json`.

## Contract

- **EVX-001:** The schemas of this version replace the schemas of the same name
  in earlier specifications. `apiVersion` of configuration, policy, and results
  stays the same. A document that was valid before stays valid.
- **EVX-002:** The binary MUST embed these schemas and serve them at
  `ainfra://schemas/v1/NAME`.
- **EVX-003:** A recipient MUST NOT need ainfra to read or verify an export:
  JSON, SHA-256, and Ed25519 are enough.
- **EVX-004:** The predicate type names version 1 of the document. A document
  with another shape MUST get another predicate type. A verifier MUST refuse a
  predicate type that it does not know. Every ainfra of major version 1 MUST
  verify version 1.

## Export

- **EVX-010:** `ainfra evidence export [DEPLOYMENT] --to DIRECTORY` MUST export
  every run of the deployment. With one or more `--run RUN` it MUST export
  exactly these runs. `--to` is required. A repeated run ID MUST be refused with
  `AINFRA-E7101`. No word for the latest run is accepted.
- **EVX-011:** A run belongs to the deployment when its plan record contains the
  name of the deployment. The documentation MUST say what follows: ainfra sees
  only its own run storage, runs from before the deployment was renamed are
  missing without a hint, and runs of two deployments with the same name appear
  together. An entry of the run storage is a run only when it is a directory,
  not a link, and its name matches `runId` of the schema, the form that ainfra
  gives every run. Other entries are ignored; the documentation MUST say so.
- **EVX-012:** Export MUST work for runs in every state, and also when the
  template, the lock, or the inputs changed or are missing. It needs only a
  valid `ainfra.yaml`.
- **EVX-013:** Export MUST NOT start OpenTofu or Ansible, contact an
  infrastructure provider, or change the run storage or the deployment. Only the
  source of the signing key can be contacted (`EVX-042`). Export MUST hold the
  operation lock of the deployment directory while it reads, so that no stage of
  this deployment changes a run meanwhile. Several exports can hold it together.
  When an operation holds the lock, export MUST NOT wait. It fails with
  `AINFRA-E7105`. The lock does not cover planning: a run can appear, or
  disappear when its planning fails. Without `--run`, a run that disappears MUST
  be skipped.
- **EVX-014:** The directory MUST contain exactly the files in `[[file]]`.
  ainfra MUST create it with mode 0700 and its files with mode 0600, and it MUST
  appear complete or not at all. An existing destination, a parent that does not
  exist, and a destination inside the run storage or the deployment MUST be
  refused with `AINFRA-E7102`. An empty directory that somebody creates there
  after this check MAY be replaced.
- **EVX-017:** The checks of an export MUST run in this order, and the first
  failure decides the diagnostic:

  | # | Check | Diagnostic |
  |---|---|---|
  | 1 | The selection of the deployment, `ainfra.yaml`, and the settings for it are valid. | `AINFRA-E7104` |
  | 2 | The destination satisfies `EVX-014`. | `AINFRA-E7102` |
  | 3 | No run ID is repeated. | `AINFRA-E7101` |
  | 4 | No operation holds the lock. | `AINFRA-E7105` |
  | 5 | The runs satisfy `EVX-015`. | `AINFRA-E7101` |
  | 6 | `evidence.json` has at most 12,000,000 bytes, signed or not. With this limit an envelope stays below the 16 MiB of `EVX-052`. | `AINFRA-E7106` |
  | 7 | ainfra can write into the parent of the destination. | `AINFRA-E7102` |
  | 8 | The signing key satisfies `EVX-041` and `EVX-042`. | See there |

  A configuration file that violates its schema stops every command of ainfra
  before these checks, with `AINFRA-E0003`. A run storage that cannot be read, a
  file that cannot be written, and an interruption MUST fail with
  `AINFRA-E7107` at any time. ainfra MUST leave no destination behind after a
  failure.
- **EVX-015:** Without `--run`, a run that cannot be described MUST be listed in
  `unreadableRuns` with one reason of `EVX-016`. A run named with `--run` that
  does not exist, belongs to another deployment, or cannot be described MUST be
  refused with `AINFRA-E7101`. An export without any described run MUST be
  refused with `AINFRA-E7101`, because a statement needs a subject. The message
  MUST contain the number of unreadable runs, and ID and reason of the first 10.
- **EVX-016:** The reasons are, and the first that applies counts:

  | Reason | Meaning |
  |---|---|
  | `incomplete-plan` | The plan record or the run record is missing. Planning failed, was interrupted, or still runs. Without a plan record, the run could belong to another deployment. |
  | `invalid-record` | The directory of the run cannot be opened, or the plan record, run record, plan summary, or an approval cannot be read or has an unsupported value. An older or newer ainfra version can be the cause. When the name in the plan record cannot be read, the run could belong to another deployment. |
  | `invalid-events` | The events or the tools of the stages cannot be read or have an unsupported value. |
  | `invalid-evidence` | The files of the run cannot be listed or read, or `EVX-021` refuses one of them. |

  Without `--run`, a run whose plan record names another deployment MUST NOT be
  mentioned, also when the rest of that record is not supported.

## Recorded run

This section defines what export reads. Every file is JSON or, for `.jsonl`, one
JSON object per line. `fixtures/run-storage` contains runs and the expected
result.

- **EVX-018:** The records are supported when these values agree:

  | File | Conditions |
  |---|---|
  | `plan-record.json` | `schemaVersion` is 1, `runId` is the name of the directory, `intent` is `apply` or `destroy`, `engine.name` is `opentofu`, `plan.path` is `plan.tfplan`, `plan.summaryPath` is `plan.json`. |
  | `run.json` | `schemaVersion` is 1, `runId` is the name of the directory, `operation` is `plan`, `state` is `succeeded`. `createdAt` is `plannedAt`. |
  | `plan.json` | The numbers of `plan.changes` |
  | `authorization.json`, `authorization-deploy.json`, `authorization-configure.json` | Optional, one approval each. `schemaVersion` is 1, `planId` is the run, `planDigest` is the digest in the plan record. `operation` equals `intent` in the first file, and is `deploy` or `configure` in the others, which exist only when `intent` is `apply`. |
  | `events.jsonl` | Optional. Each event has `schemaVersion` 1, `operation`, `state`, `occurredAt`, and sometimes `exitCode`. |
  | `tools.jsonl` | Optional, for stages that ended with `succeeded`, `failed`, or `cancelled`. Each record has `schemaVersion` 1, `operation`, `state`, `startedAt`, `finishedAt`, `ainfra`, and sometimes `engine`. |

  A file is supported when it is a regular file, not a link, of valid UTF-8,
  with at most 1 MiB for `.json` and 4 MiB for `.jsonl`. Its permissions do not
  matter. An empty `.jsonl` file has no entries; its last line feed is optional.
  Unsupported are an unknown, repeated, or missing member, a member name in
  another case, `null`, a time that is not RFC 3339, and anything after the
  object of a file or line. Only these members can be missing:
  `template.commit`, `credentials`, `outcomeReferences`, `correlationId`,
  `exitCode`, `engine` of `tools.jsonl`, and its `name` in `ainfra`. The members
  of all records are those in `fixtures/run-storage`, and `credentials` with the
  bindings of the plan, which export does not read further.
- **EVX-019:** Export MUST join the events in their recorded order:
  1. `started` begins a new execution of its operation.
  2. Any other state ends the last execution of its operation when that one is
     still `started`.
  3. `inspection-required` replaces the state of an execution that already
     ended. The end stays as first recorded.
  4. A state that neither rule covers is an execution of its own without a
     start: the stage failed before it began.

  The tools of an execution are the record with the same operation, the same
  state, and `finishedAt` equal to `occurredAt` as one of its events. The exit
  code is that of its last event that has one. When several records of tools
  fit, the last one counts.

## Evidence

- **EVX-020:** `evidence.json` MUST be an in-toto Statement v1 with the predicate
  type of `[statement]`. It has one subject for each described run, in the order
  of `runs`: the name `runs/RUN/evidence.sha256` and the SHA-256 digest of the
  evidence manifest of that run.
- **EVX-021:** The evidence manifest MUST list every regular file of the run,
  sorted by path in byte order, each as `SHA256  RELATIVE-PATH` with a line
  feed. It excludes the directories `workspace` and `handover` of the run, and at
  every level names that start with a dot. `workspace` is only the working copy
  of the engine, and `handover` can be added later without a new stage. A
  symbolic link, and a name with a backslash or a control character (Unicode
  category Cc), give `invalid-evidence`, because the lines of the manifest could
  not represent them. Other entries, such as sockets, are ignored.
  The manifest itself MUST NOT be exported. The documentation MUST say how an
  auditor with access to the run storage recalculates it.
- **EVX-022:** The predicate MUST contain:

  | Field | Value |
  |---|---|
  | `deployment` | Name of the deployment |
  | `exportedAt`, `exporter` | Time of the export; version and executable digest of ainfra |
  | `selection` | `all`, or `selected` with `--run` |
  | `runs` | The described runs, sorted by ID. IDs start with their time in UTC. |
  | `unreadableRuns` | The runs of `EVX-015`, sorted by ID. Empty with `--run`. |

  Times are in UTC with whole seconds. Fractions are cut off, not rounded. IDs
  are sorted in byte order.

- **EVX-023:** Each run MUST contain the values recorded for it:

  | Field | Value |
  |---|---|
  | `id`, `intent`, `plannedAt` | From plan record and run record |
  | `outcome` | See `EVX-024` |
  | `deploymentDigest`, `template`, `inputs` | From the plan record, inputs in the recorded order |
  | `plan.digest`, `plan.engine`, `plan.changes` | Digest of the saved plan, OpenTofu, and the number of changes |
  | `plan.recordDigest` | Digest of the plan record |
  | `plan.unchanged` | `true` when the saved plan exists and still has the recorded digest |
  | `approvals` | See `EVX-026` |
  | `stages` | See `EVX-025` |
  | `evidence` | Number of files and digest of the evidence manifest |

- **EVX-024:** `outcome` is the first that applies, using the state of the last
  execution of each operation: `planned` without a stage; `unknown` when a state
  is `started`, `cancelled`, or `inspection-required`; `failed` when a state is
  `failed`; otherwise `succeeded`. Text output and documentation MUST say that
  `succeeded` covers the stages that ran, which can be fewer than a complete
  deployment has. The documentation MUST say that a `planned` run with an
  approval is an approved attempt that ended before its first stage.
- **EVX-025:** `stages` MUST contain every execution of a stage in the order of
  its first event, also repeated and failed ones: operation, last state, start,
  end, exit code, ainfra, and engine, as far as they were recorded. A value that
  was not recorded MUST be missing. ainfra MUST NOT fill it in.
- **EVX-026:** `approvals` MUST contain each recorded approval: its ID,
  operation, caller, issuer, time of recording, and time of expiry, in the order
  of the files in `EVX-018`. An empty list means that no approval was recorded.
  It MUST NOT be described as a missing permission.

## Sanitization

- **EVX-030:** An export MUST NOT contain a plan, state, input content, engine
  output, inventory, credential, credential binding, a local path of the
  operator, or the name or address of a host or resource that ainfra read from
  one of these. Fields outside the schema MUST NOT appear. The operator chooses
  these texts, and an export contains them: the name of the deployment, the host
  and path of a Git template source, the relative paths in `inputs`, and caller,
  issuer, and ID of an approval. The documentation MUST list them.
- **EVX-031:** `template.source` of a Git source MUST contain only scheme, host,
  port, path, and subdirectory: no user information, no query, and no fragment.
  A local source MUST be exported as `local`, without its path.
- **EVX-032:** A text has the shape of a secret when it contains a match of a
  pattern in `[redaction]`; for `template.source`, also when its
  percent-decoded form does. Such a text, and a text with an unsafe character
  (`EVX-053`, rule 3), MUST be replaced as a whole with `<redacted>`. An
  input path MUST also be replaced when it is absolute or contains a backslash
  or the component `..`. This applies to `template.source`, `inputs[].path`,
  versions of tools, and ID, caller, and issuer of an approval. Other shapes are
  not recognized; the documentation MUST say so.
- **EVX-033:** The correlation ID of an approval MUST NOT be exported, because
  its content is chosen freely by the caller.

## Signature

- **EVX-040:** When the operator configures `evidenceExport.signingProfile`,
  every CLI export MUST be signed, and an export that cannot be signed MUST fail
  with the code of `EVX-041` or `EVX-042` and create nothing. Without it,
  exports are unsigned.
- **EVX-041:** The setting names an entry of `credentialProfiles`. It is accepted
  only from the system file, the user file, or the file selected with
  `--config` or `AINFRA_CONFIG`: the file is outside the deployment and the
  template source, owned by the current user or root, and neither it nor its
  directory is writable by group or others. Violations give `AINFRA-E6003`.
  `ainfra doctor environment` MUST list the setting of a project file as
  rejected with `AINFRA-E2107`. It is independent of `targetHandover`, and MAY
  name the same profile.
- **EVX-042:** The value MUST be one PEM block `PRIVATE KEY` with an Ed25519 key
  in PKCS #8, of 8 bytes to 64 KiB. Any other value MUST be refused with
  `AINFRA-E7103`. ainfra MUST obtain it only after all other checks of
  `EVX-017` passed, keep it only in memory, and never pass it to another
  program. The source `openbao` with the engine `dynamic` MUST be
  refused with `AINFRA-E7103`. Failures to obtain the value keep the codes of
  the credential sources: `AINFRA-E6002` unknown or invalid profile,
  `AINFRA-E6003` untrusted place or unsafe file, `AINFRA-E6004` `sops` missing
  or too old, `AINFRA-E6005` source failed, `AINFRA-E6008` token not revoked.
- **EVX-043:** `evidence.dsse.json` MUST be a DSSE v1 envelope. Its payload MUST
  be the bytes of `evidence.json`, and its payload type
  `application/vnd.in-toto+json`. The signature is Ed25519 over the DSSE
  pre-authentication encoding. ainfra MUST write one signature with `keyid` set
  to `sha256:` and the SHA-256 digest of the DER public key. Other tools MAY add
  signatures.

## Verification

- **EVX-050:** `ainfra evidence verify DIRECTORY --policy FILE` MUST work without
  a deployment, run storage, network, or credential, and MUST change nothing.
- **EVX-051:** The policy is a `TargetPolicy`. `capabilities` MUST be refused here
  with `AINFRA-E7110`, because evidence has none. A policy without them trusts
  its signers for both evidence and target handovers. The documentation MUST say
  that a recipient who wants to separate them needs different keys and policies.
- **EVX-052:** The checks MUST run in this order, and the first failure decides
  the diagnostic:

  | # | Check | Diagnostic |
  |---|---|---|
  | 1 | The policy is valid. | `AINFRA-E7110` |
  | 2 | The directory has only the files in `[[file]]`, all of them regular files of at most 16 MiB, and each is valid against its schema. | `AINFRA-E7110` |
  | 3 | `evidence.json` satisfies `EVX-053`. | `AINFRA-E7110` |
  | 4 | The signatures satisfy `EVX-054`. | `AINFRA-E7111` |
  | 5 | The policy lists the deployment. | `AINFRA-E7113` |
  | 6 | `exportedAt` is not older than `maximumAge` and not more than 5 minutes in the future. | `AINFRA-E7112` |

- **EVX-053:** A verifier MUST refuse `evidence.json` when one of these rules is
  broken, which a schema cannot express or validators treat differently:
  1. No JSON object has a duplicate member, and nothing follows the document.
  2. Every number is written without a fraction and without an exponent.
  3. No text contains an unsafe character: U+0000 to U+001F, U+007F to U+009F,
     U+2028, U+2029, U+202A to U+202E, U+2066 to U+2069, U+FFFD, or a surrogate
     without its pair.
  4. Every time exists in the calendar, in the years 0001 to 9999, with at most
     59 seconds.
  5. IDs are sorted in byte order within `runs` and within `unreadableRuns`, and
     none occurs twice in both together.
  6. `unreadableRuns` is empty when `selection` is `selected`.
  7. `subject` equals the list that `EVX-020` gives for `runs`.
  8. `outcome` of each run equals the value that `EVX-024` gives for `stages`.
  9. The file is UTF-8 without a byte order mark.

  Rules 1 and 9 also apply to `evidence.dsse.json`. There, `payload` and `sig`
  MUST be canonical Base64 of RFC 4648: with padding, without line breaks, and
  with zero in unused bits. Violations give `AINFRA-E7110`. Verification does
  not judge texts: it does not repeat `EVX-030` to `EVX-032`.
- **EVX-054:** When the envelope exists and the policy has signers, the payload
  MUST equal `evidence.json`, and at least `threshold` different signers MUST
  have a valid signature. A signer counts once, and only when it is not revoked
  and the time of verification is not before `notBefore` and not after
  `notAfter`. `keyid` is only a hint. When the envelope is missing, or the
  policy has no signers, the export counts as unsigned and MUST be refused
  unless the policy sets `unsigned: allow`.
- **EVX-055:** A policy MUST be refused when a signer name or public key occurs
  twice, `threshold` exceeds the number of signers, or `notBefore` is not before
  `notAfter`. The policy file MUST be a regular file or a link to one, owned by
  the current user or root, not writable by group or others, and not inside the
  export.
- **EVX-056:** A success MUST report `trust` as `signed` or `unsigned`, the names
  of the counted signers, the selection, and the number of runs for each
  outcome and of unreadable runs. Text output and documentation MUST say that
  verification confirms what ainfra recorded, not that the record is complete
  or that the infrastructure is in this state now.

## MCP

- **EVX-060:** The tool `ainfra_evidence_export` MUST return the statement for
  one exact run of the bound deployment under `EVX-011` to `013` and `015` to
  `033`. A statement above 1 MiB, encoded as in `evidence.json`, MUST be refused
  with `AINFRA-E7106`. It MUST NOT accept a destination, obtain a key, sign, or
  write anything.
- **EVX-061:** The tool only reads. It needs a session that is bound to a
  deployment, but no capability and no approval.

## Documentation

- **EVX-070:** The documentation MUST explain what an export contains and leaves
  out, that it is confidential because it can name persons, how to store and
  send it, that the digest of a small input lets a reader test guesses about its
  content, how to sign, and how to verify with and without ainfra.
- **EVX-071:** The cases in `[[case]]` are conformance cases for other
  verifiers. ainfra MUST pass them. Every file of `[[invalid]]` MUST be refused
  by the schema alone. `fixtures/run-storage` is the conformance case for
  export: the runs in it give exactly `runs` and `unreadableRuns` of its
  `expected.json`, for a deployment with the name in that file.

## Not supported in this version

A filter by time; exports over several deployments; approved writes that have no
run, such as template locks and reconciliation; decisions of policy checks; the
account that used the command line; engine events and error messages; signing
through MCP; detecting that a run was deleted. Documentation MUST NOT claim
support for anything in this section.

## Security and data

### Data

| Data | Class | Handling and retention |
|---|---|---|
| Signing key | restricted | At rest only in the source of the profile. Memory of ainfra during one export. Never in arguments, files, results, or logs. |
| Export | confidential | It can name persons (`EVX-026`). Purpose: an audit or a support case. ainfra creates it with owner-only access and never copies, sends, or deletes it. The operator and the recipient store it encrypted at rest (`SDC-020`), send it over an encrypted channel, and delete it when the audit or the case ends or its legal retention period is over. |
| Run storage | confidential | Read only. Nothing is added. |
| Policy | internal | File of the recipient. Its public keys are not secret, but its integrity decides trust. |

ainfra does not encrypt an export itself: it does not know the recipient's key,
and support and auditors must be able to read it without ainfra (`EVX-003`).

The signing key needs no provider rights. ainfra does not limit its life: the
operator rotates it, and the policy ends trust with `notAfter` or `revoked`.

### Trust boundaries and access

| Boundary | Authentication and authorization |
|---|---|
| Run storage to ainfra | File owner and permissions. Every record is decoded strictly, and only fields of the schema leave it. |
| Operator configuration to ainfra | File owner and permissions (`EVX-041`). |
| Export to its recipient | Ed25519 signature; the policy authorizes signers and deployments. |
| MCP client to ainfra | The client reads one run of the deployment to which the operator bound the session, including the names in its approvals. |

Cryptography: Ed25519 for signatures and SHA-256 for digests, both allowed by
the company table. TLS applies to the source of the key as the profile defines.

Not applicable, because ainfra is a local program of one user: tenant
boundaries, passwords for test access (`SDC-005`), and a key store
(`SDC-021`), since the key stays in the source that the operator chose.

### Threats

| STRIDE | Threat | Control |
|---|---|---|
| Spoofing | Somebody else produces an export | `EVX-054` |
| Spoofing | A target handover is passed off as evidence, or the reverse | Different predicate types and closed schemas |
| Tampering | A run is changed or removed on the way | Only detected in a signed export with a policy that requires signatures (`EVX-054`) |
| Tampering | The signature is removed | Refused unless the policy sets `unsigned: allow`. With that setting the result says `unsigned`. |
| Tampering | An old export is used again | `maximumAge`. A newer export within that time is not known to the recipient. |
| Tampering | A run is changed in the run storage after the export | The digest in `evidence` no longer fits (`EVX-021`). Only somebody with access to the run storage can compare it, and a later stage of the run changes it too. |
| Tampering | A run is deleted before the export | Not detected; the documentation says so |
| Tampering | An approval of another plan is copied into a run | `EVX-018` |
| Repudiation | Nobody knows who approved a change | `EVX-026`, only for operations over MCP. The command line records no person. |
| Information disclosure | A secret or an address leaks | `EVX-030` to `033`, closed schema. Secrets of an unknown shape in texts that the operator chose are not recognized. |
| Information disclosure | A reader guesses the content of a small input from its digest | Not prevented; the documentation says so. Digests let an auditor compare inputs. |
| Information disclosure | The export mentions runs of others | `EVX-016`: only the ID, and only when the plan record is missing or does not reveal its deployment |
| Denial of service | A huge document, or an operation that blocks an export | Limits in `EVX-017` and `EVX-052`; `EVX-013` never waits |
| Elevation of privilege | A project or an agent obtains a signature | `EVX-041`, `EVX-060`. An agent that runs commands under the account of the operator can sign like the operator. |
| Elevation of privilege | Trust in a signer of handovers also covers evidence | `EVX-051`; separate keys and policies |
