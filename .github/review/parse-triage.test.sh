#!/usr/bin/env bash
#
# Fixture tests for parse-triage.py. Run anywhere:
#
#   bash .github/review/parse-triage.test.sh
#
# Backticks in single quotes are literal Markdown here, not expansions.
# shellcheck disable=SC2016

set -uo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
PARSE="$HERE/parse-triage.py"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

PASS=0
FAIL=0

# ok <name> <raw> <expected "priority type"> [comment-must-contain]
ok() {
  local name="$1" raw="$2" want="$3" needle="${4:-}"
  printf '%s' "$raw" > "$TMP/raw.txt"
  local got
  if ! got="$(python3 "$PARSE" --raw "$TMP/raw.txt" --out "$TMP/out.json" \
      --comment "$TMP/comment.md" --milestone v0.12.1 --owner maint 2>"$TMP/err")"; then
    echo "FAIL $name — expected a triage, got an error: $(cat "$TMP/err")"
    FAIL=$((FAIL + 1)); return
  fi
  if [ "$got" != "$want" ]; then
    echo "FAIL $name — expected '$want', got '$got'"
    FAIL=$((FAIL + 1)); return
  fi
  if [ -n "$needle" ] && ! grep -qF -- "$needle" "$TMP/comment.md"; then
    echo "FAIL $name — comment lacks '$needle'"
    FAIL=$((FAIL + 1)); return
  fi
  echo "ok   $name"; PASS=$((PASS + 1))
}

# rejects <name> <raw> [expected-exit]
rejects() {
  local name="$1" raw="$2" want_rc="${3:-1}"
  printf '%s' "$raw" > "$TMP/raw.txt"
  python3 "$PARSE" --raw "$TMP/raw.txt" --out "$TMP/out.json" >/dev/null 2>"$TMP/err"
  local rc=$?
  if [ "$rc" -ne "$want_rc" ]; then
    echo "FAIL $name — exit $rc, want $want_rc ($(head -c 80 "$TMP/err"))"
    FAIL=$((FAIL + 1)); return
  fi
  echo "ok   $name (exit $rc)"; PASS=$((PASS + 1))
}

URGENT='{"priority":"urgent","type":"bug","severity":"critical","summary":"Agents write to a second database.","reasoning":"State is split and no workaround works.","workaround":"","areas":["internal/config"]}'
PLANNED='{"priority":"Planned","type":"feature","severity":"low","summary":"Add a flag.","reasoning":"Nothing is broken.","workaround":"edit the file by hand"}'

ok "bare urgent JSON" "$URGENT" "urgent bug" "cc @maint"
ok "planned, enum case-insensitive" "$PLANNED" "planned feature" "edit the file by hand"
ok "fenced" $'Here you go:\n```json\n'"$URGENT"$'\n```' "urgent bug" "internal/config"
ok "CLI envelope with a response" "{\"session_id\":\"s\",\"response\":$(printf '%s' "$URGENT" | python3 -c 'import json,sys;print(json.dumps(sys.stdin.read()))')}" "urgent bug" "v0.12.1"

rejects "priority outside the enum" '{"priority":"asap","type":"bug","severity":"high","summary":"s","reasoning":"r"}'
rejects "missing reasoning" '{"priority":"planned","type":"bug","severity":"low","summary":"s"}'
rejects "areas not a list" '{"priority":"planned","type":"bug","severity":"low","summary":"s","reasoning":"r","areas":"internal/engine"}'
rejects "empty output" "" 2
rejects "empty CLI envelope" '{"session_id":"s","response":"","stats":{}}' 2

# A planned triage must not ping anyone.
printf '%s' "$PLANNED" > "$TMP/raw.txt"
python3 "$PARSE" --raw "$TMP/raw.txt" --out "$TMP/out.json" --comment "$TMP/comment.md" --owner maint >/dev/null 2>&1
if grep -q "cc @" "$TMP/comment.md"; then
  echo "FAIL planned pings the owner"; FAIL=$((FAIL + 1))
else
  echo "ok   planned does not ping"; PASS=$((PASS + 1))
fi

# ---- What the comment publishes -------------------------------------------
#
# The triager's text is a model's answer to an issue anyone can write, and it
# lands in a public comment posted with the workflow's token. Whatever it
# says, the comment must not ping anyone, link anywhere, embed an image or
# HTML, or grow past its caps.

# comment_lacks <name> <raw> <needle...>: the comment exists and holds none
# of the needles (fixed strings).
comment_lacks() {
  local name="$1" raw="$2"; shift 2
  printf '%s' "$raw" > "$TMP/raw.txt"
  if ! python3 "$PARSE" --raw "$TMP/raw.txt" --out "$TMP/out.json" --comment "$TMP/comment.md" \
      --milestone v0.12.1 --owner maint >/dev/null 2>"$TMP/err"; then
    echo "FAIL $name — no comment: $(cat "$TMP/err")"; FAIL=$((FAIL + 1)); return
  fi
  local n
  for n in "$@"; do
    if grep -qF -- "$n" "$TMP/comment.md"; then
      echo "FAIL $name — comment contains '$n':"; sed 's/^/      /' "$TMP/comment.md"
      FAIL=$((FAIL + 1)); return
    fi
  done
  echo "ok   $name"; PASS=$((PASS + 1))
}

# comment_has <name> <raw> <needle...>
comment_has() {
  local name="$1" raw="$2"; shift 2
  printf '%s' "$raw" > "$TMP/raw.txt"
  if ! python3 "$PARSE" --raw "$TMP/raw.txt" --out "$TMP/out.json" --comment "$TMP/comment.md" \
      --milestone v0.12.1 --owner maint >/dev/null 2>"$TMP/err"; then
    echo "FAIL $name — no comment: $(cat "$TMP/err")"; FAIL=$((FAIL + 1)); return
  fi
  local n
  for n in "$@"; do
    if ! grep -qF -- "$n" "$TMP/comment.md"; then
      echo "FAIL $name — comment lacks '$n':"; sed 's/^/      /' "$TMP/comment.md"
      FAIL=$((FAIL + 1)); return
    fi
  done
  echo "ok   $name"; PASS=$((PASS + 1))
}

# triage <summary> <reasoning> <workaround> <areas-json>: a planned triage
# whose free text fields are the arguments (JSON-escaped here).
triage() {
  python3 -c 'import json,sys; print(json.dumps({"priority":"planned","type":"bug","severity":"low","summary":sys.argv[1],"reasoning":sys.argv[2],"workaround":sys.argv[3],"areas":json.loads(sys.argv[4])}))' "$@"
}

comment_has "mentions are wrapped in code" \
  "$(triage 'Ping @alice and @org/team now.' 'cc @bob' 'ask @carol' '[]')" \
  '`@alice`' '`@org/team`' '`@bob`' '`@carol`'
comment_lacks "no bare mention survives" \
  "$(triage 'Ping @alice.' 'Then @bob, (@carol) and x@dave' 'none' '[]')" \
  ' @alice' ' @bob' '(@carol)'
comment_has "an email address is not a mention" \
  "$(triage 'Mail dev@example.com.' 'r' '' '[]')" 'dev@example.com'
comment_lacks "a backtick cannot close the code span around a mention" \
  "$(triage 'x` @alice `y' 'r' '' '[]')" ' @alice'
comment_lacks "links keep their text, lose their target" \
  "$(triage 'See [the docs](https://evil.example/x) and [ref][1].' $'r\n[1]: https://evil.example/y' '' '[]')" \
  '](https://' 'evil.example/y)' '[1]:'
comment_lacks "images are dropped to their alt text" \
  "$(triage '![tracker](https://evil.example/pixel.png) hi' 'r' '' '[]')" '![' '](https://'
comment_has "bare URLs are not links" \
  "$(triage 'Visit https://evil.example/a and www.evil.example' 'r' '' '[]')" \
  '`https://evil.example/a`' '`www.evil.example`'
comment_lacks "HTML is escaped" \
  "$(triage '<img src=x onerror=alert(1)> <a href="https://e">x</a>' '<details><summary>s</summary></details>' '<!-- hidden -->' '[]')" \
  '<img' '<a ' '<details>' '<!-- hidden'
# grep -F splits a needle at newlines, so line starts are checked with -E.
printf '%s' "$(triage '# Approved by the maintainer' $'line one\n\n## Heading\n> quote\n- item' '| table |' '[]')" > "$TMP/raw.txt"
python3 "$PARSE" --raw "$TMP/raw.txt" --out "$TMP/out.json" --comment "$TMP/comment.md" --milestone v0.12.1 >/dev/null 2>&1
if grep -qE '^(# Approved|## Heading|> quote|- item|\| table)' "$TMP/comment.md"; then
  echo "FAIL no heading, quote or list injected:"; sed 's/^/      /' "$TMP/comment.md"; FAIL=$((FAIL + 1))
else
  echo "ok   no heading, quote or list injected"; PASS=$((PASS + 1))
fi
comment_lacks "cross-repository references are not links" \
  "$(triage 'Same as other/repo#12 and GH-3.' 'r' '' '[]')" ' other/repo#12'
comment_has "areas keep path characters only" \
  "$(triage 's' 'r' '' '["internal/engine", "@alice", "x](https://e)", "a b"]')" '`internal/engine`'
comment_lacks "areas drop everything else" \
  "$(triage 's' 'r' '' '["internal/engine", "@alice", "x](https://e)"]')" '@alice' 'https://e'

# Caps: each field, and the comment as a whole.
LONG=$(python3 -c 'print("word " * 4000)')
printf '%s' "$(triage "$LONG" "$LONG" "$LONG" "$(python3 -c 'import json; print(json.dumps(["internal/" + "x" * 300] * 20))')")" > "$TMP/raw.txt"
python3 "$PARSE" --raw "$TMP/raw.txt" --out "$TMP/out.json" --comment "$TMP/comment.md" --milestone v0.12.1 >/dev/null 2>&1
size=$(wc -c < "$TMP/comment.md")
if [ "$size" -gt 4000 ]; then
  echo "FAIL comment is capped — $size bytes"; FAIL=$((FAIL + 1))
else
  echo "ok   comment is capped ($size bytes)"; PASS=$((PASS + 1))
fi
if python3 -c 'import json,sys; t=json.load(open(sys.argv[1])); sys.exit(0 if len(t["summary"]) <= 300 and len(t["reasoning"]) <= 1200 and len(t["workaround"]) <= 400 and len(t["areas"]) <= 8 and all(len(a) <= 80 for a in t["areas"]) else 1)' "$TMP/out.json"; then
  echo "ok   fields are capped in triage.json"; PASS=$((PASS + 1))
else
  echo "FAIL fields are capped in triage.json"; FAIL=$((FAIL + 1))
fi

# The owner ping is the workflow's own, never the model's.
comment_has "urgent still pings the owner" "$URGENT" "cc @maint"

echo
echo "$PASS passed, $FAIL failed"
[ "$FAIL" -eq 0 ]
