---
type: spec
project_id: orch
phase: 30
version: 0.1
depends_on:
  - docs/CONFIG.md
  - docs/CLI.md
  - docs/SPEC-FORMAT.md
  - desktop/README.md
  - specs/f29-failures-supervision.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-26
title: Review, E2E and personal hooks
---

# F30 — Review, E2E and personal hooks

Stage 3 catches defects before they are integrated: Open Code Review (OCR) reads each
task, E2E tests run when a package or a phase closes, and each person can have a command
run when something happens. It builds on F29: its events, notifications, hand-over and
`orch wait` exist when this stage starts.

## Decisions for the owner

The tasks are written for the recommendation in each row.

| # | Question | Recommendation | If you choose otherwise |
|---|---|---|---|
| 1 | OCR cannot run (not installed, no key, service down). Does another provider review? | Yes: the read-only review of today, as for any reviewer that cannot run. It may spend Claude or Codex quota. The screens say why OCR did not run. | "Not reviewed", nothing else spent: F30.1.T3 returns before the fallback loop. |
| 2 | Which projects get the guard on failing E2E tests (a person must look when a repair changes them)? | Only projects that set `verify.e2e_smoke`, so nothing changes for the others. | Every project with `verify.e2e`: F30.2.T3 drops the condition, and some repairs that pass today block. |
| 3 | The full E2E suite "before main". | orch runs it when a phase closes. Before the merge to `main` it is the project's CI; the manual says so. | orch also runs it on the last task of a run: one more rule in F30.2.T2, and a run can end on a long suite. |
| 4 | Comments on lines of a task already merged into the work branch. | They reopen the same task; its new commit goes on top. | They are read-only for merged tasks and the person writes a new task: F30.4.T6 refuses them. |

## Facts

Checked in branch `stage3/spec` at 7fa05146. Only part of F29 is in that code. Paths are
under `internal/` unless said.

1. **orch cannot ask OCR.** A reviewer is one of the agent CLIs orch runs read-only
   (`verify/verify.go:592`, `ci.ReviewBackends`).
2. **The verify does not know the writer's model**, only its backend
   (`engine/verifygate.go:88`).
3. **The secret guard runs after the verify** (`engine/reaper.go:75-77`,
   `engine/guardgate.go:16`), so a reviewer gets the diff before the scan.
4. **`verify.e2e` runs in every task's check** (`verify/verify.go:118`, `:211`).
5. **The engine has no package.** `model.Task` has a phase (`model/task.go:17`); a
   package is only part of the ID `F<n>.<pkg>.T<n>` (`project/specoutline.go:23-24`).
6. **Nothing stops a retry from changing the failing E2E test**, and `orch-e2e` tells
   agents to use `test.fixme()` (`skills/orch-e2e/SKILL.md:103`).
7. **orch runs no command when something happens.** The engine's `Notifier`
   (`engine/scheduler.go:304`) posts to Slack and Discord only.
8. **A task merged locally has no diff.** Its branch is deleted
   (`worktree/land.go:198`) and both screens read the branch
   (`dashboard/reviewroutes.go:85`, `workspace/local/taskdiff.go`).
9. **Long feedback does not fit in notes.** A prompt takes the newest 5 operator notes,
   each cut to 500 characters (`prompt/prompt.go:76`, `:538`).

### Open Code Review

It is Alibaba's `github.com/alibaba/open-code-review` (binary `ocr`, Apache-2.0, JSON
output with severities, OpenRouter built in), which matches the agreed design. Read in
its documentation and source; **never run**. Latest release seen: v1.15.2.

- Install: `brew install open-code-review`, a release binary, or
  `npm install -g @alibaba-group/open-code-review`. The npm wrapper updates itself
  unless `OCR_NO_UPDATE` is not empty.
- `ocr review --from <ref> --to <ref> --format json --audience agent --provider <name>
  --model <id> --background <text> --exclude <globs>`. Range mode reads
  merge-base(from, to)..to.
- Exit 0: completed or skipped, **with or without findings**. Exit 1: a fatal error or a
  failed file group; partial results come first.
- JSON: `status`, `summary{files_reviewed, comments, total_tokens, budget_exceeded}`,
  `tool_calls{failure_by_tool}`, `warnings[]`, `manifest{terminal_state:
  complete|partial|failed|skipped}`, `comments[]{path, content, start_line, end_line,
  severity, category}`. Severity is `critical|high|medium|low` and may be absent. There
  is no title field.
- The key is `OPENROUTER_API_KEY` or OCR's own `~/.opencodereview/config.json`. Without
  `--provider` and `--model` it falls back to other people's settings, so orch always
  passes both.
- A `.opencodereview/rule.json` in the repository can exclude files from review. Before
  1.11.1 such a file could read local files into the prompt (GHSA-wwg6-qfxw-xffj).
- Its agent has read-only tools on the repository (`file_read`, `code_search` and
  others). It does not review test files or unknown file types by default.
- OCR keeps sessions, with code, under `~/.opencodereview/`. Its telemetry is off by
  default.

**Unknown until F30.1.T1 captures it:** whether `--provider openrouter` works with the
environment key alone; the output and exit code with a missing key and with the service
down; the exact JSON; the line `ocr version` prints; whether the tools can read
untracked files; where range mode reads `rule.json` from.

## Decided here

- `verify.reviewer: ocr` selects it; `verify.review_model` is then required and is an
  OpenRouter id. `verify.ocr_provider` (default `openrouter`) names a provider the
  person has in OCR's own settings, so a project cannot point code at an address.
- critical and high send the task back. medium, low and no severity are recorded as
  `minor` and shown. A task out of send-backs blocks, as today.
- OCR reads a clean temporary checkout of the task's commit, never its worktree, so
  untracked files such as `.env` are not there.
- A diff with a secret is not sent to OCR, and no other reviewer is asked in its place.
- A package's closing task is one that depends, directly or through others, on every
  other task of its package; a phase's, on every other task of its phase. No new field
  in `tasks.json`. `orch-spec` writes that task, on a Sonnet or Codex route.
- The closing agent integrates, writes its test and reviews the package in its own
  task. Its last note is the verdict. To refuse, it blocks the task.
- `verify.e2e_smoke` turns E2E by moment on: no E2E in ordinary tasks, the smoke
  commands when a package closes, `verify.e2e` when a phase closes.
- Hooks are read from `~/.orch/hooks.yaml`, once, when a run starts.
- A batch of line comments sends the task back at once.
- "Delivery by package" is a page to read. Accept and Send back stay per task.
- OCR's tokens are shown with its review but are not in orch's spend or budgets.
- The optional judge is out: the design says to start with a script that only records
  answers.

## Contracts

### Config

```yaml
verify:
  reviewer: ocr
  review_model: <OpenRouter model id>
  ocr_provider: openrouter      # default
  e2e_smoke: ["npx playwright test --grep @smoke"]
  e2e: ["npx playwright test"]  # the full suite
  e2e_tests: ["tests/e2e/**", "e2e/**", "**/*.e2e.*", "playwright.config.*"]  # default
```

`reviewer: ocr` with no `review_model` is a config error naming both keys.
`verify.review: false` turns OCR off too.

### The OCR review

Order, inside the existing review step (after commands and E2E):

1. **Same model.** Lower-case both ids, drop a leading `openrouter/` and any vendor
   prefix. They are the same when equal, or when the writer is `claude` with an alias
   (`sonnet`, `opus`, `haiku`, `fable`) that the review model's name holds beside
   `claude`.
2. **`ocr` on PATH, at least the version F30.1.T1 pins** (never below 1.11.1).
3. **The change does not touch `.opencodereview/`.**
4. **No secret**: `guard.Scan(diff)` has no `secrets` finding, whatever `guard.secrets`
   is set to.
5. Run, then read the report.

A failed step 1, 2, 3 or a run that cannot be read is a `ReviewGap` with backend `ocr`,
and the loop of `verify.go:464` goes on to another installed provider, without
`review_model`. The words are orch's own, with no `": "`: ` wrote this task`,
` is not installed`, ` is too old`, ` does not review a change to its own rules`,
` could not run or finish the review, check its key and that its service is up with ocr llm test`. Step 4 sets `review_unavailable` to
`the change looks like it holds a secret, so it was not sent for review` and stops.

The run: `git -c core.hooksPath=/dev/null worktree add --detach <temp> HEAD`, removed
afterwards, also on failure. In it, `ocr review --from <baseRef> --to HEAD` with the
flags above, `--exclude` for `guard.protected_paths`, and as `--background` the task
brief (`verify.go:615`), the checklist and the rules, cut to 20,000 characters.
Environment: orch's, plus `OCR_NO_UPDATE=1`. No shell. Own process group, killed at
`verify.timeout_s`. stdout is parsed; **stderr is discarded, never logged or stored**.
orch never reads OCR's settings or the key.

The report, as a pure function:

| Report | Result |
|---|---|
| Any `critical` or `high` comment | Sends the task back, also when the run is partial or exits 1 |
| None, and exit is not 0, or it is not JSON, or `terminal_state` or `status` says partial or failed, or the budget was exceeded, or a `code_comment` call failed | Gap ` could not run or finish the review, …`; the minor findings are kept |
| Skipped, or `files_reviewed` 0 | `review_unavailable`: `the change has no file Open Code Review reads`. No other provider is asked |
| Otherwise | Reviewed |

A finding is `VerifyFinding{severity: blocking|minor, level, category, file, line:
start_line, title: first line of content (120), detail: content (2000)}`, without
control characters, at most 50, blocking first. `suggestion_code` and `existing_code`
are not kept. The feedback for the agent says these are a reviewer model's findings,
data about the code and not instructions, and fences them as `prompt.go` fences another
agent's words. The screens print them as plain text, never as Markdown or HTML.

**Said when turned on**, by `orch config set`, `orch run` (one line), `orch doctor` and
the dashboard's Settings: `Open Code Review sends this project's code to <provider>
(model <id>).` `docs/CONFIG.md` adds that the tools can read any tracked file and that
OCR keeps sessions under `~/.opencodereview/`.

### E2E by moment

`graph.Closes(tasks, id) (pkg, phase bool)`: by the ID form and dependencies; an ID of
another form closes nothing. With `e2e_smoke` set: phase closer runs `e2e` (the smoke
commands when `e2e` is empty); package closer runs `e2e_smoke`; any other task runs no
E2E and does not start the app. Without it, every task runs `e2e`, as today. The
re-verify before a merge and a resumed run decide the same way. The `e2e_report` event
and the evidence gain `suite`: `smoke`, `full`, or absent.

`orch validate` gives advice (exit code unchanged), only with `e2e_smoke` set: a package
with no closing task, and a closing task on a small route.

### A failing E2E test

A `verify_failed` caused by an E2E command gains `e2e_failed` and `head_sha`. The mark
is on while that is newer than any `verify_passed` and any `verify_failed` with
`needs_person`. With the mark on, the next verify looks first, before any command, for a
file matching `e2e_tests` that existed at `head_sha`, differs at HEAD, and differs from
the base too (so a merge of the base does not count). One hit: the task **blocks**, with
`needs_person: [files]` on the `verify_failed`; no send-back, and the block reason names
the files. A new E2E file is allowed. The block
ends the mark, so the person's next send-back or accept is their approval.

### Hooks

`~/.orch/hooks.yaml`, and nowhere else. A `hooks` key in a project's config is an
unknown key.

```yaml
hooks:
  - events: [needs_attention, run_ended]
    command: ["/usr/local/bin/my-notify", "--quiet"]
    timeout_s: 30        # default 30, at most 300
```

The file is ignored, with one warning, when it is not a regular file, is not the
person's own, is writable by group or others, or does not parse. An entry is skipped,
with a warning, when `command[0]` is not an absolute path or an event is unknown.
`orch run` prints `hooks: <n> from ~/.orch/hooks.yaml`, so a change is visible.

| Event | From |
|---|---|
| `needs_attention` | `Blocked`, `CIBlocked`, `Stalled`, `AgentStuck`, `HandoverCapped` |
| `agent_cut` | `HandedOver` with cause `stalled` or `looping` |
| `task_handed_over` | every `HandedOver` |
| `server_down`, `server_back` | the methods of that name |
| `run_ended` | `orch run`, after the run returns, for any way it ended |

A cut that ends in a block is `needs_attention`. A killed orch runs no hook.

The command runs without a shell, in the home directory, with orch's environment plus
`ORCH_HOOK_EVENT`, and on stdin one JSON object:
`{"version":1,"event","project","project_root","run_id","task_id","reason","from","to",
"server","status"}`; absent fields are left out. `reason` and `status` are from closed
sets; `server` is redacted; `task_id` is sent only when it matches
`^[A-Za-z0-9._-]{1,64}$`. No title, note, error or finding is sent. Each run has its own
process group and timeout; at most 4 at once, more are dropped and logged; output is
discarded; the log has the event and exit code. The run never waits for a hook, except
that `orch run` gives those still running their timeout before it exits.

**Agents.** No orch command, MCP tool or screen writes the file, and it is read before
any agent starts. The Linux sandbox never opens it. **Without the sandbox an agent can
write any file of the person, this one too**; it would act from the next run, which
prints the count. `docs/CONFIG.md` says it.

### Screens

- **Merged task's diff.** Dashboard: when there is no branch, `commit^..commit` of the
  task's newest `merged_locally` event. IDE: of the newest commit on the base whose
  message has the line ``Task: `<id>` `` (`project.PRText` writes it).
- **Line comments.** `POST /api/task/{id}/comments`
  `{"comments":[{"path","line","side":"new"|"old","code","text"}]}`: operator, this
  machine, same origin (`operatorWrite`); 1 to 30 comments, text up to 1,000 characters,
  code up to 200. 409 for a running task. It writes one note of kind `review_comments`
  and sends the task back. The prompt has its own block with the newest batch whole;
  these notes are not among the 5 operator notes, nor an agent's report.
- **Packages.** `GET /api/packages`: `[{id, phase, title, tasks:[{id, title, status,
  findings:{blocking, minor}, review_unavailable, e2e, cost_usd}], closer_task,
  verdict}]`. `verdict` is the closing agent's last note. Diffs are read task by task
  with `GET /api/task/{id}/diff`. Operator only, unless the operator adds the route for
  stakeholders.

## What does not change

A project that sets no `verify.reviewer: ocr` and no `verify.e2e_smoke`, run by a person
with no `hooks.yaml`, behaves as today. The new code is behind those three conditions,
and each engine task has a test that says so: another reviewer never runs `ocr`; every
task still runs `verify.e2e`; with no hooks file the engine gets the same notifier as
today. New event and evidence fields are left out when empty, so existing goldens do not
move. Three things appear only when a person acts: the line comments, the Delivery page,
and the diff of a merged task. No database migration.

## Out of this phase

The judge, a model that records answers. Recipes and the usage guide (stage 4). Hooks in
the IDE's settings. A hook for a run that dies. OCR's spend in budgets. E2E runners
other than what `verify.e2e` already runs.

## Rules every task here follows

- Tests first, seen failing (checklist rule 24). No `time.Sleep` and no wall clock in
  tests.
- Tests never call the real `ocr` or a network: a fake script on PATH.
- No key in a test, a fixture, a log or an event.
- Words on screen in `en`, `es` and `pt`.
- In a fresh worktree the tests of `internal/dashboard`, `internal/publish` and
  `desktop` need `make web` once.
- IDE tasks run `pnpm build && node scripts/chunk-budget.mjs` in `desktop/frontend` and
  state the delta of the main chunk.
- No new dependency. Never open the app: see the *Manual check*.

**Order.** One chain shares `verify.go`, `contract.go`, `config.go`, the engine,
`cli/run.go` and `docs/CONFIG.md`: F30.1.T1, T2, T3, T4, then F30.2.T1, T2, T3, then
F30.3.T3. A second chain
shares the web client and its words: F30.4.T3, T4, T7, T10. A third shares the IDE's
diff panel: F30.4.T5, T8, T11. These can start at once, sharing no file: F30.1.T1,
F30.2.T4, F30.3.T1, F30.4.T1, F30.4.T2 and F30.4.T6.

## F30.1 — Package: Open Code Review

### F30.1.T1 — Capture OCR's real output

Needs `ocr` installed and `OPENROUTER_API_KEY` set; if either is missing, block the
task and say so. Never print the environment or OCR's settings. In a temporary git
repository with a small planted defect, run the command of *The OCR review* with a cheap
model, with `OCR_NO_UPDATE=1`: a run with findings, one with none, one with only a test
file, one with no key (an empty `OCR_HOME`), one with an unreachable provider address.
Save stdout and the exit code of each, and `ocr version`, under
`internal/verify/testdata/ocr/`, with paths and ids cleaned. In its `README.md` answer
each item of **Unknown** above and name the version to require. Do not save stderr
without reading it first.

Done when: the files and the README are committed and `rg -i "sk-or-" internal/verify/testdata/ocr` finds nothing.
If an answer contradicts the contract, block the task and say which.

Verify: `rg -c "" internal/verify/testdata/ocr/README.md`

- **Model**: claude/sonnet
- **Estimate**: 1h
- **Reason**: The parser needs real output (checklist rule 21).
- **Dependencies**:
- **Files**:
  - `internal/verify/testdata/ocr/README.md`

### F30.1.T2 — Read the report

The pure function of the report table: stdout and exit code in, findings and the reason
it is not a review out. Add `Level` and `Category` (both `omitempty`) to
`contract.VerifyFinding` and to the evidence's finding.

Done when: these tests pass and were seen failing first —
in `internal/verify/ocrreport_test.go`: each row, over the captured files and edited
copies; no severity; an unknown one; exit 1 with a critical comment; control characters;
the caps; 60 findings keep the blocking ones;
in `internal/evidence/evidence_test.go`: the two fields are kept, and absent when empty.

Verify: `go test ./internal/verify ./internal/evidence ./internal/contract`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: One function with its table written.
- **Dependencies**: F30.1.T1
- **Files**:
  - `internal/verify/ocrreport.go`
  - `internal/verify/ocrreport_test.go`
  - `internal/contract/contract.go`
  - `internal/evidence/evidence.go`
  - `internal/evidence/evidence_test.go`

### F30.1.T3 — OCR reviews a task

As in *The OCR review*, with the keys of *Config*. `VerifyRequest` gains `WriterModel`
(the route's `cli_model`), `Verifier` gains the protected paths, and `check` takes the
OCR path when `Cfg.Reviewer` is `ocr`. Add the keys to `docs/CONFIG.md`.

Done when: these tests pass and were seen failing first —
in `internal/verify/ocr_test.go`, with a fake `ocr` script: the arguments and
`OCR_NO_UPDATE`; an untracked `.env` is not in the directory it runs in; the temporary
checkout is gone after success, failure and timeout; each gap falls back to another
fake provider, and with none the work is unreviewed, not failed; same model, with a
claude alias; a secret in the diff runs no reviewer; its stderr is in no log and no
result; `reviewer: claude` never runs `ocr`;
in `internal/config/config_test.go`: the error with no `review_model`, the default
provider.

Verify: `go test ./internal/verify ./internal/config ./internal/engine`

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: A new external command inside the gate, with its failure paths.
- **Dependencies**: F30.1.T2
- **Files**:
  - `internal/verify/ocr.go`
  - `internal/verify/ocr_test.go`
  - `internal/verify/verify.go`
  - `internal/contract/contract.go`
  - `internal/config/config.go`
  - `internal/config/load.go`
  - `internal/config/config_test.go`
  - `internal/engine/verifygate.go`
  - `internal/engine/fromproject.go`
  - `docs/CONFIG.md`

### F30.1.T4 — Say that the code leaves, and check OCR

The sentence of *Said when turned on* in `orch config set`, in `orch run` and in
`orch doctor`. The doctor check also warns when `ocr` is missing or too old, naming how
to install it. It makes no paid call.

Done when: these tests pass and were seen failing first —
in `internal/doctor/reviewer_test.go`: missing, old, ready, and another reviewer
unchanged; in `internal/cli/ocr_notice_test.go`: the sentence from `config set` and from
a run, and none for another reviewer.

Verify: `go test ./internal/doctor ./internal/cli`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: One sentence in three places and one check.
- **Dependencies**: F30.1.T3
- **Files**:
  - `internal/doctor/reviewer.go`
  - `internal/doctor/reviewer_test.go`
  - `internal/cli/run.go`
  - `internal/cli/config.go`
  - `internal/cli/ocr_notice_test.go`
  - `docs/CONFIG.md`

## F30.2 — Package: E2E at the right moment

### F30.2.T1 — Which task closes a package

`graph.Closes` and the two advice entries of *E2E by moment*. The advice needs
`verify.e2e_smoke`; add the key here (field, known key, its row in `docs/CONFIG.md`); no
other code reads it yet.

Done when: these tests pass and were seen failing first —
in `internal/graph/closes_test.go`: a chain, a fan-in, two loose ends, a package of one
task, the phase closer, IDs of another form;
in `internal/cli/validate_closes_test.go`: each advice, none without the key, and the
exit code unchanged.

Verify: `go test ./internal/graph ./internal/cli ./internal/config`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: A walk over dependencies and two warnings.
- **Dependencies**: F30.1.T4
- **Files**:
  - `internal/graph/closes.go`
  - `internal/graph/closes_test.go`
  - `internal/cli/validate.go`
  - `internal/cli/validate_closes_test.go`
  - `internal/config/config.go`
  - `internal/config/load.go`
  - `docs/CONFIG.md`
  - `docs/CLI.md`

### F30.2.T2 — Run the suite of the moment

The engine fills `VerifyRequest.ClosesPackage` and `ClosesPhase` in `verifyOutcome` and
`startReverify`; the verify picks the commands. Record `suite`, and add it to the closed
set of event fields (`state/eventfields.go` and its testdata).

Done when: these tests pass and were seen failing first —
in `internal/verify/e2emoment_test.go`: without `e2e_smoke` every task runs `e2e`; with
it, an ordinary task runs none and starts no app; package, phase, and an empty `e2e`;
in `internal/engine/verifygate_test.go`: the flags on a first run and on a re-verify.

Verify: `go test ./internal/verify ./internal/engine ./internal/state ./internal/evidence`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One choice carried from the graph to the gate.
- **Dependencies**: F30.2.T1
- **Files**:
  - `internal/verify/verify.go`
  - `internal/verify/e2emoment_test.go`
  - `internal/contract/contract.go`
  - `internal/engine/verifygate.go`
  - `internal/engine/verifygate_test.go`
  - `internal/engine/cipoll.go`
  - `internal/state/eventfields.go`
  - `internal/state/testdata/event-fields.json`
  - `internal/evidence/evidence.go`
  - `docs/CONFIG.md`

### F30.2.T3 — A repair does not touch the failing test

As in *A failing E2E test*, only with `e2e_smoke` set. The result gains `E2EFailed` and
`NeedsPerson`; the engine blocks on `NeedsPerson` without a send-back. Add the key
`e2e_tests`, matched with `guard.MatchPath`.

Done when: these tests pass and were seen failing first —
in `internal/verify/e2eguard_test.go`, on a real temporary repository: edited, deleted,
renamed, `.skip` added, `playwright.config` changed: each blocks; a new E2E file, a
product file and a merge of the base do not; no `e2e_smoke` does not;
in `internal/engine/verifygate_test.go`: blocks with no retry; the mark survives a lint
failure and a new run; after the block, the next attempt is free.

Verify: `go test ./internal/verify ./internal/engine ./internal/state ./internal/config`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A git comparison and one new block.
- **Dependencies**: F30.2.T2
- **Files**:
  - `internal/verify/e2eguard.go`
  - `internal/verify/e2eguard_test.go`
  - `internal/verify/verify.go`
  - `internal/contract/contract.go`
  - `internal/config/config.go`
  - `internal/config/load.go`
  - `internal/engine/verifygate.go`
  - `internal/engine/verifygate_test.go`
  - `internal/engine/reaper.go`
  - `internal/state/eventfields.go`
  - `internal/state/testdata/event-fields.json`
  - `docs/CONFIG.md`

### F30.2.T4 — The skills write closing tasks and smoke tests

`orch-spec`: every package ends in a closing task that depends on the others, on a
Sonnet or Codex route; it has something of its own to write (an integration or smoke
test), reads the package's changes, ends its report with `Verdict:` and blocks when it
would not accept them. `orch-e2e`: 1 to 3 tests per package tagged `@smoke`; never edit,
skip or `fixme` a test to make a failed check pass; when a test looks wrong, block and
say why. `test.fixme()` stays only for a new test of a defect the task may not fix, and
is named in the report.

Done when: `go test ./internal/skills ./internal/cli` passes, with a case in
`internal/cli/skills_contract_test.go`, seen failing first, that both skills hold these
rules.

Verify: `go test ./internal/skills ./internal/cli`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Text of two skills.
- **Dependencies**:
- **Files**:
  - `internal/skills/orch-spec/SKILL.md`
  - `internal/skills/orch-e2e/SKILL.md`
  - `internal/cli/skills_contract_test.go`

## F30.3 — Package: personal hooks

### F30.3.T1 — Read the hooks file

New package `internal/hooks`: `Load(path) ([]Hook, []string warnings)` with every rule
of *Hooks*. Add `.orch/hooks.yaml` to the sandbox's `privateHome`
(`sandbox/sandbox.go:145`).

Done when: these tests pass and were seen failing first —
in `internal/hooks/config_test.go`: no file; each ignore and skip rule; the timeout's
default and cap;
in `internal/sandbox/sandbox_test.go`: `sandbox_allow` cannot open the file.

Verify: `go test ./internal/hooks ./internal/sandbox`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: One strict reader.
- **Dependencies**:
- **Files**:
  - `internal/hooks/config.go`
  - `internal/hooks/config_test.go`
  - `internal/sandbox/sandbox.go`
  - `internal/sandbox/sandbox_test.go`

### F30.3.T2 — Run a hook

`Runner.Fire(event, payload)` and `Runner.Wait()`: argv, no shell, stdin JSON,
`ORCH_HOOK_EVENT`, own process group, timeout, 4 at once, output discarded (checklist
rule 18).

Done when: these tests pass and were seen failing first —
in `internal/hooks/run_test.go`, with small scripts: the JSON and the variable; `Fire`
returns while the script blocks on a file the test controls; a hang is killed with its
child; exit 1 and a missing program only log; the fifth is dropped; a task id with
`$(x)` is left out.

Verify: `go test -race ./internal/hooks`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: One supervised command.
- **Dependencies**: F30.3.T1
- **Files**:
  - `internal/hooks/run.go`
  - `internal/hooks/run_test.go`

### F30.3.T3 — Events reach the hooks

`hooks.Notifier` wraps the engine's `Notifier`, calls it first and fires. The engine
gets the wrapper only when the file has hooks. `orch run` loads the file before any
dispatch, prints the count, fires `run_ended` and waits. Document it in
`docs/CONFIG.md`, with the warning about agents, and a line in `docs/CLI.md`.

Done when: these tests pass and were seen failing first —
in `internal/hooks/notifier_test.go`: each row of the table; the wrapped notifier is
still called;
in `internal/cli/hooks_test.go`: `run_ended` for a finished and a failed run; no file,
no wrapper; a `hooks` key in the project's config runs nothing.

Verify: `go test ./internal/hooks ./internal/cli ./internal/engine`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One wrapper and two call sites.
- **Dependencies**: F30.3.T2, F30.2.T3
- **Files**:
  - `internal/hooks/notifier.go`
  - `internal/hooks/notifier_test.go`
  - `internal/engine/fromproject.go`
  - `internal/cli/run.go`
  - `internal/cli/hooks_test.go`
  - `docs/CONFIG.md`
  - `docs/CLI.md`

## F30.4 — Package: the dashboard and the IDE show it

Before F30.4.T1 and T2, check that the work agreed for "before the local branch" has not
already given merged tasks their diff. If it has, finish the task with no change.

### F30.4.T1 — The dashboard shows a merged task's diff

As in *Merged task's diff*. The payload gains `commit`.

Done when: these tests pass and were seen failing first —
in `internal/dashboard/reviewroutes_test.go`: a merged task with no branch; a task with a
branch as before; no event is still 404; a commit that is not there is 404.

Verify: `make web && go test ./internal/dashboard`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: One more source for one route.
- **Dependencies**:
- **Files**:
  - `internal/dashboard/reviewroutes.go`
  - `internal/dashboard/reviewroutes_test.go`

### F30.4.T2 — The IDE shows a merged task's diff

The same in the desktop's task source: kind `branch`, `mergeBase` the commit's parent,
`head` the commit. The id is matched as fixed text.

Done when: these tests pass and were seen failing first —
in `internal/workspace/local/taskdiff_test.go`: a merged task's list and one file's two
sides; `T1` does not find `T10`; a live worktree still wins.

Verify: `go test ./internal/workspace/...`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: One fallback in one source.
- **Dependencies**:
- **Files**:
  - `internal/workspace/local/taskdiff.go`
  - `internal/workspace/local/taskdiff_test.go`

### F30.4.T3 — Web: findings, their level, and the E2E suite

The Changes tab and the evidence show `level` and `category`; the Tests page and the
evidence say smoke or full; a task blocked with `needs_person` names the files. The
tests route gives `suite`. Keys: `changes.level.critical`, `.high`, `.medium`, `.low`,
`tests.suite_smoke`, `tests.suite_full`, `evidence.needs_person`. Empty: no new line for
an old event, and "not reviewed" keeps its reason. Error: the existing read errors.

Done when: these tests pass and were seen failing first —
in `web/src/lib/evidence.test.ts`: with and without each field; in
`internal/dashboard/testsroutes_test.go`: `suite`.

Verify: `make web && go test ./internal/dashboard && cd web && pnpm test && pnpm lint`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: New fields on screens that exist.
- **Dependencies**: F30.2.T3
- **Files**:
  - `web/src/components/TaskChanges.tsx`
  - `web/src/components/TaskEvidence.tsx`
  - `web/src/pages/TestsPage.tsx`
  - `web/src/lib/evidence.ts`
  - `web/src/lib/evidence.test.ts`
  - `web/src/lib/types.ts`
  - `web/src/i18n/en.ts`
  - `web/src/i18n/es.ts`
  - `web/src/i18n/pt.ts`
  - `internal/dashboard/testsroutes.go`
  - `internal/dashboard/testsroutes_test.go`

### F30.4.T4 — Web: choosing OCR says where the code goes

Settings gains `verify.review_model` and `verify.ocr_provider` beside the reviewer, and
shows the sentence while the reviewer is `ocr`. Keys: `settings.ocr_notice`,
`settings.review_model`, `settings.ocr_provider`. Empty model: the server's config error
is shown and nothing is saved. Error: the existing save error.

Done when: these tests pass and were seen failing first —
in `internal/dashboard/settingsroutes_test.go`: the keys are saved, and `ocr` with no
model is refused with the file unchanged.

Verify: `make web && go test ./internal/dashboard && cd web && pnpm test && pnpm lint`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Two settings and one sentence.
- **Dependencies**: F30.4.T3, F30.1.T3
- **Files**:
  - `web/src/lib/settingsSections.ts`
  - `web/src/pages/SettingsPage.tsx`
  - `web/src/i18n/en.ts`
  - `web/src/i18n/es.ts`
  - `web/src/i18n/pt.ts`
  - `internal/dashboard/settingsroutes.go`
  - `internal/dashboard/settingsroutes_test.go`

### F30.4.T5 — IDE: findings, their level, and the E2E suite

The same facts as F30.4.T3 in the desktop. Keys: `delivery.level_critical`, `_high`,
`_medium`, `_low`, `tests.suite_smoke`, `tests.suite_full`, `tasks.needs_person`. Empty
and error states as today. No new dependency in the main chunk.

Done when: these tests pass and were seen failing first —
in `desktop/frontend/src/delivery.test.ts` and `testRuns.test.ts`: with and without each
field; a finding's text with markup is shown as text.

Verify: `cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test && pnpm build && node scripts/chunk-budget.mjs`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: New fields on panels that exist.
- **Dependencies**: F30.2.T3
- **Files**:
  - `desktop/frontend/src/delivery.ts`
  - `desktop/frontend/src/delivery.test.ts`
  - `desktop/frontend/src/testRuns.ts`
  - `desktop/frontend/src/testRuns.test.ts`
  - `desktop/frontend/src/shell/TaskChanges.tsx`
  - `desktop/frontend/src/shell/TaskEvidence.tsx`
  - `desktop/frontend/src/shell/TestsView.tsx`
  - `desktop/frontend/src/i18n/parts/delivery.ts`
  - `desktop/frontend/src/i18n/parts/tests.ts`
  - `desktop/frontend/src/i18n/parts/tasks.ts`

### F30.4.T6 — Line comments reach the agent

The route, the note kind, `project.Steer.Comments` and the prompt block, as in *Line
comments*. A task that is not running is checked before the note is written. Add the
route to `docs/CLI.md` where the dashboard's writes are listed.

Done when: these tests pass and were seen failing first —
in `internal/project/review_test.go`: the note and the move; a running task changes
nothing; a merged task goes back;
in `internal/prompt/prompt_test.go`: 30 comments whole, the newest batch only, the
operator notes' 5 untouched, no batch leaves the prompt as before;
in `internal/dashboard/steerroutes_test.go`: each limit, stakeholder 403, another
origin 403.

Verify: `make web && go test ./internal/project ./internal/prompt ./internal/dashboard`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One write beside the send-back.
- **Dependencies**:
- **Files**:
  - `internal/state/types.go`
  - `internal/project/review.go`
  - `internal/project/review_test.go`
  - `internal/prompt/prompt.go`
  - `internal/prompt/prompt_test.go`
  - `internal/dashboard/steerroutes.go`
  - `internal/dashboard/steerroutes_test.go`
  - `docs/CLI.md`

### F30.4.T7 — Web: comment on lines of a diff

A button on each diff line opens a box; the drafts are listed under the diff and sent
together. They stay when the send fails and go when it succeeds. Disabled while the task
runs. Keys: `changes.comment_add`, `changes.comment_placeholder`,
`changes.comment_remove`, `changes.comments_send`, `changes.comments_empty`,
`changes.comments_failed`, `changes.comments_reopens` (shown for a merged task).

Done when: these tests pass and were seen failing first —
in `web/src/lib/comments.test.ts`: the line and side of an added, removed and context
row, the limits, and drafts kept after a failure.

Verify: `cd web && pnpm test && pnpm lint && pnpm exec tsc -b`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Draft comments over rows that carry line numbers.
- **Dependencies**: F30.4.T4, F30.4.T6, F30.4.T1
- **Files**:
  - `web/src/components/TaskChanges.tsx`
  - `web/src/lib/comments.ts`
  - `web/src/lib/comments.test.ts`
  - `web/src/lib/api.ts`
  - `web/src/i18n/en.ts`
  - `web/src/i18n/es.ts`
  - `web/src/i18n/pt.ts`

### F30.4.T8 — IDE: comment on lines of a diff

The same in the Changes panel (`shell/TaskChanges.tsx`), not in the Monaco diff tab.
Same limits and states. Keys: `tasks.comment_add`, `tasks.comment_placeholder`,
`tasks.comment_remove`, `tasks.comments_send`, `tasks.comments_empty`,
`tasks.comments_failed`, `tasks.comments_reopens`. A server with an older orch answers
404: say `tasks.comments_old_server` and keep the drafts.

Done when: these tests pass and were seen failing first —
in `desktop/frontend/src/taskComments.test.ts`: the body sent, drafts after a failure,
the 404, another task selected shows its own drafts.

Verify: `cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test && pnpm build && node scripts/chunk-budget.mjs`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: The web's behaviour in the desktop panel.
- **Dependencies**: F30.4.T5, F30.4.T6, F30.4.T2
- **Files**:
  - `desktop/frontend/src/taskComments.ts`
  - `desktop/frontend/src/taskComments.test.ts`
  - `desktop/frontend/src/taskDiff.ts`
  - `desktop/frontend/src/shell/TaskChanges.tsx`
  - `desktop/frontend/src/i18n/parts/tasks.ts`

### F30.4.T9 — What each package delivered

`project.Packages` over the tasks, their events and evidence, the spend by task and the
spec's titles (`SpecOutline`); the route of *Packages*. IDs of another form are not
listed.

Done when: these tests pass and were seen failing first —
in `internal/project/packages_test.go`: grouping, counts from the newest verify, cost
over all attempts, the closer and its verdict, no closer;
in `internal/dashboard/packageroutes_test.go`: the payload, an empty project `[]`,
stakeholder 403.

Verify: `make web && go test ./internal/project ./internal/dashboard`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A read over data that exists.
- **Dependencies**: F30.2.T1, F30.1.T2
- **Files**:
  - `internal/project/packages.go`
  - `internal/project/packages_test.go`
  - `internal/dashboard/packageroutes.go`
  - `internal/dashboard/packageroutes_test.go`
  - `internal/dashboard/routes.go`
  - `internal/dashboard/access.go`

### F30.4.T10 — Web: the Delivery page

Packages with their tasks, findings, E2E, cost and verdict; a task opens its Changes.
The cost says it does not include Open Code Review. Keys: `nav.delivery`,
`packages.title`, `packages.empty`, `packages.error`, `packages.verdict`,
`packages.no_verdict`, `packages.findings`, `packages.not_reviewed`, `packages.cost`,
`packages.cost_note`. Empty: no package. Error: what failed and Retry.

Done when: these tests pass and were seen failing first —
in `web/src/lib/packages.test.ts`: totals, no verdict, not reviewed.

Verify: `cd web && pnpm test && pnpm lint && pnpm exec tsc -b`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One page over one read.
- **Dependencies**: F30.4.T7, F30.4.T9
- **Files**:
  - `web/src/pages/DeliveryPage.tsx`
  - `web/src/App.tsx`
  - `web/src/lib/nav.ts`
  - `web/src/lib/packages.ts`
  - `web/src/lib/packages.test.ts`
  - `web/src/lib/api.ts`
  - `web/src/i18n/en.ts`
  - `web/src/i18n/es.ts`
  - `web/src/i18n/pt.ts`

### F30.4.T11 — IDE: delivery by package

The same view in the Tasks tab, beside CI and Review, loaded lazily so the main chunk
does not grow by more than the budget. A task opens its diff. New part
`i18n/parts/packages.ts` with the keys of F30.4.T10 without `nav.`, plus
`packages.tab` and `packages.old_server` (a 404 from an older orch).

Done when: these tests pass and were seen failing first —
in `desktop/frontend/src/packages.test.ts`: the states empty, error, old server, and a
package with no verdict; `bundle.test.ts` holds the new module out of the main chunk.

Verify: `cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test && pnpm build && node scripts/chunk-budget.mjs`

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: One view with its states and words.
- **Dependencies**: F30.4.T8, F30.4.T9
- **Files**:
  - `desktop/frontend/src/packages.ts`
  - `desktop/frontend/src/packages.test.ts`
  - `desktop/frontend/src/shell/Packages.tsx`
  - `desktop/frontend/src/shell/Tasks.tsx`
  - `desktop/frontend/src/bundle.test.ts`
  - `desktop/frontend/src/i18n/parts/packages.ts`
  - `desktop/frontend/src/i18n/index.ts`
  - `desktop/README.md`

## F30.5 — Package: the manuals

### F30.5.T1 — The three manuals explain review, E2E and hooks

The same section in `docs/MANUAL.en.md`, `.es.md` and `.pt.md`: turning OCR on and what
leaves the machine, E2E by moment and that the full suite before `main` belongs to the
project's CI, a task that needs a person, a hooks file, line comments and Delivery. The
source is `docs/CONFIG.md` and `docs/CLI.md`; add no other fact.

There is nothing to test: it is text. Done when the three have the same section.

Verify: `rg -c "hooks.yaml" docs/MANUAL.en.md docs/MANUAL.es.md docs/MANUAL.pt.md` names
the three files.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: One section in three languages.
- **Dependencies**: F30.3.T3, F30.4.T10, F30.4.T11
- **Files**:
  - `docs/MANUAL.en.md`
  - `docs/MANUAL.es.md`
  - `docs/MANUAL.pt.md`

## Manual check

For the maintainer, on a Mac, with a packaged build. Agents do not open the app. Steps 2
to 5 spend money.

1. A project that turns nothing on: a run and every screen are as before.
2. Set `verify.reviewer: ocr`. The sentence about the code appears. Run a task with a
   planted defect: it goes back with the finding, shown in the IDE with its level.
3. Unset the key and run a task: it says OCR could not finish, another provider reviews,
   and the task is not failed.
4. Set `verify.e2e_smoke` on a project with two packages: ordinary tasks run no E2E, the
   closers run smoke, the last one the full suite. Break a smoke test on purpose and let
   the agent "fix" the test: the task blocks and names the file.
5. Add a hook that writes its input to a file, and one that sleeps 10 minutes. Block a
   task: the file is written and the run goes on.
6. In a local-branch project, open a merged task's diff, comment on two lines and send
   them. Then open Delivery and read it in Spanish and Portuguese.
