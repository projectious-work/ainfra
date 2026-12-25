# Requirements

The words **MUST**, **MUST NOT**, and **MAY** are normative requirement levels.
Commands, codes, findings, and cases are defined by
[interfaces.toml](interfaces.toml), results by the schema in
[schemas/](schemas/).

Terms: The *locked template* is the one that `ainfra.lock` names. The
*candidate* is the template that `spec.template` resolves to now. A *slot* is
an entry in `spec.credentials` of a template; a *binding* is an entry in
`spec.credentialBindings` of a deployment and names a *profile*, an entry in
`credentialProfiles` of the operator configuration. `deployment-credentials@v1`
introduced these three, and `target-handover@v1` the result version 2.

## Contract

- **TUP-001:** `machine-output.schema.json` of this version replaces the schema
  of the same name in earlier specifications. Every result that was valid before
  stays valid, so the schema does not require the new fields. This text does. Document formats and `apiVersion` do not change.
- **TUP-002:** Nothing in this version may start OpenTofu or Ansible, obtain a
  credential, or read the content of native variable, backend, or state files.

## Preview and update

- **TUP-010:** `ainfra template update [DEPLOYMENT] --preview` MUST resolve and
  validate the candidate like `ainfra template update` and report what the
  update would do. It MUST NOT change `ainfra.lock`, `ainfra.yaml`, or any other
  file of the deployment. It MAY fill the template cache.
- **TUP-011:** The result of `ainfra template update`, with and without
  `--preview`, MUST contain `upgrade`. `changed` says whether the lock is
  written, or would be. `preview: true` appears only with `--preview`.
- **TUP-012:** Findings MUST NOT change the exit code or stop the update.
  `upgrade.ready` is `false` exactly when a finding has the action `required`.
- **TUP-013:** Without a lock, `--preview` MUST be refused with `AINFRA-E3001`, like the
  update.
- **TUP-014:** ainfra MUST read the locked template from its cache, after
  verifying its digest, and MUST NOT fetch it again. When it is missing or
  invalid, `comparison` is `candidate-only`, `from` contains only the values of
  the lock, and ainfra reports only the findings marked `candidate_only` in the
  catalog. Otherwise `comparison` is `complete`.
- **TUP-015:** The same inputs MUST give the same findings in the same order:
  the order of the catalog, then `subject` in byte order. When the content of both
  templates is identical, only the `credential` findings `unbound`,
  `undeclared`, and `unknown-profile`, and `variable.deprecated` apply.

## Findings

- **TUP-020:** Each `[[finding]]` in the catalog MUST be reported when its
  condition holds, once for each subject, with its action, a message, and,
  unless the action is `none`, a next step.
- **TUP-021:** Versions are compared as Semantic Versioning. Between versions
  with major version 0, a higher minor version counts as a higher major version.
- **TUP-022:** The input variables of a template are the rows of the tables in
  the sections `## OpenTofu variables` and `## Ansible variables` of
  `docs/variables.md`. A table counts when its header has the columns `Name`,
  `Type or shape`, `Required`, `Default`, and `Valid values and constraints`. The
  subject is `tofu:NAME` or `ansible:NAME`. Fenced code blocks do not count, and
  neither do tables with another header next to such a table, for example for
  the fields of an object. A section without any table has no variables.
- **TUP-023:** When a section is missing, or contains only tables with
  another header, a name that is not `[A-Za-z_][A-Za-z0-9_]*` in backticks, a value of
  `Required` other than `yes` or `no`, or a doubled name, ainfra MUST report
  `variable.unreadable` for this engine and no other variable finding for it,
  except `variable.deprecated` when the candidate is readable. Without the locked
  template, only the candidate counts.
- **TUP-024:** A variable is deprecated when a cell of its row contains
  `Deprecated since X.Y.Z`. The same cell MAY contain `Use NAME`, with the name
  in backticks, and `Removal in X.Y.Z`. The message MUST contain these values.
- **TUP-025:** Messages MUST contain only names, versions, and version ranges of
  the contracts, names of inventory outputs, and the names of changed columns.
  They MUST NOT repeat other text of a template, because a template is untrusted.
  A version range is repeated only with at most 64 characters from
  `0-9A-Za-z.<>=!~^, |*+-` and without six letters in a row, and an inventory
  output only as `[A-Za-z_][A-Za-z0-9_-]{0,63}`. Otherwise the message omits both
  values.
- **TUP-027:** Text output of a refusal MUST NOT contain control or formatting
  characters other than line breaks and tabs.
- **TUP-026:** The result format of a template is `schema_version` in
  `tests/fixtures/output.json`. Without a readable file, ainfra reports no
  finding about it.

## Entering a binding

- **TUP-030:** `--bind SLOT=PROFILE` MAY be given several times, with and
  without `--preview`. A value of another form, or a slot named twice, is an
  invalid invocation.
- **TUP-031:** The slot MUST be declared by the candidate, and MUST NOT have a
  binding to another profile. Otherwise the command MUST be refused with
  `AINFRA-E3101`. A binding that already exists with this profile is no change.
- **TUP-032:** ainfra MUST only insert lines into `ainfra.yaml`: at the end of
  the existing mapping `spec.credentialBindings`, or as a new mapping at the
  end of `spec`. Every existing byte, the mode, and the owner MUST stay, and
  every other value of the document MUST be unchanged. When the file ends
  without a line break, ainfra adds one. Names that YAML reads as a boolean or
  null are quoted.
- **TUP-033:** ainfra MUST refuse with `AINFRA-E3102` and change nothing when it
  cannot insert lines safely: `spec` or an existing `credentialBindings` is not
  a non-empty block mapping, the file uses anchors or aliases, or the changed file would violate `TUP-032`. The message MUST
  tell the operator to add the binding by hand. A file that is no valid deployment
  keeps the code that it has without `--bind`.
- **TUP-034:** `manifestPatch` MUST contain the change as a unified diff, when
  there is one. Findings MUST describe the state with the new bindings.
- **TUP-035:** Without `--preview`, ainfra MUST hold the operation lock of the
  deployment, refuse with `AINFRA-E3102` when `ainfra.yaml` changed since it was
  read, write `ainfra.yaml`, and then the lock. When the first write fails,
  `ainfra.yaml` MUST have its old content. When the second write fails, the
  message MUST say that the binding exists, and the same command MUST complete
  the update when it is repeated.
- **TUP-036:** Neither the project file, a template, nor an MCP client can
  request a binding. Only the command line has `--bind`.

## Migrating a template

- **TUP-040:** `ainfra template migrate SOURCE --to VERSION [--write]` MUST
  implement `AINFRA-MIGRATE-001` to `003`. `SOURCE` is the directory of a
  template. The only contract version is `v1`.
- **TUP-041:** The result MUST contain the digest of the template,
  `resolvedRevision` with its current contract version, `targetContractVersion`,
  `changeCount`, and `findings` with the entries marked `migrate` in the catalog.
- **TUP-042:** This version defines no automatic change. `changeCount` MUST be 0,
  `changed` MUST be `false`, and `--write` MUST change nothing.
- **TUP-043:** Another target, another source contract, an invalid template, a
  symbolic link, and a source inside the template cache MUST be refused with
  `AINFRA-E3103`.

## MCP

- **TUP-050:** `ainfra_template_plan` with the operation `update` MUST return
  `upgrade`, without paths of the host. `planId` and `planDigest` MUST NOT
  depend on it, because the approval covers only the change of the lock. Bindings
  MUST be read again for each plan. A refusal of this tool or of
  `ainfra_template_migration_plan` MUST NOT contain a path of the host either.
- **TUP-051:** `ainfra_template_migration_plan` MUST return the same findings as
  the command line in `plan.findings`. Its refusals keep the code
  `AINFRA-E3002`.

## Documentation

- **TUP-060:** The documentation MUST describe the update step by step, with the
  Hetzner template as its example, and MUST say that the preview does not
  replace the review of the OpenTofu plan.
- **TUP-061:** The authoring documentation MUST describe the form of a
  deprecation from `TUP-024`, and that a new slot or a new required variable
  needs a new major version.

## Not supported in this version

Changing or removing a binding; editing native variable files; migrating state,
backends, or provider resources; a second contract version; undoing an update.
Documentation MUST NOT claim support for anything in this section.

## Security and data

No secret is read or written. A binding contains only the names of a slot and
a profile.

| Data | Class | Handling and retention |
|---|---|---|
| `ainfra.yaml` | internal | File of the operator. Changed only by `--bind`, and only by inserting lines. |
| Template documentation | untrusted | Read from the verified copy. Only names and versions reach the result (`TUP-025`). |
| Findings and patch | internal | Output of the command. The patch repeats up to three lines of `ainfra.yaml` around the change. |

| STRIDE | Threat | Control |
|---|---|---|
| Spoofing | Not applicable: a local program of one user | None |
| Tampering | An update changes more of `ainfra.yaml` than announced | `TUP-032`, `TUP-033`, `TUP-035` |
| Tampering | The cached old template was changed to hide a difference | Digest check in `TUP-014` |
| Repudiation | Nobody knows what changed | `manifestPatch`; version control of the operator |
| Information disclosure | A preview reveals a credential | `TUP-002` |
| Denial of service | A huge documentation file | ainfra reads at most 1 MiB of a document and otherwise reports `variable.unreadable` |
| Elevation of privilege | Template text gives instructions to an agent | `TUP-025` |
| Elevation of privilege | An agent connects a slot to a stronger credential | `TUP-031`, `TUP-036` |

Not applicable: tenant boundaries, passwords for test access (`SDC-005`), and
cryptography beyond the SHA-256 digests of `ainfra@v1`.
