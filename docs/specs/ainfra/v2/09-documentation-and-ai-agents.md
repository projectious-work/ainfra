## Documentation system

The top-level `docs/` remains user-oriented product documentation. This
top-level `spec/` tree is the normative product and engineering specification.
User documentation MAY summarize requirements but MUST link back when precise
contract behavior matters.

## Documentation follows implementation

ainfra is implemented in small, documented roadmap phases so a maintainer can
trace how the system grew. The normative specification describes intended
behavior; code and tests establish what was implemented; phase notes record how
and why the implementation reached that result; user documentation distills
the verified behavior.

Implementation phase notes live in the top-level `docs/dev-notes/` directory, close
to the source they describe. A note uses the roadmap phase ID in its filename,
for example `docs/dev-notes/phase-02-contracts-and-doctor.md`. It evolves with the
phase rather than being reconstructed after the work is forgotten.

Every phase note identifies:

- roadmap phase, status, scope, and intended reader;
- implemented behavior and important source/package boundaries;
- decisions, alternatives, and deviations from the specification;
- tests and manual validation performed, including known gaps;
- security, compatibility, migration, and operational consequences;
- user and template-author documentation added or changed; and
- unresolved follow-up work linked to issues rather than anonymous TODOs.

A phase is `done` only when its agreed scope is integrated into `main`
and its implementation, acceptance tests, phase note, affected specification,
and user documentation agree. Its `devNote` records the accepted conformance
matrix and validation evidence. Release-wide gates may remain pending.
`released` additionally requires a named published `release` and evidence that
its applicable release gates passed. A merge alone establishes neither state. User-facing pages MUST describe observed released behavior rather
than planned behavior. If implementation exposes a flawed specification, the
specification is amended explicitly; documentation MUST NOT silently redefine
the contract to match an accidental implementation.

Planning, agent assignment, independent plan review, controlled implementation
waves, implementation conformance, and gap closure follow the
[spec-driven development cycle](../../../engineering/spec-driven-development-cycle.md).

- **AINFRA-DOC-010:** every non-trivial implementation change MUST update the
  active phase note or state why it has no phase-note impact in its review.
- **AINFRA-DOC-011:** phase notes MUST explain decisions and observable results,
  not narrate commits or restate self-evident code.
- **AINFRA-DOC-012:** a roadmap phase with status `done` or `released` MUST reference an
  existing checked-in `docs/dev-notes/` file.
- **AINFRA-DOC-013:** release review MUST verify code, tests, phase notes,
  specification, user documentation, examples, and schemas for consistency.

- **AINFRA-DOC-015:** public roadmaps MUST label unreleased completed phases
  **Done — awaiting release**, distinguish them from `released`, and name the
  published release for every shipped phase. An explicitly internal foundation
  MAY remain **Done — internal foundation** without a separate release claim.

## Required user documentation

- installation and prerequisite versions;
- quickstart using the reference template;
- deployment creation and native variable editing;
- local and Git template sources;
- lock/update workflow;
- plan review, apply, deploy, status, recovery, and destroy;
- security and secrets model;
- machine output and exit codes;
- direct-engine recovery;
- optional Dockerfile build and enter instructions;
- supported Linux/macOS platforms;
- release, compatibility, and migration policy;
- console output, logging, and CLI configuration reference;
- complete template-authoring guide; and
- standard `docs/variables.md` authoring and drift-checking guidance.
- the agent-native product posture and division of labour between probabilistic
  reasoning and governed execution;
- an MCP-first agent journey alongside an equivalent CLI journey;
- actor separation, approval, credential, prompt-injection, tool-integrity,
  session-loss, and recovery boundaries; and
- a clear statement that ainfra makes the change process reproducible rather
  than claiming deterministic cloud outcomes.

No documentation may imply that ainfra publishes a container image or supports
Windows binaries.

## AI-agent authoring package

The repository MUST provide a concise, self-contained instruction entry point
for AI agents creating templates. It SHOULD contain:

1. objective and non-goals;
2. required directory tree;
3. manifest schema and example;
4. native variable rules;
5. standard native-variable reference format;
6. standard output schema;
7. security checklist;
8. required documentation sections;
9. local validation commands;
10. disposable live acceptance protocol;
11. completion checklist and evidence format.

- **AINFRA-DOC-001:** an agent instruction MUST not depend on hidden context or
  unstated ainfra implementation knowledge.
- **AINFRA-DOC-002:** all referenced files and commands MUST exist and be
  checked by documentation tests.
- **AINFRA-DOC-003:** examples MUST be internally consistent and validate
  against current schemas.
- **AINFRA-DOC-004:** supported values MUST be enumerated, not described with
  ambiguous phrases such as “and similar.”
- **AINFRA-DOC-005:** an agent MUST be told not to claim live support without
  disposable lifecycle evidence.
- **AINFRA-DOC-006:** agent instructions MUST distinguish proposed
  interpretation or explanation from authoritative plans, approvals, engine
  outcomes, and retained evidence.
- **AINFRA-DOC-007:** the README and documentation landing page MUST lead with
  the agent-native execution-boundary posture and present MCP before or beside
  the equivalent CLI path without describing the CLI as secondary or optional.

## Writing style

User documentation follows the *Diátaxis Framework*: tutorials, how-to
guides, reference, and explanation stay visibly distinct. Prose follows
*Plain English according to Strunk & White*.

- **AINFRA-DOC-014:** documentation, CLI and MCP messages, release notes, and
  commit messages MUST use the specification's terms (Ubiquitous Language)
  and MUST NOT introduce synonyms for specified concepts.

## Documentation quality gates

- Markdown formatting/style check;
- internal link and anchor check;
- external link check with controlled retry policy;
- schema validation of fenced/extracted examples where practical;
- command/help drift check;
- generated CLI reference drift check;
- spell check for prose without rewriting identifiers;
- site build for `docs/`;
- SVG validity and accessibility title/description checks.

## Traceability

Implementation changes SHOULD cite requirement IDs. Tests MAY encode IDs in
names or comments when the mapping is otherwise unclear. User documentation
must not be cluttered with every requirement identifier; traceability belongs
in engineering material and generated conformance reports.
