#!/usr/bin/env bash
#
# Fixture tests for policy.sh. No network, no GitHub — run it anywhere:
#
#   bash .github/review/policy.test.sh
#
# It is also wired into the `policy` job so a change to the rules that breaks
# its own fixtures fails CI before it can mislabel a real PR.

set -uo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
POLICY="$HERE/policy.sh"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

PASS=0
FAIL=0

# run <name> <files-json> <labels-json> <expected-eligible> [expected-reason-substring]
run() {
  local name="$1" files="$2" labels="$3" want="$4" want_reason="${5:-}"
  printf '%s' "$files"  > "$TMP/files.json"
  printf '%s' "$labels" > "$TMP/labels.json"

  local out
  if ! out="$(bash "$POLICY" --files "$TMP/files.json" --labels "$TMP/labels.json" --policy "$HERE/policy.json" 2>&1)"; then
    echo "FAIL $name — policy.sh exited non-zero:"
    echo "$out" | sed 's/^/      /'
    FAIL=$((FAIL + 1))
    return
  fi

  local got
  got="$(printf '%s\n' "$out" | sed -n 's/^eligible=//p')"
  if [ "$got" != "$want" ]; then
    echo "FAIL $name — expected eligible=$want, got eligible=$got"
    printf '%s\n' "$out" | sed 's/^/      /'
    FAIL=$((FAIL + 1))
    return
  fi

  if [ -n "$want_reason" ] && ! printf '%s' "$out" | grep -qF -- "$want_reason"; then
    echo "FAIL $name — reason did not mention '$want_reason'"
    printf '%s\n' "$out" | sed 's/^/      /'
    FAIL=$((FAIL + 1))
    return
  fi

  echo "ok   $name"
  PASS=$((PASS + 1))
}

# ---- the two diffs the brief asks for -------------------------------------

run "small docs+code change is eligible" \
  '[{"path":"docs/MANUAL.en.md","additions":12,"deletions":3},
    {"path":"internal/cli/status.go","additions":40,"deletions":8},
    {"path":"internal/cli/status_test.go","additions":60,"deletions":0}]' \
  '[]' \
  true \
  "123 changed lines"

run "touching .github/ is not eligible" \
  '[{"path":".github/workflows/review.yml","additions":90,"deletions":0},
    {"path":"docs/CI-REVIEW.md","additions":50,"deletions":0}]' \
  '[]' \
  false \
  ".github/workflows/review.yml"

# ---- each rule on its own --------------------------------------------------

run "over the line limit" \
  '[{"path":"internal/cli/big.go","additions":300,"deletions":150}]' \
  '[]' \
  false \
  "450 changed lines is over the 400 line limit"

run "exactly at the line limit is still eligible" \
  '[{"path":"internal/cli/edge.go","additions":400,"deletions":0}]' \
  '[]' \
  true

run "needs-human label blocks" \
  '[{"path":"README.md","additions":1,"deletions":1}]' \
  '["needs-human"]' \
  false \
  "needs-human"

run "an unrelated label does not block" \
  '[{"path":"README.md","additions":1,"deletions":1}]' \
  '["documentation","good first issue"]' \
  true

# ---- protected path patterns ----------------------------------------------

run "go.mod is protected (exact match)" \
  '[{"path":"go.mod","additions":2,"deletions":1}]' '[]' false "go.mod"

run "internal/state/** is protected (globstar)" \
  '[{"path":"internal/state/migrations/003_pr.sql","additions":10,"deletions":0}]' \
  '[]' false "internal/state/migrations/003_pr.sql"

# The token gate is access.go, bindgate.go and tokenhash.go. The old
# `internal/dashboard/auth*` pattern matched none of them, so the gate merged
# like any other file until the ratchet at the bottom caught it.
run "the dashboard's token gate is protected" \
  '[{"path":"internal/dashboard/access.go","additions":5,"deletions":2}]' \
  '[]' false "internal/dashboard/access.go"

run "the dashboard's bind gate is protected" \
  '[{"path":"internal/dashboard/bindgate.go","additions":5,"deletions":2}]' \
  '[]' false "internal/dashboard/bindgate.go"

run "the installer is protected" \
  '[{"path":"scripts/install.sh","additions":5,"deletions":2}]' \
  '[]' false "scripts/install.sh"

run "the remote daemon is protected" \
  '[{"path":"internal/workspace/daemon/auth.go","additions":5,"deletions":2}]' \
  '[]' false "internal/workspace/daemon/auth.go"

run "the desktop origin guard is protected" \
  '[{"path":"desktop/guard.go","additions":5,"deletions":2}]' \
  '[]' false "desktop/guard.go"

run "the MCP server is protected" \
  '[{"path":"internal/mcp/steer.go","additions":5,"deletions":2}]' \
  '[]' false "internal/mcp/steer.go"

run "the sandbox is protected" \
  '[{"path":"internal/sandbox/sandbox_linux.go","additions":5,"deletions":2}]' \
  '[]' false "internal/sandbox/sandbox_linux.go"

# The Python tree left main in G7.5; its protected paths left the policy with
# it, so a path under the old tree is an ordinary path again, not a zone.
run "the archived Python tree is no longer a protected zone" \
  '[{"path":"orchestrator/dashboard/middleware.py","additions":5,"deletions":2}]' \
  '[]' true

run "a neighbouring path is NOT protected" \
  '[{"path":"internal/dashboard/summary.go","additions":5,"deletions":2}]' \
  '[]' true

run "every failing rule is reported at once" \
  '[{"path":".github/workflows/ci.yml","additions":500,"deletions":0}]' \
  '["needs-human"]' \
  false \
  "over the 400 line limit"

# ---- degenerate inputs -----------------------------------------------------

run "an empty PR is eligible" '[]' '[]' true "0 changed lines"

run "missing additions/deletions count as zero" \
  '[{"path":"README.md"}]' '[]' true "0 changed lines"

# ---- every protected pattern still names a file ---------------------------
#
# A pattern that matches nothing protects nothing, and nothing else notices:
# `internal/dashboard/auth*` named no file at all. Each pattern must match
# at least one tracked file, matched the way policy.sh matches (`**` -> `*`,
# and `*` crosses `/`). Rename a protected file and this fails until the
# pattern follows it.

REPO_ROOT="$(git -C "$HERE" rev-parse --show-toplevel 2>/dev/null || true)"
if [ -z "$REPO_ROOT" ]; then
  echo "FAIL protected patterns — not in a git checkout, cannot list tracked files"
  FAIL=$((FAIL + 1))
else
  TRACKED=()
  while IFS= read -r f; do TRACKED+=("$f"); done < <(git -C "$REPO_ROOT" ls-files)
  while IFS= read -r pattern; do
    [ -n "$pattern" ] || continue
    glob="${pattern//\*\*/\*}"
    hit=""
    for f in "${TRACKED[@]}"; do
      # $glob is a pattern on purpose.
      # shellcheck disable=SC2053
      if [[ "$f" == $glob ]]; then hit="$f"; break; fi
    done
    if [ -n "$hit" ]; then
      echo "ok   protected pattern $pattern names a file ($hit)"
      PASS=$((PASS + 1))
    else
      echo "FAIL protected pattern $pattern matches no tracked file — fix or drop it in policy.json"
      FAIL=$((FAIL + 1))
    fi
  done < <(jq -r '.protected_paths[]' "$HERE/policy.json")
fi

# ---------------------------------------------------------------------------

echo
echo "$PASS passed, $FAIL failed"
[ "$FAIL" -eq 0 ]
