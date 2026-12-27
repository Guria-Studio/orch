#!/bin/sh
# Asks the built app what an installed one asks it before putting it in its
# place (docs/RELEASING.md, "The self-check flag is frozen"):
#   sh desktop/scripts/self-check.sh <path/to/orch.app> <tag>
# It must exit 0 with the tag on a line of its own, within SELF_CHECK_SECONDS.
set -eu
app=$1
tag=$2

fail() {
	echo "::error::self-check: $1" >&2
	exit 1
}

# macOS has no timeout(1); the alarm outlives the exec.
out=$(perl -e 'alarm shift; exec @ARGV; die "$!\n"' "${SELF_CHECK_SECONDS:-60}" "$app/Contents/MacOS/orch" --self-check) ||
	fail "the app did not answer --self-check"
printf '%s\n' "$out" | grep -Fqx "$tag" || fail "the app answered '$(printf '%s' "$out" | head -c 200)', not $tag"
echo "self-check: $tag"
