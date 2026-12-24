## Objectives

The test strategy provides fast local feedback, realistic process-boundary
coverage, permanent regression protection, and explicit release evidence.
Tests prove observable contracts and safety properties; they MUST NOT merely
mirror implementation structure.

- Put behavior at the lowest test level that proves it reliably.
- Add a black-box test when behavior is visible through the CLI contract.
- Keep default tests deterministic, parallel-safe, credential-free, and
  offline.
- Test failure and interruption paths as deliberately as successful paths.
- Use real OpenTofu and Ansible only where fakes cannot prove integration.
- Never make live provider tests an incidental developer command.

## Test layers

| Layer | Scope | Dependencies | Purpose |
|---|---|---|---|
| Unit | One package or pure function | None | Prove parsing, transformations, state transitions, and policy edge cases quickly. |
| Component | Packages behind one boundary | Temporary files, fake time and tools | Prove collaboration, persistence, reconciliation, cancellation, and redaction. |
| Black box | Compiled `ainfra` binary | Fake tools and isolated environment | Prove commands, output, exit codes, configuration, and filesystem effects. |
| Real-tool integration | CLI adapters | Pinned local OpenTofu and Ansible Runner | Prove supported child-tool contracts without cloud infrastructure. |
| Disposable end to end | Complete certified template | Explicit credentials and cost approval | Prove the complete create, configure, verify, and destroy lifecycle. |

Each higher layer is smaller than the layer below it (*Testing Pyramid*).
End-to-end tests do not replace focused tests: they are slower, harder to
diagnose, and cannot cover all negative paths economically.

- **AINFRA-TEST-019:** unit and component tests MUST follow *TDD, Chicago
  School*: they assert results and state, use real collaborators inside the
  core, and replace only replaceable boundaries — filesystem, clock, ID
  generation, environment, and subprocesses — with fakes named per *Test
  Doubles (Meszaros)*. Tests MUST NOT assert internal call sequences.

## Unit tests

Unit tests live beside packages as `*_test.go`. External test packages are
preferred for a package contract; same-package tests are reserved for important
unexported invariants that cannot otherwise be exercised.

Direct unit coverage is required for:

- YAML/JSON parsing, unknown fields, canonical serialization, and versions;
- source parsing, path containment, digesting, and lock comparison;
- configuration precedence, layer restrictions, and value provenance;
- diagnostic applicability, ordering, and reconciliation planning;
- plan bindings, run transitions, interruption, and recovery decisions;
- output validation and deterministic inventory conversion;
- redaction across chunks and secret-shaped output detection; and
- rich, plain, JSON, and structured-log event construction before IO.
- engine evidence framing, protocol-version negotiation, declarative profile
  validation, unknown-event behavior, and error-only classification;
- every command-discriminated machine-result shape, including partial failure
  and interrupted recovery results.

Table-driven tests SHOULD cover equivalent valid and invalid cases. Time, IDs,
environment, filesystem-sensitive decisions, and randomness use injected
values. Tests MUST NOT depend on the developer's home, locale, terminal, Git
configuration, SSH agent, or ambient environment.

## Component and process-contract tests

Component tests use temporary directories and fake `tofu`, `ansible-runner`,
`git`, and `ssh` executables. Fakes record argv, cwd, selected environment
names, stdin, signals, output chunks, and exit behavior. Fixtures simulate slow
output, split secrets, malformed events, non-zero exits, hangs, and
cancellation.

These tests prove that ainfra:

- never invokes a shell or changes argument boundaries;
- forwards only allowed environment variables;
- preserves native input bytes and expected paths;
- records sanitized correlated events under concurrent output;
- refuses stale bindings before invoking a mutating child;
- handles partial writes and interruption without false success; and
- applies only reconcilers whose preconditions still hold.

Credential-provider component tests additionally use fake SOPS and OpenBao
boundaries to prove acquisition identity, phase scoping, renewal, revocation,
redaction, cleanup, cancellation, and fail-closed provider substitution. No
fixture contains a syntactically plausible live credential.

Fake executables are fixtures, not alternate production adapters.

## Black-box CLI tests

Black-box tests build the real executable once and invoke it from outside
`internal/` packages. They use an empty controlled environment, isolated
config/cache/run directories, fake tools, fixed terminal capabilities, and
bounded timeouts.

The suite covers:

- root, group, and leaf help through both `help` and `--help` spellings;
- version, unknown commands and help topics, invalid global and command
  options, malformed format selection, missing and extra arguments, and every
  documented exit code;
- project discovery and complete config/env/flag precedence permutations;
- explicit deployment paths, nested paths, missing manifests, and fail-closed
  parent directories containing one or more deployment children;
- `-v`, `-vv`, `-vvv`, log formats, rotation, and a fake local syslog endpoint;
- rich, plain, no-color, narrow-width, non-TTY, and JSON output;
- default combined, source-filtered, `--errors`, and guarded `--raw` run-log
  views, including ainfra lifecycle events, refusal to search operational
  sinks, and refusal to guess from unstructured prose;
- doctor scopes, `doctor all`, reconciliation confirmation, partial failure,
  and post-reconciliation checks;
- lock, plan, apply, configure, deploy, status, and destroy behavior using fake
  tools;
- signal forwarding, cancellation, corrupt evidence, and recovery guidance;
  and
- MCP stdio discovery, default read-only capability exposure, explicit
  planning/deployment/destruction allowlists, authorization binding, CLI/MCP
  outcome equivalence, and refusal before child invocation.

Tests assert stdout, stderr, sinks, exit code, child invocation, and allowed
filesystem changes separately. JSON assertions decode the schema. Human output
uses reviewed golden files with volatile values normalized before comparison.
Help tests additionally prove that configuration, project discovery, network,
and child tools are untouched. Invalid-invocation tests prove the text/JSON
stdout and stderr split and verify that failures after canonical dispatch keep
their command discriminator.

## Real-tool integration tests

Real-tool tests cover every minimum supported OpenTofu and Ansible Runner minor
version plus the current preferred version. They use local fixtures, disabled
OpenTofu backends where supported, Ansible localhost/check mode, and temporary
homes and caches.

They verify argv, initialization assumptions, OpenTofu JSON UI framing and
version records, native variables, output JSON, Ansible Runner events,
check-mode interpretation, and unsupported protocol versions. A
missing selected tool produces an explicit skip locally; release gates treat a
required-version skip as failure.

## Disposable end-to-end tests

Every certified template has an opt-in test that performs:

1. doctor and lock verification;
2. reviewed plan creation and approval capture;
3. exact-plan apply;
4. standardized output and inventory generation;
5. Ansible configuration and zero-change verification;
6. repeat-plan/idempotency inspection;
7. reviewed destroy-plan execution and engine-result recording; and
8. independent provider-side teardown verification.

Live tests require an explicit enable flag, isolated credentials, budget and
region limits, unique ownership labels, a maximum lifetime, and an emergency
cleanup procedure. Evidence is sanitized. A zero destroy exit code alone MUST
NOT be reported as independently verified cleanup.

## Regression policy

Every confirmed defect receives a test that fails for the original behavior
before or with the fix. The regression belongs at the lowest effective layer;
a user-visible defect also receives a black-box assertion. Security defects add
a negative fixture proving refusal or redaction.

Regression tests reference the issue or advisory in test or fixture metadata.
A regression or golden case may be removed only when behavior is intentionally
retired, with migration documentation and review rationale. Golden and schema
updates require a readable diff; unreviewed bulk regeneration is prohibited.

- **AINFRA-TEST-001:** every defect fix MUST add or identify permanent
  regression coverage.
- **AINFRA-TEST-002:** user-visible regressions MUST be asserted through the
  compiled CLI unless that cannot reproduce the contract.
- **AINFRA-TEST-003:** changed golden files MUST be reviewed as product output,
  not accepted as mechanical data.

## Fuzzing and adversarial testing

Fuzz targets cover manifests, locks, source syntax, paths and archives,
configuration merging, structured output, inventory, Ansible events, and
redaction chunk boundaries. Seed corpora include past parser/security
regressions and compact valid examples.

Adversarial fixtures cover traversal, symlink races, special files, oversized
documents, malformed encodings, argument injection, poisoned caches, reordered
events, split secrets, log rotation races, reconciliation races, and corrupt
plans or run records. Minimized failures are committed only after secret scans.

Roadmap Phase 11 adds an agent-interface adversarial suite covering prompt
injection in template documentation and engine output, immutable tool
descriptions, deceptive tool names, tool shadowing, capability escalation,
conversational approval claims, plan creator self-approval, result-driven
credential extraction, unsafe generated remediation, retries, duplicate
requests, cancellation, and lost-session recovery.

The suite MUST use at least two independent MCP client fixtures or a protocol-
level client plus one real client compatibility run. It asserts server-side
authorization and effects; client confirmation UI is not accepted as proof.

- **AINFRA-TEST-020:** every mutating MCP tool MUST have negative tests proving
  refusal before child invocation for absent capability, absent or mismatched
  authorization, stale binding, replay, and expanded operation scope.
- **AINFRA-TEST-021:** CLI/MCP parity tests MUST derive cases from shared use-
  case fixtures and compare lifecycle state, child invocation, evidence,
  diagnostics, and recovery rather than presentation bytes.
- **AINFRA-TEST-022:** session-loss tests MUST prove that retry cannot duplicate
  a mutation and that durable status can be recovered by operation identity.

- **AINFRA-TEST-014:** fuzz targets MUST cover YAML/JSON documents, source
  references, archive/path handling, redaction chunking, standardized OpenTofu
  output, and Ansible event parsing.
- **AINFRA-TEST-015:** release fuzz smoke runs MUST use a documented bounded
  budget; longer campaigns MAY run separately and MUST preserve regressions.

## Concurrency and race testing

`go test -race ./...` is mandatory on Linux for release candidates and changes
to streaming, logging, cancellation, cache, run storage, or parallel checks.
Stress tests exercise concurrent child streams, rotation, cancellation, and
operation-lock contention.

Tests use deadlines and observable synchronization, not arbitrary sleeps. A
flaky test is a defect: fix it or quarantine it with an owner, issue, scope, and
expiry. Silently retrying until green is prohibited.

- **AINFRA-TEST-016:** race testing MUST cover all supported Go packages on
  Linux in the release gate.

## Fixtures and isolation

Shared fixtures live under top-level `testdata/`; package fixtures use adjacent
`testdata/`. Harnesses live under `test/blackbox/`, `test/integration/`, and
`test/e2e/`.

Fixtures use reserved domains, synthetic addresses, placeholder credentials,
and minimum content. Every test owns a temporary root. No test writes to real
user configuration, caches, run directories, known-hosts files, or system logs.

## Coverage and performance

Coverage highlights risk; it is not a release percentage. Critical parsers,
security policies, bindings, reconciliation, run state, inventory, and process
execution require direct positive and negative tests.

Benchmarks cover large inventories, event streams, redaction, hashing, and
template materialization. Thresholds follow a representative baseline.
Correctness, containment, and redaction MUST NOT be weakened for a benchmark.

- **AINFRA-TEST-017:** coverage is a change-risk signal, not a required global
  percentage. Security, parsers, locks, inventory, run transitions, and child-
  process boundaries require direct positive and negative tests.

## Developer and release gates

| Gate | Required suites |
|---|---|
| Local fast | Formatting, vet/static analysis, unit, component, and black-box tests. |
| Change-risk | Local fast plus race, fuzz smoke, and affected real-tool tests. |
| Release candidate | Supported unit/black-box targets, race, security, compatibility matrix, integration, and schema/golden validation. |
| Certified template | Release candidate plus the template's approved disposable end-to-end lifecycle. |

The build chapter defines native commands and tools. Release reports record
versions, suites, skips, failures, reruns, live environment, and sanitized
evidence.

- **AINFRA-TEST-010:** default tests MUST run without network, cloud
  credentials, OpenTofu, or Ansible.
- **AINFRA-TEST-011:** required release checks MUST fail on an unexpected skip.
- **AINFRA-TEST-012:** Linux and macOS black-box suites MUST cover supported
  architectures natively or through a documented build and smoke combination.
- **AINFRA-TEST-013:** test output and fixtures MUST pass the production
  artifact secret-scanning policy.
- **AINFRA-TEST-018:** schema validation MUST assert every supported standard
  `format` used by the published contracts. Positive examples and negative
  malformed-format fixtures MUST run in local and release schema gates.
