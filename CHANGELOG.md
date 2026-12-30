# Changelog

All notable changes to ainfra are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project uses [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Added a code of conduct with a private contact address.
- Added MCP authoring sessions: an agent can create, revise, and validate
  native templates and deployments in one operator-selected workspace. Writes
  need an independent signed approval and unchanged content.
- Added `ainfra_guide` with bundled, version-matched procedures and a
  provider-free example.
- Added cost-free infrastructure lifecycle tests that run the Hetzner template
  against a simulated Hetzner Cloud API with `scripts/test-infra`, through the
  CLI and through an MCP client.
- Added `ainfra_operation_inspect`, which reports the state of an operation
  even after the MCP session was lost, and `ainfra_plan_explain`.
- Added `guidance` to every MCP result: next tools, approval requirement,
  operation ID, and whether an operator must inspect the infrastructure.
- Added the side effect, required capability, and approval requirement to every
  MCP tool definition and as the resource `ainfra://tools/v1`.
- Added an optional `correlationId` to MCP mutations.
- Added `THIRD_PARTY_NOTICES` to the release archives, with the licences of the
  software linked into the binary.
- Added credential slots to templates. The operator binds each slot to an
  environment variable, a SOPS file, or OpenBao. ainfra gives a value only to
  the declared tool and phases, compares its authority with the reviewed plan,
  renews and revokes what it obtained, and redacts it from its output.
- Added the credential sources HashiCorp Vault and Google Secret Manager.
- Added doctor checks for credentials, the MCP resource
  `ainfra://credentials/v1`, and `AINFRA_SOPS_PATH`.
- Added result version 2, in which a template names the targets for a workload
  tool. Version 1 stays supported.
- Added `ainfra target export` and the MCP tool `ainfra_target_export`. They
  hand over the targets of one exact run with an in-toto statement about its
  origin. The command line can sign it with an Ed25519 key.
- Added the template `aws-kubernetes-baseline`: the private K3s cluster of the
  Hetzner baseline on Amazon EC2. It is not certified; it was tested only
  against a simulated AWS API.
- Added `ainfra target verify`, which checks a handover against the policy of
  its consumer, without a deployment or network.
- Added `ainfra evidence export` and the MCP tool `ainfra_evidence_export`. They
  describe the recorded runs of a deployment for audits and support, without
  plans, engine output, addresses, or credentials. `ainfra evidence verify`
  checks an export against a policy.
- Added private evidence of the exact tools of every stage.
- Added template catalogs: `ainfra catalog build` publishes a signed list of
  recommended and revoked template versions, and `ainfra catalog verify` checks
  it. With `templateCatalog` in the configuration, ainfra refuses templates that
  the catalog does not accept. MCP clients read it with
  `ainfra_catalog_inspect`.
- Added the draft template `google-cloud-kubernetes-baseline`: K3s on private
  Compute Engine servers behind Cloud NAT, with the variables, target, and
  lifecycle of the Hetzner baseline. It was tested only against a simulated API,
  never in a real project.
- Added `scripts/test-containers`, which deploys the Hetzner template with real
  Ansible, K3s, and OpenBao to containers on the own computer.
- Added `line` and `column` to diagnostics. Doctor names the place of a
  problem in `ainfra.yaml` and `ainfra-template.yaml`, and reports all unknown
  fields at once.
- Added `ainfra schema export` for YAML language servers, and descriptions of
  every field in the schemas of deployments and templates.
- Added `ainfra editor serve`, which shows doctor findings in editors with the
  Language Server Protocol.
- Added `ainfra completion` for Bash, Zsh, and Fish.
- Added the template `hetzner-kubernetes-gitops` in development. It builds the
  cluster of the baseline, installs Flux once, and connects it to an existing
  Git repository. `scripts/test-containers --flux` tests it.
- Added the template `hetzner-kubernetes-argocd` in development. It does the
  same with Argo CD and its web interface instead of Flux.
  `scripts/test-containers --argocd` tests it.
- Added the draft template `azure-kubernetes-baseline`, a private K3s cluster on
  Microsoft Azure. It was tested only against a simulated Azure API.

- Added `ainfra template update --preview`, which shows before an update what a
  newer template changes and what the deployment still needs. The update and the
  MCP tool `ainfra_template_plan` report the same.
- Added `--bind SLOT=PROFILE` to `ainfra template update`. It enters a missing
  credential binding into `ainfra.yaml` and changes nothing else.
- Added the command `ainfra template migrate`, which the help already named. It
  shows which newer parts of the contract a template does not use yet.
- Added policy checks. A program of the operator, for example Open Policy
  Agent, decides before ainfra publishes a plan, applies it, or destroys a
  deployment. It receives names, types, counts, and digests, but no values.

### Changed

- **Breaking:** The names of all MCP tools now contain underscores instead of
  dots, for example `ainfra_plan_create` instead of `ainfra.plan.create`. The
  old names no longer work. Update the tool names in the configuration of your
  MCP client, for example in lists of allowed tools.
- The Hetzner Kubernetes baseline 1.1.0 returns result version 2 with the
  target `cluster`.
- The Hetzner Kubernetes baseline declares the credential slot `hcloud-api`.
  Deployments must bind it in `spec.credentialBindings`. `HCLOUD_TOKEN` is
  passed on without a binding only for templates without slots.
- An MCP approval is consumed only after the credentials were acquired, so a
  failing source leaves it usable.
- `SIGINT` and `SIGTERM` interrupt OpenTofu and Ansible and leave them time to
  finish. A second signal ends ainfra at once.
- Specifications moved to `docs/specs/`, development notes to
  `docs/dev-notes/`, and the roadmap to `roadmap.yaml`. `main` is now the v1
  line; `lts/v0` keeps v0 with bug fixes only.

### Removed

- The internal roadmap schema is no longer published as an MCP resource.

### Fixed

- `ainfra template lock` and `template update` no longer crash for a Git source.
- An MCP approval for an authoring, template, or reconciliation change now
  works only once even if the server restarts.
- `ainfra plan --destroy` now refuses a plan that deletes nothing. Previously,
  a backend that did not resolve to the existing state produced an empty plan,
  and `ainfra destroy` reported success while all resources kept running.
- The Hetzner Kubernetes baseline example now declares a `backend.hcl` with an
  absolute state path, so state survives across runs.
- The Hetzner Kubernetes baseline no longer blocks pod traffic. Its node
  firewall had cut pods off from DNS, the Kubernetes API, other nodes, and the
  internet. Pods still cannot reach SSH or etcd on the nodes. Reloading the
  firewall no longer deletes the rules of K3s.
- K3s workers of the Hetzner Kubernetes baseline start again. They received
  network options that only a server accepts, so a deployment with workers
  failed.
- `ainfra doctor run` now reads the configured run directory. Previously, it
  looked below the deployment, where ainfra stores no runs, and always
  reported that nothing was retained. It also warns when the latest run has no
  conclusive outcome.
- Ctrl-C now stops `ainfra template lock`, `ainfra template update`, and
  `ainfra doctor` at once. Previously, a hanging Git process ran until its own
  time limit.
- The logging options now accept `--log-level=debug` as well as
  `--log-level debug`. An unknown level or format is an invalid invocation with
  exit code 2.
- `--help` works with a broken configuration file and writes no log.
- `ainfra template lock` and `ainfra template update` no longer crash for Git
  sources when `git init` prints a message.
- The release checks scan all commits since the previous release for secrets.
  A specification tag had shortened the range.
- Release binaries are built with the Go version of `go.mod`, also where a newer
  Go is installed.
- ainfra now deletes the copy of the environment that Ansible Runner writes to
  its artifacts. It contained the delivered credentials in plain text.
- An MCP approval now covers the exact plan that runs. Previously, a plan whose
  files were replaced after the approval check could run.
- A cancelled MCP apply or destroy no longer consumes its approval.
- The MCP approval trust store must now belong to the current user or root.
- `ainfra_deployment_inspect` no longer returns credentials that are part of
  the URL of a template source.
- `ainfra target export` now refuses a retained handover whose times or stages
  were changed.
- `ainfra target verify` now refuses deeply nested documents instead of
  crashing.
- An OpenBao server that hangs no longer delays the interruption of an engine
  until its credential has ended.
- A tool that prints to both of its output streams at once no longer crashes
  ainfra or damages the reported text, for example in
  `ainfra doctor environment`.
- Redaction now also covers JSON with ASCII-only escapes and two more forms of
  percent-encoding. A refused short value no longer blanks out other text.

### Security

- Update Go to 1.26.12, which fixes 20 known vulnerabilities in the standard
  library that ainfra could reach, and `golang.org/x/text` to 0.41.0.

## [1.0.0-alpha.9] - 2026-08-22

### Added

- Added the Phase 9 Hetzner Kubernetes baseline with a private network,
  three-node K3s control plane, optional workers, and a temporary
  source-restricted administration bastion.
- Added pinned, checksum-verified K3s and Cloudflare Tunnel installation,
  deterministic native Ansible inventory, and documented pod and service
  network inputs.
- Added disposable live-certification coverage for provisioning, converged
  re-planning, check-mode configuration, bastion removal, tunnel-only SSH,
  exact-plan destruction, and independent provider-side leak detection.
- Defined the future versioned consumer-target projection and signed
  deployment-provenance boundary while reserving live hardware attestation for
  a separate confidential-computing phase.

### Changed

- OpenTofu now receives the allowlisted Hetzner credential while continuing
  to exclude unrelated parent-process secrets.
- The baseline's OpenTofu engine is self-contained and uses protected local
  state for disposable certification; production deployments must lock a
  derivative with a capability-tested encrypted remote backend.
- K3s initializes the first server before joining the remaining nodes and
  binds every node to its declared private address.

### Fixed

- Accepted both current and legacy `ansible-runner --version` output formats.
- Prevented K3s pod and service CIDRs from overlapping the Hetzner private
  network and corrected systemd rendering for initial and joining servers.

### Security

- Retained disabled root and password authentication, operator-verified SSH
  host keys, private node administration, and Cloudflare Service Auth before
  removing the temporary bastion.
- Certified teardown by applying the exact reviewed destroy plan and then
  independently confirming that no Phase 9 Hetzner resources remained.

## [1.0.0-alpha.8] - 2026-08-20

### Added

- Added Phase 8 template-authoring conformance diagnostics for native variable
  declarations, applicable clean-room fixtures, the standard variable
  reference, and required lifecycle documentation.
- Added a self-contained human and AI authoring package covering manifest and
  output schemas, native dependency and variable rules, security, validation,
  disposable live acceptance, and sanitized evidence requirements.
- Added an independently authored provider-free clean-room template whose
  OpenTofu format, init, validate, plan, apply, destroy-plan, and destroy-apply
  lifecycle is executable without provider credentials.

### Changed

- Template doctor failures now produce a typed partial-failure result and a
  non-zero dependency exit while native-tool checks remain explicitly
  delegated to each template's clean-room validation script.
- Published the branded Hugo documentation site, installation guidance,
  template-authoring workflow, clean-room tutorial, and AI completion
  checklist through GitHub Pages.

### Fixed

- Inventory-free templates no longer need artificial output declarations or
  standardized-output fixtures.
- Updated compiled black-box coverage to verify the complete Phase 8 doctor
  summary instead of the pre-Phase 8 finding count.

### Security

- Scoped authoring-file inspection beneath the validated template root and
  retained the provider/tool boundary without adding provider-specific logic.
- Required fresh explicit approval before any billable live lifecycle and
  prohibited live-support claims without disposable evidence and independent
  teardown confirmation.

## [1.0.0-alpha.7] - 2026-08-17

### Added

- Added `ainfra mcp serve --stdio` with a fixed project boundary, read-only
  diagnostics, status, sanitized retained artifacts, and bundled v1 contract
  resources by default.
- Added explicit planning, deployment, and destruction capability groups that
  reuse the typed application lifecycle rather than shelling through the CLI.
- Added externally issued, Ed25519-signed approval artifacts bound to the
  project root, operation, reviewed plan, caller, independent issuer, and
  validity window for every lifecycle mutation.

### Changed

- Reviewed apply and destroy execution can independently verify an authorized
  plan digest and intent before executable discovery or child invocation.
- MCP cancellation now propagates through planning and lifecycle operations,
  while tool and resource execution is capped at eight concurrent requests.

### Security

- Added closed capability registries, separate destruction gating, a 4 MiB
  frame limit, protocol-only stdout, and refusal of raw engine streams.
- Added authorization mismatch, replay, expiry, self-approval, traversal,
  symlink, malformed-frame, oversized-frame, concurrency, cancellation, and
  compiled-binary black-box coverage.

## [1.0.0-alpha.6] - 2026-08-15

### Added

- Added separately reviewed destroy plans and exact-plan destruction through
  `ainfra destroy --plan RUN_ID`, with durable destructive lifecycle evidence.
- Added `ainfra status` and `ainfra logs` for private retained-run inspection,
  typed recovery guidance, combined timelines, source filtering, and guarded
  raw child-stream access.
- Added configurable structured operational logging with verbosity controls,
  private rotating files, local syslog, and correlated records.

### Changed

- Interrupted apply, destroy, and configuration stages now require inspection
  and cannot be repeated automatically.
- Certified-template guidance now requires independent provider-side teardown
  verification rather than treating a successful destroy exit as proof.
- OpenTofu structured error filtering explicitly reports `unavailable` when
  only retained raw streams and child-process facts exist.

### Security

- Added common credential-shape and chunk-safe exact-value redaction across
  operational and child-process boundaries.
- Added owner-only cache-tree verification, reviewed-plan binding
  reverification, directory-scoped log compression, and symlink-resistant
  retained-artifact reads.
- Added hostile cache, permission, evidence, concurrency, compiled-CLI, fuzz,
  race, vulnerability, and static-security coverage.

## [1.0.0-alpha.5] - 2026-08-14

### Added

- Added strict standardized OpenTofu output collection and deterministic
  Ansible inventory generation with typed applicability results.
- Added controlled `output`, `inventory`, `configure`, and composed `deploy`
  commands with stable text and v1 JSON results.
- Added Ansible configuration and independent exact-host, zero-change
  check-mode verification using retained Runner event evidence.

### Changed

- Extended reviewed plan bindings to include native Ansible variable files and
  the deployment's SSH `known_hosts` input.
- Added ordered deploy-stage reports, including explicit `not-applicable`
  records for infrastructure-only templates.
- Added the output, inventory, Ansible, convergence, and evidence workflow to
  user documentation.

### Security

- Added closed child environments, forced SSH host-key checking, populated
  bound `known_hosts` enforcement, shell-free Runner invocation, and private
  atomic run artifacts.
- Added secret-shaped output refusal, corrupt and symlinked Runner evidence
  refusal, cancellation propagation, replay refusal, and deployment operation
  locking.
- Added compiled black-box, race, schema, vulnerability, static-security, and
  independent requirement-sweep coverage.

## [1.0.0-alpha.4] - 2026-08-14

### Added

- Added `ainfra plan` with collision-resistant run IDs, private saved plans,
  immutable review records, and sanitized structural action summaries.
- Added `ainfra apply --plan RUN_ID` for exact reviewed-plan execution with
  durable started, terminal, cancellation, and inspection-required evidence.
- Added stable text and v1 JSON results for planning and apply execution.

### Changed

- Extended the deployment lifecycle from immutable template resolution through
  controlled OpenTofu initialization, planning, and reviewed apply.
- Added reviewed-plan usage, recovery, concurrency, and sensitive-evidence
  guidance to the documentation.

### Security

- Bound deployment manifests, ordered native inputs, template content,
  OpenTofu executable bytes and version, and saved-plan bytes before apply.
- Added deployment operation locking, replay refusal, destroy-intent separation,
  stale-binding detection, closed child environments, and shell-free argument
  execution.
- Added tampering, cancellation, evidence-failure, concurrent-operation, race,
  vulnerability, static-security, and compiled black-box coverage.

## [1.0.0-alpha.3] - 2026-08-13

### Added

- Added immutable local and Git-subdirectory template acquisition through
  `ainfra template lock` and explicit `ainfra template update`.
- Added the normative template-tree digest, verified private content-addressed
  cache, canonical lock publication, and lock/cache/source doctor findings.
- Added trusted cache and Git configuration for template mutations.

### Changed

- Expanded deployment and aggregate doctor scopes to verify immutable source
  bindings, cached content, digests, and local source drift.
- Updated documentation and conformance evidence for the Phase 3 boundary.

### Security

- Added contained source resolution, argument-array Git execution, immutable
  commit checkout, cache verification, and adversarial path/file-type checks.
- Prevented credential persistence by redacting source userinfo and sensitive
  query values from lockfiles, diagnostics, invocations, and machine output.
- Added cancellation, poisoned-cache, malformed-lock, traversal, race,
  vulnerability, and static-security coverage.

## [1.0.0-alpha.2] - 2026-08-13

### Added

- Added strict deployment and local-template contract validation with
  deterministic project discovery and typed configuration precedence.
- Added `ainfra doctor` environment, deployment, template, retained-run, and
  aggregate scopes with stable text and JSON findings.
- Added guarded local reconciliation and conflict-first minimal deployment
  initialization.

### Changed

- Expanded Phase 2 documentation, schemas, examples, and conformance evidence
  for the contracts-and-doctor boundary.
- Updated the development environment and processkit tooling used for release
  preparation and verification.

### Fixed

- Preserved complete failure evidence when an individual reconciliation action
  remains unsuccessful.
- Made compiled black-box builds resolve Go's effective module cache while
  retaining offline execution.
- Replaced ambiguous shell guards in container and release validation paths
  with explicit fail-closed conditionals.

### Security

- Enforced contained, non-symlink, regular-file inputs for deployments,
  templates, retained runs, and local repairs.
- Added adversarial, fuzz, race, secret, vulnerability, and static-security
  evidence for Phase 2 behavior.

## [1.0.0-alpha.1] - 2026-08-12

### Added

- Introduced the normative ainfra v1 specification, schemas, examples, and
  machine-readable CLI result contracts.
- Added the Go CLI foundation with version, help, validation, planning,
  execution, and guarded MCP server lifecycle behavior.
- Added Linux and macOS release archives for amd64 and arm64.
- Added SPDX JSON SBOMs, SHA-256 checksums, and keyless Sigstore signing for
  the release checksum manifest.
- Added the owner-reviewed macOS/Linux host container gate with Docker runtime
  hardening, SBOM generation, vulnerability scanning, and retained evidence.
- Added the versioned Hextra documentation site and Phase 1 roadmap material.

### Security

- Added secret, dependency, Go vulnerability, static-security, container,
  artifact, and release-integrity gates.
- Bound release signatures to `info@projectious.work` through GitHub OIDC,
  Fulcio, and Rekor, with verification pinned to the GitHub issuer.
- Isolated release build, module, Python, Syft, and host-gate mutable state.

### Changed

- Established the v1 development, pre-release, release, and stable promotion
  lanes.
- Promoted MCP server mode into the v1 product contract.
- Standardized local-only validation and release execution without hosted CI.

[1.0.0-alpha.1]: https://github.com/projectious-work/ainfra/releases/tag/v1.0.0-alpha.1
[1.0.0-alpha.2]: https://github.com/projectious-work/ainfra/compare/v1.0.0-alpha.1...v1.0.0-alpha.2
[1.0.0-alpha.3]: https://github.com/projectious-work/ainfra/compare/v1.0.0-alpha.2...v1.0.0-alpha.3
[1.0.0-alpha.4]: https://github.com/projectious-work/ainfra/compare/v1.0.0-alpha.3...v1.0.0-alpha.4
[1.0.0-alpha.5]: https://github.com/projectious-work/ainfra/compare/v1.0.0-alpha.4...v1.0.0-alpha.5
[1.0.0-alpha.6]: https://github.com/projectious-work/ainfra/compare/v1.0.0-alpha.5...v1.0.0-alpha.6
[1.0.0-alpha.7]: https://github.com/projectious-work/ainfra/compare/v1.0.0-alpha.6...v1.0.0-alpha.7
[1.0.0-alpha.8]: https://github.com/projectious-work/ainfra/compare/v1.0.0-alpha.7...v1.0.0-alpha.8
[1.0.0-alpha.9]: https://github.com/projectious-work/ainfra/compare/v1.0.0-alpha.8...v1.0.0-alpha.9
