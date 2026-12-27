#!/bin/sh
# Prints desktop.json, the manifest installed apps read through
# releases/latest/download/ (docs/arch/008-desktop-auto-update.md, Data model):
#   sh desktop/scripts/update-manifest.sh <vN.N.N> <zip> > desktop.json
# The archive's URL is the version's own, never `latest`; its size and digest
# are those of <zip>. A tag that is not vN.N.N, or a missing or empty zip,
# prints nothing and fails.
set -eu
tag=${1:-}
zip=${2:-}
fail() {
	echo "update-manifest: $1" >&2
	exit 1
}
# The first pattern also keeps a second line out, which grep alone would not.
case $tag in
*[!v0-9.]*) fail "not a release tag (vN.N.N): $tag" ;;
esac
printf '%s\n' "$tag" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$' || fail "not a release tag (vN.N.N): $tag"
[ -s "$zip" ] || fail "no archive, or an empty one: $zip"
size=$(wc -c <"$zip" | tr -d ' ')
sha=$(shasum -a 256 "$zip" | cut -d' ' -f1)
[ "${#sha}" -eq 64 ] || fail "no sha256 for $zip"
repo=https://github.com/Guria-Studio/orch/releases
printf '{"schema":1,"version":"%s","url":"%s/tag/%s","archive":{"url":"%s/download/%s/orch-desktop_%s_macos_universal.zip","size":%s,"sha256":"%s"}}\n' \
	"$tag" "$repo" "$tag" "$repo" "$tag" "$tag" "$size" "$sha"
