## Command surface

| Command | Purpose |
|---|---|
| `ainfra help [TOPIC]` | Show static help for ainfra, a command group, or a canonical leaf command without resolving a deployment or invoking child tools. |
| `ainfra init [DEPLOYMENT]` | Create a minimal deployment definition at an explicit path without overwriting existing files or creating infrastructure. |
| `ainfra doctor [--reconcile]` | Shorthand for `ainfra doctor all` against the nearest deployment. |
| `ainfra doctor all [TARGET] [--reconcile]` | Diagnose the applicable execution environment, deployment, resolved template, and latest-run contracts together. |
| `ainfra doctor deployment [TARGET] [--reconcile]` | Diagnose a selected deployment definition, native inputs, template lock, and referenced paths. |
| `ainfra doctor template [TARGET] [--reconcile]` | Diagnose a template layout, contract compatibility, documentation, fixtures, and available local child-tool checks. |
| `ainfra doctor run [TARGET] [--reconcile]` | Diagnose run evidence, saved-plan bindings, interruption state, and safe resumability. |
| `ainfra doctor environment [--reconcile]` | Diagnose operating-system, architecture, executable, version, and capability prerequisites required by ainfra. |
| `ainfra template lock [DEPLOYMENT]` | Resolve the selected template source and record its immutable revision and content digest. |
| `ainfra template update [DEPLOYMENT]` | Resolve an explicitly requested newer template revision and update the lock after compatibility checks. |
| `ainfra template migrate SOURCE --to VERSION [--write]` | Analyze a template-contract migration and optionally apply safe deterministic changes to a local working copy. |
| `ainfra plan [DEPLOYMENT] [--destroy]` | Create a saved apply or destroy plan bound to the deployment, opaque native inputs, template, and tool versions. |
| `ainfra apply [DEPLOYMENT] --plan RUN_ID` | Verify all bindings and apply the exact reviewed OpenTofu apply plan. |
| `ainfra configure [DEPLOYMENT] --run RUN_ID [--check]` | Run Ansible for an applied run, optionally in check mode, using generated inventory and native variables. |
| `ainfra deploy [DEPLOYMENT] --plan RUN_ID` | Apply a reviewed plan, collect output, generate inventory, configure hosts, and verify convergence. |
| `ainfra output [DEPLOYMENT] --run RUN_ID` | Show the sanitized standardized infrastructure result recorded for a run. |
| `ainfra inventory [DEPLOYMENT] --run RUN_ID` | Show or regenerate deterministic Ansible inventory from a run's validated standardized output. |
| `ainfra logs [DEPLOYMENT] --run RUN_ID [--source SOURCE] [--errors\|--raw --stream STREAM]` | Browse ainfra and engine evidence for a run, optionally selecting errors or sensitive raw child evidence. |
| `ainfra status [DEPLOYMENT]` | Summarize deployment and run state, including failures, cancellations, and recovery guidance. |
| `ainfra destroy [DEPLOYMENT] --plan RUN_ID` | Apply the exact reviewed OpenTofu destroy plan and record the engine result. |
| `ainfra version` | Print the ainfra version and machine-readable build information. |

`ainfra --help` is equivalent to `ainfra help`. `ainfra <command> --help` is
equivalent to `ainfra help <command>` after aliases and command groups are
normalized. Canonical leaf topics use the machine command identifiers in this
chapter; the command-group topics are `doctor` and `template`.

`deploy` composes apply and every subsequent stage applicable to the resolved
template. For a configurable-host template this includes output collection,
inventory generation, Ansible configuration, and Ansible check-mode
verification. For `inventory: none`, those stages are recorded as
`not_applicable` and no Ansible executable is required or invoked. `deploy`
MUST NOT create a plan or infer approval.

## Common behavior

- **AINFRA-CLI-001:** a deployment-bound command MUST resolve its deployment in
  this order: an explicit positional `DEPLOYMENT` path; `--project`;
  `AINFRA_PROJECT`; or the nearest ancestor containing `ainfra.yaml`.
- **AINFRA-CLI-008:** positional `DEPLOYMENT`, `--project`, and
  `AINFRA_PROJECT` each accept a filesystem path to either a deployment
  directory or its `ainfra.yaml`. Relative paths resolve from the current
  working directory. Both forms are canonicalized to the same deployment root
  before comparison or use. Thus `ainfra plan development` selects
  `./development`, while `ainfra deploy product-a/development/ainfra.yaml
  --plan RUN_ID` selects that explicit nested deployment.
- **AINFRA-CLI-009:** ainfra MUST NOT search configured root lists, match
  deployment basenames globally, or interpret a path segment as an environment
  name. A missing or ambiguous explicit path is an error. Supplying both a
  positional deployment and `--project` is an error unless their canonical
  targets are identical.
- **AINFRA-CLI-010:** when an explicit target directory contains no
  `ainfra.yaml`, every deployment-bound command MUST fail before invoking a
  child engine, even when descendant directories are valid deployments. It
  MUST NOT reinterpret the target as “all deployments.” The diagnostic MAY
  inspect non-symlink immediate child directories only to list valid deployment
  paths and exact rerun commands; those suggestions MUST NOT change the
  selected target or perform an operation.
- **AINFRA-CLI-002:** every command MUST support `--format text|json` where its
  result is meaningful to automation.
- **AINFRA-CLI-003:** stdout MUST contain only the requested command result. In
  JSON mode it MUST contain exactly one versioned protocol object. Stderr MAY
  contain configured operational logs and human diagnostics, but raw child
  output MUST never contaminate JSON stdout.
- **AINFRA-CLI-004:** `--non-interactive` MUST prevent prompts and fail when
  required confirmation or input is absent.
- **AINFRA-CLI-007:** `--yes` MAY satisfy a documented confirmation only when
  `--non-interactive` is also set; it MUST NOT bypass security refusals, plan
  bindings, or destructive approval requirements.
- **AINFRA-CLI-005:** cancellation signals MUST be forwarded to the active
  child process and recorded without claiming rollback.
- **AINFRA-CLI-006:** ainfra MUST show the equivalent direct engine command in
  verbose or diagnostic output, with secrets redacted.
- **AINFRA-CLI-011:** help MUST be side-effect-free, exit with status `0`, and
  MUST NOT load deployment configuration, discover a project, access the
  network, or invoke a child tool.
- **AINFRA-CLI-012:** an unknown command or help topic, unknown option,
  malformed global option, or syntactically missing or extra argument MUST
  fail before command dispatch with exit status `2`. In text mode stdout MUST
  be empty and stderr MUST contain the diagnostic and concise usage. In JSON
  mode stdout MUST contain exactly one `invocation` envelope and stderr MUST
  not duplicate the parser diagnostic.
- **AINFRA-CLI-013:** global output flags MUST be recognized independent of
  their position before `--`. Exact `--format json` and `--format=json` select
  JSON error output even when the remaining invocation is invalid. An invalid
  format value cannot select JSON and therefore uses text error output.

## Initialization

`init` creates a minimal deployment without overwriting existing files. It MAY
select a source and create examples copied from the resolved template.

- **AINFRA-INIT-001:** conflicts MUST be detected before the first write.
- **AINFRA-INIT-002:** `.gitignore` updates MUST be idempotent and append only a
  clearly marked ainfra block.
- **AINFRA-INIT-003:** init MUST NOT create credentials, private keys, backend
  resources, or infrastructure.

## Doctor

`doctor` is the single command for validation, troubleshooting, and
compatibility. With no subcommand it behaves as `doctor all` against the nearest
deployment. `doctor all [TARGET]` explicitly composes applicable execution-
environment, deployment, resolved-template, and latest-run checks. The other subcommands
narrow the target when authoring a template, inspecting a run, or testing a
development environment:

- `environment`: operating system, architecture, executable discovery,
  supported versions, and capabilities required by ainfra;
- `deployment`: manifest/schema version, native variable files, permissions,
  ignored sensitive paths, native input pointers, and referenced file
  containment;
- `template`: layout and manifest, version compatibility, dependency pins,
  documentation, OpenTofu and Ansible syntax, standardized outputs, fixtures,
  and deprecated contracts;
- `run`: event-log integrity, saved-plan bindings, executable drift, interrupted
  stages, output/inventory provenance, and safe resumability advice;
- source-lock completeness, immutable revision, digest, and cache containment
  are checked as part of the deployment or template that owns the reference.

Doctor's knowledge stops at ainfra's contracts. It MUST NOT contain
provider-specific, resource-topology, network, DNS, bastion, tunnel, host, or
application-health logic. It MUST NOT test provider credentials or backend and
target connectivity. Those concerns belong to the template and to OpenTofu or
Ansible.

Doctor MAY invoke documented, non-mutating child-tool checks such as
`tofu fmt -check`, `tofu validate`, and Ansible syntax checking. It passes
native files through unchanged and reports the command, exit status, and
sanitized diagnostics. It MUST NOT reproduce OpenTofu or Ansible validation,
interpret provider/resource semantics, or convert localized console output
into a stronger conclusion than the child tool provides. A check that requires
plugins, credentials, backend access, inventory connectivity, or provider
operations is skipped with an explanation and a direct command the operator
can run deliberately.

Each check has a stable ID and emits exactly one of `pass`, `skip`, `warning`,
or `fail`, plus concise evidence, remediation, and whether a safe automatic
reconciler exists. `--format json` returns all findings even when failures
exist, allowing editors, CI, and support tooling to consume the same contract.
Text output SHOULD group failures first and include a reproducible rerun
command. Doctor MUST distinguish an unavailable check from a passed check.

### Reconciliation

`--reconcile` asks doctor to correct findings with registered reconcilers. It
does not broaden doctor's ownership boundary. A reconciler MUST be
deterministic, idempotent, separately testable, and limited to ainfra-managed
local derived or operational artifacts. Suitable fixes include creating
ainfra runtime directories with safe permissions, tightening permissions on
ainfra-owned operational files, removing contained stale temporary files, and
regenerating inventory from already validated standardized output.

Reconciliation MUST NOT:

- edit `ainfra.yaml`, native tfvars, Ansible variables, backend configuration,
  template source, or engine-native lock files;
- install or upgrade executables, providers, modules, roles, or collections;
- run mutating OpenTofu, Ansible, Git, SSH, provider, backend, host, or network
  operations;
- alter plans, state, immutable run events, credentials, firewall rules, or
  remote infrastructure; or
- guess a fix for an ambiguous finding.

Before writing, doctor builds an ordered reconciliation plan containing check
IDs, paths, intended changes, and rollback limitations. Interactive execution
requires confirmation. Non-interactive execution requires both
`--non-interactive` and `--yes`. Doctor rechecks preconditions immediately
before each fix, records every attempted change, reruns affected checks, and
reports `applied`, `failed`, or `still_failing`. It MUST NOT claim that the
whole reconciliation was atomic when only individual file writes were atomic.

`ainfra template migrate SOURCE --to VERSION` identifies the current ainfra
template contract version, reports incompatible or deprecated constructs, and
produces an ordered migration plan. `--write` MAY apply documented
deterministic transformations to a local working copy only. It MUST produce a
patch, create a backup or require a clean version-controlled worktree, never
migrate remote or cached content in place, never rewrite native deployment
variable values, and rerun `ainfra doctor template` afterward. Provider and
resource migration remain explicit template-specific operations. Backend and
infrastructure-state migration remain OpenTofu-owned operations. None of them
may be performed by this command.

- **AINFRA-DOCTOR-008:** doctor MUST not mutate provider infrastructure.
- **AINFRA-DOCTOR-009:** missing optional prerequisites MUST be distinguished
  from blockers for the selected command.
- **AINFRA-DOCTOR-010:** diagnostics MUST contain a stable code, severity,
  affected path or component, explanation, and next action.
- **AINFRA-DOCTOR-001:** every doctor command MUST be read-only unless the user
  explicitly supplies `--reconcile` and confirms the reconciliation plan.
- **AINFRA-DOCTOR-002:** every check MUST declare its scope, child-process
  needs, prerequisites, and applicability rule.
- **AINFRA-DOCTOR-003:** skipped and unavailable checks MUST include a reason
  and MUST NOT be counted as passes.
- **AINFRA-DOCTOR-004:** diagnostic evidence MUST pass through the same
  redaction and output-scanning policy as child-process output.
- **AINFRA-DOCTOR-005:** doctor SHOULD suggest a direct child-tool command or
  documentation URL; it MUST NOT offer automatic credential, state, backend,
  firewall, connectivity, or remote infrastructure repair.
- **AINFRA-DOCTOR-006:** every doctor JSON finding MUST populate `check`,
  `scope`, `status`, `code`, `severity`, and `message`; failed or skipped checks
  MUST also populate `nextAction`.
- **AINFRA-DOCTOR-007:** adding a certified template MUST NOT require adding
  provider, topology, connectivity, or application-specific checks to ainfra.
- **AINFRA-DOCTOR-011:** bare `doctor` and `doctor all` MUST select and execute
  the same checks for the same deployment target.
- **AINFRA-RECON-001:** a check without a registered safe reconciler MUST
  remain a manual finding when `--reconcile` is set.
- **AINFRA-RECON-002:** reconciliation MUST acquire the same deployment-local
  operation lock used to prevent conflicting ainfra writes.
- **AINFRA-RECON-003:** a failed reconciliation MUST preserve its evidence and
  continue only with fixes whose preconditions remain valid.
- **AINFRA-RECON-004:** reconcilers MUST have fixtures proving idempotency,
  containment, safe interruption, and redaction.
- **AINFRA-MIGRATE-001:** migrations MUST be explicit source-version to target-
  version transformations and MUST be idempotent where automated.
- **AINFRA-MIGRATE-002:** migration analysis and resulting patches MUST be
  available in machine-readable output.
- **AINFRA-MIGRATE-003:** unsupported or ambiguous transformations MUST stop
  with a manual action, never a guessed rewrite.

## Planning

1. Load and validate deployment and lock.
2. Materialize the locked template into a new run workspace.
3. Hash deployment metadata, all declared native input files, template, and
   relevant executable versions.
4. Resolve required credential bindings, acquire them just in time, and bind
   their non-secret authority provenance to the plan.
5. Run `tofu init`, adding each declared backend configuration file as a
   repeated `-backend-config=<path>` argument in declaration order.
6. Run `tofu plan -out=plan.tfplan`, adding each declared variable file as a
   repeated `-var-file=<path>` argument in declaration order; add `-destroy`
   for a destroy plan.
7. Clean up ephemeral delivery objects and create a sanitized structural plan
   summary and immutable plan record.

- **AINFRA-PLAN-001:** plan IDs MUST be unguessable or content-derived with
  collision resistance and safe as directory names.
- **AINFRA-PLAN-002:** saved binary plans and raw plan JSON MUST be treated as
  sensitive.
- **AINFRA-PLAN-003:** plan output MUST clearly state apply versus destroy,
  deployment, template source/digest, native input digests, and next command.
- **AINFRA-PLAN-004:** a destroy plan MUST never authorize apply, and an apply
  plan MUST never authorize destroy.

## Apply

- **AINFRA-APPLY-001:** apply MUST require an exact reviewed plan/run ID.
- **AINFRA-APPLY-002:** immediately before child execution, ainfra MUST verify
  all plan bindings and plan bytes.
- **AINFRA-APPLY-003:** apply MUST execute `tofu apply <saved-plan>` rather than
  generate a new implicit plan.
- **AINFRA-APPLY-004:** ainfra MUST record `started` before process execution
  and a terminal `succeeded`, `failed`, or `cancelled` event afterward.
- **AINFRA-APPLY-005:** ambiguous interruption MUST route to manual inspection.
- **AINFRA-APPLY-006:** apply MUST reacquire each required credential through
  the reviewed symbolic binding and verify its non-secret authority identity
  before child execution.

## Output and inventory

`output` exposes the validated standardized infrastructure result. It is the
machine-readable handover surface for authorized consumers as well as the
source from which ainfra derives inventory. Consumers MUST select and validate
the declared result version and MUST treat symbolic secret-provider,
credential, or trust references as unresolved requirements, never as secret
values.

`inventory` remains an ainfra-owned deterministic projection of the result's
host information into native Ansible inventory. Expanding the standard result
with a versioned consumer-target section does not expand Ansible inventory and
MUST NOT copy target endpoints, capabilities, or credential references into
host or group variables.

After successful apply, ainfra runs `tofu output -json`, extracts only the
manifest-declared output, validates it, scans it for secret-shaped material,
and persists standardized `output.json`. Inventory is derived from that output
without reading provider state directly.

For `inventory: none`, `output` and `inventory` return a typed not-applicable
result without invoking OpenTofu output or creating inventory. `configure`
refuses for the same reason. Within `deploy`, these stages and verification are
recorded as not applicable rather than successful engine executions.

- **AINFRA-INV-001:** inventory generation MUST be a pure deterministic
  function of validated output.
- **AINFRA-INV-002:** output and inventory MUST be written atomically.
- **AINFRA-INV-003:** generated inventory MUST not contain deployment secrets.
- **AINFRA-INV-004:** an infrastructure-only template MUST NOT produce an empty
  inventory as a substitute for `inventory: none`.
- **AINFRA-INV-005:** inventory MUST be generated only from the result fields
  assigned to the inventory projection for that result version.
- **AINFRA-INV-006:** consumer target fields MUST NOT be copied into Ansible
  inventory unless a later inventory contract explicitly assigns a closed
  field to that projection.

## Run logs and engine evidence

`ainfra logs` reads retained run evidence; it never reruns an engine. Its
default view is a sanitized, chronological timeline combining ainfra lifecycle
events with OpenTofu and Ansible Runner evidence. `--source
ainfra|opentofu|ansible-runner` selects one source. For `ainfra`, `--errors`
selects typed error-level events and diagnostics. For a child engine it selects
native structured records classified as errors, failures, or unreachable
outcomes, plus child exit, timeout, cancellation, and interruption facts. It
MUST NOT search localized prose for words such as "error" or infer
infrastructure, host, or application state.

The ainfra source is the run's append-only `events.jsonl`, not the configured
operational log sinks. Rotating log files and syslog may contain events from
many commands, have independent retention, and are not authoritative run
evidence; `ainfra logs` MUST NOT ingest or search them. Thus ainfra's own
run-correlated activity is browsable without pretending that incidental
operational logs are a database.

`--raw` displays sensitive engine-native evidence without redaction and is
mutually exclusive with `--errors` and `--format json`; raw bytes bypass every
configured operational log sink.
It requires child-engine `--source`, an explicit
`--stream stdout|stderr|events`, and an interactive confirmation; automation
requires both `--non-interactive` and `--yes`. `--raw --source ainfra` is
invalid because ainfra run events are already structured and sanitized. Raw
bytes go only to stdout and a warning goes to stderr. They MUST
NOT be copied into the machine-result envelope, operational logs, syslog, or
MCP responses.

ainfra requests native structured evidence when the child protocol supports
it. OpenTofu plan and apply operations use its versioned machine-readable JSON
UI; Ansible execution uses Ansible Runner job-event artifacts. Commands without
a supported structured protocol retain separated raw stdout/stderr and a
sanitized console view. In that case `--errors` reports
`structuredFiltering: unavailable` and points to the sanitized evidence instead
of guessing from prose. Unsupported OpenTofu UI protocol majors and unsupported
Ansible Runner versions fail closed; additive unknown fields and event types
are preserved but not reclassified.

- **AINFRA-LOGS-001:** engine evidence classification MUST use version-checked
  structured fields, child-process facts, or ainfra diagnostics only.
- **AINFRA-LOGS-002:** OpenTofu state and state-oriented JSON MUST NOT be read
  to implement `logs` or enrich its result.
- **AINFRA-LOGS-003:** `--errors` MUST distinguish `available`, `partial`, and
  `unavailable` structured filtering.
- **AINFRA-LOGS-004:** `--raw` MUST preserve the selected retained stream and
  MUST NOT pass through normal renderers or logging sinks.
- **AINFRA-LOGS-005:** engine-reported counts MUST retain their attribution and
  MUST NOT be restated as ainfra-observed infrastructure convergence.
- **AINFRA-LOGS-006:** the default timeline MUST include attributable ainfra
  run events and child-engine evidence; source filtering MUST not change the
  underlying evidence.
- **AINFRA-LOGS-007:** operational file/syslog sinks MUST NOT be treated as or
  searched as authoritative run evidence.

## Configure and verify

`configure` invokes Ansible Runner with the materialized template project,
generated inventory, and every declared native Ansible variable file in
declaration order. `--check` enables check/diff behavior. `deploy` MUST run a
normal configuration followed by a separate check-mode verification.

- **AINFRA-ANS-001:** SSH host-key checking MUST be enabled.
- **AINFRA-ANS-002:** an independently populated `known_hosts` file MUST be
  required for SSH deployments unless the connection plugin provides an
  equivalent authenticated trust mechanism.
- **AINFRA-ANS-003:** successful verification requires zero unreachable and
  failed hosts and zero changes for every expected inventory host.
- **AINFRA-ANS-004:** Ansible Runner event data, not localized console prose,
  SHOULD be used for outcome verification.
- **AINFRA-ANS-005:** successful prior stages MAY be resumed; interrupted or
  failed mutating stages MUST NOT be automatically repeated.
- **AINFRA-ANS-006:** Ansible Runner is a prerequisite only when the resolved
  template declares an Ansible engine. Commands for an infrastructure-only
  template MUST NOT fail merely because Ansible Runner is absent.

## Destroy

Destroy uses the same reviewed-plan boundary as apply.

- **AINFRA-DESTROY-001:** destroy MUST require a saved destroy plan ID.
- **AINFRA-DESTROY-002:** destroy MUST verify deployment, template, opaque
  native-input, plan, and operation bindings before execution.
- **AINFRA-DESTROY-003:** ainfra MUST report the result of `tofu apply
  <destroy-plan>` without independently reading or interpreting OpenTofu state.
- **AINFRA-DESTROY-004:** provider-side independent verification MUST be
  documented for every certified template.
- **AINFRA-DESTROY-005:** destroy MUST reacquire required deployment
  credentials; it MUST NOT depend on plaintext retained from plan or apply.
- **AINFRA-DESTROY-006:** planning a destroy MUST fail without publishing a run
  when the sanitized plan summary contains no deletion. The diagnostic MUST
  direct the operator to the configured backend and to provider-side
  verification, because an unresolved backend is indistinguishable from an
  already empty deployment.

## Exit codes

| Code | Meaning |
|---:|---|
| 0 | Successful requested operation |
| 1 | Operation or child engine failed |
| 2 | Invalid command or input contract |
| 3 | Missing/incompatible dependency |
| 4 | Security or trust refusal |
| 5 | Stale binding or reviewed-plan mismatch |
| 6 | Ambiguous interrupted state requiring recovery |

Specific diagnostics use stable `AINFRA-E####` codes inside the machine
envelope; callers MUST rely on the code, not English text.

## Whole-stack consumer workflow

Ainfra leads infrastructure provisioning and produces the standardized,
sanitized target result. A consuming environment tool such as aibox plans and
applies its own deployment against that immutable result without receiving
OpenTofu state, Ansible internals, or plaintext deployment credentials.

```sh
# Provision target infrastructure.
ainfra doctor deployment development
ainfra plan development
ainfra apply development --plan INFRA_RUN
ainfra output development --run INFRA_RUN

# Bind and deploy a standard environment onto the result.
aibox doctor agent-runner
aibox plan agent-runner --target ainfra://development/runs/INFRA_RUN
aibox apply agent-runner --plan AIBOX_RUN
aibox output agent-runner --run AIBOX_RUN

# Use the environment when interactive.
aibox attach agent-runner
```

The equivalent MCP journey preserves the same ordering and saved-plan
boundaries: ainfra plans and applies infrastructure, returns a target result,
then aibox independently plans and applies the environment. A consumer result
may subsequently be handed to kaits or another authorized system.

- **AINFRA-STACK-001:** the target URI MUST resolve to an exact recorded ainfra
  result and MUST NOT mean "latest" at mutation time.
- **AINFRA-STACK-002:** downstream planning MUST NOT extend ainfra apply
  authority or mutate ainfra state.
- **AINFRA-STACK-003:** ainfra output MUST contain sufficient target identity,
  capability, access-path, trust, provenance, and symbolic provider references
  for bounded consumption without infrastructure autodiscovery.
- **AINFRA-STACK-004:** CLI and MCP documentation MUST show the same producer
  to consumer order and distinguish the infrastructure run from every
  downstream deployment run.
