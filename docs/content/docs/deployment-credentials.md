---
title: Deployment Credentials
weight: 42
---

A template declares which credentials its tools need. You decide on your own
machine where each value comes from. ainfra reads a value directly before the
tool that needs it, gives it only to that tool, and never writes it to a plan
record, result, or log.

## Bind a slot to a source

A template declares *slots*. The Hetzner baseline declares this one:

```yaml
# ainfra-template.yaml
spec:
  credentials:
    - name: hcloud-api
      description: Hetzner Cloud API token
      engine: tofu
      phases: [plan, apply, destroy]
      delivery: {environment: HCLOUD_TOKEN}
```

The deployment binds the slot to the name of a *profile*:

```yaml
# ainfra.yaml
spec:
  credentialBindings:
    hcloud-api: hetzner-operator
```

You define the profile in the system file, in the user file, or in the file that
you select with `--config`:

```yaml
# ~/.config/ainfra/config.yaml
apiVersion: ainfra.projectious.work/v1
kind: CLIConfig
credentialProfiles:
  hetzner-operator:
    provider: environment
    variable: HCLOUD_TOKEN
```

ainfra refuses profiles in the deployment or in the template. The file
and its directory must belong to you or root, and neither may be writable by
group or others. A profile in a higher
[configuration layer](/docs/configuration/) replaces the complete profile of
the same name.

Check the setup without reading a credential value:

```sh
ainfra doctor deployment
```

## Sources

### Environment variable

`provider: environment` reads `variable` from the environment of ainfra. ainfra
cannot verify where the value comes from and records it as `operator-managed`.

### SOPS

```yaml
credentialProfiles:
  hetzner-operator:
    provider: sops
    file: /home/operator/secrets/hetzner.enc.yaml
    key: [hcloud, token]
```

This needs `sops` 3.9.0 or later in `PATH`, in `executables.sops`, or in
`AINFRA_SOPS_PATH`. The key must select a string. ainfra is tested with age
keys, and against simulations of AWS KMS and the transit engine of Vault. `sops` receives only `HOME`, `PATH`, `GNUPGHOME`, `XDG_CONFIG_HOME`,
`SSL_CERT_FILE`, and `SSL_CERT_DIR`. List other variables, for example
`SOPS_AGE_KEY_FILE`, in `passEnvironment`. A key in AWS KMS needs, for example,
`AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, and `AWS_SESSION_TOKEN` there, and
a key in Vault needs `VAULT_TOKEN`.

### OpenBao

```yaml
credentialProfiles:
  hetzner-operator:
    provider: openbao
    address: https://bao.example.internal:8200
    caFile: /etc/ainfra/bao-ca.pem
    auth:
      method: jwt
      role: ainfra-deployer
      jwtFile: /run/secrets/identity.jwt
    engine: kv-v2
    mount: infrastructure
    path: hetzner/production
    field: token
```

- `auth.method` is `jwt`, or `token-file` with `tokenFile`. The login must
  return a service token, because a batch token cannot be revoked.
- `engine` is `kv-v2`, or `dynamic` for a path that issues credentials with a
  lease.
- ainfra uses HTTPS and follows neither redirects nor proxies. Plain HTTP works
  only for the local machine.

ainfra revokes a token that it obtained by login. It never renews or revokes a
token from a file.

The policy of the identity must allow these paths:

| Path | Capability | Needed for |
|---|---|---|
| `MOUNT/data/PATH` | `read` | `engine: kv-v2` |
| `MOUNT/PATH` | `read` | `engine: dynamic` |
| `auth/token/lookup-self` | `read` | Every profile |
| `auth/token/revoke-self` | `update` | `auth.method: jwt` |
| `auth/token/renew-self` | `update` | `engine: dynamic` with `auth.method: jwt` |
| `sys/leases/renew` | `update` | `engine: dynamic` |
| `sys/leases/revoke` | `update` | `engine: dynamic` with `auth.method: token-file` |

The `default` policy of OpenBao contains the three `auth/token` paths and
`sys/leases/renew`, but not `sys/leases/revoke`.

**Important:** OpenBao must not be a resource of the deployment that reads from
it. Otherwise, you cannot recreate or destroy the deployment when OpenBao is
gone. ainfra cannot check this. The same applies to every other secret store.

### HashiCorp Vault

`provider: vault` has the same fields, rules, and policy paths as `openbao`. The
two names are different authorities: a plan made with one is refused with the
other.

### AWS STS

`aws-sts` gives a deployment temporary AWS credentials without a stored access
key. It trades the OIDC token of a CI job or a Kubernetes service account for a
session of an IAM role.

A credential has three parts, so it needs three slots and three profiles that
differ only in `field`. ainfra takes them from one session:

```yaml
credentialProfiles:
  aws-key-id:
    provider: aws-sts
    region: eu-central-1
    roleArn: arn:aws:iam::123456789012:role/ainfra-deployer
    jwtFile: /run/secrets/identity.jwt
    field: accessKeyId
    duration: 1h
  aws-secret-key:
    provider: aws-sts
    region: eu-central-1
    roleArn: arn:aws:iam::123456789012:role/ainfra-deployer
    jwtFile: /run/secrets/identity.jwt
    field: secretAccessKey
    duration: 1h
  aws-session-token:
    provider: aws-sts
    region: eu-central-1
    roleArn: arn:aws:iam::123456789012:role/ainfra-deployer
    jwtFile: /run/secrets/identity.jwt
    field: sessionToken
    duration: 1h
```

The template delivers them as `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, and
`AWS_SESSION_TOKEN`.

- The trust policy of the role must allow `sts:AssumeRoleWithWebIdentity` for
  your identity provider. Limit it to the audience and subject of the job. The
  role itself needs only the permissions of the deployment.
- `duration` is between 15 minutes and 12 hours and at most the maximum session
  duration of the role. It must cover the longest phase, because ainfra cannot
  renew a session. If less than one minute remains, ainfra interrupts the tool.
- **AWS cannot revoke a session.** It stays valid until `duration` has passed,
  also after ainfra has finished.
- `sessionName` appears in CloudTrail. The default is `ainfra`. `endpoint`
  selects another address, for example of a VPC endpoint.

### Google Secret Manager

```yaml
credentialProfiles:
  hetzner-operator:
    provider: google-secret-manager
    project: example-infrastructure
    secret: hetzner-token
    identityProvider: //iam.googleapis.com/projects/123456789012/locations/global/workloadIdentityPools/ainfra-pool/providers/ci-provider
    serviceAccount: ainfra-deployer@example-infrastructure.iam.gserviceaccount.com
    jwtFile: /run/secrets/identity.jwt
```

ainfra trades the OIDC token for a Google access token and reads one secret. The
complete secret is the value; ainfra does not select a part of it.

- The identity needs `roles/secretmanager.secretAccessor` on this secret. With
  `serviceAccount`, the service account needs that role, and the identity needs
  `roles/iam.workloadIdentityUser` on the service account.
- `version` is `latest` or a number.
- ainfra cannot revoke the access tokens. They never leave its memory and end
  after 5 minutes for a service account, otherwise after at most one hour.
- `endpoints` selects other addresses for `sts`, `iamCredentials`, and
  `secretManager`, for example of Private Service Connect. Regional secrets are
  not supported.

## What the reviewed plan binds

The plan record names the slot, profile, provider, and authority of each
credential, and the version for SOPS, OpenBao and Vault KV, and Google Secret
Manager. It never contains the
value. Apply, destroy, output, configure, and deploy stop with `AINFRA-E6006`
when any of this changed after planning. Create a new plan in that case.

An OpenBao profile with `allowRotation: true` accepts a new version of the same
secret, provided that the identity has an entity ID that stays the same. A
Google profile accepts it with `allowRotation: true` and `version: latest`.

For AWS and Google, the authority includes issuer and subject of the OIDC token.
If your CI system gives the plan job and the apply job different subjects, use
one common identity for both.

A template that declares slots receives only the declared credentials. Without
slots, OpenTofu keeps receiving `HCLOUD_TOKEN` from your environment.

## Lifetime of dynamic credentials

`minimumLifetime` is the lifetime that a dynamic credential must have at the
start of a phase. The default is 15 minutes, the minimum 2 minutes. ainfra
renews the lease while the tool runs. If less than one minute remains, ainfra
interrupts the tool and exits with code 6. Inspect the infrastructure before
you continue.

## Limits of values

A value needs between 8 bytes and 64 KiB. Shorter values, such as short user
names, cannot be delivered, because ainfra could not redact them reliably. Pass
them as ordinary variables. A value for a variable must be a single line.

## Delivered files

A slot with `delivery: {file: NAME}` receives the path of a private file. The
file is below `XDG_RUNTIME_DIR`, or below the run storage if that directory is
not available, and disappears when the phase ends. Exclude
`ainfra-credentials` below `XDG_RUNTIME_DIR` and `.credentials` below the run
storage from backups. Use an encrypted disk for the run storage, which also
holds plans and raw tool output.

After a crash, a file can remain. ainfra removes it before it delivers the next
credential. You can also look for it and remove it yourself:

```sh
ainfra doctor environment
ainfra doctor environment --reconcile
```

## Agents

An MCP client can name neither a source nor a profile, and no result describes
one. `ainfra://credentials/v1` lists what this version supports in general. If
a source fails before the first tool starts, the approval stays usable.

ainfra redacts values and their common encodings from everything it prints. It
does not protect a value from a process that runs as the same user. Run the MCP
server as a user whose credential files, environment, and run storage the agent
cannot read.

## Diagnostics

| Code | Meaning | What to do |
|---|---|---|
| `AINFRA-E6001` | Invalid slot or binding, or a slot without binding | Correct the template or `spec.credentialBindings`. |
| `AINFRA-E6002` | Unknown or invalid profile | Correct `credentialProfiles`. |
| `AINFRA-E6003` | Unsafe place, owner, or permissions of a file | Move the file or correct its permissions. |
| `AINFRA-E6004` | `sops` is missing or too old | Install 3.9.0 or later. |
| `AINFRA-E6005` | The source gave no usable value | Repair the source and repeat the command. |
| `AINFRA-E6006` | The credential differs from the reviewed plan | Create a new plan. |
| `AINFRA-E6007` | The credential was about to end while a tool ran | Inspect the infrastructure. |
| `AINFRA-E6008` | A token, lease, or file could not be removed | Remove it by hand. |
| `AINFRA-E6009` | Files of a crashed command remain | Run `ainfra doctor environment --reconcile`. |
