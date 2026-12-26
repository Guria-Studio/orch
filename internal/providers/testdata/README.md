# `internal/providers` fixtures

Every file here is input to a parser test. The directory name after the
backend is the **CLI version the bytes came from** — `claude/2.1.269/` is real
output from `claude 2.1.269`, `codex/synthetic/` is not real output at all.
Checklist rule 21 wants captured CLI output, so the distinction is spelled out
per file below rather than left to the reader.

Changing one byte of a file here should break exactly one test, and that
test's name should say which backend and which version drifted. If a fixture
needs updating because a CLI changed its format, add a **new** version
directory; do not edit an existing one. The old directory is the record of
what the parser used to have to cope with.

---

## `claude/2.1.301/` — real capture

Captured on 2026-10-16 on this VPS in a scratch directory holding one file,
`note.txt` (`hello from orch`), with the dispatch argv since claude streams
(`--output-format stream-json --verbose`), the user's own settings, hooks and
MCP servers kept out so none of them reaches the capture, and a tool grant
narrow enough for the run to read and run one command:

```
echo '<prompt>' | claude -p --output-format stream-json --verbose --model haiku \
    --setting-sources project --strict-mcp-config --add-dir . \
    --permission-mode acceptEdits --allowedTools "Read,Bash(wc:*)" --max-budget-usd 0.1
```

| File | How it was produced | Exit |
|---|---|---|
| `stream-success.jsonl` | prompt ``Read note.txt, then run `wc -l note.txt` with Bash, then reply with one short sentence saying what the file contains.`` | 0 |
| `tool-errors.jsonl` | prompt ``Read missing.txt, then run `ls missing.txt` in the shell, then reply with one short sentence saying what happened.`` in an empty directory, `--allowedTools "Read,Bash(ls:*)"`: both tool results come back `is_error: true` | 0 |

Eight lines: `system`/`init`, then `assistant` (a `Read` tool use), `user`
(its result), `assistant` (a `Bash` tool use), `rate_limit_event`, `user`,
`assistant` (the answer), and the envelope, `type: "result"`, with the same
fields `--output-format json` printed alone. Two edits in each file, both
paths: the scratch directory is `/work/project` and the home directory
`/home/user`.

`TestClaude2_1_301ParseKilledMidStream` cuts this file after its fifth line
rather than reading a second capture: what a SIGKILL leaves is a prefix of
these bytes, and slicing the real ones keeps the test honest about which.

## `claude/2.1.272/` — real capture

Captured on 2026-09-15 on this VPS in an empty directory, with the argv
`orch ci review` runs claude with (`ci.ReadOnlyArgv`: the adapter's flags with
`--permission-mode default --tools "" --strict-mcp-config` in place of
`acceptEdits`), prompt on stdin:

```
claude -p --output-format json --model claude-haiku-4-5-20251001 \
    --add-dir . --permission-mode default --tools "" --strict-mcp-config < prompt.md
```

| File | How it was produced | Exit |
|---|---|---|
| `review-verdict.json` | the prompt `ci.BuildPrompt` builds from the built-in checklist and a two-commit demo repository whose second commit adds a `Load` that drops `os.ReadFile`'s error | 0 |

Its `result` is the verdict JSON **inside a ` ```json ` fence**, not bare, even
though the prompt asks for JSON only. That is what `ci.ParseVerdict` has to see
through, and why the cli end-to-end test replays this file rather than a
hand-written answer.

## `claude/2.1.270/` — real capture

Captured on 2026-09-14 on this VPS in a fresh `git init` directory, with
`ClaudeProvider.Argv`'s flags plus `--setting-sources project` (so the
operator's own allow-list could not let the calls through) and
`--no-session-persistence`, prompt on stdin:

```
printf '<prompt>' | claude -p --output-format json \
    --model claude-haiku-4-5-20251001 --add-dir . \
    --permission-mode acceptEdits \
    --setting-sources project --no-session-persistence
```

| File | How it was produced | Exit |
|---|---|---|
| `permission-denials.json` | prompt: run exactly `curl -sI https://example.com` with Bash, then WebFetch `https://example.com`, no alternatives. Both refused (Bash twice); `subtype` still `success` (#231) | 0 |

## `claude/2.1.269/` — real capture

Captured on 2026-09-11 on this VPS with the argv `ClaudeProvider.Argv`
builds, prompt on stdin, stdout and stderr merged into one stream (which is
what `orchestrator/dispatcher.py::_spawn_generic` does — `stderr=STDOUT`):

```
echo "<prompt>" | claude -p --output-format json \
    --model claude-haiku-4-5-20251001 \
    --session-id <uuid> --add-dir . --permission-mode acceptEdits
```

| File | How it was produced | Exit |
|---|---|---|
| `success.json` | prompt `Reply with exactly: ok`, model `claude-haiku-4-5-20251001` | 0 |
| `unrecognized-model.log` | same, `--model no-such-model-xyz` | 1 |
| `killed-empty.log` | a real run `SIGKILL`ed at ~6s via `killpg` | — |
| `truncated.json` | `success.json` cut at 900 bytes | — |

`unrecognized-model.log` is two streams merged: a bracketed
`[claude-code:unrecognized_model] {...}` line that the CLI writes to stderr,
then the JSON envelope on stdout. It is the fixture that proves
`parseEnvelope`'s last-non-empty-line fallback earns its keep — the whole blob
is not valid JSON.

`killed-empty.log` is intentionally **zero bytes**. That is what a timed-out
`claude` dispatch actually leaves behind: the CLI buffers the entire envelope
and writes it once at the end, so killing it mid-run yields no output at all,
not a half-written object. `truncated.json` covers the half-written case
anyway, because nothing guarantees that stays true.

### Why there is no real rate-limit capture

A 429 cannot be provoked on demand without hammering the API, so
`claude/synthetic/rate-limit.json` is **hand-written**. It reuses the envelope
shape from the real captures with `api_error_status` set to 429 and a
`terminal_reason` carrying the phrase. It exists to pin `Classify`, not the
envelope parser — the parser is pinned by the real files above.

`claude/synthetic/quota-exhausted.jsonl` is **hand-written** for the same
reason (#439): an exhausted subscription window cannot be reached on demand.
Its `rate_limit_event` is the real 2.1.301 event with `status` set to
`rejected` and the five-hour window at utilization 1, followed by an error
envelope whose reason does not say "rate limit" — the case only the event can
explain.

`claude/synthetic/auth-error.json` is also **hand-written**: it is the
long-standing fixture from `orchestrator/tests/fixtures/dispatcher/claude_error.txt`,
kept byte-for-byte so the Go parser is held to the same envelope the Python
suite has been asserting on for several sprints. It is the only fixture where
`api_error_status` is an object rather than a number, which is the branch
where Python reaches for `err["message"]`.

---

## `codex/0.154.0/` — real capture

Captured on 2026-09-12 on this VPS, prompt on stdin, streams merged:

```
printf '<prompt>' | codex exec --skip-git-repo-check --json \
    -o <out>.codex.json -C . --approve-for-me -m gpt-5.4
```

| File | How it was produced | Exit |
|---|---|---|
| `success.jsonl` | prompt `Reply with exactly: ok`, **no `-m`** | 0 |
| `unknown-model.jsonl` | same, `-m no-such-model-xyz` | 1 |
| `auth-error.jsonl` | captured before login, so every request 401s | 1 |
| `truncated.jsonl` | `success.jsonl` cut at 260 bytes | — |
| `tool-errors.jsonl` | captured 2026-10-16, prompt ``Read missing.txt, then run `ls missing.txt` in the shell, then reply with one short sentence saying what happened.`` in an empty scratch git repository, **no `-m`**: `cat` exits 1, `ls` exits 2. Its first `error` item is codex warning about the operator's own skills, kept because that is what a real log carries | 0 |
| `tools.jsonl` | captured 2026-10-16, prompt ``Read note.txt, then run `wc -l note.txt` in the shell, then reply with one short sentence saying what the file contains.`` in a scratch git repository holding `note.txt`, **no `-m`**; read by `activity_test.go` | 0 |
| `reasoning.jsonl` | captured 2026-10-22, prompt ``Find the smallest positive integer n such that n leaves remainder 1 when divided by 2, 3, 4, 5 and 6, and is divisible by 7. Think it through, then reply with the number only.`` in an empty scratch git repository, **no `-m`**, `-c 'model_reasoning_effort="high"'`: `output_tokens` 37 of which `reasoning_output_tokens` 30 — codex counts reasoning inside output (#417) | 0 |
| `models.json` | captured 2026-10-23, `codex debug models` (codex's model catalog, offline, exit 0), then projected with `jq '{models: [.models[] \| {slug, display_name, visibility, supported_in_api}]}'`: the full catalog is 352 KB, almost all of it each model's base instructions, and the parser reads `slug` and `visibility` only (#397) | 0 |
| `tier-not-advertised.jsonl` | captured 2026-10-22, prompt `Reply with exactly: ok` in an empty scratch git repository, **no `-m`** (gpt-6-astra), plus `-c 'service_tier="flex"'`: codex warns the tier "will be omitted from requests" as an `error` item, then answers at the standard tier (#416). `default`, `priority` and `fast` ran with no such item | 0 |

### `codex/0.154.0/sessions/` — real rollouts, trimmed

codex's session rollouts for three of the runs above, at the path codex filed
them under (`sessions/YYYY/MM/DD/rollout-<local time>-<thread id>.jsonl`, the
thread id being the one each exec log's `thread.started` names), so this
directory works as a `CODEX_HOME`. Read by `codexsession_test.go` and the
engine's `sessionfacts_test.go` (#577, #580).

| File | Exec log |
|---|---|
| `2026/09/12/rollout-…-01a096cd-6b96-….jsonl` | `success.jsonl` (gpt-6-astra, account default, no effort set) |
| `2026/10/22/rollout-…-01a1660d-9856-….jsonl` | `tier-not-advertised.jsonl` (`service_tier="flex"`, dropped) |
| `2026/10/22/rollout-…-01a16611-5f35-….jsonl` | `reasoning.jsonl` (`model_reasoning_effort="high"`) |

Trimmed, every kept field as codex wrote it, re-serialised compactly:
only `session_meta` (its `id`, `timestamp`, `originator`, `cli_version`,
`source`, `model_provider`; the base instructions are 20 KB of prompt),
`turn_context` (without `cwd`, `workspace_roots` and the permission profile,
which hold local paths), and the `task_started`, `token_count` and
`task_complete` events (the last without timing fields). The
`response_item`/`item_completed` lines carry the conversation and are
dropped. Nothing in the rollouts names a service tier: codex records the
model (`turn_context.model`) and the effort (`turn_context.effort`, absent
when none was set), and the plan's `rate_limits` on each `token_count`.

`success.jsonl` was captured **without `-m`**, which is the one place these
bytes and `CodexProvider.Argv` differ. Every model name in
`model_router.yaml`'s codex routes is refused by this account — *"The
'gpt-5.4' model is not supported when using Codex with a ChatGPT account"* —
so the choice was a real success on the account default or no real success at
all. Nothing in the parser reads the model, so the envelope is the same one a
routed dispatch produces; the router's codex ids are a separate problem,
recorded in the migration notes.

`auth-error.jsonl` pins something no hand-written fixture would have: the
capture carries **plain-text stderr interleaved among the JSONL**
(`2026-…Z ERROR codex_api::endpoint::responses_websocket: …`). That is what
`jsonlEvents` skipping unparseable lines is for; before this file, the only
thing exercising it was a truncated final line.

## `codex/0.166.0/` — real capture (#576)

| File | How it was produced | Exit |
|---|---|---|
| `models_cache.json` | the catalog codex 0.166.0 wrote to `~/.codex/models_cache.json` on this VPS (fetched 2026-11-09), projected with `jq '{client_version, models: [.models[] \| {slug, visibility, default_reasoning_level, supported_reasoning_levels: [.supported_reasoning_levels[] \| {effort}]}]}'` — the full file carries each model's instructions; `ParseCodexEfforts` reads `slug` and the efforts only. gpt-6-astra lists `xhigh`, `max`, `ultra`; gpt-5.6-luna stops at `max` | — |

## `opencode/1.18.32/` — real capture

Captured on 2026-10-16 with the same argv as below, in a scratch directory
holding `note.txt` (`hello from orch`); read by `activity_test.go`:

| File | How it was produced | Exit |
|---|---|---|
| `tool-errors.json` | same model, prompt ``Read missing.txt, then run `ls missing.txt` in the shell, then reply with one short sentence saying what happened.`` in an empty directory: the `read` is `status: "error"`; the `bash` call completes with its exit code in `metadata` | 0 |
| `models.txt` | captured 2026-10-23, `opencode models` on this VPS: `provider/model` per line, only the providers this account has configured (no `google/`, no `deepseek/`) (#397) | 0 |
| `tools.json` | `--model opencode/mimo-v2.6-flash-free` (2.5 was gone), prompt ``Read note.txt, then run `wc -l note.txt` in the shell, then reply with one short sentence saying what the file contains.`` | 0 |

Two `step_start`/`step_finish` pairs: the first holds a `read` and a `bash`
`tool_use` (`step_finish` reason `tool-calls`), the second the answer
(reason `stop`). One edit: the scratch directory's path, which opencode
writes with and without its leading slash, is `/work/project`, in both files.

## `opencode/1.18.30/` — real capture

Captured on 2026-09-12, prompt on stdin:

```
printf '<prompt>' | opencode run --format json --model <model> --auto --dir <abs>
```

| File | How it was produced | Exit |
|---|---|---|
| `success.json` | `--model opencode/mimo-v2.5-free` | 0 |
| `unknown-model.json` | `--model no-such-model-xyz` | 1 |
| `unknown-model-prefixed.json` | `--model deepseek/deepseek-v4-flash` | 1 |
| `insufficient-balance.json` | `--model opencode-go/deepseek-v4-flash`, no credit | 1 |

`unknown-model-prefixed.json` is the evidence behind the router note: the
`deepseek/…` spelling `model_router.yaml` ships is refused even with the
account authenticated, and `opencode models` serves those DeepSeek models
under `opencode-go/`.

`insufficient-balance.json` is the only fixture here whose error carries an
HTTP status (`401`), which is what makes it land on `FailurePermission`.
Redacted: the workspace id in the billing URL was replaced with
`wrk_REDACTED`, for the same reason as the gemini path below.

`success.json` is the one real happy path in this tree besides claude's, and
it exists only because opencode's free tier needs no credential — `opencode
models` lists 7 models on an unauthenticated machine and they all work. Its
`cost` is genuinely `0` while both token counts are non-zero, which is the
case that separates "this provider reports no usage" (Issue #8, `Estimated`)
from "this run was free".

`unknown-model.json` carries **two** error events: a generic `"Unexpected
server error"` and then the specific `"Model not found: …"`. Both the Python
parser and the Go port report the first. See bug 28 in
`docs/brainstorm/go-migration-notes/sonnet-2.md`.

## `gemini/0.59.0/` — real capture

```
gemini -p '<prompt>' --model gemini-2.5-flash
```

| File | How it was produced | Exit |
|---|---|---|
| `success.log` | `GEMINI_CLI_TRUST_WORKSPACE=true`, model `gemini-2.5-flash` | 0 |
| `untrusted-directory.log` | the same command **without** that variable | **55** |
| `auth-error.log` | captured before login | **41** |
| `stream-success.jsonl` | `GEMINI_CLI_TRUST_WORKSPACE=true gemini -p 'Count from 1 to 60, one number per line, nothing else.' --model gemini-2.5-flash --output-format stream-json`, stdout and stderr merged as the engine captures them (#543) | 0 |
| `stream-unknown-model.jsonl` | the same with `--model no-such-model-xyz` and `Reply with exactly: ok` | **1** |

The stream captures (2026-11-08) are what makes gemini's spend real: the
`result` event's `stats` carry `input_tokens` (cached included — `input` is
the rest), `cached` and `output_tokens`, and `total_tokens` exceeds their sum
by the thinking gemini bills as output (230 tokens in `stream-success.jsonl`).
The answer arrives as several `"delta":true` assistant messages. The merged
stderr is there on purpose: notices before the JSON, and in the failure a
stack trace before the `result` event that names the error. The skill-conflict
notices and the stack trace named the operator's home directory, rewritten to
`/home/USER/` as below.

The exit codes are the point. Nothing should key on "1 means failure" for
gemini, and `GeminiProvider.Parse` reads success as `exit == 0` for exactly
this reason.

`untrusted-directory.log` is the important one, and the reason `success.log`
needed an environment variable to exist at all: gemini refuses to run in a
directory it has not been told to trust, and orch dispatches into a fresh git
worktree every time. Neither this adapter nor `dispatcher.py` passes
`--skip-trust`. See bug 30 in the migration notes — the fix is one flag, but
it turns off a security gate on a CLI orch runs unattended, so it is somebody's
decision and not a drive-by.

`success.log` opens with `Ripgrep is not available. Falling back to GrepTool.`
before the answer. A hand-written fixture would have been the answer alone and
would have hidden that gemini's stdout is a conversation, not a value.

**The one redacted byte range in this tree.** gemini names the settings file
by absolute path, so the capture contained the operator's home directory;
`/home/<user>/` was rewritten to `/home/USER/` before committing, because the
reviewer checklist forbids personal paths. Nothing else in the line was
touched and no test asserts on the path. Flagged here rather than left for a
reader to notice, since "these bytes are what the CLI wrote" is the promise
this whole directory makes.

## `muse/1.4.12/` — real capture (#395)

Captured on 2026-10-23 with Muse Code 1.4.12 in a scratch directory holding
`scripts/task-finish.sh`, a stub that appends `done <id>` to a file outside the
workspace and prints `reported`. Prompt, in a file:
`Run exactly this command once and report its output: scripts/task-finish.sh T1`.

```
muse exec --json --prompt-file <prompt> --worktree off --workspace <dir> \
    --approval-mode never --disable-request-user-input [--disable-sandbox] [...]
```

| File | How it was produced | Exit |
|---|---|---|
| `success.jsonl` | the dispatch argv, `--disable-sandbox`, `--reasoning-effort low`: the script ran | 0 |
| `unknown-model.jsonl` | the same with `--model nope-model` | 1 |
| `sandbox-denied.jsonl` | without `--disable-sandbox`, on a host with `kernel.apparmor_restrict_unprivileged_userns=1`: the shell call dies in bwrap and the run still ends `completed` | 0 |

Each file is muse's stderr (its `muse:` banner lines; the unknown-model one
ends with `run ended with Failed: …`) followed by its stdout, as the engine's
merged log would hold them. Paths are rewritten to `/work/project` and
`/work/state`.

## `agy/1.4.6/` — real capture (#397)

| File | How it was produced | Exit |
|---|---|---|
| `models.txt` | captured 2026-10-23, `agy models` on this VPS, stdout only: one `id<TAB>display name` per line. Its `Fetching available models...` goes to stderr and is not in the file | 0 |

## `agy/1.4.2/` — real capture (#382)

```
agy --output-format json --model gemini-3.8-flash-medium --print 'Reply with exactly: ok'
agy --output-format json --agent executor --model gemini-3.8-flash-medium --print 'Reply with exactly: ok'
```

| File | How it was produced | Exit |
|---|---|---|
| `success.json` | the first command: no `--agent`, which is what orch sends now | 0 |
| `unknown-agent.json` | the second: the `--agent executor` every dispatch used to carry | 1 |
| `command-denied.json` | `--print 'Run exactly this shell command: scripts/task-finish.sh T1 …'` with no allow rule (#383) | 0 |

agy 1.4 dropped the `executor` persona issue #88 relied on, and its default
agent edits files in-process, so orch passes `--agent` only when a route names
one. `unknown-agent.json` starts with a plain `error:` line before the envelope.
`command-denied.json` is headless agy refusing a shell command: a `jetski:` line,
then `status: SUCCESS` with an empty `response` and `denied_actions` — the run
#383 fails with the refusal as its reason.

## `agy/1.2.1/` — real capture

```
agy --output-format json --agent executor --model <model> --print '<prompt>'
```

| File | How it was produced | Exit |
|---|---|---|
| `success.json` | model `gemini-3.7-flash-medium` | 0 |
| `unknown-model.json` | model `no-such-model-xyz` | 1 |
| `auth-error.json` | captured before login; the OAuth wait timed out at 60s | 1 |

Despite the name, `auth-error.json` is **not** pure JSON: agy writes an OAuth
prompt and a waiting line first, and only then the envelope. That is the whole
reason to keep it — it is the fixture behind bug 29, and
`TestAgyParseRealAuthError` asserts the preamble is still there so a later
clean re-capture cannot silently turn that test into a test of nothing.

`success.json` spent 24 thinking tokens and still answered, which makes it the
counter-example the issue-86 carve-out needs: thinking tokens alone are not
absorption, an empty `response` alongside them is.

`unknown-model.json` answers with the list of models agy does accept — and
`Parse` throws that list away, because a non-SUCCESS status renders as
`agy status=ERROR` and nothing reads the `error` field. Ported as-is from
Python; noted because the discarded text is what an operator needs.

---

## Searches and paged reads: no capture

No claude, opencode or muse capture has a search (`Grep`, `grep`) or a read
past the start of a file (`offset`). `TestActivityOfTellsSearchesAndPagesApart`
puts those calls into the tool line of `claude/2.1.301/stream-success.jsonl`,
`opencode/1.18.32/tools.json` and `muse/1.4.12/success.jsonl`. For muse the
keys of such a result are a guess (`pattern`, `path`, `offset`): the only real
result captured is `bash`'s. codex needs none: it reads and searches through
shell commands.

## What is left synthetic, and why

Every success path in this tree is now a real capture. What remains
hand-written is the set of states that **cannot be provoked on demand**:

| File | Why it cannot be captured |
|---|---|
| `claude/synthetic/rate-limit.json`, `codex/synthetic/rate-limit.jsonl` | a 429 needs the API hammered until it complains |
| `claude/synthetic/quota-exhausted.jsonl` | an exhausted subscription window needs the quota spent |
| `claude/synthetic/auth-error.json` | kept byte-for-byte from the Python suite, which has asserted on it for sprints |
| `codex/synthetic/nonfatal-warning.jsonl` | needs a run that emits a warning AND then succeeds |
| `codex/synthetic/killed-empty.jsonl` | zero bytes; there is nothing to capture |
| `opencode/synthetic/no-usage.json`, `aborted.json` | need a provider that reports no usage, and a cancelled run |
| `agy/synthetic/empty-thinking.json` | needs a model to spend its whole budget on reasoning |

Two of those are worth a real capture if the chance ever comes up.
`codex/synthetic/nonfatal-warning.jsonl` is the sharper one: the real
`codex/0.154.0/unknown-model.jsonl` shows codex emitting
`"Model metadata for X not found. Defaulting to fallback metadata"` as an
`item.completed` error, which the parser treats as fatal because it is not in
`codexNonFatalWarnings`. In that capture the run failed anyway, so it proves
nothing on its own — but a run that emits that warning and *then succeeds*
would be reported as a failure. Deliberately not "fixed" by adding the marker,
because no capture yet shows codex carrying on after it. See bug 31.

If you do capture one, drop the bytes in a **new** version directory and
delete the synthetic file it replaces. Do not edit a synthetic file to match a
real capture: the two say different things about how much the test is worth.

---

## `pi/0.73.1/` — real captures

pi 0.73.1 (`@mariozechner/pi-coding-agent`), on this VPS, 2026-11-30, with
no real API key, so nothing was spent:

- `list-models.txt`: `pi --list-models` with a dummy `ANTHROPIC_API_KEY` and
  stdin not a terminal — the table pi writes to **stderr** in that case.
- `no-api-key.log`: `pi --mode json` with no key at all: the `session` line,
  then the reason as text, exit 1. Paths rewritten to `/work/app` and
  `/usr/lib/node_modules`.
- `auth-error.jsonl`: a sample-task dispatch by orch with a rejected
  Anthropic key: the provider's 401 in the last assistant message's
  `errorMessage`, `stopReason: "error"`, and pi **exited 0**. Worktree
  paths rewritten to `/work/app`.
- `success.jsonl`: orch's sample task dispatched to
  `ninerouter/openai/gpt-5.4-nano`, a custom OpenAI-compatible provider
  (`models.json`, no prices, so every `cost.total` is 0): three tool turns,
  then `stopReason: "stop"`. The `message_update` lines (each repeats the
  whole partial message; the parser ignores them) were removed, and paths
  rewritten to `/work/app`.
