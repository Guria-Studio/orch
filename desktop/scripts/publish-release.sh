#!/bin/sh
# Attaches what the package job built to the tag's release:
#   TAG=v1.2.3 DMG=<name> GH_REPO=owner/repo sh desktop/scripts/publish-release.sh <dist>
# desktop.json goes up LAST: installed apps must never read a manifest whose
# archive is not there yet. So the old manifest is deleted before the first
# upload (during a re-run apps see a 404, not a digest that disagrees), and the
# new one is uploaded only after the zip on the release is downloaded again and
# matches it. No manifest for a fork, a suffixed tag or a GitHub pre-release,
# and none when the run has no zip (unsigned); such a run also leaves an
# earlier manifest and its archive alone.
set -eu
dist=$1
: "${TAG:?}" "${DMG:?}" "${GH_REPO:?}"
zip="orch-desktop_${TAG}_macos_universal.zip"
manifest="$dist/desktop.json"
fail() {
	echo "::error::publish-release: $1"
	exit 1
}
if [ -f "$manifest" ] && [ ! -f "$dist/$zip" ]; then
	fail "there is a manifest but no $zip"
fi

if [ -f "$dist/$zip" ]; then
	assets=$(gh release view "$TAG" --json assets --jq '.assets[].name')
	if printf '%s\n' "$assets" | grep -Fqx desktop.json; then
		gh release delete-asset "$TAG" desktop.json --yes
	fi
fi
gh release upload "$TAG" "$dist/$DMG" "$dist/$DMG.sha256" --clobber
if [ -f "$dist/$zip" ]; then
	gh release upload "$TAG" "$dist/$zip" "$dist/$zip.sha256" --clobber
fi

skip() {
	echo "::notice::no update manifest for $TAG: $1"
	exit 0
}
[ -f "$manifest" ] || skip "this run built none"
[ "$GH_REPO" = Guria-Studio/orch ] || skip "$GH_REPO is not Guria-Studio/orch"
printf '%s\n' "$TAG" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$' || skip "the tag has a suffix"
prerelease=$(gh release view "$TAG" --json isPrerelease --jq .isPrerelease)
[ "$prerelease" = false ] || skip "the release is a pre-release"

tmp=$(mktemp -d "${TMPDIR:-/tmp}/orch-publish.XXXXXX")
trap 'rm -r "$tmp" 2>/dev/null || true' EXIT
gh release download "$TAG" --pattern "$zip" --dir "$tmp"
sha=$(shasum -a 256 "$tmp/$zip" | cut -d' ' -f1)
url="https://github.com/Guria-Studio/orch/releases/download/$TAG/$zip"
for want in "\"version\":\"$TAG\"" "\"url\":\"$url\"" "\"sha256\":\"$sha\""; do
	grep -Fq "$want" "$manifest" || fail "desktop.json does not match the release's $zip: no $want"
done
gh release upload "$TAG" "$manifest" --clobber
