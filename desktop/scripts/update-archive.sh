#!/bin/sh
# Zips the packaged app for the in-app update and writes <zip>.sha256:
#   sh desktop/scripts/update-archive.sh <path/to/orch.app> <out.zip> [--verify]
# The zip must hold orch.app and nothing else: no __MACOSX/ or ._ entries (the
# app's extractor restores no extended attributes and refuses a second
# top-level entry). With --verify (a signed, stapled app) the copy extracted
# from the zip must pass codesign, Gatekeeper and stapler, so the bytes that
# are published are the bytes that were checked. On any failure it leaves no
# zip and no .sha256. macOS only (ditto); release-desktop.yml runs it.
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

entries=$(zipinfo -1 "$zip")
bad=$(printf '%s\n' "$entries" | awk -F/ '$1 != "orch.app" || /(^|\/)\._/ || /(^|\/)__MACOSX(\/|$)/')
[ -z "$bad" ] || fail "$zip has entries outside orch.app, or AppleDouble files:
$bad"
printf '%s\n' "$entries" | grep -Fqx 'orch.app/Contents/Info.plist' || fail "$zip has no orch.app/Contents/Info.plist"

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
