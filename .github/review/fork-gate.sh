#!/usr/bin/env bash
#
# Decide the `fork-review` check for a pull request.
#
# A PR from a fork gets no secrets, so the Gemini review cannot run on it and
# `review.yml` skips it. Without this gate nothing would say "a maintainer has
# read this code". The gate passes a fork PR only while it carries the
# `maintainer-reviewed` label, applied by someone with write access, and only
# until the next push: a push (or a reopen) takes the label off again, so the
# approval covers the commit that was read and not the ones after it.
#
# A PR from a branch of this repository passes: its author already has write
# access, and the Gemini review covers it.
#
# Pure function of its inputs: no network, no `gh`, no git. fork-gate.test.sh
# drives it; .github/workflows/fork-gate.yml gathers the inputs and acts on the
# output.
#
# Usage:
#   fork-gate.sh --fork true|false --action <pull_request action>
#                --labeled true|false [--labeler-permission admin|write|read|none]
#
#   --fork                the PR's head repository is not this repository
#                         (a deleted fork counts as a fork)
#   --action              the event's action: opened, synchronize, reopened,
#                         labeled, unlabeled, ...
#   --labeled             the PR carries `maintainer-reviewed` right now
#   --labeler-permission  the repository permission of whoever applied it
#                         last (GitHub's `permission` field: maintain reads
#                         as write, triage as read); empty when unknown
#
# Output (stdout, one per line):
#   conclusion=success|failure
#   remove_label=true|false   take `maintainer-reviewed` off the PR
#   title=<one line>
#   summary=<one line>
#
# Exit status 0 whenever a decision was made; 2 when the inputs were unusable.

set -euo pipefail

die() { echo "fork-gate.sh: $*" >&2; exit 2; }

LABEL=maintainer-reviewed
FORK=""
ACTION=""
LABELED=""
PERMISSION=""

while [ $# -gt 0 ]; do
  case "$1" in
    --fork)               FORK="${2:-}"; shift 2 ;;
    --action)             ACTION="${2:-}"; shift 2 ;;
    --labeled)            LABELED="${2:-}"; shift 2 ;;
    --labeler-permission) PERMISSION="${2:-}"; shift 2 ;;
    *) die "unknown argument: $1" ;;
  esac
done

case "$FORK" in true|false) ;; *) die "--fork: want true or false, got '$FORK'" ;; esac
case "$LABELED" in true|false) ;; *) die "--labeled: want true or false, got '$LABELED'" ;; esac
[ -n "$ACTION" ] || die "--action is required"

say() {
  echo "conclusion=$1"
  echo "remove_label=$2"
  echo "title=$3"
  echo "summary=$4"
}

if [ "$FORK" = false ]; then
  say success false "Not a fork" \
    "This PR comes from a branch of this repository; the usual checks and the Gemini review cover it."
  exit 0
fi

# New code, or a PR coming back from closed: whatever was approved before is
# not what is there now.
case "$ACTION" in
  synchronize|reopened)
    if [ "$LABELED" = true ]; then
      say failure true "Needs a new maintainer review" \
        "New commits arrived after the review, so \`$LABEL\` was removed. A maintainer reads the new code and applies the label again."
    else
      say failure false "Waiting for a maintainer review" \
        "Fork PRs do not get the Gemini review (no secrets). A maintainer reads the code and applies \`$LABEL\`."
    fi
    exit 0
    ;;
esac

if [ "$LABELED" != true ]; then
  say failure false "Waiting for a maintainer review" \
    "Fork PRs do not get the Gemini review (no secrets). A maintainer reads the code and applies \`$LABEL\`."
  exit 0
fi

case "$PERMISSION" in
  admin|write)
    say success false "Reviewed by a maintainer" \
      "\`$LABEL\` was applied by someone with $PERMISSION access, after the latest push."
    ;;
  *)
    say failure true "Label not applied by a maintainer" \
      "\`$LABEL\` was applied by someone without write access (${PERMISSION:-unknown}); it was removed. Only a maintainer's label counts."
    ;;
esac
