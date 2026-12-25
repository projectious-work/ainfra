---
title: Target Handover
weight: 47
description: Give the targets of an infrastructure run to a workload tool.
---

ainfra creates infrastructure. Another tool deploys workloads on it. A
*handover* tells that tool where it can deploy, and which run created this
place. The workload tool needs no ainfra to read it.

Always keep this order:

1. **Deploy** the infrastructure with ainfra.
2. **Export** the targets of that exact infrastructure run.
3. **Verify** the handover where it is used.
4. **Plan** the workloads with the workload tool.

The workload tool has its own run and its own ID. Never use it in place of the
ID of the infrastructure run.

A handover is optional. A workload tool can also use a target that you describe
to it by hand, or one that ainfra did not create.

## Export

The template must return [result version 2](/docs/templates/#targets) with
targets. Export the run after every stage succeeded:

```sh
ainfra deploy ./deployments/production --plan RUN_ID
ainfra target export ./deployments/production --run RUN_ID --to ./handover
```

`RUN_ID` is always an exact ID; there is no word for the latest run. The
directory must not exist, and it must be outside the deployment and the run
storage. ainfra creates it completely or not at all:

| File | Content |
|---|---|
| `result.json` | The result of the template, unchanged |
| `target.json` | The targets, with deployment, run, and times |
| `provenance.json` | An in-toto statement: template, lock, inputs, plan, stages, and tools |
| `provenance.dsse.json` | The signed statement, only with a signing key |

The export starts neither OpenTofu nor Ansible and contacts no provider. Every
export of the same run has the same `target.json` and `provenance.json`.

A handover contains addresses, user names, and digests, but no secret: a target
only *names* the credential and the trust anchor that it needs. Give those to
the workload tool on a separate, protected way.

A run without targets gives the result `not-applicable` and no directory.

**Limits:** ainfra refuses to export a run that a later apply or destroy
replaced. It sees only the runs in its own run storage. If several people or
machines change a deployment, share the run storage or agree who exports.
Runs of an ainfra version without handover lack the needed evidence. Deploy a
new plan before you export.

## Sign

Without a signature, a handover proves only that its files belong together.
Anybody can create one. To sign, create an Ed25519 key:

```sh
umask 077
openssl genpkey -algorithm ed25519 -out handover-key.pem
openssl pkey -in handover-key.pem -pubout -outform DER | base64
```

The last command prints the public key for the policy of the consumer. Store
the private key in SOPS or OpenBao and delete the file. A
[credential profile](/docs/deployment-credentials/) names the source, and
`targetHandover` selects it:

```yaml
# ~/.config/ainfra/config.yaml
apiVersion: ainfra.projectious.work/v1
kind: CLIConfig
credentialProfiles:
  handover-key:
    provider: sops
    file: /home/operator/secrets/handover.enc.yaml
    key: [handover, private-key]
targetHandover:
  signingProfile: handover-key
```

From then on, ainfra signs every export on the command line. If it cannot use
the key, it exports nothing. A project file cannot contain this setting. The
key must be a PEM block in PKCS #8 format, and its source must not issue a
dynamic secret.

**Rotate:** create a new key and add its public key as a second signer to every
policy. Then change the source, export again, and remove the old signer or set
its `notAfter`.

**Revoke:** if somebody else could have read the key, set `revoked: true` for
the signer in every policy first. Then rotate. ainfra cannot reach the policies
of your consumers.

## Verify with ainfra

The consumer writes a policy and keeps it outside the handover:

```yaml
# target-policy.yaml
apiVersion: ainfra.projectious.work/v1
kind: TargetPolicy
deployments: [production]
maximumAge: 720h
signers:
  - name: platform-team
    publicKey: MCowBQYDK2VwAyEAU9B33ULPEvWghMwOPnafhNQvzNqu9UmkRqz6XNdq+8Y=
capabilities: [kubernetes]
```

```sh
ainfra target verify ./handover --policy target-policy.yaml
```

This needs no deployment, network, or credential. Optional fields:

- `threshold`: the number of different signers that must have signed.
- `notBefore`, `notAfter`, and `revoked` for each signer.
- `unsigned: allow` accepts a handover without a signature. Use it only when
  the way to the consumer is protected.

**Important:** a successful verification confirms what the producer recorded.
It does not prove that the infrastructure still exists unchanged, and it does
not permit anything. Keep `maximumAge` short, because a consumer cannot detect
that a newer run replaced the handover.

## Verify without ainfra

JSON, SHA-256, and Ed25519 are enough. A workload tool must do all of these
steps, and stop at the first failure:

1. Accept only the four files of the table above, as regular files of at most
   16 MiB. Validate each against its schema (`ainfra://schemas/v1/`). Refuse
   unknown and duplicate members.
2. Compare the SHA-256 digests of `result.json` and `target.json` with
   `subject` in `provenance.json`.
3. Check that `targets` is the same in `result.json` and `target.json`, and
   that deployment, run ID, and times are the same in `target.json` and
   `provenance.json`.
4. Decode `payload` of the envelope and require the exact bytes of
   `provenance.json`. Verify the Ed25519 signature over the DSSE
   pre-authentication encoding with a key that you already trust. `keyid` is
   only a hint.
5. Check the deployment name, the age, and the required capabilities against
   your own policy.

Steps 2 and 4 with common tools:

```sh
cd handover
jq -r '.subject[] | .digest.sha256 + "  " + .name' provenance.json | sha256sum --check
jq -r .payload provenance.dsse.json | base64 -d | cmp - provenance.json
{ printf 'DSSEv1 28 application/vnd.in-toto+json %d ' "$(wc -c < provenance.json)"
  cat provenance.json; } > ../message
jq -r '.signatures[0].sig' provenance.dsse.json | base64 -d > ../signature
openssl pkeyutl -verify -pubin -inkey ../trusted-public-key.pem -rawin \
  -in ../message -sigfile ../signature
```

[`test/handover_verifier_test.py`](https://github.com/projectious-work/ainfra/blob/main/test/handover_verifier_test.py)
contains steps 2 to 5 in Python. The specification
[`target-handover@v1`](https://github.com/projectious-work/ainfra/tree/main/docs/specs/target-handover/v1)
has example handovers, policies, and the expected decision for each. Test your
tool with them.

## Agents

With the capability `planning`, an MCP client can call `ainfra.target.export`
with an exact `runId`. It returns the content of `target.json` and the digests.
It creates no directory and never signs. The order is the same: deploy, export,
verify, and then the plan of the workload tool. For a signed handover, the
operator runs the command above.

An agent that can run commands under your account can also sign like you. Run it
as another user when this matters.

## Diagnostics

| Code | Meaning | What to do |
|---|---|---|
| `AINFRA-E7001` | A stage or its evidence is missing | Deploy a new plan completely. |
| `AINFRA-E7002` | A later run replaced this one, or its retained handover changed | Export the current run. |
| `AINFRA-E7003` | The signing key cannot be used | Provide an Ed25519 key in PKCS #8 format. |
| `AINFRA-E7004` | The destination is not allowed | Choose a new directory. |
| `AINFRA-E7005` | The outcome of the run is unknown | Inspect the infrastructure. |
| `AINFRA-E7010` | The policy or a document is invalid | Correct the policy or obtain the handover again. |
| `AINFRA-E7011` | Digests or signatures do not satisfy the policy | Do not use the handover. |
| `AINFRA-E7012` | The handover is too old or lies in the future | Ask for a current export. |
| `AINFRA-E7013` | The policy does not list the deployment | Review the policy. |
| `AINFRA-E7014` | No target offers a required capability | Choose another target. |
