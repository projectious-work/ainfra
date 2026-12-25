# Acceptance journeys

Every journey uses the compiled binary, local Git repositories, and throwaway
keys. The cases in `[[case]]` of [interfaces.toml](interfaces.toml) run with the
clock set to 2026-12-25T12:00:00Z.

| # | Journey | Requirements |
|---|---|---|
| 1 | Without `templateCatalog`, lock, plan, and deploy work as before. | `TCA-001`, `002`, `004` |
| 2 | A publisher builds a catalog from two versions of a template. The files are valid against their schemas, every fact equals the manifest, and the digest equals the one in a new `ainfra.lock`. The recording engines show that neither OpenTofu nor Ansible started. | `TCA-010` to `013`, `020`, `021` |
| 3 | Refused: a tag that points to another commit, a source that is not a template, a missing `--previous` with sequence 2, a smaller sequence, a removed entry, a changed commit, and a revoked entry that became active again. Nothing is created. | `TCA-021`, `022` |
| 4 | A version is revoked after its repository was deleted. The new catalog lists it as revoked with the recorded facts. | `TCA-014`, `023` |
| 5 | Refused: an existing destination and one without parent. | `TCA-024` |
| 6 | With a signing profile, the build is signed and an independent program verifies the signature. An RSA key creates nothing. The key appears nowhere in arguments, output, or files. | `TCA-025` to `027` |
| 7 | Every `[[case]]` gives its result, without a deployment and without network. An independent program in another language gives the same decision. | `TCA-003`, `030` to `035`, `061` |
| 8 | Refused by verification: every file in `fixtures/invalid/`, a policy with a doubled key or a too high threshold, a policy that others can write, a policy inside the catalog, a link instead of a file, and a duplicate JSON member. | `TCA-011`, `014`, `016`, `031`, `032`, `034`, `036` |
| 9 | With enforcement on, a listed version is locked, planned, and deployed. A copy of it from a local directory is accepted too. | `TCA-040`, `042`, `044` |
| 10 | With enforcement on, a version that is not listed, a revoked one, and one without a required attestation are refused by lock, plan, apply, deploy, and configure, each with its code. No engine started, and lock and runs are unchanged. | `TCA-042`, `043`, `046` |
| 11 | A version is revoked after its deployment. Status and destroy still work, and apply of an older reviewed plan is refused. | `TCA-043`, `045` |
| 12 | A catalog that expires while a deployment runs does not stop the later stages. | `TCA-047` |
| 13 | `templateCatalog` in the project file is refused and listed by doctor environment. A configuration file that others can write is refused. A setting with only one of the two paths is refused. | `TCA-040`, `041` |
| 14 | Through MCP, an agent reads the configured catalog. A path argument is refused, and a plan for a revoked version fails with the code of the command line. | `TCA-036`, `042`, `050`, `051` |
| 15 | The documentation contains the required statements. | `TCA-015`, `060` |
