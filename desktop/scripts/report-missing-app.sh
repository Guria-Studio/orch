#!/bin/sh
# Says, where someone will see it, that a release was left without the macOS
# app: an ::error:: and an issue (a comment on it when one is already open):
#   TAG=v1.2.3 GH_REPO=owner/repo RUN_URL=... RUN_ID=... sh desktop/scripts/report-missing-app.sh
set -eu
: "${TAG:?}" "${GH_REPO:?}" "${RUN_URL:?}" "${RUN_ID:?}"
title="The macOS app of $TAG was not published"
export title
echo "::error::$title"
body="The desktop release run for $TAG did not finish: $RUN_URL

Its DMG may be attached, but installed apps are not offered this version until the run succeeds. Repair it with *Re-run failed jobs* on that page, or \`gh run rerun $RUN_ID --failed\` (docs/RELEASING.md, Desktop app)."
n=$(gh issue list --state open --search "in:title \"$title\"" --json number,title \
	--jq 'map(select(.title == env.title)) | .[0].number // empty')
if [ -n "$n" ]; then
	gh issue comment "$n" --body "$body"
else
	gh issue create --title "$title" --body "$body"
fi
