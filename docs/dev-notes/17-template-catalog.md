# Phase 17: Catalog and trust metadata

Status: built against the draft of `template-catalog@v1`. The specification is
not frozen, so the roadmap still lists the phase as an idea (`RMP-017`).
Baseline: `ainfra@v2`.

| Requirement | Evidence |
|---|---|
| `TCA-001` to `TCA-004` | `scripts/validate-specs`; the unchanged tests of the other phases; `test/catalog_verifier_test.py` |
| `TCA-010` to `TCA-016` | `internal/catalog`; `TestInvalidCatalogsAndPoliciesAreRefused` |
| `TCA-020` to `TCA-027` | `TestCatalogIsBuiltSignedAndContinued` with local Git repositories and OpenSSL |
| `TCA-030` to `TCA-035`, `TCA-061` | `TestCatalogCases`, `TestInvalidCatalogsAndPoliciesAreRefused`, `test/catalog_verifier_test.py` |
| `TCA-036` | `fixtures/invalid/catalog-control-character.json`; `TestRegistryMatchesReviewedDefinitions` |
| `TCA-040` to `TCA-047` | `TestCatalogIsEnforced`, `TestCatalogSettingsAreOnlyForTheOperator` |
| `TCA-050`, `TCA-051` | `TestCatalogIsEnforced` |
| `TCA-060` | `docs/content/docs/template-catalog.md` |

## 2026-12-25 Decisions

- Envelopes, keys, and signer rules moved from `internal/handover` to
  `internal/signature`. Both features use the same code, with different payload
  types, so that a signature for one is never valid for the other.
- The check runs before `tofu version`, because a refused operation must start
  no engine. `apply` then compares the checked digest with the lock again under
  the operation lock.
- The diagnostics use `AINFRA-E78xx` to stay clear of codes that parallel
  phases may choose.

## 2026-12-25 Fixed on the way

`ainfra template lock` with a Git source ended in a panic, because the output
of `git init` went to a nil buffer. The older tests used a stand-in for Git that
printed nothing at this point.

## 2026-12-25 Limits

- The MCP execution of a refused `apply` or `configure` is covered only by the
  shared code, not by an own journey with an approval (`TCA-046`).
- An expired catalog during a deployment is simulated by removing it.
- SOPS and OpenBao as key sources are tested for target handovers, which use the
  same code, and not again for catalogs.
- An interrupted build was not tested by killing the process.
