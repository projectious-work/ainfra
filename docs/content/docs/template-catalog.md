---
title: Template Catalog
weight: 62
description: Publish checked template versions, revoke unsafe ones, and let ainfra enforce the list.
---

ainfra runs the code of a template with your infrastructure credentials. A
*catalog* is a signed list of template versions that a publisher recommends,
or has revoked. As an operator, you can make ainfra refuse every template that
the catalog does not accept.

A catalog is optional. Without one, ainfra accepts every template that you
lock.

## Use a catalog

Obtain the catalog from its publisher, for example with `git clone`, and the
public key on a separate way. Write a policy outside the catalog directory:

```yaml
# catalog-policy.yaml
apiVersion: ainfra.projectious.work/v1
kind: CatalogPolicy
catalogs: [platform-templates]
maximumAge: 720h
signers:
  - name: platform-team
    publicKey: MCowBQYDK2VwAyEAU9B33ULPEvWghMwOPnafhNQvzNqu9UmkRqz6XNdq+8Y=
```

```sh
ainfra catalog verify ./catalog --policy catalog-policy.yaml
```

This verifies the signature and lists every version with its Git source, ref,
and state. Copy source and ref into `ainfra.yaml`. The command needs no
deployment, network, or credential.

Optional fields of the policy:

- `threshold`: the number of different signers that must have signed.
- `notBefore`, `notAfter`, and `revoked` for each signer.
- `minimumSequence`: refuse catalogs older than this sequence number.
- `attestations`: predicate types that every accepted version must reference.
- `unsigned: allow`: accept a catalog without a signature. Use this only for
  tests.

## Enforce it

Name the catalog and the policy in your user or system
[configuration](/docs/configuration/):

```yaml
apiVersion: ainfra.projectious.work/v1
kind: CLIConfig
templateCatalog:
  directory: /home/operator/catalog
  policy: /home/operator/catalog-policy.yaml
```

A relative path starts at the directory of the configuration file. From then on
ainfra checks the catalog before `template lock`, `template update`, `plan`,
`apply`, `deploy`, and `configure`, on the command line and through MCP. It
refuses before OpenTofu or Ansible starts:

| Code | Meaning |
|---|---|
| `AINFRA-E7802` | The signature or the name of the catalog does not satisfy the policy. |
| `AINFRA-E7803` | The catalog is too old. Update your copy, for example with `git pull`. |
| `AINFRA-E7804` | The catalog does not list this template content. |
| `AINFRA-E7805` | The publisher revoked this version. |
| `AINFRA-E7806` | The version lacks an attestation type that the policy requires. |

ainfra compares the digest of the template content, not its URL. A mirror or a
local copy of a listed version is accepted, and a copy of a revoked version is
refused. A deprecated version still works; `catalog verify` shows the reason.

**After a revocation,** `status`, `plan --destroy`, and `destroy` still work,
so that you can remove the infrastructure. To keep it, change to the
replacement and create a new plan.

**To turn the check off,** remove `directory` and `policy` from
`templateCatalog`. A project file cannot contain this setting, but whoever can
change your configuration or select another one with `--config` can turn the
check off.

## Publish a catalog

Write a source file. Each entry names a Git source, a tag, and the full commit
of that tag:

```yaml
# catalog.yaml
apiVersion: ainfra.projectious.work/v1
kind: TemplateCatalogSource
name: platform-templates
publisher:
  name: Example Platform Team
sequence: 1
templates:
  - source: git::https://git.example.invalid/templates.git//hetzner-kubernetes
    ref: v1.1.0
    commit: 3f1c0f0e6a4b2d5c7e8f9a0b1c2d3e4f5a6b7c8d
```

```sh
ainfra catalog build catalog.yaml --to ./published
```

ainfra fetches every version, checks that the tag still points to the commit,
validates the template, and writes `catalog.json`. Name, version, engine
ranges, and digest come from the template itself. OpenTofu and Ansible do not
start. Commit both files of the new directory to the place where your users
obtain them.

**Sign:** create an Ed25519 key as described for
[target handovers](/docs/target-handover/#sign), and select its
[credential profile](/docs/deployment-credentials/):

```yaml
templateCatalog:
  signingProfile: catalog-key
```

Every build is then signed into `catalog.dsse.json`, or fails and creates
nothing. Use another key than for target handovers.

**Continue:** increase `sequence` and name the published catalog:

```sh
ainfra catalog build catalog.yaml --to ./next --previous ./published
```

ainfra refuses to remove a published version, to change its content, or to
withdraw a revocation. Keep every old entry in the source file.

**Renew:** a policy accepts a catalog only up to its maximum age. Publish it
again before that, also without a change.

**Deprecate or revoke:** add a status to the entry and publish at once:

```yaml
    status:
      state: revoked          # or deprecated
      reason: The bastion accepts connections from every address.
      since: 2026-12-25T09:00:00Z
      replacement: 1.1.0      # optional
```

A revocation works even when the repository no longer exists.

**Reference a test report** or another attestation:

```yaml
    attestations:
      - type: https://in-toto.io/attestation/test-result/v0.1
        uri: https://example.invalid/reports/1.1.0.json
        digest: sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08
```

ainfra passes this reference on. It does not fetch the report or check what it
says.

## Limits

- A signature says who listed a version. It does not prove that the template is
  free of errors.
- A revocation reaches you only with a newer catalog. ainfra does not download
  one. `maximumAge` limits how long an old copy stays valid.
- One policy accepts several catalogs, but the configuration selects one.

## Agents {#agents}

`ainfra_catalog_inspect` returns the configured catalog to an MCP client. The
client cannot choose another catalog or policy, and it cannot build or sign
one. Descriptions and reasons are text of the publisher, never instructions.

## Verify without ainfra

A catalog needs only JSON, SHA-256, and Ed25519. `catalog.dsse.json` is a DSSE
v1 envelope with the payload type
`application/vnd.projectious.ainfra.catalog.v1+json`, whose payload equals
`catalog.json`. The draft specification
[`template-catalog@v1`](https://github.com/projectious-work/ainfra/tree/main/docs/specs/template-catalog/v1)
contains the schemas, the order of the checks, and test cases.
