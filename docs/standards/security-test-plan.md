# Security test plan

This plan names the check for each vulnerability class of the
[security testing standard](../../.standards/security-testing.md) (`SCT-007`).
Tests run only against this repository's code, the simulated services in
`test/hcloudmock/` and `test/baomock/`, and disposable containers. No test may
reach a real provider account without the owner's approval.

The gates are `scripts/validate-all` and `scripts/test-all` for each change and
`scripts/release-checks.sh run VERSION` for each release. `go.mod` pins the
version of each Go tool and `uv.lock` the version of each Python tool. The
devcontainer provides `gitleaks`.

| Class | Method and tool | Gate |
|---|---|---|
| Injection into commands and paths | `gosec`; tests of argument arrays, contained paths, and symlinks in `internal/exec`, `internal/security`, and `internal/source` | Change |
| Parsers and decoders | Go fuzz tests (`Fuzz*`). `go test` runs their seeds. | Change for the seeds; longer runs by hand, see below |
| Secrets in the history | `gitleaks` | Release |
| Secrets in output and records | Redaction tests in `internal/security`; canary values in `test/credentials/` and `scripts/test-infra` | Change; `scripts/test-infra` by hand |
| Dependencies | `govulncheck` | Change and release |
| Licences | `scripts/validate-licences` | Change |
| Cryptography | `gosec`; negative tests for signed approvals in `test/blackbox/` and for handovers in `test/handover_verifier_test.py` | Change |
| Containers and network | `ansible-lint`; `tests/policy.py` of the template; `scripts/test-containers` checks the firewall | Change; `scripts/test-containers` by hand |
| Agent tool abuse | `TestDeploymentTextCannotChangeTheRegistry`; tests of refused, replayed, and altered approvals | Change |
| Gates that install or elevate | Review of `scripts/install.sh` and `scripts/container-gate-host`; `scripts/test-install.sh` | Change |

Run one fuzz test longer after a change to its parser:

```bash
go test ./internal/lock -run '^$' -fuzz FuzzRead -fuzztime 60s
```

## Classes that do not apply

ainfra is a local command line program, and its MCP server speaks only over
standard input and output. It has no HTTP interface and no accounts. Therefore
these classes do not apply: server-side request forgery, cross-origin requests
and open redirects, authorization between tenants, access tokens of a deployed
service, load limits of a deployed service, and health or debug endpoints.

Output encoding, headers, and TLS apply only to the documentation site. The
site is static, and its host sets the headers.

## Known gaps

- There was no penetration test yet (`SCT-022`).
- The tests for agent tool abuse are not a versioned corpus of injected
  instructions (`ANI-052`).
- No tool lints the container files of the tests or the template.
- The headers and TLS settings of the documentation site are not checked.
