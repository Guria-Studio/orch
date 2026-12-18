#!/usr/bin/env bash
#
# Fixture tests for fork-gate.sh. No network, no GitHub — run it anywhere:
#
#   bash .github/review/fork-gate.test.sh

set -uo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
GATE="$HERE/fork-gate.sh"

PASS=0
FAIL=0

# run <name> <expected conclusion> <expected remove_label> -- <fork-gate.sh args...>
run() {
  local name="$1" want="$2" want_remove="$3"
  shift 4
  local out
  if ! out="$(bash "$GATE" "$@" 2>&1)"; then
    echo "FAIL $name — fork-gate.sh exited non-zero: $out"
    FAIL=$((FAIL + 1)); return
  fi
  local got remove
  got="$(printf '%s\n' "$out" | sed -n 's/^conclusion=//p')"
  remove="$(printf '%s\n' "$out" | sed -n 's/^remove_label=//p')"
  if [ "$got" != "$want" ] || [ "$remove" != "$want_remove" ]; then
    echo "FAIL $name — want conclusion=$want remove_label=$want_remove, got conclusion=$got remove_label=$remove"
    FAIL=$((FAIL + 1)); return
  fi
  if ! printf '%s\n' "$out" | grep -q '^title=.' || ! printf '%s\n' "$out" | grep -q '^summary=.'; then
    echo "FAIL $name — missing title or summary"
    FAIL=$((FAIL + 1)); return
  fi
  echo "ok   $name"; PASS=$((PASS + 1))
}

# rejects <name> -- <args...>: unusable input must exit 2, never decide.
rejects() {
  local name="$1"; shift 2
  bash "$GATE" "$@" >/dev/null 2>&1
  local rc=$?
  if [ "$rc" -ne 2 ]; then
    echo "FAIL $name — exit $rc, want 2"
    FAIL=$((FAIL + 1)); return
  fi
  echo "ok   $name (exit 2)"; PASS=$((PASS + 1))
}

run "same-repo PR passes"                    success false -- --fork false --action opened --labeled false
run "same-repo PR passes on a push"          success false -- --fork false --action synchronize --labeled false
run "fork without the label fails"           failure false -- --fork true --action opened --labeled false
run "fork labelled by an admin passes"       success false -- --fork true --action labeled --labeled true --labeler-permission admin
run "fork labelled by a writer passes"       success false -- --fork true --action labeled --labeled true --labeler-permission write
run "fork labelled on open (re-run) passes"  success false -- --fork true --action opened --labeled true --labeler-permission admin
run "label from a read-only user fails"      failure true  -- --fork true --action labeled --labeled true --labeler-permission read
run "label from an unknown user fails"       failure true  -- --fork true --action labeled --labeled true --labeler-permission ""
run "label removed fails"                    failure false -- --fork true --action unlabeled --labeled false
run "push after the label revokes it"        failure true  -- --fork true --action synchronize --labeled true --labeler-permission admin
run "push without the label fails"           failure false -- --fork true --action synchronize --labeled false
run "reopen revokes the label"               failure true  -- --fork true --action reopened --labeled true --labeler-permission admin

rejects "fork flag missing"    -- --action opened --labeled false
rejects "fork flag not a bool" -- --fork yes --action opened --labeled false
rejects "labeled not a bool"   -- --fork true --action opened --labeled 1
rejects "action missing"       -- --fork true --labeled false
rejects "unknown argument"     -- --fork true --action opened --labeled false --force

echo
echo "$PASS passed, $FAIL failed"
[ "$FAIL" -eq 0 ]
