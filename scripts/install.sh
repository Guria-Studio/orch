#!/bin/sh
# scripts/install.sh — download and install the latest orch Go binary
# release. See docs/RELEASING.md for the tag scheme and what
# .github/workflows/release-go.yml builds; this script only consumes an
# already-published release, it doesn't build anything.
#
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/Guria-Studio/orch/main/scripts/install.sh | sh
#   ./scripts/install.sh                 # latest release
#   ./scripts/install.sh v0.12.0         # a specific tag
#
# Env overrides:
#   INSTALL_DIR   Where the binary lands. Default: $HOME/.local/bin.
#   ORCH_VERSION  Same as passing a version argument.
#   ORCH_VERIFY_ATTESTATION=1
#                 Also check the archive's build provenance with
#                 `gh attestation verify` (needs the GitHub CLI, logged in, and
#                 a release from after provenance was added; see
#                 docs/RELEASING.md). Off by default.
#
# The archive is always checked against the release's checksums.txt, and the
# install stops when it cannot be: no checksums.txt, the archive not listed in
# it, or a hash that does not match. Nothing unverified reaches INSTALL_DIR.
#
# POSIX sh, not bash: the documented one-liner pipes this into `sh`, which
# is dash on Debian/Ubuntu, and dash 0.5.12 (Ubuntu 24.04) has no
# `set -o pipefail` — a bashism here made the install die on its first
# line (#442). Keep it to POSIX; `shellcheck -s sh scripts/install.sh`.
set -eu

REPO="Guria-Studio/orch"
INSTALL_DIR="${INSTALL_DIR:-$HOME/.local/bin}"
VERSION="${ORCH_VERSION:-${1:-latest}}"

die()  { echo "error: $*" >&2; exit 1; }
info() { echo "==> $*"; }

# sha256 of a file, hex only. Linux has sha256sum; macOS has shasum (and
# sha256sum only on recent releases).
sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sum=$(sha256sum "$1") || return 1
  else
    sum=$(shasum -a 256 "$1") || return 1
  fi
  echo "${sum%% *}"
}

command -v sha256sum >/dev/null 2>&1 || command -v shasum >/dev/null 2>&1 \
  || die "need sha256sum or shasum to verify the download"
if [ "${ORCH_VERIFY_ATTESTATION:-}" = "1" ]; then
  command -v gh >/dev/null 2>&1 \
    || die "ORCH_VERIFY_ATTESTATION=1 needs the GitHub CLI (gh): https://cli.github.com"
fi

# ---- resolve OS/arch, matching .goreleaser.yaml's build matrix exactly -----

os="$(uname -s)"
case "$os" in
  Linux)  goos=linux ;;
  Darwin) goos=darwin ;;
  *) die "unsupported OS: $os (orch ships linux and darwin only)" ;;
esac

arch="$(uname -m)"
case "$arch" in
  x86_64|amd64)  goarch=amd64 ;;
  arm64|aarch64) goarch=arm64 ;;
  *) die "unsupported architecture: $arch (orch ships amd64 and arm64 only)" ;;
esac

# ---- resolve the tag --------------------------------------------------------

if [ "$VERSION" = "latest" ]; then
  # Neither /releases/latest nor the newest v* tag is safe: the archived
  # Python line published v0.5.1…v0.10.1 (no -py suffix, wheels only) and
  # v0.11.0-py, so picking by tag name 404'd on v0.10.1 (#234). Pick the
  # newest release that actually carries this platform's Go archive — the
  # API lists releases newest first.
  # The answer is read on its own: without pipefail, a failed curl in a
  # pipeline would leave TAG empty and read as "there is no release". Naming a
  # version skips the API and its hourly limit.
  releases=$(curl -fsSL "https://api.github.com/repos/${REPO}/releases") \
    || die "could not ask GitHub for orch's releases. It may be its limit of 60 requests an hour without an account, counted per internet connection; it may also be the network. Passing a version from https://github.com/${REPO}/releases avoids the limit: curl -fsSL https://raw.githubusercontent.com/${REPO}/main/scripts/install.sh | sh -s -- vX.Y.Z"
  TAG=$(printf '%s\n' "$releases" \
    | grep -o "releases/download/v[0-9][^/\"]*/orch_v[^/\"]*_${goos}_${goarch}\.tar\.gz" \
    | head -n 1 \
    | sed -E 's#releases/download/([^/]+)/.*#\1#')
  [ -n "$TAG" ] || die "no release has an orch binary for ${goos}/${goarch} yet — see https://github.com/${REPO}/releases, or build from source (docs/RELEASING.md)"
else
  TAG="$VERSION"
fi

ASSET="orch_${TAG}_${goos}_${goarch}.tar.gz"
URL="https://github.com/${REPO}/releases/download/${TAG}/${ASSET}"
CHECKSUMS_URL="https://github.com/${REPO}/releases/download/${TAG}/checksums.txt"

info "Installing orch ${TAG} (${goos}/${goarch}) to ${INSTALL_DIR}"

TMP_DIR=$(mktemp -d)
trap 'rm -rf "$TMP_DIR"' EXIT

info "Downloading ${ASSET}..."
curl -fsSL -o "${TMP_DIR}/${ASSET}" "$URL" \
  || die "download failed: $URL — ${TAG} has no orch binary for ${goos}/${goarch} (releases before v0.12.0 are the Python line). Omit the version to get the newest Go release."

# A failure anywhere below stops the install: an archive that cannot be
# checked is not installed (it used to warn and carry on without a
# checksums.txt).
info "Verifying checksum..."
curl -fsSL -o "${TMP_DIR}/checksums.txt" "$CHECKSUMS_URL" \
  || die "could not download checksums.txt for ${TAG} ($CHECKSUMS_URL) — refusing to install an archive that cannot be verified"
# goreleaser writes "<sha256>  <file>"; a leading '*' marks binary mode.
expected=$(awk -v f="$ASSET" '$2 == f || $2 == "*" f { print $1; exit }' "${TMP_DIR}/checksums.txt")
[ -n "$expected" ] \
  || die "${ASSET} is not listed in ${TAG}'s checksums.txt — refusing to install an archive that cannot be verified"
actual=$(sha256_of "${TMP_DIR}/${ASSET}") \
  || die "could not compute the sha256 of ${ASSET}"
[ "$actual" = "$expected" ] \
  || die "checksum mismatch for ${ASSET}: checksums.txt says ${expected}, the download is ${actual}. Not installing it; try again, and report it if it persists: https://github.com/${REPO}/issues"

if [ "${ORCH_VERIFY_ATTESTATION:-}" = "1" ]; then
  info "Verifying build provenance..."
  gh attestation verify "${TMP_DIR}/${ASSET}" --repo "$REPO" >/dev/null \
    || die "build provenance verification failed for ${ASSET} (gh attestation verify --repo ${REPO}). Not installing it."
fi

tar -xzf "${TMP_DIR}/${ASSET}" -C "$TMP_DIR" orch

mkdir -p "$INSTALL_DIR"
install -m 0755 "${TMP_DIR}/orch" "${INSTALL_DIR}/orch"

info "Installed: $("${INSTALL_DIR}/orch" --version)"

case ":$PATH:" in
  *":${INSTALL_DIR}:"*) ;;
  *) echo "warning: ${INSTALL_DIR} is not on your PATH — add it, e.g.:" >&2
     echo "    export PATH=\"${INSTALL_DIR}:\$PATH\"" >&2 ;;
esac

info "Next: run \`orch dashboard\` and open the page it prints — it walks you through your first project."
