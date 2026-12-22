# Overview

This version is the contract for the from-scratch ainfra v1 implementation. The existing Rust implementation is evidence and history, not
an implementation baseline or compatibility constraint.

The words **MUST**, **MUST NOT**, **SHOULD**, **SHOULD NOT**, and **MAY** are to
be interpreted as normative requirement levels. Requirement identifiers are
stable references for implementation work, tests, reviews, and documentation.

## Product statement

ainfra is a small, transparent CLI that applies reusable infrastructure
templates composed of native OpenTofu and Ansible source. It acquires and
verifies templates, invokes OpenTofu, converts declared non-secret outputs into
Ansible inventory, invokes Ansible Runner, preserves review boundaries, and
provides explicit, safe teardown.

ainfra does not define an infrastructure language above OpenTofu or Ansible.
Operators edit whatever native OpenTofu and Ansible input files their selected
template documents, then list those files in `ainfra.yaml`. ainfra owns
execution state and audit evidence; OpenTofu owns infrastructure state and
backend behavior.

## Specification map

- [Requirements](requirements.md): concept, requirement families, security and
  data
- [Interface catalog](interfaces.toml)
- [Acceptance journeys](journeys.md), with implementation selections

Chapters:

- [Product boundary](01-product-boundary.md)
- [Concepts and layouts](02-concepts-and-layouts.md)
- [Contracts and template sources](03-contracts-and-sources.md)
- [CLI and lifecycle](04-cli-and-lifecycle.md)
- [Security and trust](05-security-and-trust.md)
- [Software architecture](06-software-architecture.md)
- [Build and quality environment](07-build-and-quality.md)
- [Template authoring](08-template-authoring.md)
- [Documentation and AI agents](09-documentation-and-ai-agents.md)
- [CLI configuration and logging](12-cli-configuration-and-logging.md)
- [Testing strategy](13-testing-strategy.md)
- [Go source conventions](14-go-source-conventions.md)
- [MCP server mode](15-mcp-server-mode.md)
- [Deployment credentials](18-deployment-credentials.md)
- [Agent-native product posture](19-agent-native-posture.md)

Release engineering, market positioning, and the development cycle are process
documentation in `docs/engineering/`; the roadmap is `roadmap.yaml`.

Reference diagrams:

- [Product execution flow](architecture-overview.svg)
- [Go package dependencies](package-dependencies.svg)

Supporting material:

- [`examples/`](examples/) contains conforming deployment
  and template examples.
- [`schemas/`](schemas/) contains JSON Schema contracts for
  ainfra-owned documents.
- [`fixtures/`](fixtures/) contains negative schema fixtures used
  by `scripts/validate-specs`; they are expected to fail validation.

## Decision provenance and specification authority

The specification incorporates the outcomes of these accepted decisions from
the company coordination repository. The summaries below record provenance;
their complete implementation consequences are expressed normatively in this
checked-in specification, its schemas, examples, and fixtures:

- `DEC-20260805_1450-DeftWren`: keep ainfra a native OpenTofu and Ansible
  orchestrator.
- `DEC-20260805_1518-BalancedHorizon`: rewrite from scratch as a simple Go CLI.
- `DEC-20260805_1625-TallTiger`: publish Linux/macOS binaries and an optional
  Dockerfile, but no Windows binary or published container image.
- `DEC-20260806_1115-VividDell`: keep standardized OpenTofu output a closed,
  versioned inventory handoff rather than an arbitrary Ansible-variable
  channel.
- `DEC-20260806_1148-BriskRabbit`: use layered CLI configuration with committed
  deployment policy and typed effective-configuration diagnostics.
- `DEC-20260806_1313-HumbleTulip`: accept equivalent deployment path forms and
  make Ansible conditional for infrastructure-only templates.
- `DEC-20260806_1439-ProudFlame`: enforce standard JSON Schema formats in
  specification and runtime validation.
- `DEC-20260806_1629-SureBison`: adopt the company-wide Git branching and
  release-promotion standard.
- `DEC-20260806_1803-FreshAnt`: deliver the read-only MCP stdio server mode in
  v1 after the core lifecycle and hardening phases.
- `DEC-20260807_1627-AmberFlute`: retain read-only MCP as the default while
  allowing explicitly enabled, independently authorized, plan-bound lifecycle
  mutations in v1 and standardize the `mcp serve --stdio` entry point.
- Company engineering standards, revision 2026-10-26 (agent execution,
  architecture and code design, refactoring, testing style, commit messages,
  writing): adapted in chapters 6, 9, 10, 13, 14, and 17.
- `DEC-20260823_1611-BrightSail`: harden deployment credential acquisition and
  delivery through bounded SOPS and independently operated OpenBao providers,
  with later provider expansion.
- `DEC-20260823_1818-RoyalShore`: position ainfra as an agent-native
  infrastructure execution boundary with an MCP-first experience, CLI parity,
  and governed deterministic execution.

This repository MUST be sufficient to implement and review v1 without access
to external decision records. The accepted specification commit is the sole
normative implementation and conformance baseline. An external decision does
not override that baseline: a changed outcome takes effect for implementers
only after a reviewed specification amendment updates every affected
requirement, schema, example, fixture, acceptance journey, and roadmap entry.

- **AINFRA-SPEC-001:** v1 implementation and conformance review MUST use only
  the accepted, checked-in specification baseline as normative authority.
- **AINFRA-SPEC-002:** decision identifiers and summaries in this section MUST
  be treated as provenance, not as hidden or independently overriding
  requirements.

## Conformance model

There are three independent conformance claims:

- **CLI conformance:** an ainfra binary satisfies all applicable CLI,
  lifecycle, security, and machine-interface requirements.
- **Template conformance:** a template satisfies the directory, manifest,
  engine, output, documentation, and acceptance requirements.
- **Deployment conformance:** a deployment contains valid ainfra metadata and
  native engine inputs, pins its template, and keeps local operational material
  out of version control.

The schemas validate document structure. They do not replace behavioral,
security, or lifecycle requirements in this specification.

## Publishing format

The numbered chapter files are content fragments intended for both repository
review and inclusion in a future Hugo site:

- fragments contain no front matter and no page-level H1 heading;
- the including Hugo page owns its title, metadata, navigation, and H1;
- fragment headings begin at H2 and use portable Markdown/Goldmark syntax;
- fragments contain no Hugo shortcodes or theme-specific HTML; and
- the publishing project is responsible for mapping relative document and SVG
  links into its output structure.

A Hugo page can therefore read a chapter as a page resource or repository file
and pass it through `markdownify` without stripping source-specific wrappers.
