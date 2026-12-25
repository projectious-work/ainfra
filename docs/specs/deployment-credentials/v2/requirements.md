# Requirements

The words **MUST**, **MUST NOT**, and **MAY** are normative requirement levels.
File formats are defined by the schemas in [schemas/](schemas/). Result fields,
codes, checks, and the OpenBao protocol are defined by
[interfaces.toml](interfaces.toml).

## Contract

- **DCRED-001:** The schemas of this version replace the schemas of the same
  name in `ainfra@v1`. The schemas `config` and `machine-output` also contain
  the additions of `target-handover@v1` without a change. `apiVersion` stays
  `ainfra.projectious.work/v1`, and the plan record keeps `schemaVersion: 1`. A document without the new fields stays
  valid and needs no migration.
- **DCRED-002:** The binary MUST embed these schemas and serve them at the
  existing addresses `ainfra://schemas/v1/NAME`.

## Slots

- **DCRED-005:** A template MAY declare slots in `spec.credentials`. Each slot
  MUST name its lifecycle phases, one consuming engine, and one delivery.
- **DCRED-006:** Slot names MUST be unique within a template. Delivery
  destinations MUST be unique within an engine.
- **DCRED-007:** A phase MUST give its slots to exactly these child processes:

  | Phase | Engine | Child processes |
  |---|---|---|
  | `init` | `tofu` | `tofu init` with the configured backend |
  | `plan` | `tofu` | `tofu plan` with either intent, and `tofu show` |
  | `apply` | `tofu` | `tofu apply` of an apply plan |
  | `output` | `tofu` | `tofu output` |
  | `destroy` | `tofu` | `tofu apply` of a destroy plan |
  | `configure` | `ansible` | Ansible Runner, normal and check mode |

  Every other child, including version queries, validation, doctor, and
  authoring, MUST NOT receive a credential.
- **DCRED-008:** A destination MUST be refused when it is reserved. Reserved
  are, regardless of letter case: `HOME`, `PATH`, `SHELL`, `ENV`, `BASH_ENV`,
  `IFS`, `TMPDIR`, `LANG`, `SSL_CERT_FILE`, `SSL_CERT_DIR`, `NODE_OPTIONS`; names
  starting with `LC_`, `LD_`, `DYLD_`, `PYTHON`, `PERL`, `GIT_`, `ANSIBLE_`,
  `AINFRA_`, or `TF_`; and names ending in `_PROXY`. Exceptions are
  `TF_TOKEN_*`, `TF_HTTP_USERNAME`, and `TF_HTTP_PASSWORD`.
- **DCRED-009:** When a template declares at least one slot, its engines MUST
  receive only declared credentials. When it declares none, ainfra MUST keep
  the behavior of `ainfra@v1` and pass `HCLOUD_TOKEN` to OpenTofu if it is set.

## Bindings and profiles

- **DCRED-010:** A deployment binds slots to profile names in
  `spec.credentialBindings`. A binding for an undeclared slot MUST be refused.
- **DCRED-011:** An apply plan needs the slots of `init`, `plan`, `apply`, and
  `output`, and also of `configure` when the template declares an inventory. A
  destroy plan needs the slots of `init`, `plan`, and `destroy`. Planning MUST
  refuse a needed slot that has no binding, also when the operator intends to
  run only a part of the lifecycle. A later command needs the slots of the
  phases that it runs.
- **DCRED-012:** Profiles MUST come only from the system file, the user file, or
  the file selected with `--config` or `AINFRA_CONFIG`. A file that contains
  profiles MUST be outside the deployment and the template source. It MUST be
  owned by the current user or root, and neither the file nor its directory may
  be writable by group or others.
- **DCRED-013:** A profile defined in several layers MUST be taken completely
  from the highest layer. Fields MUST NOT be merged.
- **DCRED-014:** Lifecycle commands and `ainfra doctor deployment` MUST refuse a
  violation of `DCRED-012` with `AINFRA-E6003`. `ainfra doctor environment` MUST
  list `credentialProfiles` of a project file in `rejectedProjectSettings` with
  `AINFRA-E2107`, as `ainfra@v1` defines for other prohibited settings.
- **DCRED-015:** An MCP request, template, or deployment MUST NOT select a
  provider, address, path, file, or executable.

## Sources

- **DCRED-020 (`environment`):** ainfra MUST read the named variable from its
  own environment. An unset or empty variable is an acquisition failure.
- **DCRED-021 (`sops`):** ainfra MUST run the `sops` executable, version 3.9.0
  or later, without a shell as `sops decrypt --output-type json FILE`. It MUST
  read at most 8 MiB of output, only into memory, select the value at `key`,
  and discard the rest. A name in `key` selects a member of a mapping and a
  number an element of a list. A missing value, or a value that is not a
  string, is an acquisition failure. The child MUST be stopped after 60
  seconds.
- **DCRED-022 (`sops`):** The child MUST receive only `HOME`, `PATH`,
  `GNUPGHOME`, `XDG_CONFIG_HOME`, `SSL_CERT_FILE`, `SSL_CERT_DIR`, and variables
  listed in the profile field `passEnvironment`.
- **DCRED-023 (`sops`):** ainfra MUST compute the digest of the encrypted file
  before and after decryption and fail when they differ.
- **DCRED-064 (`vault`):** The provider `vault` reads from HashiCorp Vault. It
  has the profile fields, operations, and rules of `openbao`, and `openbao` in
  this specification also means `vault`, unless a rule names both. The two
  names MUST NOT be treated as equal: a changed provider name is a changed
  authority (`DCRED-041`).
- **DCRED-024 (`openbao`):** ainfra MUST use HTTPS with TLS 1.2 or later and
  certificate verification. `caFile` replaces the system roots. Plain HTTP is
  accepted only for `127.0.0.0/8`, `::1`, and `localhost`. ainfra MUST NOT
  follow redirects and MUST NOT use a proxy.
- **DCRED-025 (`openbao`):** ainfra MUST use the operations in
  `[openbao.operations]`. Each request MUST time out after 10 seconds. Requests
  that read MUST be repeated at most twice, after a connection error or a
  status of 500 or higher. Login, renewal, and revocation follow the same rule.
- **DCRED-026 (`openbao`):** With `auth.method: token-file`, ainfra MUST read
  the token from the file at every acquisition. With `auth.method: jwt`, it
  MUST log in with the role and the JWT read from `auth.jwtFile`. A login that
  returns a batch token is an acquisition failure, because such a token cannot
  be revoked.
- **DCRED-027 (`openbao`):** ainfra MUST read `field` from the KV version 2
  secret or from the dynamic secret at `path`, as selected by `engine`. A
  missing field, or a field that is not a string, is an acquisition failure.
  Within one acquisition, profiles that differ only in `field` and
  `minimumLifetime` MUST share one login, one read, and one lease, so that
  their values belong together. The largest `minimumLifetime` applies.
- **DCRED-028:** A value MUST have between 8 bytes and 64 KiB and MUST NOT
  contain a NUL byte. For `environment` delivery, one trailing line break is
  removed and any other line break is refused.
- **DCRED-029:** The files of a profile (`file`, `caFile`, `tokenFile`,
  `jwtFile`) MAY be symbolic links. The target MUST be a regular file that is
  owned by the current user or root and that group and others cannot write. A
  token file MUST also not be readable by others. A token or JWT file MUST
  have at most 64 KiB, a CA file at most 1 MiB, and a SOPS file at most 8 MiB.
  ainfra MUST check this at every acquisition.

- **DCRED-065 (`aws-sts`, `google-secret-manager`):** `DCRED-024` and the time
  limit and repetitions of `DCRED-025` also apply to these providers. ainfra
  MUST use the operations in `[aws_sts]` and `[google_secret_manager]`. It MUST
  read the JWT from `jwtFile` at every acquisition, under the rules of
  `DCRED-029`. An empty JWT, or one with white space inside, is an acquisition
  failure.
- **DCRED-066 (`aws-sts`):** ainfra MUST request temporary credentials for
  `roleArn` with the session name `sessionName` and the lifetime `duration`. An
  answer without a complete credential, issuer, or subject, or whose principal
  is not `roleArn` with `sessionName`, is an acquisition failure. `duration`
  MUST be between 15 minutes and 12 hours and longer than `minimumLifetime`.
- **DCRED-067 (`aws-sts`):** `field` selects one of the three parts of the
  credential. The sharing rule of `DCRED-027` applies, so that the parts belong
  to one session.
- **DCRED-068 (`google-secret-manager`):** ainfra MUST exchange the JWT for an
  access token. If `serviceAccount` is set, it MUST use this token only to
  request an access token of that service account with a lifetime of 300
  seconds. It MUST then read the secret version once. The complete payload is
  the value; a payload that is not valid UTF-8 is an acquisition failure.
- **DCRED-069 (`google-secret-manager`):** ainfra MUST compare the payload with
  its CRC32C checksum, and the secret name and a numbered version in the answer
  with the profile. A difference is an acquisition failure.
- **DCRED-070 (`google-secret-manager`):** ainfra MUST take issuer and subject
  from the claims `iss` and `sub` of the JWT, only after the exchange accepted
  this JWT. A JWT without them is an acquisition failure. ainfra MUST NOT treat
  the claims as a verification of its own.

## Acquisition and delivery

- **DCRED-030:** ainfra MUST acquire a credential only for an operation that
  needs it, and only after every check that needs no credential has passed. It
  MUST acquire once per phase: the child processes of one phase in
  `DCRED-007` share the values, the lease, and the delivered files. The phase
  ends with its last child process.
- **DCRED-031:** While planning, ainfra MUST also resolve authority and version
  of the needed slots that planning itself does not deliver. Such a check, and
  the first check of `DCRED-033`, MUST NOT deliver a value. For `dynamic` it
  consists of login and lookup and MUST NOT read the path. For `aws-sts` it
  consists of one request with a lifetime of 15 minutes, whose credentials MUST
  be discarded. The value, and a
  token that ainfra obtained, MUST be discarded and revoked before the next
  engine starts.
- **DCRED-032:** Through MCP, ainfra MUST acquire and compare credentials before
  it consumes the approval.
- **DCRED-033:** Deploy MUST check and compare the credentials of all its
  phases before `tofu apply` starts, and MUST acquire and compare the
  credentials of `output` and `configure` directly before these stages.
- **DCRED-034:** A failure before the first engine starts MUST leave the plan
  and the approval usable. A failure at a later stage MUST record that stage as
  failed and require inspection.
- **DCRED-035:** `environment` delivery MUST set the value only for the child
  processes of `DCRED-007`.
- **DCRED-036:** `file` delivery MUST write the value to a new file with mode
  0600 in a new directory with mode 0700 and set the destination variable to
  its path. The directory MUST be below `XDG_RUNTIME_DIR` when that directory
  is owned by the current user with mode 0700, and otherwise below the run
  storage. It MUST NOT be in the run workspace or the deployment.
- **DCRED-037:** ainfra MUST remove delivered files when the phase ends, after
  success, failure, cancellation, and a handled signal.
- **DCRED-038:** The owning process MUST keep a lock on the delivery directory.
  A directory whose lock can be acquired is stale. The next command that
  delivers a credential MUST remove stale directories. `ainfra doctor
  environment` MUST report them and remove them only with `--reconcile`.
- **DCRED-039:** ainfra MUST redact every acquired value, OpenBao token, Google
  access token, and JWT from field values of diagnostics, results, and logs, and from rendered engine
  output. It MUST also redact these forms of them: standard and URL-safe base64
  with and without padding, percent-encoding in either letter case, and JSON
  string escaping. A longer match takes precedence. Raw engine evidence keeps
  the rules of `ainfra@v1`.

## Plan binding

- **DCRED-040:** The plan record of a template with slots MUST contain
  `credentials` with exactly one entry for every slot that the plan needs
  (`DCRED-011`). The list MAY be empty. The field `policies` of an OpenBao entry
  is the sorted union, without duplicates, of the token policies and the
  identity policies. An entry MUST NOT contain the value or anything derived from it.
- **DCRED-041:** Apply, destroy, configure, output, and deploy MUST compare the
  current entry of every slot they use with the recorded one. A difference in
  any field except `version` MUST stop the operation with `AINFRA-E6006` before
  the affected engine starts.
- **DCRED-042:** A difference in `version` MUST stop the operation in the same
  way. The only exceptions are, with `allowRotation: true`, an `openbao` profile
  whose recorded and current `entityId` are equal and not empty, and a
  `google-secret-manager` profile with `version: latest`.
- **DCRED-071:** The entry of an `aws-sts` source MUST contain the role ID that
  AWS returned, so that a role that was deleted and created again is a changed
  authority. The entry of a `google-secret-manager` source MUST contain the
  secret name from the answer, with the project as Google returned it.
- **DCRED-043:** The authority of a native source MUST be reported as
  `operator-managed`. ainfra MUST NOT claim that it verified it.
- **DCRED-044:** A plan record without the field `credentials` MUST stay valid
  for a template without slots, and MUST be refused with exit code 5 for a
  template with slots.
- **DCRED-045:** The entry of a SOPS source MUST contain version and digest of
  the `sops` executable, and a change MUST stop the operation like a change of
  authority.

## Lifetime

- **DCRED-072:** A credential of `aws-sts` ends at the earlier one of the
  returned expiration and the request time plus the requested lifetime.
  `DCRED-051` and `DCRED-053` apply to it. ainfra MUST NOT renew it, because a
  running engine cannot receive a new value.
- **DCRED-073:** AWS and Google offer no operation to revoke the credentials and
  access tokens that ainfra obtains. ainfra MUST discard them from its memory
  when the acquisition or the phase ends. This is not a failed revocation in
  the sense of `DCRED-055`.
- **DCRED-050:** For `kv-v2`, a token that ainfra obtained MUST be revoked
  directly after the read. `DCRED-051` to `053` do not apply.
- **DCRED-051:** For `dynamic`, the lifetime is the shorter one of the lease
  and the token that issued it. A token without expiry does not limit it. When
  the lifetime ends before `minimumLifetime` and renewal does not reach it,
  ainfra MUST stop before the engine starts. `minimumLifetime` MUST be at least
  2 minutes; the default is 15 minutes.
- **DCRED-052:** While the phase runs, ainfra MUST renew the lease, and a token
  that it obtained itself, when two thirds of the lifetime have passed. It
  MUST NOT renew a token read from a file. Instead, it MUST repeat the lookup
  of that token at the same time, and again before it interrupts a child, and
  use the current `ttl`.
- **DCRED-053:** When less than one minute of the lifetime remains, for any reason,
  ainfra MUST interrupt the child, wait at least 30 seconds before it kills
  it, and require inspection. While planning, it MUST discard the run instead
  and fail with `AINFRA-E6005`.
- **DCRED-054:** After the phase ends, ainfra MUST revoke a token that it
  obtained itself, which also revokes the leases of that token. With a token
  read from a file, it MUST revoke the lease with `sync: true` and MUST NOT
  revoke the token.
- **DCRED-055:** A failed removal or revocation MUST be reported with
  `AINFRA-E6008` and `ok: false`, and no further engine may start:
  - Before the first engine, the operation stops and `DCRED-034` applies.
  - Between two phases of planning, the run is discarded and no plan is
    published.
  - Between two stages of deploy, the next stage is recorded as failed and
    inspection is required.
  - After the last engine, `executionOutcome` stays unchanged, and a plan is
    still published.
- **DCRED-056:** When several failures occur, the exit code MUST be the first
  that applies of: 6, 5, 4, 3, 2, 1. `AINFRA-E6007`
  replaces `AINFRA-E0006`; every other diagnostic is listed.

## Inspection

- **DCRED-060:** `ainfra doctor deployment` and `ainfra doctor environment` MUST
  perform the checks in `[[doctor_check]]` without acquiring a value.
- **DCRED-059:** Each refusal MUST use exactly the diagnostic in this table, in
  lifecycle commands, MCP tools, and doctor. The exit codes are defined in
  `[[diagnostic]]`.

  | Refusal | Diagnostic |
  |---|---|
  | Schema violation in `spec.credentials` or `spec.credentialBindings`, reserved or duplicate destination, duplicate slot, unknown slot in a binding, needed slot without binding | `AINFRA-E6001` |
  | Unknown bound profile. Also in an unbound profile: schema violation, `minimumLifetime` below 2 minutes, `duration` against `DCRED-066`, HTTP to a remote address | `AINFRA-E6002` |
  | Untrusted place of profiles (`DCRED-012`), unsafe owner, type, permissions, or size of a file (`DCRED-029`) | `AINFRA-E6003` |
  | `sops` missing or too old | `AINFRA-E6004` |
  | Missing file, unset variable, unacceptable value, timeout, changed file during decryption, or any other failure of the source | `AINFRA-E6005` |
  | Different authority or version, or a plan record without `credentials` for a template with slots | `AINFRA-E6006` |

  Other schema violations keep the behavior of `ainfra@v1`. In `ainfra doctor
  environment`, `DCRED-014` takes precedence. Doctor reports the code in a
  finding and keeps the exit status rules of `ainfra@v1`.
- **DCRED-061:** The MCP resource `ainfra://credentials/v1` MUST equal the
  content of `examples/credential-capabilities.json`. It lists no configured
  profile.
- **DCRED-062:** The Hetzner Kubernetes baseline MUST declare the slot
  `hcloud-api` for the phases `plan`, `apply`, and `destroy`. Its documentation
  MUST state the minimum token scope, the direct-tool equivalent, expiry, and
  teardown.
- **DCRED-063:** The operator documentation MUST state that an OpenBao source
  must not be a resource of the deployment that uses it (`AINFRA-CRED-013`).
  ainfra cannot check this. It MUST also list the OpenBao policy paths that
  ainfra needs, including `sys/leases/revoke` for a dynamic secret with a token
  file, and state that values shorter than 8 bytes, such as short user names,
  cannot be delivered.
- **DCRED-074:** The operator documentation MUST also state for `aws-sts` and
  `google-secret-manager` the permissions that the identity needs, that the
  obtained credentials cannot be revoked and when they end, and that `duration`
  must cover the longest phase. It MUST show how to deliver the three parts of
  an AWS credential.

## Not supported in this version

Delivery through a pipe, standard input, a socket that ainfra opens, or a
provider API; OpenBao and Vault login methods other than token file and JWT;
AWS and Google identities other than a JWT; regional secrets of Google Secret
Manager; AWS Secrets Manager and Azure Key Vault. Of the SOPS key types, age,
AWS KMS, and the transit engine of Vault are tested, the last two against
simulations. Others may work through `passEnvironment`.
Documentation MUST NOT claim support for anything in this section.

## Security and data

### Data

| Data | Class | Handling and retention |
|---|---|---|
| Credential value, OpenBao token, Google access token, JWT | restricted | Memory of the ainfra process and of the consuming child. With `file` delivery also in a private file until the phase ends. Never in arguments, configuration, records, results, or logs. |
| Profile (address, path, role, file names) | internal | Operator configuration. Results in text, JSON, and MCP contain no field of a profile. A diagnostic message MAY name the slot, the profile, and the provider, and nothing else. |
| Plan binding (authority and version) | internal | Owner-only run evidence, kept and deleted with the run. |

A credential needs only the provider rights that the template documents
(`DCRED-062`). Its expiry is the provider's; for dynamic secrets see
`DCRED-051`, for `aws-sts` `DCRED-072`. Google access tokens end after 300
seconds for a service account and otherwise after at most one hour. Google
Secret Manager accepts only tokens with the scope `cloud-platform`; the
permissions of the identity limit what such a token can do.

### Trust boundaries and access

| Boundary | Authentication and authorization |
|---|---|
| Template and deployment to ainfra | None. Both are untrusted and can only name slots and profiles. |
| Operator configuration to ainfra | File owner and permissions (`DCRED-012`, `DCRED-029`). |
| ainfra to OpenBao | TLS server certificate; token or JWT. OpenBao policies decide what the identity may read. |
| ainfra to AWS and Google | TLS server certificate; JWT of an identity provider that the cloud account trusts. The trust policy and the permissions there decide what the identity may use. |
| ainfra to `sops` and engines | Executable digest; explicit environment. |
| MCP client to ainfra | The approval of `ainfra@v1`. No request can influence a source. |

Cryptography: TLS 1.2 or later for every service and SHA-256 for digests of
encrypted files and executables. ainfra implements no decryption; SOPS does.
CRC32C only detects transfer errors and has no security purpose. ainfra does not
verify signatures of a JWT; the receiving service does.
A delivered file is plaintext. It lies in the memory-backed runtime directory
of the user where one exists; otherwise the operator must provide disk
encryption for the run storage, and the documentation MUST say so.

Not applicable, because ainfra is a local program of one user: tenant
boundaries, passwords for test access (`SDC-005`), and a key store
(`SDC-021`), since ainfra owns no key. The delivery
directory is temporary and must be excluded from backups (`SDC-014`); the
documentation MUST say so.

### Threats

| STRIDE | Threat | Control |
|---|---|---|
| Spoofing | A false server collects tokens or identities | `DCRED-024`, `DCRED-065` |
| Spoofing | Another role or secret answers than the one requested | `DCRED-066`, `DCRED-069` |
| Tampering | A template or deployment redirects a slot to another secret | `DCRED-012`, `DCRED-015` |
| Tampering | A template injects code through a destination variable | `DCRED-008` |
| Tampering | Another credential is used after review | `DCRED-041`, `DCRED-042`; not detectable for native sources (`DCRED-043`) |
| Repudiation | Nobody knows which authority was used | `DCRED-040` |
| Information disclosure | A value leaks into output | `DCRED-039`; values never enter arguments |
| Information disclosure | A value stays on disk after a crash | `DCRED-036`, `DCRED-038` |
| Information disclosure | A provider or template reads the value it was given | Not preventable: OpenTofu providers and Ansible run the template's code. Approve only templates you would run and use narrowly scoped credentials. |
| Denial of service | A source hangs or a lease ends during apply | `DCRED-021`, `DCRED-025`, `DCRED-051` to `053` |
| Information disclosure | An AWS session stays valid after the phase | Not preventable; `duration` limits it (`DCRED-073`) |
| Elevation of privilege | Rotation widens the authority | `DCRED-041`, `DCRED-042` |
