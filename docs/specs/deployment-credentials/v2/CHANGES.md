# Changes from v1

Version 2 adds the credential sources of roadmap phase 25. Every document that
is valid under version 1 stays valid, and no existing source changes its
behavior.

| Change | Requirement IDs |
|---|---|
| Added | `DCRED-064` to `DCRED-074` |
| Changed | `DCRED-001` (schemas of `target-handover@v1`), `DCRED-031` (check of an AWS session), `DCRED-039` (Google access tokens), `DCRED-042` (rotation of a Google secret), `DCRED-059` (`duration`) |
| Retired | None |

| File | Reason |
|---|---|
| `SPEC.toml` | Version, status, and roadmap phase |
| `overview.md` | New sources and the decisions they need |
| `requirements.md` | New and changed requirements, threats, and data |
| `interfaces.toml` | Operations of AWS and Google |
| `journeys.md` | Journeys 17 to 23; journey 16 covers more sources |
| `schemas/config.schema.json` | New profiles; additions of `target-handover@v1` |
| `schemas/machine-output.schema.json` | Additions of `target-handover@v1` |
| `schemas/plan-record.schema.json` | Entries of the new sources |
| `examples/config.yaml` | Profiles of the new sources |
| `examples/credential-capabilities.json` | New providers |
| `examples/plan-record-aws-sts.json` | New |
| `examples/plan-record-google-secret-manager.json` | New |
| `examples/plan-record-vault.json` | New |
| `fixtures/invalid/config-aws-inline-token.yaml` | New |
| `fixtures/invalid/config-aws-unknown-field.yaml` | New |
| `fixtures/invalid/config-aws-user-arn.yaml` | New |
| `fixtures/invalid/config-google-inline-key.yaml` | New |
| `fixtures/invalid/config-google-pinned-rotation.yaml` | New |
| `fixtures/invalid/config-google-secret-path.yaml` | New |
| `fixtures/invalid/config-vault-inline-token.yaml` | New |
