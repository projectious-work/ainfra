#!/usr/bin/env bash
# Build the complete cross-platform release payload in the development
# container. Host-side signing consumes this script's immutable output; it
# never recompiles or modifies an archive.

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
integrity_tool="${AINFRA_RELEASE_INTEGRITY:-$repo_root/scripts/release-integrity.py}"
version=""
dry_run=false

die() {
  printf 'release packaging failed: %s\n' "$*" >&2
  exit 1
}

usage() {
  printf '%s\n' \
    'usage: scripts/package-release.sh --version=SEMVER [--dry-run]'
}

while (($# > 0)); do
  case "$1" in
    --version=*) version="${1#--version=}" ;;
    --dry-run) dry_run=true ;;
    *) usage >&2; exit 2 ;;
  esac
  shift
done

version="${version#v}"
[[ "$version" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$ ]] ||
  die "invalid semantic version: $version"

cd "$repo_root"

# Build with exactly the Go version of go.mod, even where a newer one is installed.
GOTOOLCHAIN="go$(awk '$1 == "go" { print $2 }' go.mod)"
export GOTOOLCHAIN

for tool in git go python3 tar gzip syft sha256sum; do
  command -v "$tool" >/dev/null 2>&1 || die \
    "[DEVCONTAINER ONLY] missing tool: $tool; return to the ainfra devcontainer and rerun release-package; do not install Go on the host"
done

release_root="$repo_root/dist/release"
destination="$release_root/$version"

if [[ "$dry_run" == true ]]; then
  printf '%s\n' \
    "release-package dry-run: would create $destination" \
    'targets: linux/amd64 linux/arm64 darwin/amd64 darwin/arm64' \
    'outputs: installer, four archives, four SPDX JSON SBOMs, checksums.sha256'
  exit 0
fi

[[ -z "$(git status --porcelain)" ]] || die 'worktree is not clean'
[[ ! -e "$destination" ]] || die "release directory already exists: $destination"

"$integrity_tool" require \
  "--version=$version" --stage=frozen

mkdir -p "$release_root"
staging="$release_root/.${version}.packaging.$$"
[[ ! -e "$staging" ]] || die "staging directory already exists: $staging"
mkdir -m 0700 "$staging"
mkdir -m 0700 "$staging/.go-build-cache"
mkdir -m 0700 "$staging/.go-module-cache"
mkdir -m 0700 "$staging/.syft-cache"

cleanup() {
  if [[ -d "$staging" ]]; then
    chmod -R u+w -- "$staging" 2>/dev/null || true
    rm -rf -- "$staging"
  fi
}
trap cleanup EXIT

source_epoch="$(git show -s --format=%ct HEAD)"

package_target() {
  local target_os=$1
  local target_arch=$2
  local base="ainfra_${version}_${target_os}_${target_arch}"
  local package_root="$staging/package/$base"
  local archive="$staging/$base.tar.gz"
  local sbom="$staging/$base.spdx.json"

  mkdir -p "$package_root"
  printf '+ build %s/%s\n' "$target_os" "$target_arch"
  CGO_ENABLED=0 GOOS="$target_os" GOARCH="$target_arch" \
    GOCACHE="$staging/.go-build-cache" \
    GOMODCACHE="$staging/.go-module-cache" \
    go build -trimpath -buildvcs=true \
    -ldflags "-X main.injectedVersion=$version" \
    -o "$package_root/ainfra" ./cmd/ainfra
  cp LICENSE README.md "$package_root/"
  CGO_ENABLED=0 GOOS="$target_os" GOARCH="$target_arch" \
    GOCACHE="$staging/.go-build-cache" \
    GOMODCACHE="$staging/.go-module-cache" \
    python3 scripts/validate-licences \
    --notices "$package_root/THIRD_PARTY_NOTICES"

  printf '+ archive %s\n' "${archive##*/}"
  tar --sort=name \
    --mtime="@$source_epoch" \
    --owner=0 --group=0 --numeric-owner \
    -C "$staging/package" -cf - "$base" |
    gzip -n >"$archive"

  printf '+ sbom %s\n' "${sbom##*/}"
  SYFT_CHECK_FOR_APP_UPDATE=false \
    SYFT_CACHE_DIR="$staging/.syft-cache" \
    syft "$archive" -o "spdx-json=$sbom"
  rm -rf -- "$package_root"
}

package_target linux amd64
package_target linux arm64
package_target darwin amd64
package_target darwin arm64
cp scripts/install.sh "$staging/install.sh"
chmod 0755 "$staging/install.sh"
rmdir "$staging/package"
rm -rf -- "$staging/.go-build-cache"
chmod -R u+w -- "$staging/.go-module-cache"
rm -rf -- "$staging/.go-module-cache"
rm -rf -- "$staging/.syft-cache"

(
  cd "$staging"
  sha256sum \
    "install.sh" \
    "ainfra_${version}_darwin_amd64.tar.gz" \
    "ainfra_${version}_darwin_amd64.spdx.json" \
    "ainfra_${version}_darwin_arm64.tar.gz" \
    "ainfra_${version}_darwin_arm64.spdx.json" \
    "ainfra_${version}_linux_amd64.tar.gz" \
    "ainfra_${version}_linux_amd64.spdx.json" \
    "ainfra_${version}_linux_arm64.tar.gz" \
    "ainfra_${version}_linux_arm64.spdx.json" \
    >checksums.sha256
  sha256sum --check checksums.sha256
)

mv "$staging" "$destination"
trap - EXIT

"$integrity_tool" record \
  "--version=$version" --stage=packaged

printf '%s\n' \
  "release packaging complete: $destination" \
  "source commit: $(git rev-parse HEAD)"
