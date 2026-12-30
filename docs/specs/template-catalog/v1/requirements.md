# Requirements

The words **MUST**, **MUST NOT**, and **MAY** are normative requirement levels.
File formats are defined by the schemas in [schemas/](schemas/). Commands,
codes, files, and the MCP tool are defined by
[interfaces.toml](interfaces.toml).

Terms: A *catalog* is the list of template versions of one publisher. An
*entry* is one version in it. The *source file* is what the publisher writes.
The *policy* belongs to the consumer of a catalog.

## Contract

- **TCA-001:** The schemas of this version replace the schemas of the same name
  in earlier specifications. A document that was valid before stays valid.
- **TCA-002:** The binary MUST embed these schemas and serve them at
  `ainfra://schemas/v1/NAME`.
- **TCA-003:** Another program MUST NOT need ainfra to verify a catalog: JSON,
  SHA-256, and Ed25519 are enough.
- **TCA-004:** Without `templateCatalog` in the configuration, every existing
  command MUST behave as before.

## Catalog

- **TCA-010:** A catalog is a directory with the files in `[[file]]`. ainfra
  MUST ignore every other entry of the directory.
- **TCA-011:** `catalog.json` MUST be valid against its schema. The pair of
  `name` and `version`, and the `digest`, MUST each be unique in it.
- **TCA-012:** `digest` MUST be the template tree digest of `ainfra@v2`
  (`AINFRA-LOCK-005`), and `commit` the full Git commit it was calculated from.
- **TCA-013:** `sequence` MUST grow with every published change of a catalog.
  `issuedAt` is the time of the build.
- **TCA-014:** An entry has one state:

  | State | Meaning |
  |---|---|
  | `active` | Recommended for use |
  | `deprecated` | Still usable; a replacement is advised |
  | `revoked` | Must not be used any more |

  `deprecated` and `revoked` MUST have a `reason` and the time `since`. They
  MAY have a `replacement`, which MUST be the version of an entry with the same
  name that is not revoked.
- **TCA-015:** An entry MAY reference attestations by predicate type, HTTPS
  address, and SHA-256 digest. ainfra MUST NOT fetch them, and output and
  documentation MUST NOT claim that it checked them.
- **TCA-016:** A source in a catalog MUST be a Git source of `ainfra@v2` without
  query. An HTTPS URL MUST NOT contain user information, and an SSH URL MUST NOT
  contain a password.

## Build

- **TCA-020:** `ainfra catalog build FILE --to DIRECTORY` MUST create a catalog
  from the source file. Name, version, description, contract, engines, and
  inventory output of an entry MUST come from the manifest of the template, and
  the digest from its content. Entries keep the order of the source file.
- **TCA-021:** ainfra MUST acquire each entry through Git as `ainfra@v2`
  defines, validate it as a template, and start neither OpenTofu nor Ansible.
  When `ref` does not resolve to `commit`, the build MUST be refused with
  `AINFRA-E7809`.
- **TCA-022:** `--previous DIRECTORY` names the last published catalog. The
  build MUST be refused with `AINFRA-E7809` when:

  - the name differs, or `sequence` is not greater;
  - an entry of the previous catalog is missing;
  - the commit or digest of an entry changed; or
  - a revoked entry is no longer revoked.

  Without `--previous`, `sequence` MUST be 1; otherwise the build MUST be
  refused with the same code.
- **TCA-023:** For an entry that is revoked in the source file and exists in the
  previous catalog with the same source, ref, and commit, ainfra MUST take over
  the recorded facts and MUST NOT fetch it again. A deleted repository
  therefore does not prevent its revocation from staying published.
- **TCA-024:** The directory MUST appear complete or not at all, with mode 0700
  and files with mode 0600. An existing destination, or a parent that does not
  exist, MUST be refused with `AINFRA-E7808`.
- **TCA-025:** When the operator configures `templateCatalog.signingProfile`,
  every build MUST be signed, and a build that cannot be signed MUST fail and
  create nothing. Without it, the catalog is unsigned, and the result MUST say
  so.
- **TCA-026:** The setting names an entry of `credentialProfiles`. ainfra MUST
  obtain and check the key as `deployment-credentials@v2` defines for that
  profile, only after every other check passed, keep it only in memory, and
  never pass it to another program. A dynamic secret, or a value that is not one
  PEM block `PRIVATE KEY` with an Ed25519 key in PKCS #8, MUST be refused with
  `AINFRA-E7807`.
- **TCA-027:** `catalog.dsse.json` MUST be a DSSE v1 envelope with the bytes of
  `catalog.json` as payload, the payload type
  `application/vnd.projectious.ainfra.catalog.v1+json`, and Ed25519 signatures.
  Other tools MAY add signatures.

## Verification

- **TCA-030:** `ainfra catalog verify DIRECTORY --policy FILE` MUST work without
  a deployment, network, or credential, and MUST change nothing.
- **TCA-031:** The checks MUST run in this order, and the first failure decides
  the diagnostic:

  | # | Check | Diagnostic |
  |---|---|---|
  | 1 | The policy is valid. | `AINFRA-E7801` |
  | 2 | The files are regular files of at most 16 MiB and satisfy `TCA-011`, `014`, and `016`. | `AINFRA-E7801` |
  | 3 | The signatures satisfy `TCA-033`. | `AINFRA-E7802` |
  | 4 | The policy lists the name of the catalog. | `AINFRA-E7802` |
  | 5 | `issuedAt` is not older than `maximumAge` and not more than 5 minutes in the future, and `sequence` is at least `minimumSequence`. | `AINFRA-E7803` |

- **TCA-032:** JSON with a duplicate member, an unknown field, or trailing data
  MUST be refused.
- **TCA-033:** When the envelope exists and the policy has signers, the payload
  MUST equal `catalog.json`, and at least `threshold` different signers MUST
  have a valid signature. A signer counts once, and only when it is not revoked
  and the time of verification is not before `notBefore` and not after
  `notAfter`. `keyid` is only a hint. When the envelope is missing, or the
  policy has no signers, the catalog counts as unsigned and MUST be refused
  unless the policy sets `unsigned: allow`.
- **TCA-034:** A policy MUST be refused when a signer name or public key occurs
  twice, `threshold` exceeds the number of signers, or `notBefore` is not before
  `notAfter`. The policy file MUST be a regular file or a link to one, owned by
  the current user or root, not writable by group or others, and not inside the
  catalog directory.
- **TCA-035:** A success MUST list every entry with its origin, state, and
  attestation types. `accepted` MUST be false for a revoked entry and for one
  that lacks an attestation type in `attestations` of the policy, and `refusals`
  MUST then name every cause as `revoked` or `attestation-missing`. `supported`
  MUST state whether this ainfra version knows the contract of the template.
- **TCA-036:** Names of publishers, descriptions, and reasons are text of the
  publisher. The schema MUST exclude control characters from them, and an MCP
  result with them MUST be marked as untrusted content.

## Enforcement

- **TCA-040:** `templateCatalog.directory` and `templateCatalog.policy` turn the
  enforcement on. They MUST occur together. A relative path starts at the
  directory of the configuration file.
- **TCA-041:** `templateCatalog` is accepted only from the system file, the user
  file, or the file selected with `--config` or `AINFRA_CONFIG`. The file MUST
  be outside the deployment and the template source, owned by the current user
  or root, and neither it nor its directory writable by group or others.
  Violations give `AINFRA-E6003`. A project file with this setting MUST be
  refused, and `ainfra doctor environment` MUST list it as rejected with
  `AINFRA-E2107`. A higher layer replaces the signing profile, and the pair of
  `directory` and `policy`, each completely, so that a signing profile of the
  user does not turn off the enforcement of the system.
- **TCA-042:** With enforcement on, these operations MUST check the template
  digest of the lock, or for a new lock the digest to be written, on the command
  line and through MCP:

  | Operation | Time of the check |
  |---|---|
  | `template lock`, `template update` and their MCP preview | Before the lock is written |
  | `plan` | Before OpenTofu starts |
  | `apply`, `deploy` | Before the first change |
  | `configure` | Before Ansible starts |

- **TCA-043:** The check MUST verify the catalog as `TCA-031` defines and then
  refuse with:

  | Cause | Diagnostic |
  |---|---|
  | No entry has this digest. | `AINFRA-E7804` |
  | The entry is revoked. The message names the version and its replacement. | `AINFRA-E7805` |
  | The entry lacks a required attestation type. | `AINFRA-E7806` |

  `deprecated` MUST NOT refuse an operation.
- **TCA-044:** The comparison MUST use only the content digest. The source, ref,
  and name in the deployment do not matter.
- **TCA-045:** `plan --destroy`, `destroy`, and every command that only reads
  MUST work without this check, so that infrastructure from a revoked template
  can be examined and removed.
- **TCA-046:** A refused operation MUST NOT start OpenTofu or Ansible, consume an
  MCP approval, or change the lock, a run, or the infrastructure.
- **TCA-047:** `deploy` checks once at its start. A catalog that expires during a
  deployment MUST NOT leave it half configured.

## MCP

- **TCA-050:** The tool `ainfra_catalog_inspect` MUST return the result of
  `TCA-035` for the configured catalog and policy. It is read-only, belongs to
  the default registry, and needs no approval. Without a configured catalog it
  MUST fail with `AINFRA-E7801`.
- **TCA-051:** The tool MUST NOT accept a path, URL, or policy. Building and
  signing MUST NOT be offered through MCP.

## Documentation

- **TCA-060:** The documentation MUST tell a publisher how to build, sign,
  renew, deprecate, and revoke, and an operator how to write a policy, turn on
  enforcement, and update the local copy. It MUST state the limits of
  `overview.md` and name the setting that turns the check off.
- **TCA-061:** The files in `examples/catalog/` and `fixtures/catalogs/` are
  conformance cases for other programs. ainfra MUST pass them.

## Not supported in this version

Downloading a catalog; evaluating attestations; combining several catalogs;
keyless signing and transparency logs; warnings for deprecated versions during
a plan; detecting an older catalog without `minimumSequence` or `maximumAge`.
Documentation MUST NOT claim support for anything in this section.

## Security and data

### Data

| Data | Class | Handling and retention |
|---|---|---|
| Signing key | restricted | At rest only in the source of the profile. Memory of ainfra during one build. Never in arguments, files, results, or logs. |
| Catalog and source file | public or internal | Decision of the publisher. They contain URLs, digests, and reasons, but no secret. |
| Policy and configuration | internal | Files of the operator. Their integrity decides trust. |

### Trust boundaries and access

| Boundary | Authentication and authorization |
|---|---|
| Template repository to publisher | Git transport, and the pinned commit (`TCA-021`). |
| Catalog to operator | Ed25519 signature; the policy authorizes signers and catalogs. |
| Operator configuration to ainfra | File owner and permissions (`TCA-034`, `041`). |
| MCP client to ainfra | Read-only result of the configured catalog. |

Cryptography: Ed25519 for signatures and SHA-256 for digests, both allowed by
the company table. A catalog is not encrypted.

Not applicable, because ainfra is a local program of one user: tenant
boundaries, passwords for test access (`SDC-005`), and a key store
(`SDC-021`), since the key stays in the source that the operator chose.

### Threats

| STRIDE | Threat | Control |
|---|---|---|
| Spoofing | Somebody else publishes a catalog | `TCA-033` |
| Spoofing | A signature for a target handover is presented for a catalog | Own payload type (`TCA-027`) |
| Tampering | A tag is moved to other content | `TCA-021`, `TCA-044` |
| Tampering | The signature is removed | Refused unless the policy allows unsigned catalogs (`TCA-033`) |
| Tampering | An old catalog hides a revocation | `maximumAge`, `minimumSequence`. Within that age it is not detected. |
| Repudiation | Nobody knows who listed a version | Signer names in the result |
| Information disclosure | A URL contains credentials | `TCA-016` |
| Information disclosure | The signing key leaks | `TCA-026` |
| Denial of service | A huge or deeply nested document | Size limit in `TCA-031`, limits in the schemas |
| Denial of service | An expired catalog blocks a deployment | Intended. Reading and removal keep working (`TCA-045`). |
| Elevation of privilege | A deployment selects its own catalog | `TCA-041` |
| Elevation of privilege | Text in a catalog instructs an agent | `TCA-036` |
| Elevation of privilege | An agent lists its own template | `TCA-051`. An agent that runs commands under the account of the operator can change the configuration. |
