# Contributing to ainfra

Everyone who takes part follows the [code of conduct](CODE_OF_CONDUCT.md).

## Prerequisites

- Go 1.26.12, matching the version selected by `go.mod`.
- Hugo Extended, Node.js, and npm, compatible with the pinned
  projectious.work brand-theme module.
- OpenTofu and Ansible for engine integration work.

## Build

Build the CLI and all four supported release targets with:

```bash
go build ./cmd/ainfra
scripts/build-targets.sh
```

Build the end-user documentation locally with:

```bash
docs/scripts/build.sh
```

## Test

Validate the normative v1 specification with:

```bash
uv run scripts/validate-specs
```

Check the company standards, the specification layout, and the licences of all
dependencies with:

```bash
python3 .standards/standards.py check
python3 .standards/standards.py check-specs
uv run scripts/validate-licences
```

`check-specs` needs the freeze tags: run `git fetch origin
'refs/tags/spec/*:refs/tags/spec/*'` first. `scripts/validate-all` runs all
three. A new dependency whose licence needs a review or an approval is recorded
in [`docs/standards/licences.toml`](docs/standards/licences.toml).

Test the infrastructure lifecycle without a provider account or cost:

```bash
scripts/test-infra
```

The script runs the Hetzner template through the compiled CLI, OpenTofu, and
the real Hetzner provider against a simulated API in `test/hcloudmock/`. It
covers plan, apply, inventory, a repeated plan, bastion removal, destroy with a
leak check, rate limits, and recovery from partial failures. It also tests
credentials with an OpenBao simulated in `test/baomock/` and the real `sops`.
Some of these tests wait for the end of a lease, so the script takes about two
minutes. It needs OpenTofu, `sops` 3.9.0 or later, and `age-keygen`, and
downloads the locked providers once from GitHub.

The Google Cloud template runs the same way against the Compute Engine API
simulated in `test/gcemock/`, and the AWS template against
[moto](https://github.com/getmoto/moto), extended in `test/awsmock/server.py`.
The AWS tests also need `uv` and 1 GB in `tmp/` for the unpacked provider.

No server is started, so the script does not test Ansible, K3s, or networking,
and it does not replace the live certification of a template.

Test Ansible, K3s, and OpenBao in containers on your own computer:

```bash
scripts/test-containers
```

The script needs only Docker, on Linux or macOS, with 7 GB of memory, or 3 GB
with `--small`. It builds ainfra and starts three K3s servers and one worker as
Debian containers with systemd. It then deploys the Hetzner template to them
with credentials from OpenBao, plans again, hands the target over, runs pods,
checks the firewall, and destroys the deployment. At the end it removes its
containers and writes an archive with the report and the logs to
`tmp/test-containers/`. The archive names the tested commit. Known credentials
are redacted in it, and it leaves out the kernel messages of the host. The
images stay in Docker, so that the next run is faster.

With `--flux`, the script tests `templates/hetzner-kubernetes-gitops` instead:
it adds a local Git server and checks the first sync, a changed Flux, a new
repository key, refused inputs, and the teardown. With `--argocd`, it does the
same with `templates/hetzner-kubernetes-argocd`. These templates share most files
with the baseline and with each other. `scripts/sync-gitops-template` copies them
and says where to change them.

- The servers are privileged containers. K3s loads kernel modules and changes
  network settings of the host kernel, so use a computer that you trust with
  that. The script does not change the clock or the audit rules of the host.
- The network `10.42.0.0/16` must be free.
- Behind a proxy that inspects TLS, set `AINFRA_TEST_PROXY` to its address and
  `AINFRA_TEST_CA` to its certificate file.
- Not covered: the real Hetzner API, cloud-init, a connected Cloudflare Tunnel,
  the audit service, and dynamic OpenBao credentials.

`scripts/test-infra` also runs the Azure template against a simulated API in
`test/azuremock/`. The first run downloads the Azure provider from GitHub, about
60 MB, and needs about 220 MB of disk space. With this template the script takes
about 3 minutes. `scripts/test-infra -short` skips the longest test.

To explore by hand, start the API with `go run ./test/hcloudmock/cmd/hcloud-mock`
and set its address as the `endpoint` of the `hcloud` provider block in a copy
of the template. ainfra does not forward `HCLOUD_ENDPOINT`. Faults can be
injected with `POST /_mock/faults`; `test/hcloudmock/fault.go` describes them.

Documentation changes must also pass a clean production build.

## Release environments

The release deliberately crosses one trust boundary. Run commands in this
order and in the environment shown:

> **Do not paste the complete release sequence into one terminal.** Commands
> marked **HOST** run in the normal host checkout. Commands marked
> **DEVCONTAINER** run in that checkout's ainfra devcontainer. The checkout is
> shared between them, so no second clone, checkout, worktree, or artifact copy
> is required. Go is never required on the host.

| Order | Environment | Command | Required tools | Result |
|---|---|---|---|---|
| 1 | Host | `release-freeze` | Git, GitHub CLI, Python | Immutable commit and tree identity |
| 2 | Devcontainer | `release-package` | Git, Go, Python, tar, gzip, Syft, sha256sum | Four cross-built archives, four archive SBOMs, and checksums |
| 3 | Host | `release-host-prepare` | Git, Python | Immutable, checksum-verified gate input |
| 4 | Host | `release-host` | uv, Docker, Syft, Grype | Container smoke-test, image SBOM, vulnerability report, and evidence |
| 5 | Host | `release-publish --dry-run` | Git, GitHub CLI | Publication and credential preflight without mutation |
| 6 | Host | `release-sign` | Cosign | Signed and verified checksum manifest |
| 7 | Host | `release-publish` | Git, GitHub CLI, Cosign | Tag, prerelease assets, and independent verification |

`release-package` is the only command that compiles Go. Do not run it on the
host. Syft is required in both environments for different subjects: the
devcontainer inventories the publishable archives, while the host inventories
the independently built container image. The host never compiles or modifies
the release archives.

Before the release pull request, run the release checks in the devcontainer on
the release branch and add the result to the pull request:

```bash
scripts/release-checks.sh run 1.0.0-beta.1
```

`release-freeze` refuses to run while any pull request against `main` is open,
including those of Dependabot. Merge or close them first.

Merge the release pull request (`release/vX.Y.Z`) into `main` before any
artifact is built. Then freeze the identity of that commit from a clean
worktree.

### 1. HOST — freeze the release identity

Run this in a host terminal from the repository root:

```bash
scripts/maintain.sh release-freeze --version=1.0.0-beta.1
```

Every later command verifies the ignored `tmp/release/<version>/` state. No
merge, rebase, dependency update, or generation is permitted
after this point.

### 2. DEVCONTAINER — package the release

Enter or attach to the ainfra devcontainer, open the shared repository root,
and run the following command there. If the command reports that `go` is
missing, it is being run in the wrong environment; do not install Go on the
host.

The devcontainer packages all four supported targets, including their SBOMs
and checksum manifest:

```bash
scripts/maintain.sh release-package --version=1.0.0-beta.1
```

The repository pins an aibox release that provides its complete
`supply-chain` addon. After changing that pin or its tool selections, run
`aibox apply` on the host and rebuild the devcontainer. Before packaging,
verify `go version`, `gitleaks version`, `osv-scanner --version`,
`syft version`, `grype version`, and `cosign version` inside the rebuilt
devcontainer.

### 3. HOST — prepare and run the container gate

After packaging succeeds, return to the host terminal in the same repository
root. Preparation verifies the archives and copies their binaries into an
immutable validation input:

```bash
scripts/maintain.sh release-host-prepare --version=1.0.0-beta.1
```

The command prints a unique ignored directory below `tmp/container-gate/`.
Review its immutable `input/`, the current source diff, and
[`scripts/container-gate-host`](scripts/container-gate-host). A human operator
may then run the jointly reviewed launcher and Python entrypoint on a host with
uv, Docker, Syft, and Grype.

The gate pins Python 3.13.14. The launcher asks uv to install or reuse that
exact managed runtime and creates a private virtual environment inside the
prepared run. No manual Python path or digest approval is required. The first
run may access the network to acquire Python; later runs reuse uv's cache.
On the host, select the newest unused run for exactly that version:

```bash
scripts/maintain.sh release-host --version=1.0.0-beta.1 --dry-run
```

The host gate always creates evidence only; `--dry-run` makes that
non-publishing behavior explicit. The version-scoped handover removes any need
to copy or type the generated timestamp/random run identifier.

The launcher creates `runtime/bootstrap/`, records the selected uv and Python
paths, versions, and executable digests, and then directly executes the Python
entrypoint. On macOS, one
installation possibility is:

```bash
brew install uv syft grype
brew install --cask docker
```

Start Docker Desktop, install its CLI tools into `/usr/local/bin`, and enable
the default Docker socket. The gate checks all required executables before it
creates authoritative `evidence/` and prints OS-specific installation
guidance when a container tool is missing. uv's managed Python and download
cache use the fixed per-user cache documented by the release specification;
all other per-run state remains below `runtime/`.

On Linux, install Docker Engine from the distribution or Docker's official
repository, and install Syft and Grype into `/usr/local/bin`, `/usr/bin`, or
the fixed Linuxbrew prefix. Both conventional and rootless Docker daemons are
supported because the gate invokes only the Docker CLI and does not select or
mount a socket itself.

Go is required only inside the devcontainer. Host preparation requires Git and
Python, consumes the checksum-verified release archives, and never compiles
release artifacts.

## Release checksum signing

The following `release-package` example is a **DEVCONTAINER** command. It
writes the four
publishable archives, their SPDX JSON SBOMs, and `checksums.sha256` below
`dist/release/<version>/`:

```bash
scripts/maintain.sh release-package --version=1.0.0-beta.1
```

The command requires a clean worktree, refuses to overwrite an earlier
release directory, injects the release version, uses the source commit time for
reproducible archives, and verifies the completed checksum manifest. On the
host, install Cosign once:

```bash
brew install cosign
```

Before signing, validate the prepared directory without opening a browser or
creating a public transparency-log entry:

```bash
scripts/maintain.sh release-sign --version=1.0.0-beta.1 --dry-run
```

Also run the non-mutating publication preflight. It verifies the frozen
identity, host evidence, checksums, release notes, remote connectivity, and
repository credentials before the interactive signing step:

```bash
scripts/maintain.sh release-publish --version=1.0.0-beta.1 --dry-run
```

For the release, run the same command without `--dry-run`:

```bash
scripts/maintain.sh release-sign --version=1.0.0-beta.1
```

Cosign opens Sigstore's login flow. Select GitHub and authenticate as the
`projectious` user. The script signs `checksums.sha256`, writes
`checksums.sha256.sigstore.json`, and immediately verifies the bundle against
the fixed identity `info@projectious.work` and OIDC issuer
`https://github.com/login/oauth`. The browser authorization flow starts at
`https://oauth2.sigstore.dev/auth`, but that endpoint is not the issuer claim
in the Fulcio certificate. `GH_TOKEN` is not used for signing; it
remains available to the later GitHub release publication stage.

GitHub email configuration and Cosign installation are one-time setup. The
interactive approval, short-lived Fulcio certificate, Rekor entry, signature,
and verification are intentionally repeated for every release.

With the exact release commit checked out on `main`, validate publication without changing GitHub:

```bash
scripts/maintain.sh release-publish --version=1.0.0-beta.1 --dry-run
```

The real command creates the immutable annotated tag, uploads the eleven
prepared assets as a GitHub prerelease, downloads them into a private
temporary directory, and independently re-verifies checksums and the Sigstore
identity.
It is safely resumable after a matching local tag, remote tag, or GitHub
release was created by an interrupted prior attempt:

```bash
scripts/maintain.sh release-publish --version=1.0.0-beta.1
```

Do not give an agent container-runtime authority. Do not alter the host script
after owner review without new, explicit owner permission. The host script
creates `evidence/`, fails rather than overwriting an existing run, removes
only its unique temporary image, and retains its result for review.

## Before committing

Run the relevant local build, test, formatting, linting, and security checks.
All repository validation and publication runs locally. Do not introduce
GitHub Actions or another hosted CI or deployment path.

## Commit message format

Use Conventional Commits such as `feat:`, `fix:`, `docs:`, and `chore:`.
Reference the relevant GitHub issue or pull request when one exists.

## Branches and releases

ainfra uses *GitHub Flow*: `feat/`, `fix/`, `chore/`, and `spec/` branches
start from `main` and are squash-merged into it after review. `lts/v0` takes
bug fixes for v0 only. Read
[`docs/engineering/release-engineering.md`](docs/engineering/release-engineering.md)
before changing a long-lived branch or preparing a release.

## Repository layout

| Path | Owns |
|---|---|
| `docs/` | Hugo/projectious.work brand-theme end-user documentation |
| `docs/specs/` | Normative specifications, examples, schemas, and fixtures |
| `scripts/` | Local validation and release tooling |
| `test/` | Black-box and integration tests and the simulated provider APIs |
| `context/` | processkit-managed project context |
