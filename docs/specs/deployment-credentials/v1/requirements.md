# Requirements

The words **MUST**, **MUST NOT**, and **MAY** are normative requirement levels.
File formats are defined by the schemas in [schemas/](schemas/), result fields
and codes by [interfaces.toml](interfaces.toml).

## Slots

- **DCRED-001:** A template MAY declare slots in `spec.credentials`. Each slot
  MUST name its lifecycle phases, one consuming engine, and one delivery.
- **DCRED-002:** Slot names and delivery destinations MUST be unique within a
  template for the same engine.
- **DCRED-003:** Engine `tofu` MUST accept only the phases `init`, `plan`,
  `apply`, and `destroy`. Engine `ansible` MUST accept only `configure`, which
  includes the check-mode verification.
- **DCRED-004:** A destination MUST be refused when it is reserved: `HOME`,
  `PATH`, `SHELL`, `ENV`, `BASH_ENV`, `SSL_CERT_FILE`, `SSL_CERT_DIR`; any name
  starting with `LD_`, `DYLD_`, `PYTHON`, or `ANSIBLE_`; and any name starting
  with `TF_` except `TF_TOKEN_*`, `TF_HTTP_USERNAME`, and `TF_HTTP_PASSWORD`.
- **DCRED-005:** When a template declares at least one slot, its engines MUST
  receive only declared credentials. When it declares none, ainfra MUST keep
  the behavior of `ainfra@v1` and pass `HCLOUD_TOKEN` to OpenTofu if it is set.

## Bindings and profiles

- **DCRED-010:** A deployment MAY bind a slot to a profile name in
  `spec.credentialBindings`. A binding for an undeclared slot MUST be refused.
- **DCRED-011:** A slot without a binding MUST use the native source with the
  delivery destination as its variable name.
- **DCRED-012:** Profiles MUST be read only from the system and user
  configuration layers and from a file selected with `--config` or
  `AINFRA_CONFIG`. `credentialProfiles` in `ainfra.config.yaml` of a deployment
  MUST be refused with exit code 4.
- **DCRED-013:** A profile defined in several layers MUST be taken completely
  from the highest layer. Fields MUST NOT be merged.
- **DCRED-014:** When a configuration file that contains profiles is writable
  by its group or by others, ainfra MUST refuse it with exit code 4.
- **DCRED-015:** An MCP request, template, or deployment MUST NOT select a
  provider, address, path, file, or executable.

## Sources

- **DCRED-020 (`environment`):** ainfra MUST read the named variable from its
  own environment. An unset or empty variable is an acquisition failure.
- **DCRED-021 (`sops`):** ainfra MUST run the configured `sops` executable
  without a shell as `sops decrypt --extract EXPRESSION FILE`. It MUST build
  EXPRESSION from the `key` list and MUST keep the output in memory.
- **DCRED-022 (`sops`):** The child MUST receive only `HOME`, `PATH`,
  `GNUPGHOME`, `XDG_CONFIG_HOME`, `SSL_CERT_FILE`, `SSL_CERT_DIR`, and variables
  listed in the profile field `passEnvironment`.
- **DCRED-023 (`openbao`):** ainfra MUST use HTTPS with certificate
  verification. It MUST accept plain HTTP only for a loopback address, and it
  MUST NOT follow redirects to another origin.
- **DCRED-024 (`openbao`):** With `auth.method: token-file`, ainfra MUST read
  the token from the file at every acquisition. With `auth.method: jwt`, it
  MUST log in with the role and the JWT read from `auth.jwtFile`.
- **DCRED-025 (`openbao`):** ainfra MUST read `field` from the KV version 2
  secret or from the dynamic secret at `path`, as selected by `engine`.
- **DCRED-026:** A value MUST be between 1 byte and 64 KiB and MUST NOT contain
  a NUL byte. For environment delivery, one trailing line break is removed and
  any other line break is refused.

## Acquisition and delivery

- **DCRED-030:** ainfra MUST acquire a credential only for an operation with a
  phase that the slot declares, and only after all other checks of that
  operation passed.
- **DCRED-031:** For apply, configure, deploy, and destroy through MCP, ainfra
  MUST acquire and verify credentials before it consumes the approval.
- **DCRED-032:** `environment` delivery MUST set the value only in the
  consuming child process.
- **DCRED-033:** `file` delivery MUST write the value to a new file with mode
  0600 in a new directory with mode 0700, and set the destination variable to
  its path. The directory MUST be below `XDG_RUNTIME_DIR` when that is set and
  private, and otherwise below the run storage. It MUST NOT be in the run
  workspace or the deployment.
- **DCRED-034:** ainfra MUST remove delivered files when the child ends, after
  success, failure, cancellation, and a handled signal.
- **DCRED-035:** When ainfra was killed, the next command that delivers a
  credential, and `ainfra doctor environment`, MUST remove files left by
  processes that no longer run.
- **DCRED-036:** ainfra MUST redact every acquired value, also in its base64,
  URL-encoded, and JSON-escaped form, from diagnostics, results, logs, and
  rendered engine output. Raw engine evidence keeps the rules of `ainfra@v1`.

## Plan binding

- **DCRED-040:** For every slot used while planning or needed by the planned
  operation, the plan record MUST contain the slot, profile name, provider,
  delivery, authority, and version defined in [interfaces.toml](interfaces.toml).
  It MUST NOT contain the value or anything derived from it.
- **DCRED-041:** Apply and destroy MUST acquire again and compare. A change of
  profile name, provider, delivery, or authority MUST stop the operation with
  exit code 5 before the engine starts.
- **DCRED-042:** A change of version alone MUST stop the operation in the same
  way unless the profile sets `allowRotation: true`.
- **DCRED-043:** Authority of a native source MUST be reported as
  `operator-managed`. ainfra MUST NOT claim that it verified it.
- **DCRED-044:** A plan record without credential entries MUST stay valid for a
  template without slots, and MUST be refused for a template with slots.

## Lifetime

- **DCRED-050:** When an OpenBao token or lease ends before `minimumLifetime`
  (default 15 minutes) and cannot be renewed to reach it, ainfra MUST stop
  before the engine starts.
- **DCRED-051:** ainfra MUST renew a renewable token or lease when two thirds
  of its lifetime have passed, for as long as the child runs.
- **DCRED-052:** When a renewal fails and the remaining lifetime is below one
  minute, ainfra MUST interrupt the child, record the operation as
  inspection-required, and exit with code 6.
- **DCRED-053:** After the child ends, ainfra MUST revoke a lease and a token
  that it obtained itself. It MUST NOT revoke a token read from a token file.
- **DCRED-054:** A failed removal or revocation MUST be reported as an error
  with the original outcome preserved. It MUST NOT be reported as a successful
  operation.

## Inspection

- **DCRED-060:** `ainfra doctor deployment` MUST check slots, bindings,
  profiles, and required executables without acquiring a value.
- **DCRED-061:** The MCP resource `ainfra://credentials/v1` MUST list the
  supported providers, their authentication methods, delivery forms, and
  whether authority and version can be verified. It MUST NOT list configured
  profiles.
- **DCRED-062:** The Hetzner Kubernetes baseline MUST declare the slot
  `hcloud-api` and document the minimum token scope, the direct-tool
  equivalent, expiry, and teardown.

## Security and data

| Data | Class | Handling |
|---|---|---|
| Credential value, OpenBao token, JWT | restricted | Memory only, except for `file` delivery (`DCRED-033`). Never in arguments, configuration, records, results, or logs. |
| Profile (address, path, role, file names) | internal | Operator configuration. Names of profiles may appear in results; addresses and paths appear only in the plan record and in local text output, never in MCP results. |
| Plan binding | internal | Owner-only run evidence. Contains no value and no digest of one. |

| Threat | Control |
|---|---|
| A template or deployment redirects a slot to another secret | Profiles come only from operator configuration (`DCRED-012`, `DCRED-015`). |
| A template injects code through a destination variable | Reserved names (`DCRED-004`). |
| Another credential is used after review | Comparison before the engine starts (`DCRED-041`, `DCRED-042`); not detectable for native sources (`DCRED-043`). |
| A value leaks into output | Redaction (`DCRED-036`); values never enter arguments. |
| A value stays on disk after a crash | Private runtime directory and removal at the next start (`DCRED-033`, `DCRED-035`). |
| A provider or template reads the value it was given | Not preventable. OpenTofu providers and Ansible run the template's code. Approve only templates you would run, and use narrowly scoped credentials. |
