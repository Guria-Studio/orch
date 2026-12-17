#!/bin/sh
# Stamps the app's version into a packaged Info.plist:
#   sh scripts/stamp-version.sh <bin/orch.app/Contents/Info.plist> <version>
# <version> is the Taskfile's VERSION (`git describe --tags`, or
# ORCH_DESKTOP_VERSION in the release workflow), e.g. v0.31.0 or
# v0.31.0-3-gabc1234-dirty. macOS reads CFBundleShortVersionString and
# CFBundleVersion as numbers, so both get the leading MAJOR.MINOR.PATCH
# (0.31.0); a version with none (a dev build, a bare sha) gets 0.0.0. The
# template build/darwin/Info.plist keeps 0.0.0. Prints the stamped value;
# exits non-zero, leaving the file as it was, when the plist lacks either key.
set -eu
plist=$1
v=$(printf '%s\n' "${2#v}" | awk -F'[^0-9.]' '{ print $1; exit }')
if ! printf '%s\n' "$v" | awk '/^[0-9]+\.[0-9]+\.[0-9]+$/ { ok = 1 } END { exit !ok }'; then
	v=0.0.0
fi
tmp="$plist.stamp.$$"
trap 'rm -f "$tmp"' EXIT
awk -v v="$v" '
	pending && /<string>/ { sub(/<string>[^<]*<\/string>/, "<string>" v "</string>"); pending = 0; n++ }
	/<key>CFBundleShortVersionString<\/key>|<key>CFBundleVersion<\/key>/ { pending = 1 }
	{ print }
	END { if (n != 2) exit 3 }
' "$plist" >"$tmp" || {
	echo "stamp-version: $plist has no CFBundleShortVersionString and CFBundleVersion to stamp" >&2
	exit 1
}
mv "$tmp" "$plist"
echo "$v"
