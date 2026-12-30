# orch — Step-by-step user manual (Go CLI)

> Also available in: [Español](MANUAL.es.md) · [Português](MANUAL.pt.md)
>
> This manual documents the **Go** `orch` binary — the single-binary
> rewrite. Every command below is real output from `orch --help` on a
> built binary; the full flag reference lives in [`CLI.md`](CLI.md), which
> is the source of truth this manual is kept in sync with. Looking for the
> old Python `orch`? See [Python legacy](#python-legacy) at the bottom.

**orch runs AI agents as a team and shows your client a live page, not a
status thread.** It is for freelancers and agencies building with AI: it splits
the work into a graph of tasks, runs each one on the coding agent CLI you route
it to, in parallel, and keeps a page your client can open to see where the work
stands. No client? The same page is your own status board.

```bash
curl -fsSL https://raw.githubusercontent.com/Guria-Studio/orch/main/scripts/install.sh | sh
cd my-project                        # a git repository
orch start "what you want to build"
```

`orch start` sets the project up with the AI CLIs it finds, lets claude (or codex)
plan the idea with you, estimates the plan and runs the first tasks with the dashboard
open. The rest of this manual is that same path step by step, and what comes
after it: `orch run` for the remaining tasks, `orch dashboard` to watch and
review the work, and `orch publish` for the client page.

**Total setup time**: ~2 minutes (one `curl | sh`, no Python, no venv).
**Per-feature time**: a few minutes of spec-writing + unattended execution.

---

## Contents

1. [Install](#1-install)
2. [Create a new project](#2-create-a-new-project)
3. [Write specs and atomize them into tasks.json](#3-write-specs-and-atomize-them-into-tasksjson)
4. [Check the plan before running](#4-check-the-plan-before-running)
5. [Run — dispatch tasks to AI agents](#5-run--dispatch-tasks-to-ai-agents)
6. [Open the dashboard](#6-open-the-dashboard)
7. [Inspect a run: status, tasks, events, logs](#7-inspect-a-run-status-tasks-events-logs)
8. [Fix things by hand: task set, task-status, reset](#8-fix-things-by-hand-task-set-task-status-reset)
9. [The model router](#9-the-model-router)
10. [Inspecting config](#10-inspecting-config)
11. [MCP — letting an agent drive orch directly](#11-mcp--letting-an-agent-drive-orch-directly)
12. [Installing orch's skills](#12-installing-orchs-skills)
13. [When something fails](#13-when-something-fails)
14. [Updating orch](#14-updating-orch)
15. [Features by layer](#15-features-by-layer)
16. [Python legacy](#python-legacy)

---

## 1. Install

```bash
curl -fsSL https://raw.githubusercontent.com/Guria-Studio/orch/main/scripts/install.sh | sh
```

Downloads the right `linux`/`darwin` × `amd64`/`arm64` tarball from the
latest GitHub Release, verifies its checksum, and installs to
`~/.local/bin` (override with `INSTALL_DIR=...`). No Go toolchain, no
Python, no dependencies to resolve — `orch` is one static binary. A
download whose checksum cannot be checked, or does not match, is not
installed.

Or from source, CLI only (`go install github.com/Guria-Studio/orch/cmd/orch@latest`, Go ≥ 1.26): it builds without the web bundles, so `orch dashboard` and `orch publish` need the script or a release tarball instead.

Or grab a tarball directly from
[the Releases page](https://github.com/Guria-Studio/orch/releases) and
put `orch` on your `PATH` yourself. See [`RELEASING.md`](RELEASING.md) for
the full tag scheme and how releases are built.

Every release's archives carry a signed build provenance attestation: proof
that the file was built by this repository's release workflow from that tag.
With the [GitHub CLI](https://cli.github.com), check a tarball you downloaded:

```bash
gh attestation verify orch_vX.Y.Z_linux_amd64.tar.gz --repo Guria-Studio/orch
```

or have the script check it for you:
`curl -fsSL …/install.sh | ORCH_VERIFY_ATTESTATION=1 sh`.

Verify:

```bash
orch --version
orch --help
```

`orch --help` lists the commands by layer: *Start a project*, *Run tasks*,
*Follow progress*, *Deliver results*, *Integrations*, *Advanced*.

### AI CLIs you need

At least **one** of these on your `PATH`, authenticated with a
subscription or API key. orch dispatches to all eight, and one project can
mix them — each task goes to the CLI its model routes to
([§9](#9-the-model-router)):

- **`claude`** — Claude Code CLI (Anthropic)
- **`codex`** — Codex CLI (OpenAI)
- **`gemini`** — Gemini CLI (Google)
- **`opencode`** — OpenCode (any provider it is configured for)
- **`agy`** — Antigravity CLI (Google; several model families behind one CLI)
- **`muse`** — Muse Code (Meta). orch runs it with approvals and its sandbox
  off (`--approval-mode never --disable-sandbox`), so the agent can report
  its task done
- **`pi`** — pi coding agent (any provider it is configured for). It has no
  permission prompts and no MCP: its agents report through
  `scripts/task-finish.sh`
- **`acp`** — any [Agent Client Protocol](https://agentclientprotocol.com)
  agent, through orch's own bridge (`orch acp run`): the route's `cli_model`
  names the agent ([§ `acp`](#acp--new))

You only need the CLIs your tasks actually route to.

To leave the small tasks to a cheaper, open model, follow the
[open models guide](OPEN-MODELS.en.md) ([es](OPEN-MODELS.es.md) ·
[pt](OPEN-MODELS.pt.md)).

Run `orch doctor` any time to check what's actually reachable — see
[§13](#13-when-something-fails).

---

## 2. Create a new project

**The short way**: in a git repository, `orch start "what you want to build"` does
this whole section and §3 for you — it scaffolds with the CLIs on your PATH,
installs the planning skills, lets claude plan the idea with you (`/orch-plan`;
codex plans instead when the project's premium model is codex's or claude is not
installed, and with neither, start stops before writing anything),
checks and estimates the plan, and offers to run the first two tasks with the
dashboard open. The rest of this section is the same path step by step.

```bash
orch init ~/work/my-app --template python-api
```

```
$ orch init --help
Scaffold a new orch project.

With no arguments, asks three questions (project id, template, confirm) and shows everything it is about to write before writing any of it; --advanced asks the rest.
The project goes in the current directory, with the default models of the AI CLIs on PATH.
With a path or any of the flags below, scaffolds directly.

Templates: chatbot-whatsapp, data-pipeline, expo-mobile, nextjs-saas, python-api

Usage:
  orch init [PATH] [flags]

Flags:
      --advanced              Also ask the project root, state backend, budget preset, spec root, tier models and openspec layout
      --force                 Overwrite an existing project's files
  -h, --help                  help for init
      --no-permissions        Do not allow orch's agent rules in the settings of the CLIs the project uses; orch claude-permissions / orch agy-permissions add them later
      --no-report-findings    Write report_findings.enabled: false, the default (kept for scripts that pass it)
      --project-name string   Name used in generated files; default = the directory name
      --report-findings       Write report_findings.enabled: true: agents queue the bugs they find in orch, and you review each before it is sent (off by default)
      --sdd                   Also scaffold the openspec/ layout
      --template string       Project template (chatbot-whatsapp, data-pipeline, expo-mobile, nextjs-saas, python-api); omit for a blank project
```

Run it with **no arguments**, in your project's directory, and it asks three
questions — project id (default: the directory's name), template (default:
blank) and the confirm gate — so Enter through all of them gives a project
that runs. It scaffolds into the **current directory**, picks the default
models from the AI CLIs it finds on `PATH` (claude first, then codex, gemini,
opencode, agy, muse, pi) and writes your repository's own branch as
`dispatch.base_branch`. `orch init --advanced` also asks the root, state
backend, budget preset, spec root, tier models and openspec layout.

```bash
orch init
```

That writes `.orchestrator/config.yaml`, `.orchestrator/model_router.yaml`,
`tasks.json`, and (with `--sdd`) an `openspec/` layout. It also writes a
`.mcp.json` pointing at `orch mcp` — see [§11](#11-mcp--letting-an-agent-drive-orch-directly)
— which is left alone on re-`init`, `--force` included, since it may
already list your project's other MCP servers.

An agent reports its task through `scripts/task-finish.sh` /
`task-block.sh` and orch's MCP tools, and a CLI run headless refuses what it
has no rule for. So `orch init` and `orch start` **grant orch's basic
permissions by default** to each CLI the project routes to that is on your
`PATH` — never to one it does not use, and only those scoped rules, never a
skip-permissions flag: claude's in the project's `.claude/settings.json`, agy's
in `~/.gemini/antigravity-cli/settings.json` (outside the project, so the path
and every rule added are printed). The wizard asks and Enter accepts; batch
`init` and `start --yes` just write them. `--no-permissions` writes nothing and
names `orch claude-permissions` / `orch agy-permissions`, which add them later.
codex, opencode and muse need nothing written; `orch doctor` reports each CLI
(gemini as unknown). gemini refuses a folder it was not told to trust, and every
task runs in a fresh worktree, so orch sets `GEMINI_CLI_TRUST_WORKSPACE=true` on
each gemini dispatch; set it to `false` in your environment to keep the gate.

orch's rules are not enough for a claude agent to check its work: when its
Done-when is that the tests pass, it has to run `pnpm`, `uv` or
`docker compose`, and claude refuses them. `orch doctor` (`claude.toolchain`)
and `orch run` match each command the project's checks run (`verify.commands`,
or what verify detects when there are none), with its arguments, against the
deny, ask and allow rules, in that order as claude does; they name each missing
rule of those claude would not be given and each command a deny or ask rule refuses (a headless
agent cannot answer an ask). `orch claude-permissions` adds the missing ones
after asking; a deny or ask rule is yours to remove. `init` and `start`
never write them on their own.

`orch claude-permissions` then offers what else is missing, in groups: listing
and counting files and this project's tools (recommended), reading what files
hold (once refused), web pages, editing files and the checks in other forms (you
decide), other programs, deleting files
and reaching outside the project (risky).
Past refusals are included. `--recommended` adds the recommended groups without
asking. What you grant reaches the next attempt of every task, committed or
not; only a person can grant, never an agent or a run.

Agents get only what you approved (recorded in your own
`~/.orch/claude-grants.json`): the project's settings approve nothing by
themselves, so after an upgrade run `orch claude-permissions` once. Once you
have answered, what you did not approve is forbidden to claude agents (never
the basic tools named bare, nor what your own claude settings allow).
`--approved` and `--revoke` list what you approved and take it back. While
claude's settings files do not parse, tasks on claude wait and the run says why. claude also reads the
project's own settings files by itself, and orch cannot stop what it applies
from them. Without a sandbox, an agent allowed to run the project's tools runs
code as you: the rules are not a wall around it. An agent that can edit files
and run the project's checks can run anything those files say; the sandbox is
what limits that. Agents on an `acp` route do not use these permissions: orch allows each request
once, what you refused included. So where you have answered them, or decided on
any ACP agent, an unattended
run starts an ACP agent only after `orch approve acp <agent>`; its tasks wait
until then. A chat is not held: it asks you for each request. See
[CONFIG.md](CONFIG.md#approving-an-acp-agent) for what the approval does not
cover (a package pinned by version, not content).

A new project has `report_findings.enabled: false`: the wizard and `orch start`
ask once, **no** by default, and say how to turn it on
(`orch init --report-findings`, or `report_findings.enabled: true` in
`.orchestrator/config.yaml`). Turned on, agents that hit a bug in orch itself
**queue** a report in the project's database — nothing leaves the machine and
nothing is filed on their own. You read each one, title and body as
they would be posted on Guria-Studio/orch under your `gh` login, with
`orch findings` or the dashboard's System › Findings page, and send it
(`orch findings send ID`) or dismiss it. Sending files a public issue with
your `gh` login, so the dashboard's Send/Dismiss buttons work only from this
machine; opened over a tunnel or from another device on the network they are
disabled with that command as the hint (`orch findings send ID`, or open the
dashboard at `http://127.0.0.1:<port>`, e.g. via `ssh -L`). `orch run` and Now
say how many wait. See
[`DOGFOODING.md`](DOGFOODING.md).

A blank project starts with **one sample task**, `F0.T1` ("Add a Getting
started section to README.md"), on the cheapest model of an installed CLI, so
the first `orch run` shows an agent at work. Each task branches from a
commit, so commit what init wrote first — init says so when the repository
has none:

```bash
git add -A && git commit -m "orch init"
orch run
```

With no git remote, the work stays on each task's local `orch/<task-id>`
branch: no push and no pull request.

A templated project (`--template`) ships with real, routed tasks in
`tasks.json` — `orch tasks` works immediately, no atomizing required to
try the rest of this manual.

---

## 3. Write specs and atomize them into tasks.json

Specs are markdown files under `<project-root>/docs` (or wherever
`spec_root` in `config.yaml` points) in the format described in
[`SPEC-FORMAT.md`](SPEC-FORMAT.md). `orch atomize` parses them and merges
new tasks into `tasks.json` — **read-only unless you pass `--apply`**:

```bash
$ orch atomize --help
Parse markdown specs and merge them into tasks.json (read-only unless --apply)

Usage:
  orch atomize [flags]

Flags:
      --apply               Escribí tasks.json (con backup). Sin este flag es read-only.
      --file string         Sólo un archivo markdown (bypass del walk de --specs-dir)
  -h, --help                help for atomize
      --list                Modo listar: sólo imprime lo parseado, sin merge/diff
      --no-backup           No crear backup .bak-<ts> al escribir (default: sí crea)
      --specs-dir string    Directorio de specs .md (default: <project-root>/<spec_root>, "specs")
      --tasks-json string   Path a tasks.json (default: <project-root>/tasks.json)
```

(The flag help text is in Spanish in the binary today — that's the real
output, not a typo in this manual.)

```bash
# Preview: parses every spec under the specs dir, shows a diff, writes nothing
orch atomize

# Just one file
orch atomize --file specs/f1-auth.md

# Apply — writes tasks.json (with a tasks.json.bak-<ts> backup unless --no-backup)
orch atomize --file specs/f1-auth.md --apply
```

**Guarantees**: idempotent (re-running with the same spec doesn't touch
existing task IDs, only adds new ones); a task naming a model that isn't
in `model_router.yaml` is caught by `orch validate` / at dispatch, not
silently accepted; fenced code blocks in a spec are skipped by the parser
(so an example spec inside `specs/README.md` doesn't get imported as real
tasks).

**New tasks land in `backlog`**, and `orch run` never dispatches a backlog
task. `--apply` ends by saying so, with the command that promotes them —
`orch task set --id F1.1.T1 --status todo` for one, a `for id in …; do …;
done` loop over the same command for several. Promote the ones you want run.
If you forget, `orch run` (and `orch estimate`) say how many tasks sit in
backlog and print the same command instead of only "nothing is ready".

---

## 4. Check the plan before running

The Go binary's `run` command has **no `--dry-run` flag** — that's a
known, documented gap versus Python (see `run`'s row in
[`CLI.md`](CLI.md)). Preview what a run would do with the read-only
commands instead:

```bash
# Everything wrong with the DAG or routing, before you spend a token
orch validate

# What's ready to dispatch right now
orch tasks --status todo

# The dependency graph, as Graphviz DOT
orch graph | dot -Tpng -o plan.png

# What the next run would dispatch, and what it would cost and take
orch estimate
```

`orch validate` runs the same checks Python's preflight did that have a
Go home today: config/router/tasks load, schema, dependency cycles, and
unresolved model routes. Exit code `0` clean, `2` if it found at least one
error. It also prints advice about task size and missing estimates.
Advice does not change the exit code.

```bash
$ orch validate --help
Static validation of tasks.json + routing (schema, deps, cycles, routes)

Usage:
  orch validate [flags]

Flags:
      --files   Also check that parent dirs of each task.files[] entry exist + are writable (not implemented yet)
  -h, --help    help for validate
      --json    Emit the full validation report as JSON on stdout
```

Also run `orch doctor` here (see [§13](#13-when-something-fails)) — it
covers the environment side `validate` doesn't: provider CLIs actually on
`PATH`, VCS readiness, orphaned worktrees, budget preset sanity, SQLite
health.

---

## 5. Run — dispatch tasks to AI agents

```bash
$ orch run --help
Walk the DAG, dispatching ready tasks to their CLI agents

Usage:
  orch run [flags]

Flags:
  -h, --help            help for run
      --max-tasks int   Start at most this many tasks (their retries do not count); 0 means no limit
      --mode string     auto dispatches everything ready; semi asks before each critical task (default "auto")
      --no-push         Skip pushing task branches — for a project with no remote
      --only string     Only dispatch tasks whose id matches this glob (dependencies still resolve across the whole DAG)
      --task-locks      Take a per-task lock, so several orch instances can share one project
      --worktree-mode   Give each task its own git worktree and branch (also settable as dispatch.worktree_mode)
```

```bash
# Dispatch everything ready, no prompts
orch run

# Ask before each task marked critical
orch run --mode semi

# Isolate each task in its own git worktree/branch and open a PR per task
# on success (needs dispatch.worktree_mode / vcs.auto_pr — see CONFIG.md)
orch run --worktree-mode

# No remote to push to yet
orch run --no-push
```

**Ctrl-C** drains in-flight work before exiting, with exit code **130**. A
**second** Ctrl-C SIGKILLs every child process group immediately.

**Worktree mode**: each task gets its own git worktree and branch, in
`<project>.worktrees/<task-id>/` next to the project (see `CONFIG.md`); on
success `orch` commits, pushes, and — if `vcs.auto_pr` is on — opens a PR
into `dispatch.base_branch`, then leaves the task `in-progress` for the CI
poller. A green CI check marks it `done` (and merges it too, if
`github.auto_merge` is on — a merge refused because the base just moved is
retried for a couple of minutes, and a PR behind its base is updated first,
so dependents start from a base that has the code; a merge that never goes
through is reported with gh's own error in the `pr_auto_merge_failed`
event and the task's note); a red one goes back to its
agent with the failing logs, once by default, then `blocked` — or, on a small
route, to a stronger one (*Timeouts and red CI*, in §9). A red that GitHub caused by never starting the
job (Actions billing, the spending limit) is blocked at once with that
reason, no retry spent. A PR that conflicts with its base is brought up to
date in the task's kept work: orch merges the base in and pushes when it
merges cleanly, with no agent — after re-running the local verify's checks on
the merge when `verify.enabled` is on, so a clean merge that breaks a test
goes back to the agent instead of to the PR; otherwise the agent gets the conflicting files
and the base commits behind them to resolve, `retry.conflict` times (1 in a
new project; a config without the key keeps the old block) before the task is
blocked naming the files. A run that opens a PR exits before polling that
PR's CI — a run finishing green is noticed on the *next* `orch run`, same
as Python.

**Merge queue** (`merge_queue.enabled`, off by default, needs
`github.auto_merge`): green PRs merge one at a time — by phase, then by how
many tasks depend on each — and each is first brought up to date with `main`
and, when that changed it, re-verified (checks and E2E, not the LLM review)
and pushed so CI runs on what will actually merge. A conflict, a failing
re-verify or a blocking semantic check sends the task back to its agent. If the
branch has GitHub's merge queue on, orch leaves the order to it. The queue is
on the dashboard's CI page. See `merge_queue` in `docs/CONFIG.md`.

**How well the conflict radar predicts** (`radar: warn`, the default): `orch
radar report` counts, over the last 30 days (`--since 7d`, `72h`, `all`), the
radar's warnings (two tasks declaring the same files, two open PRs that
conflict) and the collisions that really happened (a PR or a local land that
conflicted with the base, a clean base merge that broke the local verify, a
semantic check that stopped a merge), and which collisions a warning came
before: recall (collisions predicted) and precision (warned pairs that did
collide), with each collision and what predicted it; `--json` for scripts.

**Collisions git does not see** (`semantic_checks`, #522): two tasks that each
add migration `005`, or each register `GET /api/tests`, merge cleanly and break
`main` together. Rules in `config.yaml` catch them — `sequence` (file names),
`unique_key` (added lines) or `command` (your script) — when a PR opens (a
warning) and before orch merges or lands it (`mode: block` sends the task back
to its agent). `orch init` writes the migration rule for the stack it finds
(Alembic, Django, Supabase, numbered SQL). See `semantic_checks` in
`docs/CONFIG.md`.

**Project knowledge** (`knowledge.enabled`, on in a new project): what one task
learns reaches the tasks after it. Lessons are short markdown files under
`.orch/knowledge/`, committed and reviewed like any other file. An agent
records one with the MCP tool `orch_learn` (it lands in its PR); orch drafts
one when the local verify rejected an attempt and the next one passed, or when
the agent resolved a conflicting PR; you add your own with `orch knowledge
add`. Each dispatch prompt carries the few most relevant under `Project
knowledge` — those whose `area` covers the task's files first. `orch knowledge
list` / `show` / `rm` manage them and `orch knowledge stats` compares
first-try success before and since the first lesson. See
[`CONFIG.md`](CONFIG.md#knowledge--new-451).

**Local verify with the task's app** (`verify.app`): orch starts the app in
the task's worktree, with the task's `.env`, before running the E2E tests,
once per verify of every task. An app that migrates its database on boot, starts
scheduled jobs or calls real providers does that each time. So point it at a
database and services only that task uses. `dispatch.isolate_compose` isolates
only the containers inside the task's compose project, not a database the
`.env` points to outside it. See
[`CONFIG.md`](CONFIG.md#verify--new).

**Concurrency, budgets, retries** are all config-driven, not flags — see
[`CONFIG.md`](CONFIG.md).

**The budget window is per project.** `budgets.yaml` counts this project's own
dispatches, weighted (cache reads at 10%, cache writes at 125%), against a
`token_budget` you calibrate; it is not your plan's quota, which other projects
and your own terminal share. claude and codex do report the plan's real
5-hour and weekly windows — claude in its stream, codex in its session rollout
under `~/.codex/sessions/` (`$CODEX_HOME`), which orch reads after each codex
dispatch — and the dashboard's Providers and quota page and `orch report usage`
show them. Write `source: provider` under a provider in `budgets.yaml` (or
`orch budget set codex --source provider`) to pause at `threshold_pct` of
those windows instead; until a fresh report exists the token window decides.
`orch budget show` says, per provider, which one is deciding. A new project's
`budgets.yaml` already gates claude and codex this way (85% in the default
`conservative` preset); a provider that reaches its limit is announced once in
`orch run`'s output with the `orch budget set` command that raises it, and
`orch status` shows which tasks wait and until when.

**Which model actually ran.** `codex exec` does not say; its session rollout
does. orch records, per attempt, the model and effort codex ran (and
`default` when codex dropped a service tier the model does not offer) beside
the route's: `orch status --json` shows it as `effective`, the table adds
`(ran <model>)`, `orch metrics` counts the attempts that ran something else,
and each such attempt writes one `model_mismatch` event (`orch events <task>`).
Nothing reported stays unknown.

### Starting without GitHub

A repository with no remote yet — or a remote that is not on GitHub, or a
machine where `gh` is missing or not signed in — does not need pull requests to
get work onto the base branch. Set `vcs.provider: local` (`orch init` writes it
for you in those cases; `orch start` too once the repository has a commit).
Either way init says which mode it chose: with a GitHub remote and `gh` signed
in to it, each finished task is pushed to its own branch and opens a pull
request; otherwise it is merged here, and init names the reason and the switch
(`gh auth login`; for GitLab, `vcs.provider: gitlab` with glab signed in):

```yaml
dispatch:
  worktree_mode: true
vcs:
  provider: local
```

Each task still works on its own branch, in its own worktree. When it finishes
and passes the local verify, orch **squash-merges it into
`dispatch.base_branch` right here** — one commit per task, titled like the PR
would be — and deletes the branch. Tasks merge one at a time, and a dependent
is only dispatched once its dependencies are on the base, so it starts from
their work. Nothing is pushed and `gh` is never run. A task whose work
conflicts with the base gets the base merged into its worktree and goes back to
its agent to resolve the conflict, `retry.conflict` times, then blocks naming
the files (its work stays on `orch/<task-id>`). With the local verify on, a
base that moved while the task worked is merged into its worktree before the
verify (and again, re-running the checks, if it moves during it), so what lands
is what was verified. If the base branch is checked
out with uncommitted changes to the same files, the merge is refused and the
task blocks: commit or stash, then `orch task-status <id> todo`.

`orch status` shows `merged_locally` as the task's last event, the dashboard
says "Merged locally" where a PR link would be, and the run receipt lists the
merges. `orch doctor` does not ask for a remote or `gh`.

**Moving to GitHub later**: create the repository, `git remote add origin
<url>`, `git push -u origin main`, then set `vcs.provider: github` (and
`gh auth login`). From the next `orch run` on, each task opens a PR as usual.

### Review, E2E tests and your own hooks

The first three are part of the local verify, the check orch makes of a task's
work before publishing it. It needs `verify.enabled: true` (what `orch init`
writes) and `dispatch.worktree_mode: true`. Every key is described in
[`CONFIG.md`](CONFIG.md#verify--new).

#### Review with Open Code Review (optional)

Each task is already reviewed by an AI other than the one that wrote it. If you
prefer, [Open Code Review](https://github.com/alibaba/open-code-review), a free
program (`ocr`) that calls a model of your choice through OpenRouter, can do
that review instead. You lose nothing by not using it.

**What leaves your computer.** To the provider (by default OpenRouter), under
**your** key, go:

- the change: your files before and after the task;
- the task's title and description, its section of the spec, the review
  checklist and your project's rules (the last three as they were before the
  task started, so a change cannot write its own instructions; a path you wrote
  that leaves the project is read from your own folder, as it is now);
- any other file of the project that the reviewer decides to open while it
  reads, changed or not.

**Left out** of the copy it works on: files listed in `guard.protected_paths`,
`.env` files, private keys and credential files, `.gitignore`,
`.gitattributes`, the `.opencodereview/` folder and anything git does not
track. A change that seems to hold a known secret, or that touches a protected
or secret-looking file, is not sent at all, to this or any other reviewer, and
the task is marked as not reviewed.

OpenRouter charges your account, and that money is **not** counted in orch's
spend or budgets. Give the key a credit limit on OpenRouter before you use it.

**Turn it on**, in this order:

1. Install `ocr` 1.15.1 or newer. In the desktop app, open *Settings > Review
   and hooks* and press *Set up*: with Homebrew there is an *Install* button,
   otherwise a link to the download page. By hand: `brew install
   open-code-review`, or a binary from the project's releases page.
2. Give it your key. The same screen has *Set up the key*, which opens a
   terminal where you type it (orch never sees it), and *Test the connection*,
   which sends one short message and may cost a fraction of a cent. By hand:

   ```sh
   mkdir -p -m 700 "$HOME/.orch/ocr"
   OCR_HOME="$HOME/.orch/ocr" ocr config provider
   ```

   These are settings of `ocr` that only orch uses. A key you set for your own
   use of `ocr` is not read.
3. Tell the project to use it. On that same screen press *Use it in this
   project*, type the *OpenRouter model* and press *Save* (*Stop using it*
   undoes this; neither approves anything). Or edit the project's
   `.orchestrator/config.yaml`:

   ```yaml
   verify:
     reviewer: ocr
     review_model: deepseek/deepseek-v3.2   # an OpenRouter model id
   ```

4. Approve it: *Approve* on that screen, or `orch approve ocr` in the project's
   folder (type `yes`). Until you do, nothing is sent. The approval is yours and
   only for that folder; another model, provider or `origin` asks again. For a
   project on a server, run the command there.

**What it does with the result.** Findings marked critical or high send the
task back to its agent. The rest are shown as minor. OCR does not read every
file (test files and types it does not know, for one): the dashboard and the
desktop app say how many were not read and name them. When it skips a file that
somebody has to read, such as a very large one, another AI reviews the change
as well, and the screen says who.

**When it cannot run** (not installed, not approved, no key, the service is
down, or the model is the one that wrote the task), another installed AI among
claude, gemini, codex and opencode, not the writer, reviews instead, and the
task says why OCR did not run. **This spends your quota with that provider on
every task** until OCR works again. If nobody can review, the task is not
failed, but it is marked as not reviewed.

`orch run` and `orch doctor` tell you before any money is spent. A run starts with one of these two
lines:

```
note: Open Code Review will send this project's code to OpenRouter (model <id>).
note: Open Code Review is not approved for this project on this machine, so it is sent nothing: run `orch approve ocr`.
```

`orch doctor` warns under `verify.reviewer` with what is missing and how
to fix it: not approved, `ocr is not installed`, another program called `ocr`,
too old, or `no key is set`. It does not check that the key works.

#### End-to-end tests

An end-to-end (E2E) test drives your finished app, as a person would. Without
more setup, every task runs the commands in `verify.e2e`. With
`verify.e2e_smoke` set, they run by moment instead:

```yaml
verify:
  e2e_smoke: ["npx playwright test --grep @smoke"]   # a few quick tests
  e2e: ["npx playwright test"]                       # the whole suite
  e2e_report: e2e-report.json                        # Playwright's JSON report
```

- When a **package** closes (the `F1.2` of a task `F1.2.T3`): the smoke tests.
- When a **phase** closes: the whole suite.
- Every other task: no E2E.

A package or phase closes with a *closing task*, one that depends on all the
others in it. `orch validate` warns about each one that lacks it, and **while a
phase lacks one, all its tasks keep running the whole `e2e` suite**. It costs
time and, when a test fails, another attempt of the agent.

Before the code reaches `main`, running the whole suite is the job of **your
project's CI**. orch does not check that such a CI exists or runs E2E tests.

If a command is not installed, orch skips it with a warning, and the task can
pass without it: check `orch doctor`. The dashboard's Tests page says for each
run whether it was the smoke flows or the full suite.

**When an agent changes a test that had just failed** (with `e2e_smoke` set),
the task stops and waits for you, because a test edited to pass proves nothing. The reason on the task
names the files. Look at the change, then:

- **Accept** (in the dashboard, the desktop app or `orch task accept --id ID`)
  if the change to the test is right. This merges nothing: the task goes back to
  the queue, and the next `orch run` checks the same work again without running
  an agent, and publishes it if it passes. Your yes covers only the contents of
  those files as you saw them, once.
- **Send back** if it is wrong, with a note saying so. The agent works again. If
  the test is still changed, the task stops again.

orch cannot see everything: a helper file outside your test folders, or a
change to the script a command runs, goes unnoticed. Without `e2e_report` it
also cannot tell which tests ran.

#### The judge: a second opinion (optional)

A small decision model answers yes or no about each finished task: was each written criterion met, was a test weakened, does the reviewer's complaint show in the change. It is **only an opinion**: it approves, blocks and returns nothing, and does not replace the review.

**When it runs.** On each attempt, after the verify's commands and E2E tests pass, beside the review and before the push. It is not asked if a check fails first.

**Turn it on** (desktop app, *Settings > Judge*; it is off, and the choice is yours, per project folder):

1. In *Project settings*, have **Verify before the push** (`verify.enabled`) and **One worktree per task** (`dispatch.worktree_mode`) on; without both the judge never runs, and *Settings > Judge* says which is missing. The second changes how orch works: each task runs in its own folder and branch.
2. Pick where to use it: **OpenRouter** (needs your OpenRouter key), **TypeSafe** (your TypeSafe key), **Your own model** (the address of a server that speaks the *System One* protocol; an ordinary chat endpoint does not work; key optional) or **9router** (its address, `http://localhost:20128` by default; key optional; it needs a version that serves `/v1/systemone`). An address is `https`, or `http` to `localhost`, or to your computer or a private network by IP address (a name such as `x.localhost` needs `https`).
3. Write a model or press a suggestion, and add the key or address. Changing an address removes its key and approvals.
4. Press **Test with an example**. It sends nothing of your project, and may cost a little.
5. Turn the switch on, read what will be sent and press **Approve**.

**What is sent.** The task's title, the change (all of it, or the part that fits) with its file names, the task's written criteria (the *Done when* or *Acceptance criteria* list of its spec section or description) and the title and file of each blocking finding. It goes to the service you chose: through OpenRouter also to the model's maker, through 9router to the provider you connected there. By default a request holds about 11,000 tokens (30,000 only on TypeSafe) for Jev, so a large change may be judged only in part.

**What stops it.** The switch off, or no approval for that project, address and model; no key or address where one is needed; a change that touches a secret-looking or `guard.protected_paths` file, or holds a known secret (nothing is sent; detection cannot catch every secret); a judge model that wrote the task; a `judge` budget over its cap. `.env*`, `.gitignore`, `.gitattributes`, `.opencodereview/` and files with binary content are left out.

**Cost.** You pay the service; see the price on the model's page at OpenRouter or in TypeSafe's model list (with 9router or your own server, whatever runs there). An attempt sends at most `max_requests` requests (4). To lower it for yourself, add `"limits": {"max_requests": 1}` to `~/.orch/judge.json`, leaving the rest as it is. Use a key with a low spending limit. Spend counts in the task's total when the service reports a cost (TypeSafe does not); a `judge` entry in `budgets.yaml` caps it.

**Read the answers** on the task's page. *Look* means a criterion was not met or a test was weakened; *Fine* the opposite; *Info* is a yes or no about a reviewer's point; *Unsure* covers "not sure" and "not seen". "Partial" means it saw only part of the change. A warning about text addressed to an AI means: trust the answers less. *Look* also marks the task's card. Settings says how often it agreed with what happened (a blocking review, failed CI or your send-back), after 20 compared tasks. If it rarely warns of problems, warns on good work, or you do not read it, turn it off.

**A project on a server** is set up from the same screen. The key, the choice and the approval are the server user's, in `~/.orch` there, and the server makes the test request and the run's. A key goes to the server only when you type it there; key and address serve all of that user's projects, and people who share the server user share them. *Own machine* and *9router* on `localhost` mean the server's, not your Mac's. With an older orch on the server, Settings shows the commands below instead.

**Terminal** (on a server: there, in the project's folder). `orch judge test` and `orch judge status` check the result.

```sh
orch judge use openrouter          # also: typesafe, own, 9router; --model, --address
orch judge key openrouter          # typed without echo
orch approve judge                 # type yes; --revoke removes it
orch judge off                     # or: on
```

**Known limits.** It can be wrong, and text in the change can sway it. A verify repeated after orch restarts asks, and pays, again. Without the sandbox (Linux only), an agent running as you could read the file with your keys. The web dashboard and the client page do not show the opinion. Details: [`CONFIG.md`](CONFIG.md#verifyjudge--new).

#### Comments on lines of a change

In the desktop app, open a task's changes, press *Comment on this line* on the
lines you mean, and then *Send comments*. The **same task** reopens and its
agent gets your comments on the next `orch run`. You can do this on merged work
too:

- Not merged yet: the next attempt goes on over the task's branch and its open
  PR. Accept waits until that work is published.
- Already merged: the next attempt starts from the base branch and adds a new
  commit. The package's smoke tests and final verdict were about the old code:
  **send its closing task back yourself**.

One send takes up to 30 comments of 1,000 characters. A running task takes
none (stop it first), and a comment that holds a secret is refused. The *Quality* page's *Delivery* tab shows what each
package delivered: findings, E2E, cost and the closing agent's verdict.

#### Your own hooks

A hook runs a command of yours when something happens, for example to tell you
that a task needs you. Hooks live only in **your** `~/.orch/hooks.yaml`; a
project cannot bring its own.

```yaml
hooks:
  - events: [needs_attention, run_ended]
    command: ["/usr/local/bin/my-notify", "--quiet"]
```

The command takes its full path and runs without a shell. The events are
`needs_attention`, `agent_cut`, `task_handed_over`, `server_down`,
`server_back` and `run_ended`.

A new or changed hook **does not run until you approve it**: `orch approve
hooks` (type `yes`), or *Settings > Review and hooks* in the desktop app. Read
what it shows: the command runs as you, with your environment, its secrets
included. orch sends it no code, titles or notes, only which event happened and
on what. If it cannot run, `orch run` says how many hooks are waiting, and the
last result of each is shown in that screen and kept in
`~/.orch/hooks-status.json`. A hooks file that others can write to, or that
does not parse, is ignored with a warning. See [`CONFIG.md`](CONFIG.md#hooksyaml).

These approvals stop accidents and a cloned project's settings. They do not
stop a hostile agent running as your own user.

---

## 6. Open the dashboard

```bash
$ orch dashboard --help
Serve the operator dashboard on a local HTTP port.

Shows the project's state. From this machine the operator can also
act on it — edit and steer tasks, accept or send back their work,
change config, budgets and lessons — through the same functions as
the CLI commands; it never drives orch run. The
client profile (`stakeholder` in config) gates every data route
behind a token and an allow-list, so your client sees only the
client page — see `profile` and `token` under `dashboard:` in
config.yaml, which the flags below override.

Usage:
  orch dashboard [flags]

Flags:
  -h, --help             help for dashboard
      --host string      Address to bind; beyond localhost (0.0.0.0) every remote request needs the token (default "127.0.0.1")
      --port int         Port to listen on; 0 picks any free one (default 7420)
      --profile string   Access profile: operator, stakeholder or both (default: config.yaml)
      --token string     Shared token a client session must present (default: config.yaml)
      --tunnel           Also start the Cloudflare quick tunnel (needs tunnel.enabled and cloudflared), and stop it on exit

Global Flags:
      --config string         Path to config.yaml (default: .orchestrator/config.yaml)
      --project-id string     Project id override. Env fallback: ORCH_PROJECT_ID.
      --project-root string   Project root; default = cwd. Env fallback: ORCH_PROJECT_ROOT.
```

```bash
# Everything, for you
orch dashboard

# A synthetic project with realistic history, to look around first
# (nothing is dispatched; the data is deleted when you stop it)
orch dashboard --demo

# The last finished run as Markdown to paste into a PR or a chat: tasks done
# and blocked, wall and agent time, spend per provider, PRs (--json for scripts)
orch report receipt

# The same run in plain words: what was built, why each blocked task stopped,
# and the next steps with the command for each (orch run prints it when it ends)
orch report summary

# A link to hand a client, over a Cloudflare quick tunnel (needs
# `tunnel: enabled: true` in config.yaml and cloudflared on PATH — the
# Share panel shows how to install it). Prints the client page link, with
# the token every request through the tunnel needs; Ctrl+C revokes it.
# The Share panel can also share through Tailscale (serve or Funnel).
orch dashboard --tunnel
```

The dashboard has four destinations, plus **System** (tools, providers and
quota, skills, knowledge, findings, settings) listed apart. **Now** is the first screen:
the run, each agent at work with a running clock, the blocked tasks and the
ones waiting on a budget window (with the command that unblocks each,
and from this machine the buttons that do it), phases and the budget window;
once a run has finished, its receipt with the run in plain words under it —
why each blocked task stopped and the next steps with their commands.
**Work** holds List, Kanban, Graph, Phases and Pace as tabs sharing one set of
filters in the URL; **Usage** holds tokens and spend by model, task and
attempt, and the budget; **Delivery** holds the
client page, the client summary, CI, Tests (each E2E run the local verify made, with what a
failing test left: error, step, screenshot, video, trace) and Share (a
Cloudflare quick tunnel or Tailscale). **Logs** opens as a panel over any
page. Old addresses (`/kanban`, `/budget`, `/tunnel`…) redirect to their new
place. **⌘K** (Ctrl+K) searches pages, tasks and filters and copies CLI
commands; `g` then `n`/`w`/`c`/`d` changes destination, `/` searches the task
list and `?` lists every shortcut. A task's page renders its description as
Markdown: inline code, and fenced blocks with their language, syntax colors
and a copy button (Edit still shows the raw text).

Its **Changes** tab is the review: what the task's branch `orch/<id>`
changed against its base (`git diff --merge-base`), as a file list with +/−
counts and syntax-colored hunks — a file over 400 changed lines opens
collapsed. Next to it, each time the local verify sent the work back, and the
review's findings under the `file:line` they name. The local operator acts
from there: **Accept** squash-merges the task's PR (`orch task accept`),
**Send back** reopens the task with your note for its agent (`orch task note
--retry`), **Block** holds it with the note as the reason. In local mode
(`vcs.provider: local`) there is no PR: Accept commits what the task left in
its worktree and squash-merges `orch/<id>` into the base here, as the run
does, then marks the task done; if the work conflicts with the base nothing
changes and the error names the files, for you to send it back. Accept merges
nothing while the task's agent is running, nor anything it cannot account for: in local mode, work in which the pre-PR guard
finds something set to `block`; with a forge, a branch holding commits the PR
does not have, or a PR whose head cannot be read. The task is done only once
the merge happened, not when it was only queued. A client
session does not get the tab unless `api_task_diff` is in
`dashboard.stakeholder_routes`.

When an agent needs a decision only you can make (a product choice, two
specs that disagree), it asks instead of guessing: the MCP
tool `orch_ask` blocks its task on the question and its options. The block
reaches your notification channels, and the run's summary names
`orch task answer --id ID`. That command prints the question with numbered
options; answer with `--option N` or in your own words, or from the task
page, where the question shows with one button per option. The task goes back
to todo and its next attempt reads the question and your answer under
"Operator notes". Never use it for a secret: questions and answers are kept in
the task's notes and sent to the model, so orch refuses one that looks like a
key or a token; set the secret where the project reads it instead. Clients
never see the question, only that the task is waiting on the team.

**System › Knowledge** lists the project's lessons (`.orch/knowledge/`) with
their area, source, task and date, filters them by area and source, and
searches them the way the MCP tool `orch_knowledge_search` does. Per lesson
it shows how many dispatch prompts carried it and, of the tasks those were for
that are done, how many finished on the first try — a lesson no prompt used,
or whose tasks still needed retries, is one to edit or delete. The local
operator adds, edits and deletes lessons there through the same function as
`orch knowledge add` / `rm`; each change is a `knowledge_edited` event, and
the file is yours to commit. **Curate now** runs
`orch knowledge curate` (#452): a dialog shows what the curation would do and
cost, and **Confirm** dispatches its one task in the background; the page then
links to that task, which the run shows like any other. One curation at a time. A client session never gets the page.

The dashboard speaks English, Spanish and Portuguese (Brazil). It starts in
your browser's language and falls back to English; the language button at the
bottom of the sidebar (or ⌘K → *Change language*) switches it and this browser
remembers the choice. `dashboard.language` in `config.yaml` is a different
setting: it picks what the **client** reads (client page, executive summary, PDF),
not the operator's screens. Commands, flags and config keys stay in English.

`--profile operator` (the default) shows everything: tasks, spend per
model, logs. `--profile stakeholder` — the client profile; the name is a
config alias — gates every data route behind the `--token` and an allow-list
of client-safe routes — no log lines, no
prompts, no per-model cost breakdown unless `dashboard.show_spend_to_stakeholder`
is on. See [`DASHBOARD-PROFILES.md`](DASHBOARD-PROFILES.md) for the access
model in full and [`DELIVERING-TO-STAKEHOLDERS.md`](DELIVERING-TO-STAKEHOLDERS.md)
for the client-facing walkthrough (executive summary, phase timeline, ETA,
blockers).

---

## 7. Inspect a run: status, tasks, events, logs

```bash
# One-screen summary: tasks by status, spend, last events, run summary
orch status

# Every task with status/routing/deps, filterable
orch tasks --status todo,in-progress
orch tasks --only 'F1.*'

# Event history for one task
orch events F1.1.T2 --tail 50

# That task's raw agent log
orch logs F1.1.T2 --tail 200
```

All four accept `--json` (except `logs`, which never had one in Python
either) for scripting, and share the project flags
(`--project-root`/`--project-id`/`--config`).

To watch a run instead of taking snapshots, `orch tui` keeps the same
picture live in the terminal: the task table with each task's elapsed time,
progress per phase, spend per provider, and the selected task's log as
steps. `↑`/`↓` (or `j`/`k`) select a task, `f` cycles the status filter,
`q` quits. It only reads, so it runs beside `orch run` in another terminal.

```bash
$ orch status --help
The quick check: task counts, costs, last events, run summary (--json for scripts)

Flags:
  -h, --help            help for status
      --json            Emit the raw snapshot as JSON
      --only string     Restrict task rows to ids matching this glob
      --status string   Comma-separated status filter (e.g. todo,in-progress)
```

---

## 8. Fix things by hand: task set, task-status, reset

```bash
# Move a task's status directly (illegal transitions exit 3)
orch task-status F1.1.T5 todo --note "re-queued after manual fix"

# Same thing, via the newer `task set` surface. There is no milestone flag:
# a milestone is a phase, and a task's phase lives in tasks.json
orch task set --id F1.1.T5 --status todo

# Route a task to another model: a model_router.yaml key, written to tasks.json
orch task set --id F1.1.T5 --model codex/gpt-5.4

# See which in-progress tasks look stuck, without touching anything
orch reset

# Actually revert them to todo
orch reset --requeue --only 'F1.*'
```

```bash
$ orch task set --help
Set a task's status, or its model

Flags:
  -h, --help            help for set
      --id string       Task ID, e.g. F1.1.T3
      --model string    Set the task's model in tasks.json: a model_router.yaml key, which names the backend
      --status string   Set the task status (e.g. done, in-progress, blocked)
```

`reset` reads the **real** runtime status from the state backend, not
`tasks.json`'s own (potentially stale) `status` field — a deliberate
difference from Python, documented in [`CLI.md`](CLI.md).

---

## 9. The model router

`model_router.yaml` maps a task's declared model to a backend CLI, its
`cli_model` name, and a cost tier.

**Using several AIs.** A task's `"model"` in `tasks.json` is a key of
`model_router.yaml`, and that entry names the CLI that runs it. Three
tasks, three CLIs:

```json
"tasks": [
  { "id": "T1", "model": "claude/sonnet", ... },
  { "id": "T2", "model": "codex/gpt-5.4", ... },
  { "id": "T3", "model": "gemini/gemini-2.5-flash", ... }
]
```

```yaml
# .orchestrator/model_router.yaml — orch init already writes these entries
claude/sonnet:
  backend: claude
  cli_model: sonnet
  tier: standard
  is_premium: false
codex/gpt-5.4:
  backend: codex
  cli_model: gpt-5.4
  tier: standard
  is_premium: false
gemini/gemini-2.5-flash:
  backend: gemini
  cli_model: gemini-2.5-flash
  tier: cheap
  is_premium: false
```

`orch router validate` checks that every task resolves to an entry, and
`orch doctor` that each CLI those entries name is installed.

**Reasoning effort.** A route's `effort:` sets how hard its CLI thinks.
`low`, `medium` and `high` work on every backend (codex, agy and muse pass
them on). codex routes also take the higher levels — `xhigh`, `max`, `ultra`
— that codex's model catalog (`~/.codex/models_cache.json`, written by codex
itself) lists for that model; without the catalog, or for a level the model
does not list, `orch validate` fails and names the levels that model takes.
The full matrix is in `docs/CONFIG.md`.

```yaml
codex/gpt-6-astra:
  backend: codex
  cli_model: gpt-6-astra
  tier: premium
  effort: xhigh
```

**Failover when a provider runs out of quota.** By default a rate-limited
task waits out `retry.rate_limit` and tries the same CLI again. Give its
route a `failover:` list of other route keys and the retry goes at once to
the first one whose provider still has quota, in the same worktree, so the
work done so far carries over. claude's own report that its window is
exhausted counts too. orch remembers the exhausted provider until its reset
(the time claude reports, else the rate-limit backoff), and the run's later
tasks on that route go straight to the failover. Spend, events and the
dashboard show the backend that actually ran. A key that is not a route
fails `orch validate`.

```yaml
claude/sonnet:
  backend: claude
  cli_model: sonnet
  tier: standard
  failover: [codex/gpt-5.4, gemini/gemini-2.5-flash]
```

**Small tasks.** A route with `task_size: small` is meant for small tasks. It
is for a model that carries out a well-defined task and does not plan, such
as an open-weight one. On that route `orch validate` prints advice for each task
that names more than 3 files or estimates over 1 h, and the task runs all
the same. The prompt of a small task carries its section of the spec, whole
and up to 8,000 characters, and tells the agent not to open the file. A
longer section stays in its file, and the agent is told to read only that
section. The CLI starts with skills off wherever it can: pi, codex, opencode
and claude turn off every skill; muse turns off only the ones it takes from
other CLIs; gemini, agy and acp have no switch that orch can use. A task that
needs a skill of the project belongs on a route without `task_size`. The full
table is in [`CONFIG.md`](CONFIG.md#model_routeryaml--the-routes).

```yaml
pi/qwen:
  backend: pi
  cli_model: ollama/qwen3-coder   # one that `pi --list-models` shows
  tier: cheap
  task_size: small
```

**When the model server is off.** A server that does not answer is not the
task's failure. `orch run` asks it before dispatching; while it does not answer,
the tasks of its routes wait, spend no attempt and are not handed to another
route, the other routes go on, and you get a notification. When it answers
again they are dispatched, with another notification. An attempt that dies
because of the server does not count against the task either. You start the
server, or fix its key; there is nothing to do in orch. The address is the
route's `server:`; a `pi` route with none takes it from pi's `models.json`, and
orch reads the address there, never the key. `server: none` turns the check off.

**When a small model cannot do its task.** It gets two tries (a failed local
verify or a failed attempt), then the task is handed to a stronger route. A
timeout hands it over at once; a rate limit or a permission error does not. The
target is the route's `escalation_model`, else `supervision.handover_to`, else
a Claude Sonnet route, else a Codex one. With none of them the task is blocked,
and the message says which of the two keys to set. The next agent works on what
the last one left. The task stays on its new route, even after a restart or
after you set it back to `todo`. One run hands over at most 3 tasks
(`supervision.max_handovers`; 0 is no cap): the next one is blocked, nothing
else starts, the running agents finish, the run ends `stuck` and you are
notified. A new `orch run` counts from zero.

```yaml
# config.yaml
supervision:
  handover_to: [claude/sonnet, codex/gpt-5.4]
```

**Sending a task back to its route.** Edit its model, to the small route's key
even if `tasks.json` still names it:

```bash
orch task edit --id F1.T3 --model pi/qwen
```

**A stuck agent.** An agent is stuck when it shows no sign of life for
`watch.stall_after_s` (10 minutes by default), or loops: it makes the same call
5 times with no file of its worktree changed in between. Running the tests,
editing and running them again is not a loop.

- On a small route orch stops that agent and hands the task over, keeping its
  work. Your webhook gets `task F1.T3 goes from pi/qwen to claude/sonnet: it
  went silent after 12m0s` (or `it was repeating the same call`) instead of
  "looks stuck", and `orch events F1.T3` shows `cut by orch: …` with what the
  agent was doing.
- orch does not stop an agent before its model has written anything, nor for
  silence with `watch.liveness: false`. On a route with its own `server` (a local
  model computes there, so the agent looks idle) it waits twice
  `stall_after_s`. In both cases the timeout still ends the attempt.
- An agent whose command only waits (ssh, a container, a remote job, a download
  outside its worktree) looks silent and is cut: for such a project raise
  `watch.stall_after_s` or turn `cut_stuck_small` off.
- The task is blocked instead, saying why, when there is no route to hand it
  to, at the hand-over limit, or when its work cannot be committed (the agent
  left a merge of its own half done; the worktree is kept).
- A task marked done or blocked while the agent ran stays so, and one whose
  model server is off waits for it.
- On any other route orch only tells you. To only be told for small routes too,
  set `supervision.cut_stuck_small: false`; with `watch.enabled: false` orch
  neither tells nor stops.

**Timeouts and red CI.** A timeout is not retried unless you write
`retry.timeout.max_attempts` (the first dispatch counts).

- A PR whose CI is red goes back to its agent with the failing logs, once by
  default. `retry.ci_failed.max_attempts` says how many times; unwritten,
  `vcs.ci_max_retries` does. `ci_failed.max_attempts: 0` sends nothing back,
  while `ci_max_retries: 0` still means once.
- Still red after that, the task is blocked. On a small route it is handed over
  instead, to the same PR with the CI logs, and the stronger route gets the
  same number of tries. With a limit of 0 it is blocked, not handed over.
- A PR that conflicts with its base is not a reason to hand over: the task
  stays on its route.
- A red or conflicting PR that cannot go back to its agent is blocked, so it
  does not hold the run open.

**Waiting instead of looking.** `orch wait` returns when something needs your
attention or the run ends, so a script or a chat agent does not have to poll:

```bash
orch run > run.log 2>&1 &
orch wait --json
```

It exits `0` when the run finished with nothing to do, `3` when something needs
attention (a question, a blocked task, a server that is off, a stuck agent),
`4` when the run ended any other way and `5` when `--timeout` passed. To wait
again, pass the `at` of the last result as `--since`, or it returns at once
with the same item. All flags and exit codes are in [`CLI.md`](CLI.md).

```bash
# Every task.model resolves to a router entry?
orch router validate

# Append inferred entries for anything unrouted, at a given tier
orch router add-missing --tier standard
orch router add-missing --yes   # skip the confirmation prompt
```

```bash
$ orch router --help
Inspect and maintain model_router.yaml

Available Commands:
  add-missing Append inferred model_router.yaml entries for every unrouted task model
  validate    Check that every task.model resolves to a model_router.yaml entry
```

`add-missing` shows the plan and asks `y/N` before writing, same as
Python — `--yes` is how a script opts out of the prompt (never
TTY-detection: an unattended `--mode auto` run must not silently pause on
stdin).

---

## 10. Inspecting config

```bash
orch config show
```

Prints the effective config — defaults merged with `config.yaml` and any
overrides — followed by where each value came from, and any keys in your
`config.yaml` that orch doesn't recognize (a good way to catch a typo'd
key silently doing nothing). Full key reference: [`CONFIG.md`](CONFIG.md).

```bash
$ orch config --help
Config helpers

Available Commands:
  show        Print the effective config, merged with defaults, and where each value came from
```

---

## 11. MCP — letting an agent drive orch directly

```bash
$ orch mcp --help
Serve orch's state to an MCP-capable agent over stdio.

Its tools read the project's tasks, run, budget, events and lessons;
report a task done or blocked, or ask the operator; and steer a task
on the operator's behalf. docs/MCP.md lists each one.

Speaks JSON-RPC on stdin/stdout; run it from an MCP client, not
from a terminal. See docs/MCP.md.
```

`orch init` already wrote a `.mcp.json` pointing at `orch mcp` — an
MCP-capable agent (Claude Code included) picks it up automatically from
the project root. There is no Python equivalent; see [`MCP.md`](MCP.md)
for the full tool list and the illegal-transition error shape (it names
every status the task may legally move to next, since the caller is a
model that can retry).

---

## 12. Installing orch's skills

```bash
$ orch install-skills --help
Install orch's skills (the orch manual, the planning pipeline, TDD, E2E) into claude, codex, opencode or cursor

Flags:
      --all              Install every embedded skill (default when --skill is omitted)
      --dry-run          Show what would be installed without writing anything
      --force            Overwrite an already-installed skill of the same name
  -h, --help             help for install-skills
      --path string      Claude target install directory (default: ~/.claude/skills)
      --skill strings    Install only this skill (repeatable); default is --all
      --target strings   Agent(s) to install into: claude, codex, opencode, cursor (repeatable) (default [claude])
```

```bash
orch install-skills                          # into ~/.claude/skills, --all
orch install-skills --target codex --target opencode
orch install-skills --dry-run                # preview first
```

`--target claude` writes real skill directories under `~/.claude/skills`.
`--target codex` writes the same skill directories under codex's own
`$CODEX_HOME/skills` (`~/.codex/skills` when `CODEX_HOME` is unset), which
codex discovers. `opencode` gets a clearly-delimited,
idempotently-replaceable section appended to the project's `AGENTS.md`
instead; `cursor` gets a `.cursor/rules/<name>.mdc`
file. Nine skills ship embedded in the binary: `orch-tdd`, how an agent
works a task test-first (red, green, clean); `orch-e2e`, how an agent
explores a running app in a browser and leaves Playwright specs; and `orch`,
the operating
manual for an agent working inside a project, and the planning pipeline —
`orch-plan` runs `orch-prd` (idea → `docs/prd/`), `orch-arch`
(→ `docs/arch/`), `orch-spec` (→ `specs/`, in the exact format
`orch atomize` parses) and `orch-tasks` (→ `tasks.json` via
`orch atomize --apply`), stopping for you after each document and before
anything is applied. On a repository that already has code, `orch-plan` first
runs `orch-discover` (→ `docs/arch/000-discovery.md`): what the code is, every
claim citing its file, with the tracked secrets, the boot-time side effects
and the questions for the client, and then proposes `gate.critical_paths`,
`guard.protected_paths`, rules and `verify.commands`, applying only the ones
you confirm. The dashboard's System › Skills page has a **How it works** tab
that walks these steps — each skill, what it reads and writes, the command
that starts it — and flags the ones no CLI has installed yet.

---

## 13. When something fails

### Run `orch doctor` first

```bash
$ orch doctor --help
Environment preflight — provider CLIs, VCS, worktrees, budget config, SQLite

Flags:
  -h, --help   help for doctor
      --json   Emit the full doctor report as JSON on stdout
```

```bash
orch doctor
```

Checks: provider CLIs referenced by `tasks.json`+`model_router.yaml`
actually on `PATH`, routing completeness, budget preset sanity, orphaned
git worktrees, VCS readiness (repo/remote/auth), whether `.mcp.json`
exists, and SQLite health. Same exit-code convention as `validate`: `0`
clean, `1` warnings only, `2` at least one error.

Each CLI's login is checked where the CLI can say so for free:
`claude auth status`, `codex login status` and `opencode auth list` read the
local credentials (no token spent, no model called), and not logged in is an
error naming the login command. gemini, agy, muse and pi have no such
command: their `backend.<cli>.auth` line is a `skip` that says the login was
not checked and how to check it by hand — run that before the first `orch run`.

It is also a **readiness report**, in five sections — Config (config,
router, tasks.json, models), Backends, Tasks, Permissions, Environment — and
it ends on a verdict: ``Ready to `orch run`.`` or the first thing in the way.
Tasks says which tasks `orch run` would dispatch now and lists the `backlog`
tasks whose dependencies are done, with `orch task-status <id> todo` for each.
Permissions has one `<cli>.permissions` check per CLI the project uses: can
its agent report a task done (claude's and agy's rules, codex's `--add-dir`
grant of the state directory). `orch doctor --json` carries each check's
`section` and the `verdict`.

### Task blocked

1. `orch logs <task-id> --tail 100` — read the agent's own output
2. `orch events <task-id>` — see what orch itself recorded (dispatch,
   fail, retry, budget_pause…)
3. Fix the spec or the code by hand
4. `orch task-status <task-id> todo --note "..."` to re-queue it
5. `orch run` again — it only picks up `todo` tasks

### `orch` won't start — exit 1, project layout error

`tasks.json` or `.orchestrator/config.yaml` is missing or unreadable.
`orch init --force` if it's meant to be a real project, or check
`orch doctor --json`'s `config.parse`/`router.parse` entries for the
parse error itself.

### `orch validate` / `orch doctor` exit 2

At least one error-severity finding — read the human output (or `--json`)
for which check failed and why; both commands print every check they ran,
not just the failing ones.

### An illegal status transition — exit 3

`task-status`/`task set --status` refuse a transition the state machine
doesn't allow (e.g. `done` → `todo` directly). The error names the
task's current status.

---

## 14. Updating orch

```bash
# Re-run the installer — it always fetches the latest v* (non -py) release
curl -fsSL https://raw.githubusercontent.com/Guria-Studio/orch/main/scripts/install.sh | sh

# or: orch upgrade

# Verify
orch --version
```

Both ask GitHub which release is the latest, and GitHub allows 60 such
requests an hour without an account, counted per internet connection: every
machine on your network shares them. When they are used up, `orch upgrade` says
when the limit renews. Naming a version does not ask:

```bash
curl -fsSL https://raw.githubusercontent.com/Guria-Studio/orch/main/scripts/install.sh | sh -s -- vX.Y.Z   # a version from the Releases page
```

A copy the desktop app installed (under `~/.orch/bin/`) is updated by the app,
not by `orch upgrade`: update the app on your computer, then connect to that
machine from it.

**The Mac app updates itself.** About once a day it looks for a new release. It
downloads a newer version in the background, checks it, and installs it when you
quit the app. Closing the window is not quitting. Logging out, restarting or
shutting down the Mac installs nothing: the update waits for the next time you
quit. It has to be in a folder your user can change, such as Applications, and
not run from the disk image. To turn this off, use *Settings > General >
Updates > Download updates automatically*: then nothing is downloaded or
installed until you ask. *Update check* in the same place turns off the check
too. v0.42.0 is the last version you install by hand: download its DMG from the
Releases page and drag orch to Applications.

Upgrading the binary never touches a project's own
`.orchestrator/config.yaml`, `model_router.yaml`, or `budgets.yaml` — if
you want a new default into an existing project, run `orch init --force`
there and diff before you commit (it overwrites your project's own
tuning, so don't do it blindly).

---

## 15. Features by layer

Every command orch has, grouped by who needs it and what for. The core is the
path this manual walks; the other layers are there when you need them, and
none of them is required to start. [`CLI.md`](CLI.md) has every flag.

**Core — agents as a team, a page for your client**

| Command | What it is for |
|---|---|
| `orch start "idea"` | The first command: sets the project up, plans the idea with claude or codex, estimates it and runs the first tasks ([§2](#2-create-a-new-project)). |
| `orch run` | Dispatches every ready task to its agent in parallel, each in its own worktree and PR, checked before the push, with CI watched ([§5](#5-run--dispatch-tasks-to-ai-agents)). |
| `orch dashboard` | Your screen: the agents at work, what needs you, each task's diff to accept or send back, and the Share button for a live client link ([§6](#6-open-the-dashboard)). |
| `orch publish` | Writes the client page as a static site, to a folder or a `gh-pages` branch (`--watch` keeps it current). |
| The client page | What your client opens: progress by phase, blockers in plain words, the estimated finish. Live behind a token, or published. |

**Agencies — several clients at once**

| Command | What it is for |
|---|---|
| `orch dashboard --portfolio "$HOME/clients/*"` | Every client project in one dashboard, so you see which one needs you without switching folders. |
| `orch cloud setup` + `orch publish --to cloud` | Hosts each client page on a Cloudflare Worker in your own account, with a stable link that works while your machine is off ([`CLOUD.md`](CLOUD.md)). |
| `orch report pdf` | The client page as a one-page A4 PDF, to attach to an email or an invoice. |
| `orch notify digest` | The executive summary and each phase's progress, printed or sent to Slack/Discord (`--send`); cron it for a weekly update. |
| `presentation.branding` | Your agency's name, logo and colour on the client page and the PDF instead of orch's ([`CONFIG.md`](CONFIG.md)). |

**Integrations — the tools your client already uses**

| Command | What it is for |
|---|---|
| `orch sync issues` | Turns the client's labelled GitHub issues into tasks (`gh-<number>`), adding only what is new on each run. |
| `orch atomize --from-issues label:orch --model M` | Turns each open GitHub issue the search matches into a spec (`specs/issue-<n>-<slug>.md`) and its tasks; preview by default, `--apply` writes. A re-run imports nothing twice. The task's PR closes the issue on merge (`Closes`); with `vcs.provider: local` orch closes it with a comment once its last task lands. |
| `orch atomize --from spec-kit --model M` (or `--from openspec`) | Turns each spec-kit feature's `specs/<feature>/tasks.md` (or each OpenSpec change's `openspec/changes/<change>/tasks.md`) into a spec, `specs/speckit-<feature>.md` / `specs/openspec-<change>.md`, and its tasks: phases, `[P]` runs and `depends on` become dependencies, checked tasks are left out. Preview by default, `--apply` writes; a re-run with an unchanged `tasks.md` changes nothing ([`SPEC-IMPORT.md`](SPEC-IMPORT.md)). |
| `orch export clickup` | Mirrors the plan into a ClickUp Folder for a client who tracks work there; re-run it and statuses follow. |
| `orch export multica` | Creates the plan as Multica issues, one parent per phase. |
| `orch ci setup` / `ci review` / `ci usage` | Writes the CI pipeline the repository calls for, runs an AI review of each PR inside CI, and adds up the billed Actions minutes. |
| `orch mcp` | Lets an MCP-capable agent read and move orch's tasks as tools ([§11](#11-mcp--letting-an-agent-drive-orch-directly)). |

**Advanced — tuning and repair**

| Command | What it is for |
|---|---|
| `orch bench` | Runs the same project on each provider and compares done tasks, time and spend (real agents, capped by `--max-usd`). |
| `orch router suggest` / `router refresh` | Which route has worked for which kind of task, with cheaper or stronger suggestions; routes for models your CLIs gained ([§9](#9-the-model-router)). |
| `orch knowledge curate` / `knowledge stats` | Merges and prunes the lessons agents wrote, as a PR; measures first-try success before and since the first lesson. |
| `orch provider disable` / `enable` | Pauses a provider while it misbehaves; its tasks wait instead of failing. |
| `orch budget set` | Changes a provider's token budget, window, threshold or source (`tokens` / `provider`) without editing YAML. |
| `orch budget show` | Each provider's window, what decides it (this project's tokens or the plan's reported quota) and when it resets. |
| `orch task salvage` | Accepts work an earlier attempt committed but never published, without running the agent again. |
| `orch reset` | Finds tasks stuck in progress after a crash, and requeues them with `--requeue` ([§8](#8-fix-things-by-hand-task-set-task-status-reset)). |
| `orch dashboard token` | Rotates or inspects the token a client link needs. |
| `orch config show` / `set` / `unset` | The effective config and where each value came from; edit keys keeping the file's comments ([§10](#10-inspecting-config)). |
| `orch findings` | The queue of bug reports agents wrote about orch itself; read each, then send or dismiss it. |
| `orch upgrade` | Installs the latest release over this binary, checksum-verified ([§14](#14-updating-orch)). |
| `orch claude-permissions` / `agy-permissions` | Adds the rules those CLIs need before their agents can report a task done; claude's also adds those for the programs the project's checks run. |

---

## Python legacy

The pre-rewrite `orch` — the FastAPI dashboard, `pipx install orch`, the
full sprint history this Go binary is replacing feature-by-feature — is
frozen on the `python-legacy` branch, tagged **`v0.11.0-py`**. It still
installs and runs exactly as documented in that tag's own manual:

```bash
git checkout v0.11.0-py
pipx install .
```

or

```bash
pipx install git+https://github.com/Guria-Studio/orch.git@v0.11.0-py
```

No new features land on that line — only the Go binary moves forward. See
[`RELEASING.md`](RELEASING.md) for why the two lines share one tag
namespace, split by a `-py` suffix rather than a separate branch prefix.

---

## References

- Full CLI flag reference, parity notes with Python: [`CLI.md`](CLI.md)
- Config keys: [`CONFIG.md`](CONFIG.md)
- Spec markdown format: [`SPEC-FORMAT.md`](SPEC-FORMAT.md)
- MCP server / tools: [`MCP.md`](MCP.md)
- Dashboard access model: [`DASHBOARD-PROFILES.md`](DASHBOARD-PROFILES.md)
- Sharing the client page: [`DELIVERING-TO-STAKEHOLDERS.md`](DELIVERING-TO-STAKEHOLDERS.md)
- Release process / tag scheme: [`RELEASING.md`](RELEASING.md)

## Feedback

This manual is a living doc, updated in the same PR that lands a new
subcommand. If you hit a case that isn't covered, open an issue at
<https://github.com/Guria-Studio/orch/issues> or send a PR with the
missing section.
