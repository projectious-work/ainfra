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

## Export

- **EVX-010:** `ainfra evidence export [DEPLOYMENT] --to DIRECTORY` MUST export
  every run of the deployment. With one or more `--run RUN` it MUST export
  exactly these runs. `--to` is required. A repeated run ID MUST be refused with
  `AINFRA-E7101`. No word for the latest run is accepted.
- **EVX-011:** A run belongs to the deployment when its plan record contains the
  name of the deployment. ainfra can only see runs in its own run storage; the
  documentation MUST say so.
- **EVX-012:** Export MUST work for runs in every state, and also when the
  template, the lock, or the inputs changed or are missing. It needs only a
  valid `ainfra.yaml`.
- **EVX-013:** Export MUST NOT start OpenTofu or Ansible, contact a provider, or
  change the run storage or the deployment. It MUST hold the operation lock of
  the deployment while it reads, so that no stage changes a run meanwhile.
- **EVX-014:** The directory MUST contain exactly the files in `[[file]]`.
  ainfra MUST create it with mode 0700 and its files with mode 0600, and it MUST
  appear complete or not at all. An existing destination, a parent that does not
  exist, and a destination inside the run storage or the deployment MUST be
  refused with `AINFRA-E7102`.
- **EVX-015:** Without `--run`, a run that cannot be described MUST be listed in
  `unreadableRuns` with one reason of `EVX-016`. A run named with `--run` that
  does not exist, belongs to another deployment, or cannot be described MUST be
  refused with `AINFRA-E7101`. An export without any described run MUST be
  refused with `AINFRA-E7101`.
- **EVX-016:** The reasons are, and the first that applies counts:

  | Reason | Meaning |
  |---|---|
  | `no-plan-record` | There is no plan record. Planning did not finish. The run could belong to another deployment. |
  | `invalid-record` | The plan record, run record, plan summary, or an approval cannot be read or has an unsupported value. |
  | `invalid-events` | The events or the tools of the stages cannot be read. |
  | `invalid-evidence` | The files of the run cannot be listed, for example because of a symbolic link. |

  Without `--run`, a run whose readable plan record names another deployment
  MUST NOT be mentioned.

## Evidence

- **EVX-020:** `evidence.json` MUST be an in-toto Statement v1 with the predicate
  type of `[statement]`. It has one subject for each described run, in the order
  of `runs`: the name `runs/RUN/evidence.sha256` and the SHA-256 digest of the
  evidence manifest of that run.
- **EVX-021:** The evidence manifest MUST list every regular file of the run,
  sorted by path in byte order, each as `SHA256  RELATIVE-PATH` with a line
  feed. It excludes `workspace/`, `handover/`, and names that start with a dot.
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

- **EVX-023:** Each run MUST contain the values recorded for it:

  | Field | Value |
  |---|---|
  | `id`, `intent`, `plannedAt` | From plan record and run record |
  | `outcome` | See `EVX-024` |
  | `deploymentDigest`, `template`, `inputs` | From the plan record |
  | `plan.digest`, `plan.engine`, `plan.changes` | Digest of the saved plan, OpenTofu, and the number of changes |
  | `plan.recordDigest` | Digest of the plan record |
  | `plan.unchanged` | Whether the saved plan still has the recorded digest |
  | `approvals` | See `EVX-026` |
  | `stages` | See `EVX-025` |
  | `evidence` | Number of files and digest of the evidence manifest |

- **EVX-024:** `outcome` is the first that applies, using the last state of each
  operation: `planned` without a stage; `unknown` when a state is `started`,
  `cancelled`, or `inspection-required`; `failed` when a state is `failed`;
  otherwise `succeeded`. Text output and documentation MUST say that
  `succeeded` covers the stages that ran, which can be fewer than a complete
  deployment has.
- **EVX-025:** `stages` MUST contain every execution of a stage in the order of
  its first event, also repeated and failed ones: operation, last state, start,
  end, exit code, ainfra, and engine, as far as they were recorded. A value that
  was not recorded MUST be missing. ainfra MUST NOT fill it in.
- **EVX-026:** `approvals` MUST contain each recorded approval: its ID,
  operation, caller, issuer, time of recording, and time of expiry. An empty
  list means that no approval was recorded. It MUST NOT be described as a
  missing permission.

## Sanitization

- **EVX-030:** An export MUST NOT contain a plan, state, input content, engine
  output, name or address of a host or resource, credential, credential
  binding, or a local path of the operator. The relative paths in `inputs` are
  the only paths of the deployment. Fields outside the schema MUST NOT appear.
- **EVX-031:** `template.source` of a Git source MUST NOT contain user
  information or the value of a sensitive query parameter. A local source MUST
  be exported as `local`, without its path.
- **EVX-032:** Text that has the shape of a secret MUST be replaced with
  `<redacted>` in every text that is not a digest, a time, or a fixed word.
- **EVX-033:** The correlation ID of an approval MUST NOT be exported, because
  its content is chosen freely by the caller.

## Signature

- **EVX-040:** When the operator configures `evidenceExport.signingProfile`,
  every CLI export MUST be signed, and an export that cannot be signed MUST fail
  with `AINFRA-E7103` and create nothing. Without it, exports are unsigned.
- **EVX-041:** The setting names an entry of `credentialProfiles`. It is accepted
  only from the system file, the user file, or the file selected with
  `--config` or `AINFRA_CONFIG`: the file is outside the deployment and the
  template source, owned by the current user or root, and neither it nor its
  directory is writable by group or others. Violations give `AINFRA-E6003`.
  `ainfra doctor environment` MUST list the setting of a project file as
  rejected with `AINFRA-E2107`. It is independent of `targetHandover`, and MAY
  name the same profile.
- **EVX-042:** The value MUST be one PEM block `PRIVATE KEY` with an Ed25519 key
  in PKCS #8, of 8 bytes to 64 KiB. ainfra MUST obtain it only after all other
  checks of the export passed, keep it only in memory, and never pass it to
  another program. The provider `openbao` with the engine `dynamic` MUST be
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
- **EVX-051:** The policy is a `TargetPolicy`, so that a recipient keeps one list
  of trusted signers. `capabilities` MUST be refused here with
  `AINFRA-E7110`, because evidence has none.
- **EVX-052:** The checks MUST run in this order, and the first failure decides
  the diagnostic:

  | # | Check | Diagnostic |
  |---|---|---|
  | 1 | The policy is valid. | `AINFRA-E7110` |
  | 2 | The directory has only the files in `[[file]]`, all of them regular files of at most 16 MiB, and each is valid against its schema. | `AINFRA-E7110` |
  | 3 | The subjects equal the runs and the digests in `evidence`. | `AINFRA-E7110` |
  | 4 | The signatures satisfy `EVX-054`. | `AINFRA-E7111` |
  | 5 | The policy lists the deployment. | `AINFRA-E7113` |
  | 6 | `exportedAt` is not older than `maximumAge` and not more than 5 minutes in the future. | `AINFRA-E7112` |

- **EVX-053:** JSON with a duplicate member, an unknown field, or trailing data
  MUST be refused. Run IDs MUST be sorted and MUST NOT repeat, also between
  `runs` and `unreadableRuns`.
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

- **EVX-060:** The tool `ainfra.evidence.export` MUST return the statement for
  one exact run of the bound deployment under `EVX-011` to `013`, `015`, and
  `020` to `033`. It MUST NOT accept a destination, obtain a key, sign, or write
  anything.
- **EVX-061:** The tool only reads. It needs a session that is bound to a
  deployment, but no capability and no approval.

## Documentation

- **EVX-070:** The documentation MUST explain what an export contains and leaves
  out, that names in approvals can be personal data, how to sign, and how to
  verify with and without ainfra.
- **EVX-071:** The cases in `[[case]]` are conformance cases for other
  verifiers. ainfra MUST pass them.

## Not supported in this version

A filter by time; exports over several deployments; approved writes that have no
run, such as template locks and reconciliation; the account that used the
command line; engine events and error messages; signing through MCP; detecting
that a run was deleted. Documentation MUST NOT claim support for anything in
this section.

## Security and data

### Data

| Data | Class | Handling and retention |
|---|---|---|
| Signing key | restricted | At rest only in the source of the profile. Memory of ainfra during one export. Never in arguments, files, results, or logs. |
| Export | internal | Private files of the operator. Names in approvals can be personal data. The operator gives it only to recipients who need it, and deletes it; ainfra never does. |
| Run storage | confidential | Read only. Nothing is added. |
| Policy | internal | File of the recipient. Its public keys are not secret, but its integrity decides trust. |

### Trust boundaries and access

| Boundary | Authentication and authorization |
|---|---|
| Run storage to ainfra | File owner and permissions. Every record is decoded strictly, and only fields of the schema leave it. |
| Operator configuration to ainfra | File owner and permissions (`EVX-041`). |
| Export to its recipient | Ed25519 signature; the policy authorizes signers and deployments. |
| MCP client to ainfra | The client reads one run of the deployment to which the operator bound the session. |

Cryptography: Ed25519 for signatures and SHA-256 for digests, both allowed by
the company table. An export is not encrypted; the operator chooses the
transport.

Not applicable, because ainfra is a local program of one user: tenant
boundaries, passwords for test access, and a key store, since the key stays in
the source that the operator chose.

### Threats

| STRIDE | Threat | Control |
|---|---|---|
| Spoofing | Somebody else produces an export | `EVX-054` |
| Spoofing | A target handover is passed off as evidence, or the reverse | Different predicate types and closed schemas |
| Tampering | A run is changed or removed on the way | `EVX-043`, `EVX-052` |
| Tampering | A run is changed in the run storage after the export | The digest in `evidence` no longer fits (`EVX-021`) |
| Tampering | A run is deleted before the export | Not detected; the documentation says so |
| Repudiation | Nobody knows who approved a change | `EVX-026` |
| Information disclosure | A secret or an address leaks | `EVX-030` to `033`, closed schema |
| Information disclosure | The export mentions runs of others | `EVX-016`; only the ID of a run without a plan record |
| Denial of service | A huge document | 16 MiB limit in export and verification |
| Elevation of privilege | A project or an agent obtains a signature | `EVX-041`, `EVX-060` |
