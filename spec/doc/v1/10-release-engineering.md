## Versioning

ainfra uses Semantic Versioning. Contract versions evolve independently and
appear in their `apiVersion` or schema-version fields.

- patch: compatible fixes and documentation corrections;
- minor: compatible functionality and template/source capabilities;
- major: breaking CLI or contract behavior;
- prerelease: `v1.0.0-alpha.1`, `-beta.1`, and `-rc.1`.

## Branching and promotion

ainfra follows the projectious.work branching and release-promotion standard.
While the v1 rewrite proceeds beside the stable product, its long-lived
branches are:

| Branch | Purpose |
|---|---|
| `v1.x-dev` | Reviewed integration of short-lived `feat/*` and `fix/*` branches. |
| `v1.x-pre-release` | Exact alpha/beta staging pointer. |
| `v1.x-release` | Exact release-candidate and final-release pointer. |
| `main` | Published stable history. |

The three v1 branches begin at the same stable `main` commit. Topic branches
merge only into `v1.x-dev`, using the repository's normal reviewed integration
policy. The pre-release and release branches receive no direct commits and no
topic-branch merges.

Promotions MUST preserve commit identity. An approved source tip advances the
next branch only by a fast-forward equivalent to `git merge --ff-only`:

```text
stable baseline on main
        │
        ├── v1.x-dev ── feat/* and fix/* integration
        │       │
        │       └── fast-forward ──> v1.x-pre-release
        │                                  │
        │                                  └── alpha / beta tags
        │                                           │
        │                       fast-forward ──> v1.x-release
        │                                                   │
        │                                                   └── rc / final tags
        │                                                           │
        └────────── fast-forward final commit into main <───────────┘
```

Squash, rebase, and merge commits are prohibited during promotion. If a
fast-forward is impossible, the release stops; divergence is reconciled on
`v1.x-dev` and the affected validation is repeated. Force-pushing a long-lived
branch or moving a published tag is prohibited.

The first alpha/beta promotion starts feature freeze for that release train.
Until the final commit reaches `main`, `v1.x-dev` accepts only approved release-
scope fixes, tests, documentation, and release preparation. A stabilization
fix branches from `v1.x-dev`, returns there through review, and is re-promoted
through every applicable stage.

Alpha and beta tags are created on validated `v1.x-pre-release` commits. RC and
stable tags are created on validated `v1.x-release` commits. If tracked content
changes after an RC, the result receives a higher RC and repeats validation.
The stable tag, `v1.x-release`, and `main` MUST resolve to the same final commit.

For an incident in the current stable major, `fix/<topic>` starts from the
affected stable tag, not from development. After the patch reaches `main`,
`main` is merged into the same-major development line to retain ancestry, and
the fix is separately forward-ported to affected newer majors. A
`vX.x-maintenance` branch is created from the latest stable vX tag only when a
newer major is stable and major X remains explicitly supported.

- **AINFRA-REL-012:** commit messages and squash-merge titles MUST follow
  *Conventional Commits*; types map to changelog sections and to the
  Semantic Versioning bump, and `!` or a `BREAKING CHANGE:` footer marks a
  breaking change.
- **AINFRA-REL-013:** after every merge into `v1.x-dev`, the author MUST check
  the verification of the merge commit; a red `v1.x-dev` MUST be fixed forward
  before new work builds on it. Intentionally failing suites of open changes
  MUST NOT turn `v1.x-dev` red.

## Changelog

`CHANGELOG.md` follows Keep a Changelog structure:

```markdown
## [Unreleased]

### Added
### Changed
### Deprecated
### Removed
### Fixed
### Security
```

Every release moves entries into a dated version section. Conventional Commits
MAY support automation, but a curated changelog is authoritative. Breaking
changes include explicit migration instructions.

## Release targets and artifacts

Required binary archives:

```text
ainfra_<version>_linux_amd64.tar.gz
ainfra_<version>_linux_arm64.tar.gz
ainfra_<version>_darwin_amd64.tar.gz
ainfra_<version>_darwin_arm64.tar.gz
```

Also publish:

- source archive/reference to signed tag;
- SHA-256 checksums;
- SBOMs;
- signatures or attestations according to release infrastructure;
- release notes derived from the curated changelog;
- installation and verification instructions.

Do not publish Windows binaries or an ainfra container image. The repository
Dockerfile is source and is validated, not published as an image artifact.

## Pre-release gate

1. Confirm intended version, clean release branch, and accepted scope.
2. Review all changes since the previous tag.
3. Run formatting, vet, static analysis, and curated linting.
4. Run unit, race, coverage, fuzz-smoke, process-contract, and local-engine
   integration tests.
5. Run `govulncheck`, `gosec`, OSV, and secret scans.
6. Review direct/transitive dependencies and licenses.
7. Validate schemas and every example.
8. Build user documentation, check links, and verify CLI reference drift.
9. Validate template-authoring instructions with a clean-room exercise or
   fixture.
10. Run the owner-approved host container-validation script against the
    optional Dockerfile; retain its build, runtime-smoke, SBOM, image-scan, and
    cleanup evidence.
11. Cross-build all four supported targets in the development container.
12. Generate checksums and SBOMs in the development container.
13. Prepare the host gate only from those checksum-verified artifacts; the
    host MUST NOT compile release binaries. Smoke-test the archives on
    representative Linux/macOS systems and scan final artifacts.
14. Verify changelog, migration notes, phase notes, supported versions, and
    security docs against the implemented behavior.
15. Run disposable live acceptance when provider/template behavior changed.
16. Create signed tag and release from the exact validated commit.
17. Download published artifacts and independently verify checksums,
    signatures, `ainfra version`, and `ainfra help`.

## First beta entry gate

The first `v1.0.0-beta.1` release requires Phase 10, Agent-ready MCP
workflows, to pass implementation and conformance review. Mark the phase
`shipped` when the validated beta is published. In addition to the
pre-release gate, retain a real MCP-client acceptance record
showing progressive guide discovery, native template creation and revision,
ainfra and OpenTofu/Ansible validation, template binding, reviewed planning,
independently authorized deployment, status and evidence inspection, reviewed
destruction, and teardown verification. The journey must include a
provider-free fixture and a cost-approved disposable run of the certified
template. Tool-list presence or CLI-only success is not sufficient evidence.

Later roadmap phases are not beta prerequisites merely because they follow
Phase 10. A concrete defect in the beta journey or an unmet mandatory v1
contract still blocks the release regardless of its roadmap phase.

## Host container-validation phase

Container build and runtime evidence MUST be produced by a human operator on a
host with Docker, Syft, and Grype. An AI agent in a restricted development
container MUST NOT receive a Docker socket, privileged companion, host shell,
or equivalent path around its isolation boundary. The agent prepares and
reviews repository changes, the owner invokes the approved host script, and the
agent may then inspect the resulting evidence.

The repository MUST provide one narrowly scoped host script for this check.
The calling agent first creates a self-contained run directory with this fixed
layout:

```text
tmp/container-gate/<release-semver>/<run-id>/
├── input/
│   ├── provenance.json
│   ├── checksums.sha256
│   ├── Dockerfile
│   └── context/
├── runtime/                # absent before the reviewed bootstrap starts
└── evidence/               # absent before host execution
```

The script accepts exactly one argument: the path to that run directory. The
argument selects the complete Docker build input rather than a phase name. A
phase-name argument such as `phase-01`, additional arguments, options, input
outside the fixed layout, and input inherited from the caller's current
directory or environment MUST be rejected.

The script MUST resolve the repository root independently of the caller's
current directory. It MUST canonicalize the supplied path, prove that it is a
direct child of the canonical `tmp/container-gate/` directory, require a
collision-resistant `<run-id>` basename, and reject symlinks, special files,
hard-linked regular files, path traversal, unexpected entries, and
world-writable input. It MUST verify `checksums.sha256` over the Dockerfile and
complete context before doing any build work. It MUST treat `input/` as
immutable and create `evidence/` itself with exclusive, restrictive
permissions. Existing `evidence/` content MUST cause a fail-closed refusal
rather than be reused or overwritten. When the reviewed bootstrap described
below is used, it MUST require `runtime/` to be absent and create the fixed
`runtime/bootstrap/` layout exclusively before invoking the Python entrypoint.
The Python entrypoint MUST then validate the bootstrap manifest and reject
every unexpected runtime entry.

For every invocation, the script MUST:

1. derive the run identifier from the validated directory basename and create
   `evidence/` below that directory;
2. print the run identifier, canonical input path, and evidence path
   prominently at start and completion;
3. validate and retain `provenance.json`, including the source commit, branch,
   dirty-worktree state and diff checksum; independently retain the verified
   input checksum manifest, host architecture, UTC timestamps, and versions of
   the script runtime, Docker, Syft, and Grype;
4. state every exact command immediately before execution, both on the
   terminal and in an append-only command log in that run directory;
5. retain separate build, image-inspection, non-root runtime-smoke, SPDX JSON
   SBOM, machine-readable Grype, and cleanup evidence;
6. use a unique temporary image tag derived from the run identifier;
7. fail closed on a failed command, missing tool, high-or-critical
   vulnerability, malformed or missing evidence, or failed cleanup; and
8. remove the temporary local image even when an earlier check fails, while
   retaining the evidence directory for review.

The script is host-executed trusted code. The following restrictions are
absolute:

- it MUST NOT invoke `sudo`, `su`, `doas`, or any privilege-elevation
  mechanism;
- it MUST NOT use `eval`, `source`, `sh -c`, `bash -c`, dynamically
  constructed command strings, caller-supplied shell fragments, or indirect
  command execution, except for the reviewed launcher's direct `exec` of the
  fixed uv argument vector permitted below;
- it MUST accept only the single validated run-directory path described above
  and MUST NOT accept image names, commands, build arguments, runtime
  arguments, mounts, devices, or environment assignments from positional
  arguments, input files, or uncontrolled environment variables;
- it MUST NOT use privileged containers, host PID/network/IPC/user namespaces,
  host filesystem mounts, devices, added capabilities, security-policy
  relaxation, or mount any Docker/Podman/containerd socket into the tested
  image;
- it MUST NOT publish, push, sign, or otherwise transfer the temporary image;
- it MUST pass only `input/context/` as the Docker build context and only
  `input/Dockerfile` as the Dockerfile, without executing any other input file;
- it MUST configure per-run mutable state inside `runtime/`, keep
  authoritative logs and results inside `evidence/`, and MUST NOT write
  elsewhere except through Docker's private local image storage and the fixed,
  owner-controlled tool caches or managed runtimes permitted below; and
- cleanup MUST target only the exact run-specific image tag and MUST NOT use
  globs, broad pruning, or deletion of unrelated images, containers, volumes,
  files, or directories.

A host implementation MAY use a two-stage, jointly owner-reviewed gate bundle:
a minimal fixed launcher and a Python entrypoint executed by an owner-installed
bootstrap tool such as `uv`. This is supporting infrastructure for this
already-permitted container-validation phase, not an independent reason for
host execution. A virtual environment MAY live under
`runtime/bootstrap/venv/`. Persistent tool caches and a managed Python runtime
MAY live in fixed, owner-controlled host-user locations outside the run
directory. Those locations and raw bootstrap logs are execution
infrastructure, not evidence.

When such tool-managed state is used:

- the owner MUST install and approve the bootstrap tool; neither stage MUST
  install or update it;
- the launcher MUST accept only the run-directory path, resolve itself and the
  bootstrap executable from owner-approved fixed paths, perform the minimum
  canonicalization and containment checks needed to derive the run directory,
  and reject pre-existing `runtime/` or `evidence/` content;
- the launcher MUST create `runtime/bootstrap/` exclusively with restrictive
  permissions, construct an allowlisted environment from scratch, set fixed
  cache and managed-interpreter locations, and directly `exec` a fixed uv
  argument vector without a dynamic shell or caller-controlled arguments;
- the launcher MUST record its own identity, the exact uv invocation,
  bootstrap-tool identity, selected interpreter artifact, and complete
  acquisition output in a bootstrap manifest and log under
  `runtime/bootstrap/` before and during the handoff;
- the interpreter policy MAY name a bounded supported series, but each run MUST
  select an exactly pinned version and record the selected build's identity and
  digest;
- dependencies MUST be standard-library-only where practical or
  owner-reviewed and locked or checksummed;
- inline dependency metadata is permitted only inside the controlled gate,
  covered by its owner-reviewed source hash, independently recorded, and
  consistent with the approved dependency lock or empty dependency set;
- candidate-controlled project, workspace, Docker-context, or other inline
  metadata, tool configuration, package indexes, executable search paths, and
  inherited `UV_*`, Python, or package-manager variables MUST NOT change what
  executes;
- project isolation such as `--no-project`, or an equivalent control for the
  approved tool version, MUST prevent candidate dependency resolution;
- network acquisition MUST be disabled or restricted to explicitly permitted,
  pinned, logged, and integrity-verified interpreter or dependency artifacts;
- after startup, the Python entrypoint MUST perform the complete run-directory
  and input validation, validate the exact bootstrap manifest and runtime
  layout, reject unexpected state, and copy an authoritative bootstrap summary
  plus hashes of the raw manifest and log into `evidence/`;
- the evidence MUST record the launcher and Python source hashes,
  bootstrap-tool version and identity, resolved interpreter version, build,
  path and digest, dependency identity, cache and runtime locations, network
  acquisitions, and exact invocation;
- runtime state MUST NOT be treated as evidence or a release artifact; and
- cleanup MAY remove only the unique run's `runtime/` content. Approved
  persistent caches and managed runtimes MAY remain and MUST NOT be broadly
  deleted.

A fully preinstalled, offline interpreter remains a conforming bootstrap path.
Managed acquisition is the standard path when the launcher pins the exact
version and records enough contemporaneous output for the Python entrypoint to
validate and summarize it as evidence.

The initial script requires explicit owner review before its first host
execution. After that review, its content is controlled: an agent MUST NOT
change it without prior, explicit owner permission for that specific change.
The permission and subsequent owner review MUST be visible in the pull-request
or equivalent review record. Generic permission to work on a phase, release,
Dockerfile, or test suite does not authorize modification of the script.

The host operator remains responsible for reviewing the script, supplied
Dockerfile, input checksum manifest, and relevant source diff before every
execution. Evidence describes only the immutable input tree identified by its
recorded checksums and does not transfer trust to later input or source state.
Container evidence generated for a dirty worktree MAY close an implementation
phase gate when the dirty state and diff checksum are recorded, but it MUST NOT
satisfy the clean-release requirement in AINFRA-REL-001.

A future trusted execution service is a separate architectural decision. This
specification neither assigns it to aibox nor expands aibox's current scope.

## Documentation release checklist

Review and update when applicable:

- README status and installation;
- prerequisites and supported tool versions;
- CLI reference and machine interface;
- deployment/template/lock contracts;
- OpenTofu, output/inventory, and Ansible integration;
- security and recovery;
- template-authoring and AI-agent guidance;
- optional Dockerfile usage;
- reference template and live evidence;
- compatibility/migration;
- implementation phase notes and roadmap status;
- specification status/version;
- changelog and release notes.

## Release standard

- **AINFRA-REL-001:** no release is built from a dirty worktree.
- **AINFRA-REL-002:** artifacts MUST be derived from the signed release tag.
- **AINFRA-REL-003:** release checks MUST fail closed on errors; documented
  warnings require explicit review.
- **AINFRA-REL-004:** published checksums, SBOMs, and signatures MUST be
  verified after publication.
- **AINFRA-REL-005:** a release MUST not claim provider support beyond current
  redacted acceptance evidence.
- **AINFRA-REL-006:** security fixes MUST use the changelog Security section and
  coordinated disclosure where appropriate.
- **AINFRA-REL-007:** promotion branches MUST be exact fast-forward pointers
  and MUST NOT contain unique commits.
- **AINFRA-REL-008:** release tags MUST be annotated, SHOULD be signed, and
  MUST NOT be moved or reused after publication.
- **AINFRA-REL-009:** agents MUST identify the active version line, source,
  target, intended version, and operation type before changing branches or
  opening a pull request.
- **AINFRA-REL-010:** mandatory host container evidence MUST be produced only
  through the owner-approved script from its single validated run-directory
  argument and retained under that unique run identifier.
- **AINFRA-REL-011:** the host script MUST satisfy every absolute restriction
  above and MUST NOT change after initial owner review without prior, explicit
  owner permission for the specific change.
