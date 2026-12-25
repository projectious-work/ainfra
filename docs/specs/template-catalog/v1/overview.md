# Overview

This page is explanatory. The contract is in [requirements.md](requirements.md).

## Goal

ainfra runs the code of a template with infrastructure credentials. Today a
person decides alone which Git repository to trust, and nobody can say later
that a published version is unsafe. A **catalog** closes this gap: a publisher
lists checked template versions in one signed file, and an operator can make
ainfra refuse everything that is not in it.

## How it works

1. The publisher lists template versions in a source file: Git URL, tag, and
   commit.
2. `ainfra catalog build` fetches each version, reads its manifest, calculates
   its content digest, and writes `catalog.json`. With a signing key it also
   writes `catalog.dsse.json`.
3. The publisher distributes the two files, for example in a Git repository.
4. The operator writes a **policy**: trusted signers, accepted catalogs, and
   maximum age. `ainfra catalog verify` checks a catalog and lists its
   templates.
5. The operator can name catalog and policy in the configuration. From then on
   ainfra locks, plans, applies, and configures only template versions that the
   catalog lists and has not revoked.

A template is recognized by the digest of its content, not by its URL. A mirror
or a local copy of a listed version is therefore accepted, and a copy of a
revoked version is refused.

## Decisions for the owner

1. **Revocation blocks everything except removal.** A revoked version can no
   longer be locked, planned, applied, or configured. `ainfra destroy` still
   works, because otherwise infrastructure would keep running and costing
   money. The alternative is to block that too.
2. **The check is off until the operator configures it.** Existing deployments
   keep working. The alternative is to require a catalog by default.
3. **ainfra does not download a catalog.** The operator updates the local copy,
   for example with `git pull`. The maximum age makes a forgotten update
   visible. The alternative is an HTTPS download by ainfra.
4. **Attestations are only referenced.** The catalog names type, address, and
   digest, for example of a test report. A policy can require a type. ainfra
   does not download or evaluate the report itself.

## Limits

A signature says who listed a version, and not that the template is free of
errors. A revocation reaches an operator only with a newer catalog. Whoever can
change the operator's configuration can turn the check off.

## Verification without external cost

All journeys use throwaway keys, local Git repositories, and recording
stand-ins for OpenTofu and Ansible.
