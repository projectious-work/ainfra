# Requirements

The words **MUST**, **MUST NOT**, and **MAY** are normative requirement levels.
File formats are defined by the schemas in [schemas/](schemas/). Commands,
codes, files, and the MCP tool are defined by
[interfaces.toml](interfaces.toml).

Terms: The *result* is the standard output of a run, as ainfra retained it. A
*target* is a place where a workload tool can deploy. The *handover* is the
directory that ainfra exports for such a tool.

## Contract

- **THO-001:** The schemas of this version replace the schemas of the same name
  in earlier specifications. `apiVersion` of configuration and policy stays
  `ainfra.projectious.work/v1`. A document that was valid before stays valid.
- **THO-002:** The binary MUST embed these schemas and serve them at
  `ainfra://schemas/v1/NAME`. `ainfra doctor environment` MUST list `"1"` and
  `"2"` in `standardOutputSchemaVersions`.
- **THO-003:** A workload tool MUST NOT need ainfra to read a handover: JSON,
  SHA-256, and Ed25519 are enough.

## Result version 2

- **THO-010:** A template MAY return standard output with `schema_version: "2"`.
  It has the `hosts` of version 1 with unchanged meaning and rules, and
  `targets`. Version 1 MUST stay supported and MUST NOT be reinterpreted as
  version 2.
- **THO-011:** Every reference MUST resolve: `credential`, `trust`, and
  `provider` name an entry in `references` of the same target. Every entry in
  `references` MUST be used.
- **THO-012:** A capability MUST have a matching endpoint, and an endpoint a
  matching capability:

  | Capability | Endpoint | Credential types | Trust types |
  |---|---|---|---|
  | `ssh`, `docker`, `podman` | `ssh` | `ssh-key`, `ssh-certificate` | `ssh-known-hosts`, `ssh-ca` |
  | `kubernetes` | `kubernetes` | `kubeconfig`, `bearer-token`, `client-certificate` | `x509-ca` |

- **THO-013:** The check for secret-shaped text that `ainfra@v1` applies to
  hosts MUST also cover every name and text in `targets`.
- **THO-014:** A result that violates its schema or `THO-011` to `013` MUST be
  refused with `AINFRA-E4101`, like any invalid result, when ainfra collects it.
- **THO-015:** Targets MUST NOT enter the generated inventory. The inventory of
  a version 2 result MUST equal the inventory of a version 1 result with the
  same hosts.
- **THO-016:** ainfra MUST take targets only from the result. It MUST NOT add to
  them from OpenTofu state, a provider, or the network.

## Export

- **THO-020:** `ainfra target export [DEPLOYMENT] --run RUN --to DIRECTORY` MUST
  export exactly the named run. `--run` and `--to` are required, and no word
  for the latest run is accepted.
- **THO-021:** Before exporting, ainfra MUST verify the deployment, lock,
  template, inputs, and run evidence like `ainfra output` does.
- **THO-022:** The run MUST be an apply run whose stages `apply` and `output`
  succeeded, and also `configure` and `configure-check` when the template has a
  playbook. A stage that was started and did not succeed, and missing evidence
  of `THO-034`, MUST be refused with `AINFRA-E7001`. A run that requires
  inspection MUST be refused with `AINFRA-E7005`, which takes precedence.
- **THO-023:** The run MUST be refused with `AINFRA-E7002` when a later apply or
  destroy of a deployment with the same name was started, whatever its outcome. ainfra can
  only see runs in its own run storage; the documentation MUST say so.
- **THO-024:** A version 1 result and a template with inventory mode `none` MUST
  give a successful result with `applicability: not-applicable` and the reason,
  and MUST NOT create the directory. For inventory mode `none` this takes
  precedence over `THO-022`.
- **THO-025:** The directory MUST contain exactly the files in `[[file]]`.
  `result.json` MUST have the bytes of the retained result. ainfra MUST create
  the directory with mode 0700 and its files with mode 0600, and it MUST appear
  complete or not at all. An existing destination, or a parent that does not
  exist, MUST be refused with `AINFRA-E7004`. The destination MUST NOT be
  inside the run storage or the deployment.
- **THO-026:** The first export MUST retain `target.json`, `provenance.json`,
  and the evidence manifest in the run. Every later export, and the MCP tool,
  MUST return the same bytes for these files. If a retained file no longer
  matches the digests in the statement, or the statement no longer matches the
  run, the export MUST be refused with `AINFRA-E7002`.
- **THO-027:** Export MUST NOT start OpenTofu or Ansible, contact a provider, or
  change the infrastructure or the authority of the run.

## Target description

- **THO-030:** `target.json` MUST depend only on the result, the deployment
  name and digest, and the run. `targets` MUST equal `targets` of the result.
- **THO-031:** `uri` MUST be `ainfra://DEPLOYMENT/runs/RUN`. `completedAt` is
  the end of the last stage in the statement, and `appliedAt` the end of the
  stage `apply`.

## Provenance

- **THO-032:** `provenance.json` MUST be an in-toto Statement v1. Its subjects
  MUST be the SHA-256 digests of `result.json` and `target.json`, in this order.
- **THO-033:** The predicate MUST contain the values recorded for this run:

  | Field | Value |
  |---|---|
  | `deployment`, `template`, `inputs` | From the plan record, inputs in recorded order |
  | `lock` | Digest of the bytes of `ainfra.lock`, verified by `THO-021` |
  | `plan` | Plan identity and intent, digest of the saved plan, digest of the plan record |
  | `run` | Run identity, operation, state, and times |
  | `stages` | One entry for each stage, in the order of execution |
  | `evidence` | Number of files and digest of the evidence manifest |

- **THO-034:** From this version on, ainfra MUST record for each stage, in
  private run evidence, its start and end, its state, the version and
  executable digest of ainfra, and the version and executable digest of the
  engine that it started. The stage `inventory` starts no engine. ainfra MUST
  NOT fill in these values later for a run that lacks them.
- **THO-035:** The evidence manifest MUST list every regular file of the run at
  the first export, sorted by path in byte order, each as
  `SHA256  RELATIVE-PATH` with a line feed. It excludes `workspace/`,
  `handover/`, and names that start with a dot. A symbolic link MUST be
  refused with `AINFRA-E7001`. The manifest itself MUST NOT be exported.
- **THO-036:** A handover MUST NOT contain a plan, state, input content, engine
  output, credential, credential binding, or a local path of the operator. The
  relative paths in `inputs` are the only paths.

## Signature

- **THO-040:** When the operator configures `targetHandover.signingProfile`,
  every CLI export MUST be signed, and an export that cannot be signed MUST
  fail with `AINFRA-E7003` and create nothing. Without it, exports are
  unsigned.
- **THO-041:** The setting names an entry of `credentialProfiles`. It is accepted
  only from the system file, the user file, or the file selected with
  `--config` or `AINFRA_CONFIG`, under the same conditions as the profiles: the
  file is outside the deployment and the template source, owned by the current
  user or root, and neither it nor its directory is writable by group or
  others. Violations give `AINFRA-E6003`. `ainfra doctor environment` MUST
  list the setting of a project file as rejected with `AINFRA-E2107`.
- **THO-042:** ainfra MUST obtain the key exactly as `deployment-credentials@v1`
  defines for that profile: the source, the checks of its files, the limits of
  8 bytes to 64 KiB, TLS, redaction, and the revocation of an obtained token.
  Line breaks inside the value are allowed, because no variable is set. This
  version changes nothing else about profiles. The provider `openbao`
  with the engine `dynamic` MUST be refused with `AINFRA-E7003`. Failures to
  obtain the value keep these codes: `AINFRA-E6002` unknown or invalid profile,
  `AINFRA-E6003` untrusted place or unsafe file, `AINFRA-E6004` `sops` missing
  or too old, `AINFRA-E6005` source failed, `AINFRA-E6008` token not revoked.
- **THO-043:** The value MUST be one PEM block `PRIVATE KEY` with an Ed25519 key
  in PKCS #8. ainfra MUST obtain it only after all other checks of the export
  passed, keep it only in memory, and never pass it to another program.
- **THO-044:** `provenance.dsse.json` MUST be a DSSE v1 envelope. Its payload
  MUST be the bytes of `provenance.json`, and its payload type
  `application/vnd.in-toto+json`. The signature is Ed25519 over the DSSE
  pre-authentication encoding. ainfra MUST write one signature with `keyid` set
  to `sha256:` and the SHA-256 digest of the DER public key.
- **THO-045:** Additional signatures MAY be added to the envelope by other
  tools. ainfra offers no command for this.

## Verification

- **THO-050:** `ainfra target verify DIRECTORY --policy FILE` MUST work without a
  deployment, run storage, network, or credential, and MUST change nothing.
- **THO-051:** The checks MUST run in this order, and the first failure decides
  the diagnostic:

  | # | Check | Diagnostic |
  |---|---|---|
  | 1 | The policy is valid. | `AINFRA-E7010` |
  | 2 | The directory has only the files in `[[file]]`, all of them regular files of at most 16 MiB, and each is valid against its schema. | `AINFRA-E7010` |
  | 3 | Both subject digests match the files. | `AINFRA-E7011` |
  | 4 | `target.json` agrees with `result.json` and with deployment, run, and times of the statement. | `AINFRA-E7011` |
  | 5 | The signatures satisfy `THO-053`. | `AINFRA-E7011` |
  | 6 | The policy lists the deployment. | `AINFRA-E7013` |
  | 7 | `completedAt` is not older than `maximumAge` and not more than 5 minutes in the future. | `AINFRA-E7012` |
  | 8 | Each capability in the policy is offered by at least one target. | `AINFRA-E7014` |

- **THO-052:** JSON with a duplicate member, an unknown field, or trailing data
  MUST be refused. `result.json` MUST also satisfy `THO-011` to `013`.
- **THO-053:** When the envelope exists and the policy has signers, the payload
  MUST equal `provenance.json`, and at least `threshold` different signers
  MUST have a valid signature. A signer counts once, and only when it is not
  revoked and the time of verification is not before `notBefore` and not after
  `notAfter`. `keyid` is only a hint. When the envelope is missing, or the
  policy has no signers, the handover counts as unsigned and MUST be refused
  unless the policy sets `unsigned: allow`.
- **THO-054:** A policy MUST be refused when a signer name or public key
  occurs twice, `threshold` exceeds the number of signers, or `notBefore` is
  not before `notAfter`. The policy file MUST be a regular file or a link to
  one, owned by the current user or root, not writable by group or others, and
  not inside the handover directory.
- **THO-055:** A success MUST report `trust` as `signed` or `unsigned` and the
  names of the counted signers. Text output and documentation MUST say that
  verification confirms what the producer recorded, and not that the
  infrastructure still exists unchanged.

## MCP

- **THO-060:** The tool `ainfra.target.export` MUST apply `THO-021` to `024`,
  `026`, and `027`. It returns the content of `target.json` and the digests,
  and writes only the retained files. It MUST NOT accept a destination, obtain
  a key, or sign.
- **THO-061:** The tool belongs to the capability `planning`, needs an exact run,
  and needs no approval, because it changes no infrastructure and gives no
  authority.
- **THO-062:** CLI and MCP documentation MUST show the same order: deploy,
  export, verify, and then the plan of the workload tool. They MUST name the
  infrastructure run separately from a later workload run.

## Template and documentation

- **THO-070:** The Hetzner Kubernetes baseline MUST return version 2 with one
  target `cluster`: capability `kubernetes`, the private address of the first
  control-plane server with port 6443, the credential `cluster-admin` of type
  `kubeconfig`, the trust `cluster-ca` of type `x509-ca`, and the platforms of
  the servers that run workloads.
- **THO-071:** The documentation MUST tell a workload tool how to verify a
  handover without ainfra, how the operator creates, stores, rotates, and
  revokes a signing key, and that a workload tool can also use a target that
  has no handover.
- **THO-072:** The files in `examples/handover/` and `fixtures/handover/` are
  conformance cases for workload tools. ainfra MUST pass them.

## Not supported in this version

Targets of a deployment without hosts; operating systems other than Linux;
resolving a credential or trust reference; keyless signing, transparency logs,
and hardware attestation; signing through MCP; checking live infrastructure.
Documentation MUST NOT claim support for anything in this section.

## Security and data

### Data

| Data | Class | Handling and retention |
|---|---|---|
| Signing key | restricted | At rest only in the source of the profile. Memory of ainfra during one export. Never in arguments, files, results, or logs. |
| Handover | internal | Private files of the operator. It contains addresses, user names, and digests, but no secret. The operator deletes it; ainfra never does. |
| Retained documents and manifest | internal | Owner-only run evidence, kept and deleted with the run. |
| Policy | internal | File of the consumer. Its public keys are not secret, but its integrity decides trust. |

The signing key needs no provider rights. ainfra does not limit its life: the
operator rotates it, and the policy ends trust with `notAfter` or `revoked`.

### Trust boundaries and access

| Boundary | Authentication and authorization |
|---|---|
| Template to ainfra | None. The result is untrusted and closed by schema. |
| Operator configuration to ainfra | File owner and permissions (`THO-041`). |
| Handover to its consumer | Ed25519 signature and digests; the policy authorizes signers and deployments. |
| MCP client to ainfra | The capability `planning`. The client receives no signature and no path. |

Cryptography: Ed25519 for signatures and SHA-256 for digests, both allowed by
the company table. TLS applies to the source of the key as the profile defines.
A handover is not encrypted; the operator chooses the transport.

Not applicable, because ainfra is a local program of one user: tenant
boundaries, passwords for test access (`SDC-005`), and a key store
(`SDC-021`), since the key stays in the source that the operator chose.

### Threats

| STRIDE | Threat | Control |
|---|---|---|
| Spoofing | Somebody else produces a handover | `THO-053` |
| Spoofing | A deployment of the same signer is passed off as another | `THO-051`, check 6 |
| Tampering | An address is changed on the way | `THO-032`, `THO-044`, `THO-051` |
| Tampering | The signature is removed | Refused unless the policy allows unsigned handovers (`THO-053`) |
| Tampering | An old handover is used again | `maximumAge`. A run replaced within that time is not detected by the consumer; `THO-023` protects only the export. |
| Repudiation | Nobody knows who made the claim | Signer names in the result; plan and evidence digests |
| Information disclosure | A secret leaks through a target | `THO-013`, `THO-036`, closed schemas |
| Information disclosure | The signing key leaks | `THO-043`; no plaintext file is accepted as setting |
| Denial of service | A huge or deeply nested document | Size limit in `THO-051`, limits in the schemas |
| Elevation of privilege | A project or an agent obtains a signature | `THO-041`, `THO-060`. An agent that runs commands under the account of the operator can sign like the operator. |
| Elevation of privilege | A consumer treats the handover as permission | `THO-055`; the handover contains only names of credentials |
