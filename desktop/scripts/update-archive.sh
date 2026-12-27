#!/bin/sh
# Zips the packaged app for the in-app update and writes <zip>.sha256:
#   sh desktop/scripts/update-archive.sh <path/to/orch.app> <out.zip> [--verify]
# The zip must pass the check the app applies before unpacking it: only
# orch.app, no links, no AppleDouble files, nothing others may write, a program
# its owner can run. With --verify (a signed, stapled app) the copy extracted
# from the zip must pass codesign, Gatekeeper and stapler, so the bytes that
# are published are the bytes that were checked. On any failure it leaves no
# zip and no .sha256. macOS only (ditto), needs go; release-desktop.yml runs it.
set -eu
app=$1
zip=$2
verify=${3:-}
tmp=
ok=
cleanup() {
	[ -z "$tmp" ] || rm -r "$tmp" 2>/dev/null || true
	[ -n "$ok" ] || rm -f "$zip" "$zip.sha256"
}
trap cleanup EXIT

fail() {
	echo "::error::update-archive: $1" >&2
	exit 1
}

mkdir -p "$(dirname "$zip")"
rm -f "$zip" "$zip.sha256"
ditto -c -k --norsrc --keepParent "$app" "$zip"

# The app's own check of an update archive (internal/appupdate, Inspect): what
# installed apps would refuse is not published.
root=$(cd "$(dirname "$0")/../.." && pwd)
built=$(cd "$(dirname "$zip")" && pwd)/$(basename "$zip")
(cd "$root" && go run ./internal/appupdate/checkarchive "$built") ||
	fail "$zip is not an archive the app would install (see the line above)"

if [ "$verify" = --verify ]; then
	tmp=$(mktemp -d "${TMPDIR:-/tmp}/orch-zip.XXXXXX")
	ditto -x -k "$zip" "$tmp"
	codesign --verify --deep --strict "$tmp/orch.app"
	spctl --assess --type execute --verbose "$tmp/orch.app"
	xcrun stapler validate "$tmp/orch.app"
fi

(cd "$(dirname "$zip")" && shasum -a 256 "$(basename "$zip")" >"$(basename "$zip").sha256")
ok=1
cat "$zip.sha256"
