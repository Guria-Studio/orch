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

## Agreed decisions

Accepted by the owner on 2026-12-26. The manuals say what each one costs.

| # | Agreed | What it costs |
|---|---|---|
| 1 | Each task is reviewed by Open Code Review (OCR). When it cannot run (not installed, not approved, no key, service down), another AI reviews instead, as orch does today, and each task says why OCR did not run. | **This may spend your Claude or Codex quota on every task** until OCR works again. |
| 2 | An end-to-end (E2E) test drives the finished app. When an agent edits a test that has just failed, the task stops for a person. If you accept the change, orch checks that same work again without running the agent, and publishes it only if the checks pass; your yes covers only those contents of those files. This is for projects that turn on E2E by moment (`verify.e2e_smoke`). | The task waits for you. In those projects **ordinary tasks no longer run E2E**: it runs when a package or a phase closes. |
| 3 | The full E2E suite runs when a phase closes. Before the code reaches `main` it is left to the project's CI. This replaces "end of phase and before `main`". | **orch does not check that such a CI exists or runs E2E.** |
| 4 | Comments on lines of a change already merged into the work branch reopen its task: the same task runs again and adds a new commit. | **The package's smoke flows and its final verdict were about the old code and have to run again**: nothing reruns them by itself, you send the closing task back. |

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
10. **The IDE already asks before running a cloned project's commands**
    (`desktop/runtrust.go`), from the list of `workspace/local/runcommands.go`, which
    names `verify.e2e` (`:90`) and would not name a new list of commands.
11. **Accept cannot do this today** (seen in a run of v0.38.0). It never queues the task
    again. On a forge with no PR it refuses (`ErrNoPR`, `project/review.go:51`) and the
    task stays blocked. With `vcs.provider: local` it merges the branch, even past the
    guard. With an open PR it merges the remote head, leaves unpushed commits behind, and
    the task stays `blocked`. A fix lands **before this stage**: local Accept runs the
    guard, and a forge Accept refuses when the local branch has commits the PR lacks and
    marks the task as merged after a merge.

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

**Captured by F30.1.T1** (1.15.1, fake provider; every answer and the rest of the facts
are in `internal/verify/testdata/ocr/README.md`):

- `--provider openrouter` needs an entry for the provider in OCR's settings, even an
  empty one; the environment key then works.
- A missing key is exit 1 with an empty stdout. A dead service is exit 1 with JSON.
- Range mode reads `.opencodereview/rule.json` and `.gitattributes` from the working
  tree, and the root `.gitignore` from the `--to` commit. A file the last one excludes is
  absent from the review's JSON; only `--preview` names it.
- Its tools read every tracked file, `.env.production` and deleted ones included, and
  nothing outside the repository.
- The person's own `~/.opencodereview` can change the provider's address, start MCP
  servers and exclude everything. `OCR_HOME` replaces the whole folder.
- A review leaves its whole conversation in `sessions/`, and nothing removes it.

## Decided here

- **Consent per person.** A project may ask for OCR, but **no code is sent until this
  person approved it for this project on this machine**, in a personal file, after a
  sentence that names OpenRouter and the model. No MCP tool or web route approves.
- **What an approval is worth.** It stops accidents and a cloned repository's settings.
  **It does not stop a hostile agent running as the same user**: without a sandbox (and
  macOS has none) a process can fake a terminal, unset `ORCH_TASK_ID` or write the file.
- **A change with only tests**, which OCR does not read, is reviewed by the read-only
  reviewer.
- **E2E stops running per task only in a project that sets `verify.e2e_smoke`.** Without
  it, nothing about E2E changes.
- `verify.reviewer: ocr` selects OCR; `verify.review_model` is then required and is an
  OpenRouter id. `verify.ocr_provider` (default `openrouter`) names a provider in
  **orch's own OCR settings**, so a project cannot point code at an address.
- orch runs OCR with `OCR_HOME` set to `~/.orch/ocr` (the folder of the approvals file,
  plus `ocr`; `ocrtool.Home`), so nobody's `mcp_servers`, address override or global rules reach a run of
  orch and the approval's sentence is true. The person sets the key there with a command
  orch shows; orch never opens those settings.
- critical and high send the task back. medium, low and no severity are recorded as
  `minor` and shown. A task out of send-backs blocks, as today.
- OCR reads a clean temporary copy made of two commits, base and work, never the task's
  worktree or the person's repository.
- A change or task text with a secret, or a change that touches a protected or
  secret-looking file, is not sent to OCR, and no other reviewer is asked in its place.
- orch asks for `--effort low`, always. The trial with a real key decides whether that
  stays.
- A package's closing task depends, directly or through others, on every other task of
  its package; a phase's, on every other task of its phase. No new field in
  `tasks.json`. It runs on a Claude Sonnet or a Codex route; an Opus one is accepted
  with a line of advice.
- A phase without all its closing tasks keeps today's E2E: every task runs the full
  suite.
- The closing agent integrates, writes its test and reviews the package's diff in its
  own task. To refuse, it blocks the task.
- Hooks are read from `~/.orch/hooks.yaml` when a run starts, and a hook runs only
  after the person approved it as it is now.
- A batch of line comments sends the task back at once.
- "Delivery by package" is a screen to read. Accept and Send back stay per task.
- The new screens are in the IDE, as agreed. The web dashboard only gets what keeps it
  from showing something false.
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
  e2e_tests: ["tests/e2e/**", "e2e/**", "**/*.e2e.*", "**/playwright.config.*"]  # default
```

`reviewer: ocr` with no `review_model` is a config error naming both keys.
`verify.review: false` turns OCR off too.

### The personal file

`~/.orch/approvals.json`, mode 0600, never in a project:
`{"ocr": {"<project root, symlinks resolved>": {"origin", "provider", "model", "at"}},
"hooks": {"<hash>": "<at>"}}`. It is written only by `orch approve ocr|hooks` and by the
IDE's own window (not an HTTP route, not an MCP tool). `orch approve` shows what is
approved and reads `yes` from a terminal; with no terminal, or with `ORCH_TASK_ID` set,
it refuses, and no flag skips that. The sandbox never opens the file. These checks stop
accidents and a cloned repository's settings, **not a hostile agent running as the same
user**, which without a sandbox (macOS has none) can fake a terminal, unset the variable
or write the file; `docs/CONFIG.md` says it in these words.

`origin` is the URL of the `origin` remote without user or password, `""` when there is
none (a value like any other). Another origin at the same path needs a new approval.

The sentence for OCR: `Open Code Review will send this project's code to <OpenRouter |
the provider <name> of orch's own OCR settings> (model <id>).` A change of provider or model
needs a new approval, as does a change of origin.

### The OCR review

Order, inside the existing review step (after commands and E2E):

1. **Approved** for this project, provider and model.
2. **Same model.** Lower-case both ids, drop a leading `openrouter/` and any vendor
   prefix. They are the same when equal, or when the writer is `claude` with an alias
   (`sonnet`, `opus`, `haiku`, `fable`) that the review model's name holds beside
   `claude`.
3. **`ocr` on PATH, 1.15.1 or newer** (`ocrtool.MinOCRVersion`: what orch relies on was
   seen only there). Another program called `ocr` never gets the code.
4. **The change does not touch `.opencodereview/`.**
5. **Nothing secret.** The change touches no file of `guard.protected_paths` and no
   secret-looking one (`.env` files other than templates, `.envrc`, private keys,
   `.netrc`, `.npmrc`, `.pgpass`, git and tool credentials: `guard.SecretFile`, the list
   the IDE already used), and `guard.Secret` finds nothing in the whole diff, before it
   is cut (added, removed and context lines, files marked binary by attributes
   included), nor in the `--background` text.
6. Make the copy, `--preview` it, review it and read the report.

A failed step 1 to 4, or a run that cannot be read, is a `ReviewGap` with backend `ocr`,
and the loop of `verify.go` goes on to another installed provider, without
`review_model`. The words are orch's own, with no `": "`:
` is not approved on this machine, run orch approve ocr`, ` wrote this task`,
` is not installed`, ` cannot run, the ocr on the PATH is another program`, ` is too old`,
` does not review a change to its own rules`,
` had no file it reads in this change` and
` could not run or finish the review, check the key in orch's OCR settings and that its service is up`.
When another provider then reviews, the gap is still kept, as `review_fallback` in the
result, the event and the evidence, so the screens can say why OCR did not run. Step 5
sets `review_unavailable` to
`the change looks like it holds a secret, so it was not sent for review` or
`the change touches a protected or secret-looking file, so it was not sent for review`
and stops. Before any of these steps the engine's own check (`VerifyRequest.Withhold`,
`guard.secrets: block`) is asked, once, as for every reviewer. With `warn` or `off` the
read-only reviewer still gets the diff, so step 5 asks `guard.MaySend` itself: OCR is never
sent a secret.

**The copy.** A temporary repository that borrows the person's objects (alternates) and,
through a temporary index, two new commits in it: `base`, the tree of the merge base, and
`work`, the tree of `HEAD`, its child. Both without the files of
`guard.protected_paths`, every `.env*`, private-key and credential file names, everything
under `.opencodereview/` and every `.gitattributes` and `.gitignore`. Nothing is written
to the person's repository, `side: "old"` cannot read a removed file, and nothing is
checked out: the tools read the commits, so there are no links, hooks or untracked
files. It is removed afterwards, also on failure. git runs without the person's global
and system configuration.

**The run.** First `ocr review --from base --to work --format json --preview`, then the
same without `--preview` and with `--audience agent`, `--provider`, `--model`,
`--effort low` and, as `--background`, the task brief, the checklist and the rules, cut to
20,000 characters. The spec's section, the checklist and the rules are read from the merge
base's objects, never from the worktree: a symbolic link (or a path through one), a path
outside the repository, a secret or protected file, and a file only the worktree has are
left out and recorded (`brief_left_out`), and the review goes on. The other reviewers read the
worktree, uncommitted files included, and leave out (same record) a path written outside
the repository, `.git`, secret files, and a link that leaves the repository when the task
added or changed it (compared with the merge base; in a task's worktree an untracked link
is the task's unless the person's checkout has the same one). `guard.ReadRepoFile` also
serves the task prompt, which reads a path the person wrote as written and warns in the
run's output of what it leaves out. `orch ci review` refuses every link out of the
checkout. No shell. The environment is only `PATH`, `HOME`, `TMPDIR`, `LANG`,
`LC_ALL`, `OPENROUTER_API_KEY`, `HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY` (and lower
case), `SSL_CERT_FILE`, `SSL_CERT_DIR`, and as orch sets them `OCR_HOME`,
`OCR_NO_UPDATE=1`, `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`,
`GIT_NO_REPLACE_OBJECTS=1` and `GIT_GRAFT_FILE=/dev/null` (the last two also on every git
read of a secret scan: a replace ref or a graft would show it other content or history). stdout is
parsed; **stderr is discarded, never logged or stored**. orch never reads OCR's settings
or the key. It creates `~/.orch/ocr` with mode 0700, the sandbox never opens it, and each
run removes its own session from it, by `session_id` (or, for a run that was killed, the
folder named after its temporary repository). What an orch killed by SIGKILL left, the
`orch-ocr-<digits>` temporary folder and its session folder, `orch run` removes once it is
over a day old; nothing with another name, and no link.

**Coverage.** From the preview, for each file of the change:

| Not read by OCR because | Then |
|---|---|
| `too_large`, `provider_directory`, `secret_exclude`, `gitignore`, `user_exclude`, or a reason orch does not know | The read-only reviewer is asked too, and OCR's findings are kept |
| `binary`, `deleted`, `unsupported_ext`, `default_path`, or taken out of the copy | No second reviewer; the record lists it as not read by OCR |

A change with nothing OCR would read goes to the read-only reviewer alone
(` had no file it reads in this change`), with no paid run. The record lists what OCR did
not read (`not_read`, file and reason) and who else read the change
(`second_reviewer`), and the task's review shows both, in the desktop app and the dashboard.
A file that needed reading and was cut from the second reviewer's diff (200,000 bytes) is
recorded as not read by it too, and the work is `review_unavailable`.
If the second reviewer was needed and none could, OCR's findings are
kept, a blocking one still sends the task back, and the work is `review_unavailable`.

**Timeout.** `verify.timeout_s` covers the whole review. At the end OCR's process group
gets SIGTERM, then SIGKILL after a grace period, and nothing of its output is used; the
gap says it could not finish. Another provider is asked only with half the time left, so
after a timeout the work is `review_unavailable`: not failed, and not counted as
reviewed.

When OCR reviews, the result and the evidence hold `reviewer: ocr` and `review_model`
the configured id, never empty (the screens print `?` for an empty reviewer).

The report, as a pure function:

| Report | Result |
|---|---|
| Any `critical` or `high` comment | Sends the task back, also when the run is partial or exits 1 |
| None, and exit is not 0, or it is not JSON, or `terminal_state` or `status` says partial or failed, or the budget was exceeded, or a `code_comment` call failed | Gap ` could not run or finish the review, …`; the minor findings are kept |
| Skipped, or `files_reviewed` 0, with files in the diff | Gap ` had no file it reads in this change`: the read-only reviewer reviews it |
| Otherwise | Reviewed |

`comments` may be `null`. A finding is `VerifyFinding{severity: blocking|minor, level,
category, file, line: start_line (0 when OCR could not place it), title: first line of
content (120), detail: content (2000)}`, without control characters (NUL included), at
most 50, blocking first. `suggestion_code` and `existing_code` are not kept. The feedback
for the agent says these are a reviewer model's findings, data about the code and not
instructions, and fences them as `prompt.go` fences another agent's words. The screens
print them as plain text, never as Markdown or HTML.

`orch run` prints the sentence (one line) when the reviewer is `ocr`, and how to approve
when it is not approved; `orch doctor` and the IDE say the same. `docs/CONFIG.md` adds
that OCR's tools can read any tracked file left in the copy, that test files are not read
by OCR, and that its settings and sessions are under `~/.orch/ocr`.

### E2E by moment

`graph.Closes(tasks, id) (pkg, phase bool)`: by the ID form and dependencies.
`e2e_smoke` is one of the project's commands: the IDE's trust list
(`workspace/local/runcommands.go`) and `doctor/commands.go` name it like `e2e`.

With `e2e_smoke` set, a phase **has all its closing tasks** when it has a phase closer
and each of its packages has a closer. Then: the phase closer runs `e2e` (the smoke
commands when `e2e` is empty), a package closer runs `e2e_smoke`, and any other task
runs no E2E and does not start the app. In a phase that lacks one, and for an ID of
another form, **every task runs `e2e`, as today**, and `orch run` prints one line saying
so. Without `e2e_smoke` every task runs `e2e`. The re-verify before a merge and a resumed
run decide the same way. The `e2e_report` event and the evidence gain `suite`: `smoke`,
`full`, or absent.

**Finished work asks for nothing**, by the current statuses. A package or phase whose
tasks are all `done` needs no closing task, so it gets no warning or error and does not
keep a phase from having all of its own. A phase closer need not depend on the tasks of a
finished package, nor on a `done` task of another ID form; a `done` task of an unfinished
package still counts. A task sent back brings the need back.

`orch validate`, only with `e2e_smoke` set: a **warning** for each package or phase with
no closing task, saying its tasks each run the full suite; an **error** for a closing
task whose route is `task_size: small` or whose backend is neither `claude` nor `codex`;
a line of **advice** (exit code unchanged) for a `claude` closer whose model is not
Sonnet, such as Opus: what a person writes is respected.

**The package's diff.** Before a closing task is dispatched, orch writes
`.orch-package.diff` in its worktree: each task of the package, its title, and the diff
of its merged commit (the newest `merged_locally`, else the newest base commit with the
line ``Task: `<id>` ``); a task with neither is named as not found. At most 2 MB, cut
per task and marked. It is never committed. The prompt says to read it, review how the
pieces work together, and end the last note with a line starting `Verdict:`.

### A failing E2E test

A `verify_failed` caused by an E2E command gains `e2e_failed` and `head_sha`; this holds
for the re-verify of `engine/cipoll.go` too, which records no event today. That puts a
mark on the task. **A block, a send-back, a new run and an accept do not end it.** It ends
only with a passed verify in which every E2E command of the moment **really ran**
(recorded as `e2e_ran`): a command that exits 127 is skipped as a pass today
(`verify/verify.go:211`), and leaves the mark.

With the mark on, the next verify looks first, before any command. A file counts when it
matches `e2e_tests` and exists on the base, or is named `playwright.config.*`, **new ones
too** (a new `.ts` config takes over from the base's `.js`). It is a hit when it differs
at HEAD from `merge-base(base, HEAD)`, so a base that moved is not an edit, unless HEAD descends from `head_sha` and the file is as it was
there. So a merge of the base does not count, and a test the task itself added is free.
One hit: the task blocks, with `needs_person: [files]` on the `verify_failed`, no
send-back, and a reason that names the files.

**Accept.** On a task blocked with `needs_person`, `Steer.Accept` does not merge and does
not ask for a PR. It records `e2e_approved {head_sha, files: {path: blob}}` (a deleted
file has an empty blob) for the commit at the head of `orch/<id>`, and returns the task
to the queue. The next run **starts no agent**: it opens a worktree on that local branch
(a new `Worktree.Reopen`: no fetch, no salvage; `Recreate` resets the branch to origin),
verifies it, and publishes it as any passed work (push to the open PR, or the local
merge). The guard lets through only those blobs of those files. The approval is **used
once**, and only while it is newer than every verify, dispatch and send-back of the task:
after a failed check or a send-back an agent runs again, and the guard looks as before.
When the branch no longer heads at `head_sha`, the approval is void and the task is
blocked again.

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

**Approval.** A hook's hash covers its events, argv, timeout and the content of every
argv element that is an absolute path to a file, so a script named by its full path is
hashed too (`["/bin/sh", "/Users/me/x.sh"]`). **Not covered**: a script named by a
relative path, and the files a script calls; `docs/CONFIG.md` says so. A hook whose hash is not approved, new
or changed, **does not run**: `orch run` warns and names `orch approve hooks`. The hash
is checked again before each run of the hook. `orch run` prints
`hooks: <n> approved, <m> waiting`. The last result of each hook (event, time,
`ok|exit <n>|timeout|not started`) is kept in `~/.orch/hooks-status.json`.

| Event | From |
|---|---|
| `needs_attention` | `Blocked` (also an agent's question, `reason: question`), `CIBlocked`, `Stalled`, `AgentStuck`, `HandoverCapped` |
| `agent_cut` | `HandedOver` with cause `stalled` or `looping` |
| `task_handed_over` | every `HandedOver` |
| `server_down`, `server_back` | the methods of that name |
| `run_ended` | `orch run`, after the run returns, for any way it ended |

A cut that ends in a block is `needs_attention`. A killed orch runs no hook.

The command runs without a shell, in the home directory, with orch's environment plus
`ORCH_HOOK_EVENT`, and on stdin one JSON object:
`{"version":1,"event","project","project_root","run_id","task_id","reason","from","to",
"server","status"}`. `reason` and `status` are from closed sets. The values that come
from the repository's files are sent only when they match, else left out: `task_id` and
`project` `^[A-Za-z0-9._-]{1,64}$`; `from` and `to` `^[A-Za-z0-9._:/-]{1,128}$`;
`server` (redacted) `^[A-Za-z0-9._:/\[\]-]{1,200}$`; `project_root`
`^[A-Za-z0-9._ /-]+$`. No title, note, error or finding is sent. Each run has its own
process group and timeout; at most 4 at once, more are dropped and logged; output is
discarded. The run never waits for a hook, except that `orch run` gives those still
running their timeout before it exits.

No orch command of an agent, MCP tool or screen writes `hooks.yaml`.

### Screens

- **Merged task's diff.** Dashboard: when there is no branch, `commit^..commit` of the
  task's newest `merged_locally` event. IDE: of the newest commit on the base whose
  message has the line ``Task: `<id>` `` (`project.PRText` writes it).
- **Line comments.** `POST /api/task/{id}/comments`
  `{"comments":[{"path","line","side":"new"|"old","code","text"}]}`: operator, this
  machine, same origin (`operatorWrite`); 1 to 30 comments, text up to 1,000 characters,
  code up to 200. 409 for a running task. It writes one note of kind `review_comments`
  and sends the task back. The prompt has its own block with the newest batch whole,
  without control or direction characters; these notes are not among the 5 operator
  notes, nor an agent's report. MCP `orch_context` carries the same batch.
  - **Work not merged.** The next attempt goes on over the task's branch, here or on
    origin, whichever is ahead (diverged: the task is blocked and neither moves), and
    pushes to the open PR. Until then orch does not merge it: CI is not polled and
    Accept refuses. The pre-PR guard reads the whole branch.
  - **Merged, PR closed, or no branch left.** It starts from the base, and in the last
    two the answer says that the agent will not have that code.
  - **Pending until published.** A batch is pending until work done over it is pushed to
    the PR or landed in local mode. Until then every attempt goes on over the branch,
    with its unpushed commits, and its prompt carries the comments: after a guard block,
    a failed push or verify, a cut, a hand-over or a dead run too. Accept waits for it. A
    plain Send back is unchanged.
- **Packages.** `GET /api/packages`: `[{id, phase, title, tasks:[{id, title, status,
  findings:{blocking, minor}, review_unavailable, review_fallback,
  e2e:{result, suite, counts:{passed, failed, flaky, skipped}}, cost_usd, cost_estimated,
  cost_partial}], closer_task, verdict}]`. `title` may be `""`; after `status`,
  `closer_task` and `verdict`, a field the data does not answer is left out, never zero.
  `result` is `passed|failed|needs_person`, `suite` `smoke|full`. `cost_estimated`: part
  of the cost is priced from `pricing.yaml`; `cost_partial`: some spend has no price.
  `verdict` is the line starting `Verdict:` of the closing
  agent's newest note that has one, never an operator's comment, only while the closer is
  `done` or `blocked`, and never one older than its newest dispatch. Diffs are read task by
  task with `GET /api/task/{id}/diff`. Operator only, unless the operator adds the route
  for stakeholders.
- **Personal settings** (OCR approval, hooks and their last result) reach the IDE through
  its own window methods, for projects on this machine. For a project on a server the
  IDE shows the command to run there, with its path:
  `orch approve ocr --project-root '<path>'` (or `hooks`).

## What does not change

A project that sets no `verify.reviewer: ocr` and no `verify.e2e_smoke`, run by a person
with no `hooks.yaml`, runs as today: another reviewer never runs `ocr`, every task still
runs `verify.e2e`, no file is written into a worktree, and with no hooks file the engine
gets the same notifier. Each engine task has a test that says so. New event and evidence
fields are left out when empty. No database migration.

**What a new plan gets.** After F30.2.T4, in a project that uses the flow with
open-weight models (`model_router.yaml` has a route with `task_size: small`) or sets
`verify.e2e_smoke`, `orch-spec` ends every package of a **new** plan with a closing task
on Claude Sonnet or Codex, screens or not: one more task per package, which costs tokens.
It integrates, writes its own integration test, reviews and gives its verdict. Smoke
tests, their `@smoke` tags and the checks of `orch validate` depend on `e2e_smoke` alone.
With neither, a plan is the one it was. Existing specs and `tasks.json` files stay as
they are.

## Out of this phase

The judge, a model that records answers. Recipes and the usage guide (stage 4). In the
web dashboard: line comments, the delivery screen, OCR's settings and hooks. Editing
hooks in the IDE, and approving from the IDE for a project on a server. A hook for a run
that dies. OCR's spend in budgets. E2E runners other than what `verify.e2e` already runs.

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

**Order.** E2E and hooks come first and do not wait for OCR: F30.2.T1, T2, T3, T6, T5,
then F30.3.T3, with F30.3.T1 and T2 beside them. OCR's tasks (F30.1.T2, T3, T4) come
after those because they share `verify.go`, `contract.go`, the engine, `cli/run.go` and
`docs/CONFIG.md`; the capture F30.1.T1 blocks only them and the manuals. The IDE chain
is F30.4.T5, T8, T11, T12. These can start at once: F30.1.T1, F30.2.T1, F30.2.T4,
F30.4.T1, F30.4.T2 and F30.4.T6. `docs/CLI.md` and `docs/CONFIG.md` get rows from
tasks outside the chain too; a merge conflict there goes back to its agent.

## F30.1 — Package: Open Code Review

### F30.1.T1 — Capture OCR's real output

**The one thing still asked of the owner.** None of this is decided. The owner provides it before this task
runs (if any is missing, block the task and say which):

1. `ocr` 1.15.1 or later, installed by them (`brew install open-code-review`).
2. `OPENROUTER_API_KEY` in the environment of the run. A key made for this, with a credit
   limit, is the simplest cap.
3. A model id. Proposed: `deepseek/deepseek-v3.2`, about US$0.26 per million input tokens
   and US$0.38 per million output (DeepInfra, read on
   openrouter.ai/deepseek/deepseek-v3.2 on 2026-12-26; other providers there charge more;
   it accepts tool calls).
4. A written OK to spend at most US$1 on the captures, in a note on the task.

Never print the environment or OCR's settings. In a temporary git repository with a
small planted defect, run the command of *The OCR review*, with `OCR_NO_UPDATE=1`: a run
with findings, one with none, one with only a test file, one with no key (an empty
`OCR_HOME`), one with an unreachable provider address. Then: a canary file outside the
repository that a comment in the code asks the model to read, once by `../` and once by
absolute path; and a repository with its own `.opencodereview/rule.json` excluding
everything, committed and uncommitted, and a repository config that names another
provider address. Save stdout and the exit code of each, and `ocr version`, under
`internal/verify/testdata/ocr/`, with paths and ids cleaned. In its `README.md` answer
each item of **Unknown** above, say what the tools could read, what the repository files
changed, what was spent, and name the version to require. Do not save stderr without
reading it first.

Done when: the files are committed and `rg -i "sk-or-" internal/verify/testdata/ocr`
finds nothing. If the tools read outside the repository, or an answer contradicts the
contract, block the task and say which.

Verify: `rg -c "" internal/verify/testdata/ocr/README.md`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: The parser and the safety of the checkout need real output (checklist rule 21).
- **Dependencies**:
- **Files**:
  - `internal/verify/testdata/ocr/README.md`
  - `internal/verify/testdata/ocr/findings.json`
  - `internal/verify/testdata/ocr/clean.json`
  - `internal/verify/testdata/ocr/skipped.json`
  - `internal/verify/testdata/ocr/no-key.json`
  - `internal/verify/testdata/ocr/unreachable.json`
  - `internal/verify/testdata/ocr/outside-read.json`
  - `internal/verify/testdata/ocr/repo-rules.json`
  - `internal/verify/testdata/ocr/exit-codes.txt`
  - `internal/verify/testdata/ocr/version.txt`

### F30.1.T2 — Read the report

The pure function of the report table: stdout and exit code in, findings and the reason
it is not a review out. Add `Level` and `Category` (both `omitempty`) to
`contract.VerifyFinding` and to the evidence's finding, and `ReviewFallback`
(`omitempty`) to `contract.VerifyResult` and the evidence's review.

Done when: these tests pass and were seen failing first —
in `internal/verify/ocrreport_test.go`: each row, over the captured files and edited
copies; no severity; an unknown one; exit 1 with a critical comment; control characters;
the caps; 60 findings keep the blocking ones;
in `internal/evidence/evidence_test.go`: the three fields are kept, and absent when empty.

Verify: `go test ./internal/verify ./internal/evidence ./internal/contract`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: One function with its table written.
- **Dependencies**: F30.1.T1, F30.2.T6
- **Files**:
  - `internal/verify/ocrreport.go`
  - `internal/verify/ocrreport_test.go`
  - `internal/contract/contract.go`
  - `internal/evidence/evidence.go`
  - `internal/evidence/evidence_test.go`

### F30.1.T3 — OCR reviews a task, only with approval

As in *The OCR review*, with the keys of *Config* and the approval of *The personal
file* (`internal/approvals`). `VerifyRequest` gains `WriterModel` (the route's
`cli_model`), `Verifier` gains the protected paths and a function that answers whether
this provider and model are approved for the project, and `check` takes the OCR path
when `Cfg.Reviewer` is `ocr`. `review_fallback` goes into the verify event
(`state/eventfields.go` and its testdata). The evidence holds `reviewer: ocr` and
`review_model` the configured id. Add the keys to `docs/CONFIG.md`.

Done when: these tests pass and were seen failing first —
in `internal/verify/ocr_test.go`, with a fake `ocr` script: **not approved runs no
`ocr`** and says how to approve; an approval for another model does not count; the
arguments, `--effort low` among them; the environment holds no variable outside the list
and `OCR_HOME` is `~/.orch/ocr`, mode 0700; an untracked `.env` is not in the copy; a
tracked `.env.production` can be read on neither side, nor can a removed private key;
`.opencodereview/`, `.gitattributes`, `.gitignore` and protected files are not there;
the person's repository gets no new object; the copy and the run's own session are gone
after success, failure and timeout, and another session stays; the whole process group is
killed; a timeout asks nobody else; each gap falls back to another fake provider and keeps
`review_fallback`, and with none the work is unreviewed, not failed; a test-only change is
reviewed by the other; each coverage reason asks the second reviewer or lists the file;
same model, with a claude alias; a secret on a removed line, one in a file marked binary,
one in the task's description, and a change to a protected or `.env` file run no
reviewer; its stderr is in no log and no result; `reviewer: claude` never runs `ocr`; an
OCR review records `reviewer: ocr` and the configured model in the result and the
evidence;
in `internal/config/config_test.go`: the error with no `review_model`.

Verify: `go test ./internal/verify ./internal/config ./internal/engine ./internal/state ./internal/evidence ./internal/guard ./internal/sandbox && cd desktop && go test ./...`

- **Model**: claude/sonnet
- **Estimate**: 8h
- **Reason**: A new external command inside the gate, with its consent, a filtered copy of the repository and its failure paths.
- **Dependencies**: F30.1.T2, F30.3.T3
- **Files**:
  - `internal/verify/ocr.go`
  - `internal/verify/ocrcopy.go`
  - `internal/verify/ocr_test.go`
  - `internal/ocrtool/home.go`
  - `internal/verify/verify.go`
  - `internal/guard/guard.go`
  - `internal/guard/guard_test.go`
  - `desktop/drafts.go`
  - `internal/sandbox/sandbox.go`
  - `internal/sandbox/sandbox_test.go`
  - `internal/prompt/prompt.go`
  - `internal/contract/contract.go`
  - `internal/evidence/evidence.go`
  - `internal/evidence/evidence_test.go`
  - `internal/config/config.go`
  - `internal/config/load.go`
  - `internal/config/config_test.go`
  - `internal/engine/verifygate.go`
  - `internal/engine/cipoll.go`
  - `internal/engine/fromproject.go`
  - `internal/state/eventfields.go`
  - `internal/state/testdata/event-fields.json`
  - `docs/CONFIG.md`

### F30.1.T4 — `orch run` and `orch doctor` say where the code goes

When the reviewer is `ocr`, `orch run` prints the sentence of *The personal file*, or how
to approve. `orch doctor` says the same and warns when `ocr` is missing or old. It makes
no paid call: to know whether a key is set it runs `ocr review --from HEAD --to HEAD` with
the run's `OCR_HOME` (nothing is sent, and its session is removed), and says "a key is
set", never that the key works. It shows the command that sets one,
`OCR_HOME="$HOME/.orch/ocr" ocr config provider`.

Done when: these tests pass and were seen failing first —
in `internal/doctor/reviewer_test.go`: missing, old, not approved, ready, and another
reviewer unchanged;
in `internal/cli/ocr_notice_test.go`: each line from a run, none for another reviewer.

Verify: `go test ./internal/doctor ./internal/cli`

- **Model**: claude/sonnet
- **Estimate**: 1h
- **Reason**: Two places that only inform.
- **Dependencies**: F30.1.T3
- **Files**:
  - `internal/doctor/reviewer.go`
  - `internal/doctor/reviewer_test.go`
  - `internal/cli/run.go`
  - `internal/cli/ocr_notice_test.go`

### F30.1.T5 — IDE: Open Code Review, as something optional

In *Personal settings* (Settings, "Review and hooks"), one group for OCR, always there and
closed to "Set up" / "Not now"; open in a project whose config says `reviewer: ocr`. No
badge and no notice anywhere else. It says first that OCR is optional. Set up asks the
window for the state (`Personal.OCRTool`: `ocrtool.CheckOCR`, which runs only
`ocr version` with `OCR_NO_UPDATE=1`, a clean environment and a short limit; 1.15.1 is the
minimum): not installed, too old, installed, or could not be
checked. Only a program whose first line begins with `open-code-review` is OCR: another
`ocr` on the PATH is named with its path, and gets none of these commands. Install (`brew install open-code-review`, shown), the key
(`ocr config provider`) and the connection test (`ocr llm test`, which says it may cost),
both with `OCR_HOME` set to `ocrtool.Home()` so they reach orch's own OCR settings (the key
command makes the folder, mode 0700; the screen shows the command that runs, and a server
gets the `$HOME` form),
each run on a click in a new terminal tab; with no Homebrew, the download page. orch never
asks for, reads or shows the key. Approve is F30.4.T12's and shows only when the config
says `ocr`. A project on a server gets the commands to run there.

| Key | en | es | pt |
|---|---|---|---|
| `personal.ocr_optional` | Optional. Without Open Code Review orch works the same and another AI reviews each task. | Opcional. Sin Open Code Review orch funciona igual y otra IA revisa cada tarea. | Opcional. Sem o Open Code Review o orch funciona igual e outra IA revisa cada tarefa. |
| `personal.ocr_is_reviewer` | The reviewer of this project. | Es el revisor de este proyecto. | É o revisor deste projeto. |
| `personal.ocr_not_reviewer` | Not the reviewer of this project. | No es el revisor de este proyecto. | Não é o revisor deste projeto. |
| `personal.ocr_setup` | Set up | Configurar | Configurar |
| `personal.ocr_later` | Not now | Ahora no | Agora não |
| `personal.ocr_checking` | Checking… | Comprobando… | Verificando… |
| `personal.ocr_missing` | Not installed. | No instalado. | Não instalado. |
| `personal.ocr_old` | Version {version} is too old ({minimum} or newer). | La versión {version} es demasiado vieja ({minimum} o más nueva). | A versão {version} é antiga demais ({minimum} ou mais nova). |
| `personal.ocr_update` | Update it with: {command} | Actualizala con: {command} | Atualize com: {command} |
| `personal.ocr_installed` | Installed ({version}). | Instalado ({version}). | Instalado ({version}). |
| `personal.ocr_unchecked` | Could not check it: {error} | No se pudo comprobar: {error} | Não foi possível verificar: {error} |
| `personal.ocr_other_program` | another program called ocr is on the PATH ({path}) | en el PATH hay otro programa llamado ocr ({path}) | há outro programa chamado ocr no PATH ({path}) |
| `personal.ocr_recheck` | Check again | Volver a comprobar | Verificar de novo |
| `personal.ocr_install` | Install | Instalar | Instalar |
| `personal.ocr_download` | Download page | Página de descarga | Página de download |
| `personal.ocr_key` | Set up the key | Configurar la clave | Configurar a chave |
| `personal.ocr_key_note` | You type the key in the terminal; orch never sees it. Save it in OCR's own settings: a key exported in .zshrc does not reach the runs started from the IDE. Any model of that list will do: orch names its own on each review. A key you already set in OCR for other uses is separate from this one. | La clave la escribís en la terminal; orch nunca la ve. Guardala en la configuración de OCR: una clave exportada en .zshrc no llega a las corridas iniciadas desde el IDE. Sirve cualquier modelo de esa lista: orch indica el suyo en cada revisión. Una clave que ya tengas en OCR para otros usos es aparte de esta. | Você digita a chave no terminal; o orch nunca a vê. Salve-a na configuração do OCR: uma chave exportada no .zshrc não chega às execuções iniciadas pelo IDE. Qualquer modelo dessa lista serve: o orch indica o dele em cada revisão. Uma chave que você já tenha no OCR para outros usos é separada desta. |
| `personal.ocr_key_note_server` | You type the key in that terminal; orch never sees it. Any model of that list will do: orch names its own on each review. A key you already set in OCR for other uses is separate from this one. | La clave la escribís en esa terminal; orch nunca la ve. Sirve cualquier modelo de esa lista: orch indica el suyo en cada revisión. Una clave que ya tengas en OCR para otros usos es aparte de esta. | Você digita a chave nesse terminal; o orch nunca a vê. Qualquer modelo dessa lista serve: o orch indica o dele em cada revisão. Uma chave que você já tenha no OCR para outros usos é separada desta. |
| `personal.ocr_test` | Test the connection | Probar la conexión | Testar a conexão |
| `personal.ocr_test_note` | The test sends one short message to the provider and may cost a fraction of a cent. It is how you know the key works. | La prueba envía un mensaje corto al proveedor y puede costar una fracción de centavo. Así sabés que la clave funciona. | O teste envia uma mensagem curta ao provedor e pode custar uma fração de centavo. É como saber que a chave funciona. |
| `personal.ocr_server` | Run there: | Ejecutá allí: | Execute lá: |

Done when: these tests pass and were seen failing first —
in `internal/ocrtool/ocrtool_test.go`, with a fake `ocr`: the version as 1.15.1 prints it,
older, not installed, another program, an error, no version, a clean environment, a hang;
in `desktop/personal_test.go`, with a fake `ocr` and `brew`: the state; reading the
settings runs neither;
in `desktop/frontend/src/ocr.test.ts`: each state above, and nothing run without a click.

Verify: `go test ./internal/ocrtool && cd desktop && go test ./... && cd frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test && pnpm build && node scripts/chunk-budget.mjs`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: An optional tool installed and configured only by the person's own clicks.
- **Dependencies**: F30.4.T12
- **Files**:
  - `internal/ocrtool/ocrtool.go`
  - `internal/ocrtool/ocrtool_test.go`
  - `internal/ocrtool/home.go`
  - `internal/ocrtool/home_test.go`
  - `desktop/personal.go`
  - `desktop/personal_test.go`
  - `desktop/frontend/src/ocr.test.ts`
  - `desktop/frontend/src/shell/SettingsOCR.tsx`
  - `desktop/frontend/src/shell/Press.tsx`
  - `desktop/frontend/src/shell/SettingsPersonal.tsx`
  - `desktop/frontend/src/i18n/parts/personal.ts`
  - `desktop/frontend/src/App.tsx`

### F30.1.T6 — IDE: use Open Code Review in a project

In the group of F30.1.T5, for a folder with an orch project on this Mac, "Use it in this project" saves `verify.reviewer: ocr` and `verify.review_model`
through `PATCH /api/config` (`config.Set`), with the model typed by the person, none
preselected, after saying what it sends and that it costs; "Stop using it" unsets both, so
the project is reviewed as before. Saving approves nothing: Approve follows.

| Key | en | es | pt |
|---|---|---|---|
| `personal.ocr_use` | Use it in this project | Usar en este proyecto | Usar neste projeto |
| `personal.ocr_model` | OpenRouter model | Modelo de OpenRouter | Modelo do OpenRouter |
| `personal.ocr_use_warning` | It will send this project's code to OpenRouter, and it costs money there. | Va a enviar el código de este proyecto a OpenRouter, y allí cuesta dinero. | Vai enviar o código deste projeto para o OpenRouter, e lá isso custa dinheiro. |
| `personal.ocr_save` | Save | Guardar | Salvar |
| `personal.ocr_stop` | Stop using it | Dejar de usarlo | Parar de usar |
| `personal.ocr_save_failed` | Not saved: {error} | No se guardó: {error} | Não foi salvo: {error} |

Done when: these tests pass and were seen failing first —
in `desktop/frontend/src/ocrUse.test.ts`: `no model is preselected and Save is off without
one`, `saving sets reviewer and model and approves nothing`, `the warning is shown before
saving`, `stopping unsets both`, `a server project has no button`, `a refused save says
why`.

Verify: `cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test && pnpm build && node scripts/chunk-budget.mjs`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Two keys of the project's config, saved after a warning.
- **Dependencies**: F30.1.T4, F30.1.T5
- **Files**:
  - `desktop/frontend/src/ocrUse.test.ts`
  - `desktop/frontend/src/shell/SettingsOCR.tsx`
  - `desktop/frontend/src/i18n/parts/personal.ts`

## F30.2 — Package: E2E at the right moment

### F30.2.T1 — Which task closes a package, and the new commands

`graph.Closes` and the `validate` warnings and error of *E2E by moment*. Add
`verify.e2e_smoke` and `verify.ocr_provider` (default `openrouter`; field, known key, its
row in `docs/CONFIG.md`), and name it in the
IDE's trust list (`workspace/local/runcommands.go`, beside `verify.e2e`) and in
`doctor/commands.go`, so a cloned project's smoke commands are confirmed like the others.
Nothing runs it yet.

Done when: these tests pass and were seen failing first —
in `internal/graph/closes_test.go`: a chain, a fan-in, two loose ends, a package of one
task, the phase closer, IDs of another form;
in `internal/cli/validate_closes_test.go`: each warning; the error for a `pi` and a
small closer; advice and no error for an `opus` one; neither for sonnet and codex;
nothing without `e2e_smoke`;
in `internal/workspace/local/runcommands_test.go`: the smoke commands are listed, and
change the list;
in `internal/doctor/commands_test.go`: a missing smoke program is named.

Verify: `go test ./internal/graph ./internal/cli ./internal/config ./internal/workspace/... ./internal/doctor`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A walk over dependencies, its checks and two lists.
- **Dependencies**:
- **Files**:
  - `internal/graph/advice.go`
  - `internal/graph/closes.go`
  - `internal/graph/closes_test.go`
  - `internal/cli/validate.go`
  - `internal/cli/validate_closes_test.go`
  - `internal/config/config.go`
  - `internal/config/load.go`
  - `internal/workspace/local/runcommands.go`
  - `internal/workspace/local/runcommands_test.go`
  - `internal/doctor/commands.go`
  - `internal/doctor/commands_test.go`
  - `docs/CONFIG.md`
  - `docs/CLI.md`

### F30.2.T2 — Run the suite of the moment

The engine fills `VerifyRequest.ClosesPackage` and `ClosesPhase` in `verifyOutcome` and
`startReverify`; the verify picks the commands, and `orch run` prints the line for a
phase that lacks a closing task. Record `suite`, and add it to the closed
set of event fields (`state/eventfields.go` and its testdata).

Done when: these tests pass and were seen failing first —
in `internal/verify/e2emoment_test.go`: without `e2e_smoke` every task runs `e2e`; with
it, an ordinary task runs none and starts no app; package, phase, and an empty `e2e`; a phase lacking a closer, and an ID of another
form, run `e2e` on every task;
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
  - `internal/cli/run.go`

### F30.2.T3 — A repair does not touch the failing test

As in *A failing E2E test*, only with `e2e_smoke` set, **except Accept** (F30.2.T6). The
result gains `E2EFailed`, `E2ERan` and `NeedsPerson`; the engine blocks on `NeedsPerson`
without a send-back. `collectReverify` (`engine/cipoll.go:806`) records the
`verify_failed` with the same fields and blocks on `NeedsPerson` without asking the agent
again. Add the key `e2e_tests`, matched with `guard.MatchPath`.

Done when: these tests pass and were seen failing first —
in `internal/verify/e2eguard_test.go`, on a real temporary repository: a base test
edited, deleted, renamed, `.skip` added: each blocks; `playwright.config` changed, **and a
new `playwright.config.ts` beside the base's `.js`**, also in a subfolder: block; a test
the task added and then edited does not; a product file and a merge of the base do not, nor does a base that moved;
an edit redone on a branch started again from the base blocks; no `e2e_smoke` does not;
in `internal/engine/verifygate_test.go`: blocks with no retry; the mark survives a lint
failure, a new run, a block followed by a send-back that leaves the edit, **and a pass
whose E2E command exited 127**; a pass where every E2E command ran ends it;
in `internal/engine/cipoll_test.go`: a failure found again records the event.

Verify: `go test ./internal/verify ./internal/engine ./internal/state ./internal/config`

- **Model**: claude/sonnet
- **Estimate**: 4h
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
  - `internal/engine/cipoll.go`
  - `internal/engine/cipoll_test.go`
  - `internal/state/eventfields.go`
  - `internal/state/testdata/event-fields.json`
  - `docs/CONFIG.md`

### F30.2.T6 — An accepted test change is verified, not redone

The **Accept** paragraph of *A failing E2E test*, on top of the fix of fact 11:
`Steer.Accept`, the `e2e_approved` event, `Worktree.Reopen`, and a dispatch that verifies
the kept commit with no agent, as `resumeVerify` does (`engine/resume.go`). The new event goes into the closed set, the feeds and their
words: en `E2E test change approved`, es `Cambio de test E2E aprobado`, pt
`Mudança de teste E2E aprovada`.

Done when: these tests pass and were seen failing first —
in `internal/project/e2eapprove_test.go`, on a `needs_person` task: with a PR nothing is
merged; with no PR on a forge it does not refuse; with `vcs.provider: local` nothing is
merged; the blobs recorded and the task queued;
in `internal/worktree/lifecycle_test.go`: with no remote, `Reopen` checks out the local
branch with its unpushed commits and makes no salvage branch;
in `internal/engine/approved_test.go`, on a real temporary repository: no agent is
spawned; the published commit holds the approved contents; no salvage branch is made; an
open PR gets the push and no second PR; a later different content of the same file, and
another file, block; a branch that moved blocks; after a failed check, and after a send-back, the next run
starts an agent, the approval is not used again and the same edit left in place blocks.

Verify: `go test ./internal/project ./internal/worktree ./internal/engine ./internal/verify ./internal/state && cd desktop/frontend && pnpm install --frozen-lockfile && pnpm test`

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: One approval and one dispatch with no agent.
- **Dependencies**: F30.2.T3, F30.4.T6
- **Files**:
  - `internal/project/e2eapprove.go`
  - `internal/project/e2eapprove_test.go`
  - `internal/project/review.go`
  - `internal/engine/approved.go`
  - `internal/engine/approved_test.go`
  - `internal/engine/scheduler.go`
  - `internal/engine/worktreeadapter.go`
  - `internal/worktree/lifecycle.go`
  - `internal/worktree/lifecycle_test.go`
  - `internal/verify/e2eguard.go`
  - `internal/contract/contract.go`
  - `internal/engine/verifygate.go`
  - `internal/state/types.go`
  - `internal/state/eventfields.go`
  - `internal/state/testdata/event-fields.json`
  - `internal/engine/record.go`
  - `internal/dashboard/events.go`
  - `desktop/frontend/src/runFeed.ts`
  - `desktop/frontend/src/i18n/parts/runfeed.ts`

### F30.2.T4 — The skills write closing tasks and smoke tests

`orch-spec`, in the projects *What a new plan gets* names: every package ends in a closing
task that depends on the others, on a
Claude Sonnet or Codex route; it has something of its own to write (an integration or smoke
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

### F30.2.T5 — The closing task gets the package's diff

As in *The package's diff*, only with `e2e_smoke` set. `.orch-package.diff` is written
before each dispatch of a closing task and handled like the feedback file: removed before
orch commits, never part of the branch. The prompt block names it and asks for the
`Verdict:` line.

Done when: these tests pass and were seen failing first —
in `internal/engine/packagediff_test.go`, on a real temporary repository: two merged
tasks in order; one not found, named; the cut at 2 MB; nothing for another task, or
without the key; the file is not in the commit;
in `internal/prompt/prompt_test.go`: the block, and every existing golden unchanged.

Verify: `go test ./internal/engine ./internal/prompt`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: The closer cannot review what it has to reconstruct.
- **Dependencies**: F30.2.T6
- **Files**:
  - `internal/engine/packagediff.go`
  - `internal/engine/packagediff_test.go`
  - `internal/engine/verifygate.go`
  - `internal/engine/scheduler.go`
  - `internal/engine/compose.go`
  - `internal/prompt/prompt.go`
  - `internal/prompt/prompt_test.go`

## F30.3 — Package: personal hooks and approvals

### F30.3.T1 — The personal file and `orch approve`

New package `internal/approvals`: read and write of *The personal file*, and the hash of
a hook. `internal/hooks` starts here with `Load(path)` and every file rule of *Hooks*.
`orch approve ocr` (reads the project's `verify.ocr_provider` and
`verify.review_model`, shows the sentence) and `orch approve hooks` (shows each hook's
events, argv and whether it is new or changed). Put the limit of *The personal file* and
of the hash in `docs/CONFIG.md`. Add `.orch/approvals.json` and
`.orch/hooks.yaml` to the sandbox's `privateHome` (`sandbox/sandbox.go:145`). Add both
commands to `docs/CLI.md`.

Done when: these tests pass and were seen failing first —
in `internal/approvals/approvals_test.go`: mode 0600; another root, origin, provider or model is
not approved; no origin is a value; a password in the origin is not stored; the hash changes with argv and with the script's content; a broken file
approves nothing;
in `internal/cli/approve_test.go`: no terminal, `ORCH_TASK_ID` set, and any answer but
`yes` write nothing;
in `internal/sandbox/sandbox_test.go`: `sandbox_allow` cannot open either file;
in `internal/mcp/server_test.go`: the tool list gains nothing.

in `internal/hooks/config_test.go`: no file; each ignore and skip rule; the timeout's
default and cap.

Verify: `go test ./internal/hooks ./internal/approvals ./internal/cli ./internal/sandbox ./internal/mcp`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One small store and one command that asks.
- **Dependencies**: F30.2.T1
- **Files**:
  - `internal/hooks/config_test.go`
  - `internal/hooks/config.go`
  - `internal/approvals/approvals.go`
  - `internal/approvals/approvals_test.go`
  - `internal/cli/approve.go`
  - `internal/cli/approve_test.go`
  - `internal/cli/root.go`
  - `internal/sandbox/sandbox.go`
  - `internal/sandbox/sandbox_test.go`
  - `internal/mcp/server_test.go`
  - `docs/CLI.md`
  - `docs/CONFIG.md`

### F30.3.T2 — Read and run hooks

In `internal/hooks`,
`Runner.Fire(event, payload)` / `Runner.Wait()`: only approved hooks, argv, no shell,
stdin JSON, `ORCH_HOOK_EVENT`, own process group, timeout, 4 at once, output discarded,
the last result saved (checklist rule 18).

Done when: these tests pass and were seen failing first —
in `internal/hooks/run_test.go`, with small scripts: the JSON and the variable; `Fire`
returns while the script blocks on a file the test controls; a hang is killed with its
child; exit 1 and a missing program only log; the fifth is dropped; a hook never
approved, and one whose script changed after approval, do not run; `$(x)` in a task id,
route, project or server is left out.

Verify: `go test -race ./internal/hooks`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One strict reader and one supervised command.
- **Dependencies**: F30.3.T1
- **Files**:
  - `internal/hooks/run.go`
  - `internal/hooks/run_test.go`

### F30.3.T3 — Events reach the hooks

`hooks.Notifier` wraps the engine's `Notifier`, calls it first and fires. The engine
gets the wrapper only when the file has hooks. `orch run` loads the file before any
dispatch, prints the count and the warnings, fires `run_ended` and waits. A task blocked
on its agent's question fires `needs_attention` with `reason: question`, whatever the
agent's exit; the wrapper reads the task's newest note to know it. Document hooks in
`docs/CONFIG.md`, with the warning about agents.

Done when: these tests pass and were seen failing first —
in `internal/hooks/notifier_test.go`: each row of the table; the wrapped notifier is
still called;
in `internal/engine/reaper_test.go`: a question notifies on a clean and on a failed exit;
in `internal/cli/hooks_test.go`: `run_ended` for a finished and a failed run; no file,
no wrapper; a `hooks` key in the project's config runs nothing.

Verify: `go test ./internal/hooks ./internal/cli ./internal/engine`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One wrapper and two call sites.
- **Dependencies**: F30.3.T2, F30.2.T5
- **Files**:
  - `internal/hooks/notifier.go`
  - `internal/hooks/notifier_test.go`
  - `internal/engine/fromproject.go`
  - `internal/engine/reaper.go`
  - `internal/engine/reaper_test.go`
  - `internal/cli/run.go`
  - `internal/cli/hooks_test.go`
  - `docs/CONFIG.md`

## F30.4 — Package: the IDE shows it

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

In the desktop's task source, when a task has neither a worktree nor a branch
`orch/<id>`: find the newest commit on the project's base branch whose message has the
line ``Task: `<id>` `` (orch writes it in every merged commit; match it as fixed text).
Answer kind `branch`, `mergeBase` the commit's parent, `head` the commit.

Done when: these tests pass and were seen failing first —
in `internal/workspace/local/taskdiff_test.go`: a merged task's list and one file's two
sides; `T1` does not find `T10`; a live worktree still wins; no such commit says no
source, as today.

Verify: `go test ./internal/workspace/...`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: One fallback in one source.
- **Dependencies**:
- **Files**:
  - `internal/workspace/local/taskdiff.go`
  - `internal/workspace/local/taskdiff_test.go`

### F30.4.T3 — Web: nothing false or blocked on the dashboard

Only two things. On the Tests page and in the task's evidence a run says whether it was the smoke flows or the full
suite (`suite` of the tests route, `smoke|full`, absent for old runs: show nothing), so
"3 passed" is not read as the whole suite. (the evidence manifest's
`e2e.suite` or `suite`, the same values). In the Changes tab, Accept is enabled for a
task blocked with `needs_person` (a field of its `verify_failed` event, a list of files),
also with no PR; the files are in the block reason already. Accept
there does not merge: it sends the work to be checked again.

| Key | en | es | pt |
|---|---|---|---|
| `tests.suite_smoke` | Smoke flows | Flujos smoke | Fluxos smoke |
| `tests.suite_full` | Full suite | Suite completa | Suíte completa |

Done when: these tests pass and were seen failing first —
in `internal/dashboard/testsroutes_test.go`: `suite`, and absent for an old event;
in `web/src/lib/tests.test.ts`: the label for each value and none;
in `web/src/lib/evidence.test.ts`: the evidence's label, and none for an old manifest.

Verify: `make web && go test ./internal/dashboard && cd web && pnpm test && pnpm lint && pnpm exec tsc -b`

- **Model**: claude/sonnet
- **Estimate**: 1h
- **Reason**: One label and one button.
- **Dependencies**: F30.2.T6
- **Files**:
  - `web/src/lib/evidence.test.ts`
  - `web/src/lib/evidence.ts`
  - `web/src/components/TaskEvidence.tsx`
  - `web/src/pages/TestsPage.tsx`
  - `web/src/lib/tests.ts`
  - `web/src/lib/tests.test.ts`
  - `web/src/components/TaskChanges.tsx`
  - `web/src/i18n/en.ts`
  - `web/src/i18n/es.ts`
  - `web/src/i18n/pt.ts`
  - `internal/dashboard/testsroutes.go`
  - `internal/dashboard/testsroutes_test.go`

### F30.4.T5 — IDE: findings, why OCR did not run, and the E2E suite

The verify events and the evidence now may carry, on each finding, `level`
(`critical|high|medium|low`) and `category`; on the result, `review_fallback` (why OCR
did not run, when another reviewed), `suite` (`smoke|full`) and, on a failed verify,
`needs_person` (files). All are absent in old events: show nothing for them. The task's
panels show level and category beside each finding, the fallback reason as orch wrote
it, "needs you" with the files, and the Tests view labels each run. Finding text is
plain text. `review_unavailable` and the read errors show as today.

| Key | en | es | pt |
|---|---|---|---|
| `delivery.level_critical` | Critical | Crítico | Crítico |
| `delivery.level_high` | High | Alto | Alto |
| `delivery.level_medium` | Medium | Medio | Médio |
| `delivery.level_low` | Low | Bajo | Baixo |
| `delivery.fallback` | Another reviewer was used: {reason} | Se usó otro revisor: {reason} | Outro revisor foi usado: {reason} |
| `tests.suite_smoke` | Smoke flows | Flujos smoke | Fluxos smoke |
| `tests.suite_full` | Full suite | Suite completa | Suíte completa |
| `tasks.needs_person` | A test that had failed was changed or did not run. Check: {files} | Una prueba que había fallado se cambió o no se ejecutó. Revisá: {files} | Um teste que havia falhado foi alterado ou não foi executado. Verifique: {files} |
| `shell.changes.accept_checks_confirm` | You confirm the test change is right: {files}. orch checks the work again on its next run; this step merges nothing. | Confirmás que el cambio en los tests está bien: {files}. orch vuelve a verificar el trabajo en su próxima corrida; este paso no fusiona nada. | Você confirma que a mudança nos testes está certa: {files}. O orch verifica o trabalho de novo na próxima execução; este passo não faz merge de nada. |
| `shell.changes.accept_checks_done` | Test change approved. orch will check the work again; nothing was merged. | Cambio de test aprobado. orch volverá a verificar el trabajo; no se fusionó nada. | Mudança de teste aprovada. O orch vai verificar o trabalho de novo; nenhum merge foi feito. |

**Accept's words.** On a task blocked with `needs_person` the IDE and the dashboard use
the two `shell.changes.accept_checks_*` texts above (the web under its own key names,
with the same words): the confirmation names the files, and the message after it is
this one, not the server's. Every other task keeps today's text. F30.2.T6 must behave as
they say: Accept approves the test change, merges nothing, and the work is checked again
on the next run.

Done when: these tests pass and were seen failing first —
in `desktop/frontend/src/delivery.test.ts` and `testRuns.test.ts`: with and without each
field; a finding's text with markup is shown as text.

Verify: `cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test && pnpm build && node scripts/chunk-budget.mjs`

- **Model**: claude/sonnet
- **Estimate**: 3h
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

### F30.4.T8 — IDE: comment on lines of a diff

In the Changes panel (`shell/TaskChanges.tsx`), not in the Monaco diff tab. A button on
each diff line opens a box; drafts are listed under the diff, kept per task, and sent
together as `POST …/api/task/{id}/comments` with
`{"comments":[{"path","line","side":"new"|"old","code","text"}]}`: the new line number
for an added or context row, the old one for a removed row; at most 30 comments, `text`
up to 1,000 characters, `code` (the line) up to 200. Drafts stay when the send fails and
go when it succeeds. Sending is off while the task runs (409). A server with an older
orch answers 404.

| Key | en | es | pt |
|---|---|---|---|
| `tasks.comment_add` | Comment on this line | Comentar esta línea | Comentar esta linha |
| `tasks.comment_placeholder` | What should change? | ¿Qué hay que cambiar? | O que precisa mudar? |
| `tasks.comment_remove` | Remove comment | Quitar comentario | Remover comentário |
| `tasks.comment_save` | Save comment | Guardar comentario | Salvar comentário |
| `tasks.comment_stale` | This line changed or left the diff. The comment is kept. | Esta línea cambió o ya no está en el diff. El comentario se conserva. | Esta linha mudou ou saiu do diff. O comentário foi mantido. |
| `tasks.comment_limit` | {max} comments are the most one send takes. | {max} comentarios es lo máximo por envío. | {max} comentários é o máximo por envio. |
| `tasks.comments_title` | Comments on lines | Comentarios en líneas | Comentários em linhas |
| `tasks.comments_limits` | {count} of {max} comments, up to {chars} characters each | {count} de {max} comentarios, de hasta {chars} caracteres cada uno | {count} de {max} comentários, com até {chars} caracteres cada |
| `tasks.comments_send` | Send {count} comments | Enviar {count} comentarios | Enviar {count} comentários |
| `tasks.comments_empty` | No comments yet | Sin comentarios todavía | Nenhum comentário ainda |
| `tasks.comments_sent` | Comments sent. | Comentarios enviados. | Comentários enviados. |
| `tasks.comments_failed` | The comments were not sent: {error} | No se enviaron los comentarios: {error} | Os comentários não foram enviados: {error} |
| `tasks.comments_running` | Sending is off while the task runs. | No se puede enviar mientras la tarea corre. | Não é possível enviar enquanto a tarefa roda. |
| `tasks.comments_goes_on` | The next attempt goes on over the task's branch and its open PR. If the branch is gone or the PR is closed, it starts from the base. | El próximo intento sigue sobre la rama de la tarea y su PR abierto. Si la rama ya no está o el PR está cerrado, arranca desde la base. | A próxima tentativa continua sobre o branch da tarefa e o PR aberto. Se o branch não existe mais ou o PR foi fechado, ela começa da base. |
| `tasks.comments_done` | Sending reopens the task. If its work is not merged, the next attempt goes on over its branch and open PR; if it is, or the branch is gone or the PR closed, it starts from the base. After a merge, run the package's closing task again. | Enviar reabre la tarea. Si su trabajo no está unido, el próximo intento sigue sobre su rama y su PR abierto; si lo está, o la rama ya no está o el PR está cerrado, arranca desde la base. Si estaba unido, después volvé a correr el cierre del paquete. | Enviar reabre a tarefa. Se o trabalho não foi unido, a próxima tentativa continua sobre o branch e o PR aberto; se foi, ou se o branch não existe mais ou o PR foi fechado, ela começa da base. Se foi unido, rode depois o fechamento do pacote de novo. |
| `tasks.comments_reopens` | This task is merged. Sending reopens it and the next attempt starts from the base; run the package's closing task again afterwards. | La tarea ya está unida. Enviar la reabre y el próximo intento arranca desde la base; después volvé a correr el cierre del paquete. | A tarefa já foi unida. Enviar a reabre e a próxima tentativa começa da base; depois rode de novo o fechamento do pacote. |
| `tasks.comments_old_server` | This server's orch is too old for comments | El orch de este servidor es viejo para comentarios | O orch deste servidor é antigo para comentários |

Comments on work that is not merged go on over the task's branch and its open PR; on a
merged task, or when the branch is gone or the PR closed, the next attempt starts from the
base. Before sending, the panel says which it can be; after, it shows the server's message,
warnings included. `comments_reopens` is for a task known to be merged, `comments_done` for
a done one that may not be, `comments_goes_on` for the rest. `comments_send` is
`Send 1 comment` for one. A draft whose line changed or left the diff is kept and marked.

Done when: these tests pass and were seen failing first —
in `desktop/frontend/src/taskComments.test.ts`: the body sent, the line and side of each
row, the limits, drafts after a failure, the 404, another task shows its own drafts.

Verify: `cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test && pnpm build && node scripts/chunk-budget.mjs`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Draft comments over rows that carry line numbers.
- **Dependencies**: F30.4.T5, F30.4.T6, F30.4.T2
- **Files**:
  - `desktop/frontend/src/taskComments.ts`
  - `desktop/frontend/src/taskComments.test.ts`
  - `desktop/frontend/src/taskDiff.ts`
  - `desktop/frontend/src/shell/TaskChanges.tsx`
  - `desktop/frontend/src/shell/DiffComments.tsx`
  - `desktop/frontend/src/shell/TaskComments.test.tsx`
  - `desktop/frontend/src/i18n/parts/tasks.ts`

### F30.4.T9 — What each package delivered

`project.Packages` over the tasks, their events and evidence, the spend by task and the
spec's titles (`SpecOutline`); the route of *Packages*. `review_fallback` is read from the verify event's fields and is
absent until OCR is in use. IDs of another form are not
listed.

Done when: these tests pass and were seen failing first —
in `internal/project/packages_test.go`: grouping, counts and `review_fallback` from the newest verify, cost
over all attempts, the closer and its `Verdict:` line, an operator's `Verdict:` ignored, no closer;
in `internal/dashboard/packageroutes_test.go`: the payload, an empty project `[]`,
stakeholder 403.

Verify: `make web && go test ./internal/project ./internal/dashboard`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A read over data that exists.
- **Dependencies**: F30.2.T3
- **Files**:
  - `internal/project/packages.go`
  - `internal/project/packages_test.go`
  - `internal/dashboard/packageroutes.go`
  - `internal/dashboard/packageroutes_test.go`
  - `internal/dashboard/routes.go`
  - `internal/dashboard/access.go`

### F30.4.T11 — IDE: delivery by package

On the Quality page, beside CI and Review, loaded lazily so the main chunk stays in budget.
It reads `GET …/api/packages`:
`[{id, phase, title, tasks:[{id, title, status, findings:{blocking, minor},
review_unavailable, review_fallback, e2e:{result, suite, counts:{passed, failed, flaky,
skipped}}, cost_usd, cost_estimated, cost_partial}], closer_task, verdict}]`, as in
*Packages*: absent fields show nothing. Each
package shows its tasks, findings, E2E, cost and verdict. A task opens its diff; "Full
diff" reads `GET …/api/task/{id}/diff` for each task and shows them in one list under the
task's title, saying which have none. A 404 on `/api/packages` is an older orch.

| Key | en | es | pt |
|---|---|---|---|
| `packages.tab` | Delivery | Entrega | Entrega |
| `packages.empty` | No packages yet | Todavía no hay paquetes | Ainda não há pacotes |
| `packages.error` | Could not read the packages: {error} | No se pudieron leer los paquetes: {error} | Não foi possível ler os pacotes: {error} |
| `packages.retry` | Retry | Reintentar | Tentar de novo |
| `packages.old_server` | This server's orch is too old for this view | El orch de este servidor es viejo para esta vista | O orch deste servidor é antigo para esta tela |
| `packages.verdict` | Verdict | Veredicto | Veredito |
| `packages.no_verdict` | No verdict yet | Sin veredicto todavía | Sem veredito ainda |
| `packages.findings` | {blocking} blocking, {minor} minor | {blocking} bloqueantes, {minor} menores | {blocking} bloqueantes, {minor} menores |
| `packages.not_reviewed` | Not reviewed: {reason} | Sin revisar: {reason} | Sem revisão: {reason} |
| `packages.cost` | Cost: {cost} | Costo: {cost} | Custo: {cost} |
| `packages.cost_note` | Does not include Open Code Review | No incluye Open Code Review | Não inclui o Open Code Review |
| `packages.full_diff` | Full diff | Diff completo | Diff completo |
| `packages.diff_missing` | No diff for {task} | Sin diff para {task} | Sem diff para {task} |

Done when: these tests pass and were seen failing first —
in `desktop/frontend/src/packages.test.ts`: empty, error, old server, no verdict, not
reviewed, a full diff with one task missing; `bundle.test.ts` holds the new module out of
the main chunk.

Verify: `cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test && pnpm build && node scripts/chunk-budget.mjs`

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: One view with its states and words.
- **Dependencies**: F30.4.T8, F30.4.T9
- **Files**:
  - `desktop/frontend/src/packages.ts`
  - `desktop/frontend/src/packages.test.ts`
  - `desktop/frontend/src/shell/Packages.tsx`
  - `desktop/frontend/src/shell/Quality.tsx`
  - `desktop/frontend/src/shell/Quality.test.tsx`
  - `desktop/frontend/src/shell/TaskChanges.tsx`
  - `desktop/frontend/src/bundle.test.ts`
  - `desktop/frontend/src/i18n/packages.ts`
  - `desktop/frontend/src/i18n/parts/packages.ts`
  - `desktop/frontend/src/i18n/index.ts`
  - `desktop/frontend/src/i18n/i18n.test.ts`
  - `desktop/README.md`

### F30.4.T12 — IDE: approve OCR, and see the hooks

A section in Settings for the selected project on this machine, over bound methods of the
window (`desktop/personal.go`, using `internal/approvals` and `internal/hooks`), never an
HTTP route. It shows, when the project's reviewer is `ocr`, the provider, the model,
whether it is approved, and an Approve button under the sentence; the method approves
only the provider and model it last showed. It lists each hook: events, command, waiting
or approved, last result, and an Approve button for a new or changed one. Editing stays
in the file. Under both, the limit of an approval
(`personal.limit`). A project on a server shows the command to run there, with its path
(`orch approve ocr --project-root '<path>'`).

| Key | en | es | pt |
|---|---|---|---|
| `personal.title` | Review and hooks on this Mac | Revisión y hooks en esta Mac | Revisão e hooks neste Mac |
| `personal.ocr_sentence` | Open Code Review will send this project's code to {provider} (model {model}). | Open Code Review va a enviar el código de este proyecto a {provider} (modelo {model}). | O Open Code Review vai enviar o código deste projeto para {provider} (modelo {model}). |
| `personal.limit` | Approval stops accidents and a cloned project's settings. It does not stop a hostile agent running as your user. | La aprobación evita accidentes y la configuración de un repo clonado. No frena a un agente hostil que corra con tu usuario. | A aprovação evita acidentes e a configuração de um repositório clonado. Não impede um agente hostil rodando com o seu usuário. |
| `personal.approve` | Approve | Aprobar | Aprovar |
| `personal.approved` | Approved | Aprobado | Aprovado |
| `personal.waiting` | Waiting for your approval | Espera tu aprobación | Aguardando sua aprovação |
| `personal.hooks_empty` | No hooks. Add them in {path}. | No hay hooks. Agregalos en {path}. | Não há hooks. Adicione-os em {path}. |
| `personal.hooks_ignored` | The hooks file is ignored: {reason} | El archivo de hooks se ignora: {reason} | O arquivo de hooks é ignorado: {reason} |
| `personal.last` | Last run: {result}, {when} | Última corrida: {result}, {when} | Última execução: {result}, {when} |
| `personal.never` | Never run | Nunca corrió | Nunca rodou |
| `personal.error` | Could not read your settings: {error} | No se pudo leer tu configuración: {error} | Não foi possível ler sua configuração: {error} |
| `personal.server` | This project is on a server. Run there: {command} | El proyecto está en un servidor. Ejecutá allí: {command} | O projeto está em um servidor. Execute lá: {command} |

`personal.title` and the sentences above are the section's; its other words are in
`i18n/parts/personal.ts`. A held key or the second click of a double click approves
nothing, and the buttons take no press for a moment after what they are about changes.
An approval whose provider, model, origin or hook no longer match what was shown writes
nothing and shows the new one.

Done when: these tests pass and were seen failing first —
in `desktop/personal_test.go`: approving another model than shown is refused; a server
folder approves nothing, and its command holds the quoted path;
in `desktop/frontend/src/personal.test.ts`: each state above.

Verify: `make web && cd desktop && go test ./... && cd frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test && pnpm build && node scripts/chunk-budget.mjs`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: The consent and the hooks where the person works.
- **Dependencies**: F30.3.T3, F30.4.T11
- **Files**:
  - `desktop/personal.go`
  - `desktop/personal_test.go`
  - `desktop/main.go`
  - `desktop/frontend/bindings/github.com/Guria-Studio/orch/desktop/index.ts`
  - `desktop/frontend/bindings/github.com/Guria-Studio/orch/desktop/personal.ts`
  - `desktop/frontend/src/personal.ts`
  - `desktop/frontend/src/personal.test.ts`
  - `desktop/frontend/src/shell/SettingsPersonal.tsx`
  - `desktop/frontend/src/shell/Settings.tsx`
  - `desktop/frontend/src/i18n/parts/personal.ts`
  - `desktop/frontend/src/i18n/index.ts`

## F30.5 — Package: the manuals

### F30.5.T1 — The three manuals explain review, E2E and hooks

The same section in `docs/MANUAL.en.md`, `.es.md` and `.pt.md`: turning OCR on, approving it and what
leaves the machine, E2E by moment and that the full suite before `main` belongs to the
project's CI, a task that needs a person, a hooks file and its approval, line comments and Delivery
in the IDE. The
source is `docs/CONFIG.md` and `docs/CLI.md`; add no other fact.

There is nothing to test: it is text. Done when the three have the same section.

Verify: `rg -c "hooks.yaml" docs/MANUAL.en.md docs/MANUAL.es.md docs/MANUAL.pt.md` names
the three files.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: One section in three languages.
- **Dependencies**: F30.1.T4, F30.3.T3, F30.4.T11, F30.4.T12
- **Files**:
  - `docs/MANUAL.en.md`
  - `docs/MANUAL.es.md`
  - `docs/MANUAL.pt.md`

## Manual check

For the maintainer, on a Mac, with a packaged build. Agents do not open the app. Steps 2
to 5 spend money.

1. A project that turns nothing on: a run and every screen are as before.
2. Set `verify.reviewer: ocr` and run a task before approving: nothing goes to
   OpenRouter and the task says how to approve. Approve in the IDE, plant a defect: the
   task goes back with the finding and its level.
3. Take the key out of orch's OCR settings and run a task: it says OCR could not finish, another provider reviews,
   and the task is not failed.
4. Set `verify.e2e_smoke` on a project with two packages: ordinary tasks run no E2E, the
   closers run smoke, the last one the full suite. Break a smoke test and let the agent
   "fix" the test: the task blocks. Send it back without restoring it: it blocks again. Accept: no agent
   runs, and the same change is checked and published.
5. Add a hook that writes its input to a file, and one that sleeps 10 minutes. Before
   approving, neither runs. Approve, block a task: the file is written and the run goes
   on. Edit the script: it stops running and the IDE says it is waiting.
6. In a local-branch project, open a merged task's diff, comment on two lines and send
   them. Then open Delivery, read the full diff, in Spanish and Portuguese.
