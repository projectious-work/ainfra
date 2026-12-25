# Requirements

The words **MUST**, **MUST NOT**, and **MAY** are normative requirement levels.
File formats are defined by the schemas in [schemas/](schemas/). Configuration,
gates, files, and codes are defined by [interfaces.toml](interfaces.toml).

Terms: A *policy check* is a program that the operator configured to decide
about an operation. A *gate* is the point at which ainfra asks it. A *decision*
is the answer of the program.

## Contract

- **POL-001:** `config.schema.json` of this version replaces the schema of the
  same name in earlier specifications. `apiVersion` stays
  `ainfra.projectious.work/v1`, and a document that was valid before stays
  valid.
- **POL-002:** The binary MUST embed the schemas of this version and serve them
  at `ainfra://schemas/v1/NAME`.
- **POL-003:** Without a configured check, every command MUST behave as before:
  same results, same evidence, and no additional process.
- **POL-004:** ainfra MUST NOT interpret, translate, or ship policies.

## Configuration

- **POL-010:** `policyChecks` maps the name of a check to its program, its
  arguments, its gates, the policy files it reads, and its timeout. The default
  timeout is 30 seconds.
- **POL-011:** The setting is accepted only from the system file, the user
  file, or the file selected with `--config` or `AINFRA_CONFIG`. In a project
  file, every command that resolves its configuration for a deployment MUST
  refuse it with `AINFRA-E8214`, and `ainfra doctor environment` MUST list it
  as rejected with `AINFRA-E2107`.
- **POL-012:** The checks of all accepted files apply together. A later file
  MUST NOT change or remove a check: the same name with a different definition
  MUST be refused with `AINFRA-E8213`. The same name with an equal definition
  is one check.
- **POL-013:** An invalid `policyChecks` MUST be refused with `AINFRA-E8213`. An
  empty setting is invalid, because it would look like protection.
- **POL-014:** `ainfra doctor environment` MUST show the names and gates of the
  configured checks as the effective value `policyChecks` with their source.
- **POL-015:** Before a check runs, ainfra MUST verify each configuration file
  with checks, the program, and each entry of `files`. After resolution of
  links, each MUST be a regular file outside the deployment and outside a local
  template source. The file and its directory MUST belong to the current user
  or root and MUST NOT be writable by group or others. The program MUST be
  executable, and its configured path MUST NOT contain a symbolic link.
  Violations and missing files give `AINFRA-E8214`.

## Gates

- **POL-020:** The gate `plan` MUST run after OpenTofu created the saved plan,
  for apply plans and destroy plans, and before ainfra publishes the plan. When
  it does not allow the plan, ainfra MUST remove the run, so that no plan
  exists that could be executed.
- **POL-021:** The gates `apply` and `destroy` MUST run before the operation of
  the same name, also as part of `ainfra deploy` and through MCP. They run after
  ainfra verified the reviewed plan under the operation lock, and before it
  obtains a credential for the operation, consumes an approval, or records its
  start.
- **POL-022:** When the gate `apply` or `destroy` does not allow the operation,
  the reviewed plan and the approval MUST stay usable for a later attempt.
- **POL-023:** Every attempt MUST ask the checks again. ainfra MUST NOT reuse an
  earlier decision.
- **POL-024:** At a gate, ainfra MUST run all its checks one after another in
  byte order of their names, also after one denied. An interruption by the
  user ends the gate at once.
- **POL-025:** The operation MUST continue only when every check of the gate
  allowed it. ainfra MUST NOT offer an option, a variable, or an MCP argument
  to skip a check.

## Input

- **POL-030:** The program MUST receive on standard input exactly one document
  that satisfies `policy-input.schema.json`.
- **POL-031:** At the gates `apply` and `destroy`, ainfra MUST derive the
  document from the verified plan record and the saved plan, not from a
  document of the gate `plan`.
- **POL-032:** `plan.resources` MUST count the resource changes of the saved
  plan, grouped by mode, type, provider, and action, and sorted by these fields
  in byte order. A replacement counts once, as `replace`. The counts of managed
  and data resources together MUST equal `plan.summary`.
- **POL-033:** The document MUST NOT contain a value of a variable, an output,
  or a resource attribute, a resource name or address, the content of an input
  file, a credential, the name of a credential profile, or a path outside the
  deployment.

## Program

- **POL-040:** ainfra MUST start the program directly with the configured
  arguments, without a shell and without replacing anything in them. Its
  working directory MUST be new, empty, and private, and removed afterwards.
- **POL-041:** The program MUST receive only the variables `HOME`, `PATH`,
  `SSL_CERT_DIR`, and `SSL_CERT_FILE` of the environment, and no credential.
- **POL-042:** ainfra MUST end the program when the timeout passed.
- **POL-043:** The program MUST answer with exit code 0 and one JSON document on
  standard output that satisfies `policy-decision.schema.json`. ainfra MUST
  refuse an unknown field, a duplicate member, trailing data, and more than
  1 MiB.
- **POL-044:** A program that does not start, exceeds the timeout, or does not
  answer as `POL-043` requires MUST be treated as not allowed, with
  `AINFRA-E8212`. The message MUST name the check and the reason, and MAY
  contain the first 500 characters of standard error without control
  characters.

## Decision

- **POL-050:** For `deny`, ainfra MUST report one diagnostic `AINFRA-E8211` for
  each violation, with the check, the gate, the rule, and the message of the
  program. Known credentials MUST be redacted.
- **POL-051:** When checks fail with different codes, all diagnostics MUST be
  reported, and the highest exit code applies.
- **POL-052:** Text from a program is untrusted data. An MCP client MUST receive
  it only in diagnostics.

## Evidence

- **POL-060:** For each check that ran, ainfra MUST append one line that
  satisfies `policy-evidence.schema.json` to the private file `policy.jsonl` of
  the run. When this fails, the operation MUST NOT continue.
- **POL-061:** The line MUST contain the digests of the input document, the
  program, and the policy files, so that a decision can be explained later.

## Documentation

- **POL-070:** The documentation MUST contain a complete example with Open
  Policy Agent, describe the input and the decision, and state the limits in
  `overview.md` and that a program sees a deployment before it is approved.
- **POL-071:** The example policies in `examples/policies/` MUST work with the
  documented command.

## Not supported in this version

A gate before `ainfra configure`, which is covered by the gate `apply` of the
same run; warnings that do not stop an operation; values of variables or
resources; built-in engines and policy bundles; signed decisions; operating
systems without support in `ainfra@v1`. Documentation MUST NOT claim support
for anything in this section.

## Security and data

### Data

| Data | Class | Handling and retention |
|---|---|---|
| Input document | internal | Names, types, counts, and digests. Standard input of the program only; ainfra keeps its digest. |
| Decision | internal | Diagnostics and private run evidence, kept and deleted with the run. |
| Policy files | internal | Files of the operator. ainfra reads them only to compute a digest. |

This version handles no secret. A program that needs a credential of its own
obtains it without ainfra.

### Trust boundaries and access

| Boundary | Authentication and authorization |
|---|---|
| Operator configuration to ainfra | File owner and permissions (`POL-015`). |
| ainfra to the program | The operator chose the program; it runs with the rights of the operator. |
| Program to ainfra | None. The answer is closed by schema and size. |
| Template to the program | Names of resource types and providers come from the template and are untrusted. |
| MCP client to ainfra | The client cannot select, change, or skip a check. |

Cryptography: only SHA-256 for digests. ainfra opens no network connection for
this feature.

### Threats

| STRIDE | Threat | Control |
|---|---|---|
| Spoofing | A project brings its own lenient check | `POL-011`, `POL-015` |
| Tampering | A project replaces the program or a policy file | `POL-015` |
| Tampering | A user file weakens a check of the system file | `POL-012` |
| Tampering | The plan changes between the gate and its execution | Verification of the plan record under the lock; the saved plan is executed unchanged |
| Repudiation | Nobody knows why a change was allowed | `POL-060`, `POL-061` |
| Information disclosure | Values reach a policy service | `POL-033`, `POL-041` |
| Information disclosure | A message of a program reveals a credential | `POL-050` |
| Denial of service | A program hangs or answers without end | `POL-042`, `POL-043` |
| Elevation of privilege | A failing check is taken as permission | `POL-044`, `POL-025` |
| Elevation of privilege | A message instructs an agent | `POL-052` |

A program or policy file that is exchanged between its verification and its use
is not detected when somebody has the rights of the operator.
