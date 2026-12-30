# `config.yaml` reference

Every key orch reads, what it does, and what happens to the keys it no longer
reads.

This documents the **Go** loader (`internal/config`). The Python loader
accepts a superset — see "Keys that are ignored" for the difference and why
it is a warning rather than an error.

The file lives at `.orchestrator/config.yaml` in the project root. Every key
is optional: a project with no config at all gets the defaults below, which is
what `orch init` produces when you pick no template.

---

## Where values come from

Last wins:

1. the defaults in this document
2. `.orchestrator/config.yaml`
3. `dashboard.yaml` at the project root, deep-merged — a compatibility path
   for projects scaffolded before H-2. `orch init` no longer writes one.

`orch config show` prints the effective values **and the files they came
from**, which is the fastest way to answer "why is orch doing that?". A credential
that is set prints as `(set)`.

`orch config set` and the dashboard's Settings page edit the file in place:
comments, key order and the keys they do not touch stay, and so do blank lines,
except in a file where putting them back would change a value written over
several lines; it is then written without them.

> **Duplicate keys.** YAML allows the same key twice; the last one silently
> replaces the first, taking its whole subtree with it. orch matches that
> behaviour — its own packaged config had a duplicate `dashboard:` for
> several releases — but **warns** when it sees one. If a value you edited
> seems to have no effect, check for a second definition further down.

---

## Keys

### `concurrency`

How many dispatches may be in flight.

```yaml
concurrency:
  global_max: 6          # hard ceiling across every backend
  per_provider:          # second gate, per backend name
    claude: 3
    codex: 2
    opencode: 3
  per_file: 0            # cap per declared file; 0 = off
```

### `spec_root`

```yaml
spec_root: specs         # default
```

Joined to each task's `specRef` to build the `Spec ref (READ FIRST):` line of
the dispatch prompt. A task with `specRef: f0.md` under the default gets
`specs/f0.md`. Point it at wherever your specs live — `docs/specs`, `sdd/`,
whatever.

Before a dispatch, orch looks for the spec where the agent will run (#341,
#342). In worktree mode, a spec the project has and the task's worktree does
not — never committed and pushed to `base_branch` — blocks the task with
`spec_missing: …`; push it, then `orch task-status <id> todo`. A spec that is
nowhere, or has no heading for the ref's `#anchor`, dispatches with a prompt
that says so. `orch atomize` warns about unpushed specs and `orch validate`
reports every dangling `specRef` as a `spec.missing` warning.

A spec, a review checklist or a knowledge rule goes into what a provider is
sent. orch never reads one from `.git` or from a secret file (`.env` files
other than templates, private keys, credential files). A path you wrote that
leaves the repository (`verify.checklist: ../x`, `spec_root: ../shared`, a
`specRef`) is followed, from your own checkout. A symbolic link that leaves
the repository is followed when it is yours: the base branch has it, or your
own checkout holds it untracked (a `specs` folder linked to your notes, say).
It is refused when the task added or changed it; without
`dispatch.worktree_mode`, a link you committed and have not pushed to the base
counts as the task's. So does a link in a task's worktree where git cannot say
(a broken or replaced `.git`, a base that is not there); in your own checkout a
base that is not there is compared with `HEAD`. `orch ci review` run by hand
refuses a checklist that is a link out of the repository. What a review goes
without is in its record (`brief_left_out`); what a task's prompt goes without
is a
`warning:` in the run's output. Spec titles in reports and exports, and the
lesson lists of the CLI and the dashboard, are sent nowhere and read as they
are.

### `state`

```yaml
state:
  backend: sqlite        # the only value
  sqlite_path: null      # relative to the state dir, or absolute
```

`sqlite_path` empty means `<state dir>/orch.db`.

> **Upgrading, with a `%` and two hex digits in the path** (`50%20off`): an
> older orch decoded them, so the project in `50%20off` kept its state in the
> database of the one in `50 off`, if there was such a folder. orch now opens
> the path as written, where that project has no history: its finished tasks
> read `todo`. It is the same for a folder above the project, for `sqlite_path`
> and for `--project-id`. To keep the state, stop orch and copy `orch.db` (and
> `orch.db-wal`, if there is one) from the decoded path over the new one.

> **`backend: file` is an error.** The JSONL backend was removed. orch refuses
> to start rather than open an empty database and report a project with no
> history. Run `orch migrate` to import the JSONL, then drop the key.

### `dispatch`

```yaml
dispatch:
  worktree_mode: true    # each task runs in its own git worktree
  base_branch: main
  worktree_setup: ""     # e.g. "pnpm install --frozen-lockfile"
  isolate_compose: true  # each task gets its own docker compose project
  tdd: false             # agents work test-first
  sandbox: false         # confine each agent to its worktree (Linux, Landlock)
  sandbox_allow: []      # extra read-write paths for a sandboxed agent
  min_free_disk_mb: 2048 # what `orch init` writes; absent = 0, never hold
  min_free_mem_mb: 1024  # what `orch init` writes; absent = 0, never hold
  unestimated_timeout_m: 60 # timeout of a task with no estimateHours; absent = 60
```

**`sandbox`** (default `false`, Go only, #481) confines every dispatched task
agent's filesystem access with [Landlock](https://docs.kernel.org/userspace-api/landlock.html),
so a prompt injected through a spec, an issue or a fetched page cannot read
`~/.ssh`, another project or another task's worktree, nor write outside its
own. orch spawns the CLI through a hidden launcher, `orch sandbox-exec --rw …
--ro … -- <cli> <args>`, which restricts itself and then execs the CLI in its
place; the restriction is inherited by everything the agent runs and cannot be
lifted. What the agent may touch:

- **read-write**: its worktree, the project's database directory (`orch done`
  writes `orch.db`), in the git common directory only what a commit writes
  (`objects`, `refs`, `logs`, `lfs`, `reftable` and the task's own
  `worktrees/<id>`, with no new symbolic links in them), `/tmp`, `/var/tmp`,
  `$TMPDIR`, `/proc`, `/dev/null`, `/dev/zero`, `/dev/full`, `/dev/tty`,
  `/dev/pts`, `/dev/shm`, `~/.cache`, `~/.npm`, every `sandbox_allow` entry,
  and the dispatched CLI's own config and session state — only that CLI's:

  | CLI | read-write in `$HOME` |
  |---|---|
  | claude | `~/.claude`, `~/.claude.json` |
  | codex | `~/.codex` |
  | opencode | `~/.config/opencode`, `~/.local/share/opencode`, `~/.local/state/opencode` |
  | gemini, agy | `~/.gemini` |
  | muse | `~/.local/share/muse`, `~/.config/muse` |
  | pi | `~/.pi` |

- **read-only** (and executable): `/usr`, `/bin`, `/sbin`, `/lib*`, `/etc`,
  `/opt`, `/sys`, `/run`, `/dev`, `/nix`, `/snap`, `/home/linuxbrew`, the rest
  of the git common directory (its `config`, `hooks`, `info`), the
  project root (config, `.claude/settings.json`), the prompt's directory, the
  directory of the `orch` binary, `~/.gitconfig`, `~/.config/git`, `~/.agents`,
  `~/.local`, `~/go`, every directory on `PATH`, and the parent of each one
  named `bin` (where nvm's or Homebrew's `lib/` lives).
- **everything else is denied**, notably the rest of `$HOME`. A path that is
  `$HOME` itself or above it is never added, so `~/bin` on `PATH` opens
  `~/bin` and not the home directory. Nothing opens `~/.orch/run` (it holds
  the workspace daemon's token), your [personal files](#personal-files), such
  as `~/.orch/approvals.json` and `~/.orch/hooks.yaml`, or a symlink that
  leads to them: not `sandbox_allow`, not `PATH`.

**Before a run.** `orch run` refuses to start unless, in a git repository,
every task works in a worktree (`worktree_mode`) and the git directory is not
under a path the agent writes anyway (`/tmp`, `$TMPDIR`, `~/.cache`, a
`sandbox_allow` entry). `orch doctor` (`sandbox.git`) says which one fails.

**The agent's git.** Git's configuration is not the agent's to write. Commit,
amend, add, merge, rebase, cherry-pick, stash, creating and switching branches,
fetch and push work. These do not: deleting or renaming a branch or a tag
(`fetch --prune` with something to delete included), `git config`, adding a
remote, recording an upstream (`push -u`), `gc`, `worktree add`,
`sparse-checkout`, adding or initialising a submodule, and recording a `rerere`
resolution. Git may print `Unable to create '…/packed-refs.lock'` after a
command that did work. The agent runs with `gc.auto=0` and
`maintenance.auto=false` (your own `GIT_CONFIG_*` variables are kept). When it
ends, orch removes the `CHERRY_PICK_HEAD` and the like that a finished rebase
or cherry-pick could not.

**orch's git in a task's worktree** is more careful than without the sandbox:

- A relative `core.hooksPath` (husky's `.husky/_`) is taken from your checkout,
  not from the agent's worktree.
- It does not go into a submodule or a nested repository, so **uncommitted work
  inside a submodule is neither collected nor shown in a diff**.
- A task whose submodule is not at its recorded commit blocks. If the task
  moved it, `git add` it; if the base moved it, run `git submodule update`.
- A task blocks, with its work left in place, when its `.git` file, its
  `worktrees/<id>` folder or its `config.worktree` is not what git and orch
  made, git would write there through a symbolic link, or its `.gitmodules`
  is not a regular file.
- A local land moves the base branch only when it is checked out in the
  project's folder or nowhere, and only that folder is checked for uncommitted
  changes.
- `git replace` refs are ignored, so they change neither what you review nor
  what lands. The programs orch starts, your scripts included, get
  `GIT_NO_REPLACE_OBJECTS=1`.

**Partial clones.** Where orch's git only reads, it does not fetch: **a review,
a diff or a local land that needs an object you do not have yet fails**. Fetch it
with your own git first, or use a full clone.

**Other things orch does not do with the sandbox on:**

- It does not run `worktree_setup` again when a base merge changes a lockfile,
  so dependencies may be old. The run's log says so.
- It does not write a draft lesson, remove an old `verify.e2e_report` or read
  E2E attachments through a link that leaves the worktree.

`orch dashboard` and `orch mcp` read the setting when they start: restart them
after you turn the sandbox on. A dashboard with several projects applies the
sandbox's git settings to all of them once one has it on.

**The desktop app and a server's daemon run no git in a task's folder** of a
project with the sandbox on. The task's diff shows its branch, not the live
changes, and the git panel shows one sentence, so you cannot stage, commit or
discard there. Search and the file list show ignored files in that folder too.
Terminals and agent sessions you open there run their own git, which orch does
not control. The app and the daemon read the project's
`.orchestrator/config.yaml`, and treat one that does not load as sandboxed. A
run that turns the sandbox on only in another file (`--config`) is not seen.

- **After you turn the sandbox off**, orch, the app and the daemon run git in a
  folder a sandboxed task left, with no check. Look at it, or delete it, first.
- **An older app with a newer daemon** shows the daemon's refusal in English.
- **A newer app with an older daemon** gets no refusal. Update the daemon.

**What the sandbox does not cover.** It protects your machine, not orch's
review steps:

- `verify.commands`, `worktree_setup` and git hooks run your project's scripts
  as you, unconfined, and an agent can edit the scripts they call. So can a
  relative filter or merge driver in the repository's own configuration.
- A child process that started a session of its own outlives the agent, and can
  change a file between orch checking it and git using it.
- The agent writes refs, `main` and `origin/main` among them. In a local
  project, what a review compares against and what has landed are not proof
  against the agent.
- Another task's agent can still move a ref between orch checking it and
  pushing it.

**`sandbox_allow`** lists extra paths a sandboxed agent may read and write
(`~/` is `$HOME`): a hook in your `~/.claude/settings.json` that runs a script
from elsewhere, a tool that keeps state outside the dirs above. A denied access
shows in the task's log as the tool's own `Permission denied`.

**ACP agents under the sandbox.** A route on backend [`acp`](#acp--new) gets no
agent folder from the table above: orch does not know where an ACP agent keeps
its state, so list those folders in `sandbox_allow`. A listed folder that does
not exist is skipped, so create it before the run; the same goes for `~/.npm`
(agents started through `npx`) and `~/.cache`. An agent that cannot write what
it needs stops and its task blocks; it is not run outside the sandbox. With
opencode you see `acp: the agent closed its output`, and the cause (`EACCES`,
`Permission denied`) is in the task's log.

What was tried, with opencode started through `npx`:

```bash
mkdir -p ~/.npm ~/.cache ~/.config/opencode ~/.local/share/opencode ~/.local/state/opencode
```

```yaml
dispatch:
  sandbox: true
  sandbox_allow:
    - ~/.config/opencode
    - ~/.local/share/opencode
    - ~/.local/state/opencode
```

`codex-acp` was blocked without its folder listed (no run with it listed was
tried), and `claude-agent-acp` was only tried up to its login. Other agents were
not tried under the sandbox.

It needs Linux 5.19 or newer (Landlock ABI 2) with `landlock` in the kernel's
`lsm=` list, as Ubuntu 24.04's kernel has (22.04's 5.15 is ABI 1). orch uses the newest rules the
kernel knows and degrades to the subset an older ABI enforces (best effort);
ABI 1 is refused because it cannot let git rename an object into place. Kernels
5.19 to 6.1 (ABI 2) do not control truncation: there the agent cannot write the
read-only paths, git's configuration included, but can empty a file in them.
With
`sandbox: true` on a machine that cannot enforce it — macOS, Windows, an older
or Landlock-less kernel — **`orch run` refuses to start** rather than run the
agents unconfined, and `orch doctor` says why (`sandbox.landlock`).

Limits: only the filesystem is confined. The network is not restricted, nor
connecting to UNIX sockets (an agent can still reach `docker.sock`, or an
`ssh-agent` through `SSH_AUTH_SOCK`, though it cannot read the keys). `refs` is
writable, so an agent can rewrite other branches.
`sudo` and setuid programs stop working (Landlock sets `no_new_privs`). Only
task agents are confined; the `verify` reviewer, `orch report summary --ai`
and `orch ci` run as before.

**`tdd`** (default `false`, Go only) makes every task test-first. The
dispatch prompt gains one constraint: write each acceptance criterion's test
with the repository's own framework, see it fail for the expected reason, then
write the least code that makes it pass, and name the tests in the done note.
That is the `orch-tdd` skill (`orch install-skills`) in four lines, so it
reaches agents that never installed it. With [`verify`](#verify--new) on, a
change that touches no test file is sent back to its agent before anything
runs (a [dependency's test](#dependencies-review) does not count). A test file is one named the way its ecosystem names tests
(`*_test.go`, `*.test.ts`, `*.spec.tsx`, `test_*.py`, `*Test.java`, …) or
under a `tests/`, `test/`, `__tests__/` or `spec/` directory. A change made
only of documentation needs no test (the other checks and the review still
run): a README, changelog, license, notice, contributing, code of conduct,
security or authors file; other `.md`, `.markdown`, `.rst` or `.adoc` files at
the repository root or under `docs/` or `doc/`; and images under those two. It
never counts a file under a dot, `testdata/`, `fixtures/`, `golden/`,
`prompts/`, `skills/`, `templates/` or `content/` directory, `AGENTS.md`,
`CLAUDE.md`, `GEMINI.md`, `SKILL.md`, `.mdx`, or a `.txt` with another name
(`requirements.txt`). Off, the prompt is unchanged.

**`worktree_setup`** is a shell command orch runs inside each fresh worktree
before the agent starts, and again when a CI retry recreates it. A worktree is
a clean checkout with no `node_modules` or `.venv`, so without it every
agent's first test run fails and the agent has to install from the lockfile on
its own (#324). Use the command your CI installs with: `pnpm install
--frozen-lockfile`, `npm ci`, `uv sync --frozen`, `go mod download`. It runs
with `sh -c` in the worktree, for at most 10 minutes; a non-zero exit blocks
the task with the tail of its output, and the worktree is removed. Empty (the
default) runs nothing. Go only.

It runs once more when orch merges the base into a task's worktree and the
merge changes a lockfile (`pnpm-lock.yaml`, `package-lock.json`,
`npm-shrinkwrap.json`, `yarn.lock`, `bun.lock`, `bun.lockb`, `uv.lock`,
`poetry.lock`, `Pipfile.lock`, `Gemfile.lock`, `composer.lock`, at any depth):
another task added a dependency, and the verify after the merge would
otherwise fail on the missing module, not on the agent's work. A failure
there keeps the merge, logs the command's output as a warning, and leaves the
verify to report what is missing. The command must be safe to run twice. It
runs with the task's own `COMPOSE_PROJECT_NAME` and `ORCH_TASK_SLOT`, so only
for a worktree created in this run: one orch found from an earlier run, or
recreated for a CI retry, is left as it is, with a warning in the run log.

**`min_free_disk_mb`** (Go only, #497) holds back a new dispatch, in worktree
mode, while the disk holding the project has less free space than this many
MB. Each worktree is a full checkout with its own dependencies and build
output, so several tasks in parallel can fill a disk mid-task and fail it with
`No space left on device`. A held task waits like one over its budget: the run
log says so once (`deferred: low disk space`, with `free_mb`), a stalled run's
warning names it (`low-disk`), and it is dispatched as soon as space is back,
for instance when finished tasks have their worktrees removed. Running tasks
are never stopped. `orch init` writes `2048`; a config without the key gets
`0`, which never holds a dispatch, so an existing project behaves as before.

**`min_free_mem_mb`** (Go only) holds back a new dispatch while the machine has
less available memory than this many MB: on Linux the smaller of
`MemAvailable` in `/proc/meminfo` and the headroom (limit minus usage) of
orch's cgroup and every limited ancestor — a container's or a systemd slice's
limit binds however much the host has free; cgroup v2 and v1 — or on macOS the free, inactive, speculative and purgeable
pages `vm_stat` reports. It is the agents that fill memory — a running agent
CLI holds hundreds of MB, orch itself a few dozen — and the runs of several
projects on one machine add up, so the check reads the whole machine and
protects every project on it. A held task waits like one over its budget (the
run log says `deferred: low memory` once, with `free_mb`; a stalled run's
warning names `low-memory`) and goes when memory is back. Running tasks are
never stopped. Memory that cannot be read, or another platform, dispatches.
`orch init` writes `1024`; a config without the key gets `0`, which never
holds a dispatch.

**`unestimated_timeout_m`** (default `60`, Go only, #529) is the timeout, in
minutes, of a task with no `estimateHours`: every task `orch sync issues`
creates, and any task whose estimate is 0. It replaces the 60-second floor such
a task used to get, which killed it in its first minute. A task with an
estimate keeps `estimateHours × default_timeout_multiplier`.

A timeout is not retried unless `retry.timeout.max_attempts` is written, since a
hung agent would only hang again. The one other exception: when the agent's log was still growing as the timeout fired (written
in the last quarter of the timeout, at most the last two minutes), the agent
was working rather than hung, and the task gets one more attempt with twice the
time. That happens once per task and run.

**`isolate_compose`** (default `true`, Go only) gives each dispatched task its
own docker compose project. Parallel tasks run in sibling worktrees of one
repository, and with a fixed top-level `name:` in the compose file every one
of them used the same project: one task's `docker compose up` recreated the
containers another was testing against, and its `down` removed them (#343).
With it on, orch sets `COMPOSE_PROJECT_NAME=<project>-<task-id>` (lowercased,
anything but `a-z0-9_-` turned into `-`, so `usebot` / `F1.T2` is
`usebot-f1-t2`) in the agent's environment and in `worktree_setup`'s,
replacing any value your shell exported. It beats a top-level `name:`; only
`-p` beats it, so the dispatch prompt gains one line telling the agent its
project, not to pass `-p`/`--project-name`, and not to stop or remove another
compose project's containers. Off, orch leaves `COMPOSE_PROJECT_NAME` and the
prompt alone.

Everything `orch run` starts (agents, reviewers, your commands and hooks) gets
**`ORCH_IN_RUN`**: a `todo` typed from there is not a person's reset (`task-status`
in `docs/CLI.md`).

Every task, isolated or not, also gets **`ORCH_TASK_ID`** and
**`ORCH_TASK_SLOT`**: a small integer (1, 2, …) no other task running in the
same `orch run` holds, the lowest free one, given back when the task finishes.
A project name does not stop two tasks from binding the same host port, and
orch does not rewrite compose files, so the convention for published ports is
a variable with a default, set per task from the slot:

```yaml
# docker-compose.yml
services:
  api:
    ports:
      - "${API_PORT:-3001}:3001"   # 3001 in your own checkout
```

```yaml
# .orchestrator/config.yaml — compose reads .env from the project directory;
# keep .env gitignored, or orch's auto-commit picks it up.
dispatch:
  worktree_setup: >-
    pnpm install --frozen-lockfile &&
    echo "API_PORT=$((3001 + ORCH_TASK_SLOT))" >> .env
```

Slot 1 is the first task, so the base port stays your own stack's. `orch
doctor` warns (`compose.isolation`) about compose files at the root or one
directory down that set a fixed `name:` or publish a fixed host port.

With `worktree_mode` on and no git repo — or no remote — orch **degrades and
says so** rather than failing: see `orch doctor`. With no remote and
`vcs.provider: github`, each task's work stays on its local `orch/<task-id>`
branch and nothing reaches the base; `vcs.provider: local` merges it in (see
`vcs` below).

**Where worktrees live.** Each task gets `<project>.worktrees/<task-id>/`, a
directory *next to* the project, on branch `orch/<task-id>`:
`/work/usebot` dispatches into `/work/usebot.worktrees/F1.T1`. Not inside the
checkout, because Node, TypeScript and pnpm look for `node_modules` and
`pnpm-workspace.yaml` in every ancestor directory, and a worktree under the
project found the project's own (#249). So the project's parent directory must
be writable, and a project at the filesystem root or one whose name ends in
`.worktrees` is refused: move it, or turn `worktree_mode` off.

- A dispatched agent gets `ORCH_PROJECT_ROOT` and `ORCH_PROJECT_ID` in its
  environment, so every `orch` it runs (`orch mcp`, the task scripts) reaches
  the project's database rather than bootstrapping one in the worktree. Running
  `orch` yourself from inside `<project>.worktrees/<task-id>/` also resolves
  the project, as long as it holds `.orchestrator/`.
- A task's worktree starts from the remote's `base_branch` (freshly fetched)
  plus the branch `orch/<dep>` of every dependency the base does not contain
  yet, since a dependency is done as soon as its agent says so, usually before
  its PR merges (#322). A dependency whose work is already in the base is not
  merged again (#345): its PR is merged, its branch is gone from the remote
  (deleted after the merge — its local copy is not used instead), or the base
  contains its tip. Each skip is logged at INFO. A dependency branch that
  conflicts with the base otherwise blocks the task at dispatch, naming the
  dependency: resolve its PR, then `orch task-status <id> todo` to retry.
- A branch `orch/<task-id>` left by an earlier attempt is deleted before the
  new worktree is made, logged at INFO, once no worktree has it checked out
  (one whose directory was deleted by hand is pruned first). If a worktree that
  still exists has it checked out — most likely another `orch run` — the task
  blocks with a reason naming that path (#345).
- Worktrees an older orch left inside the project, in `.worktrees/<task-id>/`,
  still resolve the same way. `orch run` removes one when it dispatches that
  task again, and `orch doctor` lists the rest (`worktree.orphans`). The
  scaffolded `.gitignore` keeps ignoring `.worktrees/` for them.

**Claude permissions.** `claude` runs with `--permission-mode acceptEdits`:
every tool that is not allow-listed (Bash, WebFetch, `mcp__orch__*`…) is
refused without a prompt, and the run still ends `success`. orch hands each
claude dispatch its settings with `--settings`: the deny and ask rules of the
project's settings files, which always win, and what you approved.

A task's dispatch and the plan `orch welcome` starts get these settings. The
reviewer, `orch verify` and the report summary run claude with no tools. A
session you sit at (`orch start`, a chat, a terminal) is claude's own: claude
asks you there. Agents on an `acp` route do not use these permissions: orch
(`orch acp run`) passes them no settings and allows each request once, so where
you answered these permissions an ACP agent needs your approval first
([Approving an ACP agent](#approving-an-acp-agent)); `orch run`, `orch doctor`
and `orch claude-permissions` say so.

**Approvals.** What only restricts (deny, ask) passes as it is. Everything else
in `.claude/settings.json`, `.claude/settings.local.json` and `.mcp.json` needs
your approval: each allow rule, and each other key (`hooks`, `env`,
`apiKeyHelper`, an MCP server, each `additionalDirectories` entry, any key
orch does not know), with its exact value, so a change asks again. The `orch`
server `orch init` writes is not asked about, read from the folder the agent
works in; nor are orch's two report scripts there, while they are orch's. A mode that skips permission
prompts is never approved, nor is a rule that names no program (`Bash(*)`,
`Bash(npx:*)`), one with characters that do not show, or a key with a dot in it,
which is never read as the nested key it spells. A directory is approved as the
place it leads to, links followed; one inside the project is not passed, since
the agent's working folder covers its own copy of it.

Approvals are kept in your own `~/.orch/claude-grants.json`, one record per
project folder and git origin, never inside the project. A folder you have not
approved anything in has nothing approved, whatever its settings say: that
includes a project from before this record existed, and a folder you moved. A
run with nobody to ask goes on without what was not approved, says so in its
output and records a `claude_unapproved` event. Once you have answered anything
for a folder, every allow rule you have not approved is denied to claude
dispatches, one that arrived later too. Two kinds are not denied, and claude
then reads them from the project's own file, which `orch claude-permissions`
says: a rule whose denial would shut something you approved, one of orch's own
or something your own claude settings allow; and, so that an agent keeps its
tools, a glob of tool names or a bare `Read`, `Grep`, `Glob`, `Edit`, `Write` or
`Bash`. What you took back stays denied over your own settings, and out of a
wider rule you approved; when it cannot be (one of the tools above named bare,
a glob, or a rule that would shut something approved that is no wider than it),
`--revoke` and the run say so, and the window lists it. Approving a wider rule afterwards does not lift
it: it stays denied until you approve that rule itself. Approving a wider rule
does lift the denial of a narrower one you only left unapproved.

**A settings file orch cannot read.** When `.claude/settings.json` or
`settings.local.json`, in the project or in a task's worktree, does not parse as
a JSON object (a byte order mark is read past), orch cannot tell what claude
takes from it. In a folder where you have answered about permissions, tasks on
claude then wait: not started, not failed, no attempt spent, the other tasks go
on, and the run names the file and why. Fix it and they start; when the file is
in the branch a worktree starts from, fix it there and run again. A folder never
answered is warned once and runs as before. A damaged record approves nothing and denies
the project's rules, and so does an origin that became another repository (the
same one through ssh or https is not another).

`orch claude-permissions` shows what is waiting and asks; `--yes` and
`--recommended` take what is recommended and nothing else. `--approved` lists
what you approved and `--revoke <rule or id>` takes it back, from the record
and from the settings file. orch also denies the agent editing the project
root's settings files and that record (a pattern character in the path is
matched as any one character), running the permission commands, and the
options that make `git log`/`diff`/`show` and `rg` write files or run programs.

**What claude reads by itself.** claude loads the project's own settings files
from the folder it works in, and `--settings` only adds to them. In a folder
whose trust dialog you accepted, and for hooks, `env`, `apiKeyHelper` and MCP
servers also where you did not, claude applies what is committed there whether
or not you approved it in orch. orch shows those as information and cannot stop
them. A worktree holds only what git tracks, so an ignored or uncommitted
settings file is not there.

**What this does not do.** Without a sandbox (`dispatch.sandbox`, Linux), an
agent allowed to run the project's own tools runs code as you, and code running
as you can change any of your files, this record included. An agent that can
edit files and run the project's checks can run anything those files say; the
sandbox is what limits that. The rules decide what claude asks for; they are
not a wall around it.

For a project on a server, the record is the server user's, on the server.
Refused calls are logged and land
in the outcome event's `permission_denials`: a `Bash` call with its command, a
`Read`, `Edit`, `Write` or `NotebookEdit` call with its file (relative to the
agent's folder when inside it, never what was to be written). The rule orch
proposes for a refused file names that file alone (`Edit(...)` for any change,
`Read(...)`), and none for a path a rule would read as a pattern. claude keeps
some files to itself, so it may still refuse one the rule names. A minimal allow-list for
dispatched agents:

```json
{
  "permissions": {
    "allow": ["Bash(git status:*)", "Bash(git add:*)", "Bash(git commit:*)",
              "Bash(pnpm:*)", "Bash(go test:*)", "Bash(scripts/task-*.sh:*)",
              "WebFetch", "WebSearch", "mcp__orch"],
    "deny": ["Bash(git push:*)"]
  }
}
```

### `vcs`

```yaml
vcs:
  provider: github       # github | gitlab | local
  host: github.com
  auto_pr: true          # open a PR per finished task
  ci_max_retries: 1      # CI re-dispatches before blocking; 0 means 1 (retry.ci_failed.max_attempts: 0 means none)
  ci_poll_interval_s: 30
  pr_base: ""            # local work branch: what its pull request is opened against; "" = origin's default branch
```

Needs `gh` (or `glab`) authenticated. Without it, PRs are skipped with a
warning; worktrees still work.

A red PR goes back to its agent with `.orch-ci-feedback.md` in the worktree:
the PR URL, then (GitHub) the head commit, each failing check with its verdict
and URL, and the end of the failed jobs' `gh run view --log-failed` output.
When no log can be captured (a cancelled, timed-out or infra-failed job, or
`gh` refusing) the file says so and asks the agent to note in its status if the
failure is unrelated to its change, rather than showing an empty block (#598).

`provider: local` (#455) is for a repository with no remote, a remote not on
GitHub, or no `gh` signed in to it (`orch init` writes it in each of those cases
and says why; with a GitHub remote and `gh auth status --hostname <host>` passing
it keeps `github` and says tasks open pull requests): with
`dispatch.worktree_mode` on, each task that finishes and passes the local
verify is squash-merged into `dispatch.base_branch` in the repository itself,
one at a time, and its branch deleted — nothing is pushed, no PR is opened,
`auto_pr`, `host` and the `ci_*` keys are ignored. A task whose work conflicts
with the base goes back to its agent with the base merged in
(`retry.conflict`), then blocks naming the files. With `verify.enabled`, a base
that moved cleanly while the task worked is merged into its worktree before
the verify, and one that moves during the verify (another task landed) is
merged in and the checks run again, without the LLM review, before anything
lands (#522; see [how orch merges](#how-orch-merges) for when the review runs
too): what lands is what was verified. A failure there is a normal
verify send-back, its `verify_failed` event marked `base_moved`. `orch init` writes `local`
when the repository has no remote or `gh` is not on PATH; a project without
the key keeps `github`. Moving to GitHub later: push the base branch, set
`provider: github`. See the manual's "Starting without GitHub".

### How orch merges

**Landing a task** (`provider: local`) and the checks for conflicts (with the
base, between two tasks' branches, and whether a pushed branch was taken) do not
run a merge driver configured in the repository's own git config, `.git/config`.
They use:

- drivers in your global or system git config;
- `.gitattributes` files **committed** to the repository, which choose git's own
  drivers (`merge=union`, `binary`) and your global ones. `.git/info/attributes`
  and uncommitted attribute files are not read;
- the repository's rename settings and `core.sharedRepository`; no other merge
  setting of its `.git/config` (`merge.renormalize`, line endings).

**The merges inside a task's worktree** (a dependency's branch, and the base)
are plain `git merge`, with everything the repository has: its drivers, hooks,
filters and settings.

So with a lockfile driver in the repository's config, only landing and the
conflict checks change: a file that needs the driver there counts as a conflict,
so the task goes back to its agent with the base merged in, or blocks naming the
files. To have the driver everywhere, define it in your global git config.

Where a base merge in the worktree holds other content than the merge above
would, the verify that follows includes the LLM review, also where it would
otherwise run the checks alone. Without `verify.enabled` or `verify.review`
nothing is reviewed, as you chose.

### `github`

```yaml
github:
  test_command: pytest   # what the generated CI workflow runs
  auto_merge: false      # requires branch protection you control
```

`orch init` writes `.github/workflows/orch-ci.yml` (never over an existing
one) and fills `test_command` from what the repo is made of when the config
still has the packaged `pytest`: `go.mod` → `go test ./...`; `package.json`
→ its root `check` script if it has one, else `pnpm -r --if-present test`
with `pnpm-lock.yaml`, `yarn test` with `yarn.lock`, else `npm run test
--if-present`; `pubspec.yaml` → `flutter analyze && flutter test`;
`pyproject.toml`, `requirements.txt` or `setup.py` → `pytest`. A repo with
none of those (an empty one, scaffolded before its code) gets
`test_command: ""` and a placeholder workflow that passes and says to edit it
or run `orch ci setup` — not Python (#348). A template's own command is kept,
including a Python template's `pytest`. The workflow's setup steps follow the
command's first word (`go`, `pnpm`, `yarn`, `npm`, `flutter`; anything else
gets Python). Both are plain files afterwards: edit them freely.

With `auto_merge: true`, a green PR is merged before its task is finished,
so dependents start from a base that has its code. A merge refused because
the base just moved is retried (up to 5 attempts over about 2½ minutes); a PR
behind a base that requires up-to-date branches is updated (`gh pr
update-branch`) and merged once its CI passes again. One that never merges
finishes the task with the PR open, and the `pr_auto_merge_failed` event
carries gh's error (#347).

### `retry`

The policy the reaper applies to a failed dispatch. Two forms, and they
compose: the scalars set the baseline, a per-class block overrides it.

```yaml
retry:
  max_attempts: 2               # baseline for every class
  backoff_seconds: 5            # baseline
  rate_limit_backoff_seconds: 60  # seeds rate_limit's backoff

  rate_limit:                   # per failure class
    max_attempts: 5
  version_drift:
    max_attempts: 0             # never retry: a rerun reproduces it
```

The classes are `transient`, `timeout`, `rate_limit`, `version_drift`,
`ci_failed` and `conflict`, and not all of each block is read:

| Class | What is read |
|---|---|
| `transient`, `rate_limit` | `max_attempts` and `backoff_seconds`. A route's `failover` moves a task whose provider is out of quota whatever `max_attempts` says |
| `version_drift` | `max_attempts`; its retry never waits |
| `conflict` | `max_attempts` only (below) |
| `timeout` | `max_attempts`, the dispatches of a task whose attempt timed out, the first included (0 and 1 retry nothing), and `backoff_seconds`, by default `retry.backoff_seconds`. Unwritten, a timeout is not retried. Either way an agent still working when it was killed first gets one more attempt with twice the time, once per task and run; that attempt counts. A small route hands its task over instead |
| `ci_failed` | `max_attempts`, the dispatches after a red CI, instead of `vcs.ci_max_retries` when written, and `backoff_seconds`, the wait before each (0 unwritten). The two zeros differ: `ci_failed.max_attempts: 0` sends nothing back, `vcs.ci_max_retries: 0` still means one |

A red or conflicting PR whose task cannot go back to its agent is blocked, so
the run can end. What no later poll could better blocks at once: no route for
the task, the task gone from `tasks.json`, worktree mode off. A worktree that
cannot be rebuilt, a task that cannot be reopened or a merge that cannot be
pushed blocks only after 5 polls in a row and 15 minutes since the first; a
conflict the forge keeps reporting though the branch holds its base, after 10
polls in a row and the same 15 minutes. A poll that no longer shows the problem
starts the count over. The reason says what failed and ends with the `orch task
set` command that runs the task again.

A task on a `task_size: small` route that is still red after its limit is not
blocked but handed over, to the same pull request with the CI logs, and the
target gets the limit again. What counts against a limit is an agent that
started, so a run that ends first spends nothing; the task's `ci_attempts` is
the count of the route it is on now. A limit of 0 blocks. A conflicting PR is not a
cause: it stays on its route.

A failure with no class of its own (output orch cannot read, or an unknown
error) takes the scalars. Permission, budget and id-spoof failures are not
retried.

No `retry` key changes the model; the route does. A route's `escalation_model`
(in `model_router.yaml`) takes over in one case: the dispatch of a task's
second attempt fails as `transient`, `rate_limit` or with no class of its own,
and the third attempt, its retry, runs on that route. `max_attempts` must be at
least 2 (with exactly 2, this third attempt is one more than it says), and the
task must have cost less than `budget.per_dispatch_usd`. Nothing else escalates: not a
`version_drift` (there `fallback_cli_model` changes the model), not a timeout,
permission, budget or id-spoof failure, and not a third attempt that is a local
verify send-back, the answer to a local merge conflict, the longer-timeout
retry or a `failover`. Nor does a `task_size: small` route escalate by attempt
number: its `escalation_model` is only where its task is
[handed over](#supervision--new-f29) to.

**The escalation is remembered (F29).** Once a task has escalated, it stays on
that route: after a restart of the run, a red CI, a merge conflict or a task put
back to `todo`, it is dispatched there, with no `escalation_model` of that route
and no failover back to a small one. In semi mode a premium target is asked about
first. **To send a task back**, edit its model: `orch task edit --id <ID>
--model <route>` (the same route it names now will do), the dashboard, or a new
`model` in `tasks.json` that `orch atomize --apply` or a run reads. A change in
`tasks.json` made and undone by hand before orch reads it changes nothing. If the
route it escalated to leaves `model_router.yaml`, the task blocks.

Every retry the reaper queues — a retry, an escalation, a rate-limit
failover, a timed-out agent that was still working — tells the next attempt
why the last one failed (#540): its prompt carries the failure class, the
message and the last 40 lines of the attempt's log. CI retries and verify
send-backs already leave theirs in the feedback file. What the local verify
last rejected is in every later attempt's prompt too (see `verify`).

`conflict` is the one class outside the reaper: a PR the CI poller finds
conflicting with its base (#438). Only `max_attempts` is read. **A config
without it is off** (`0`), so upgrading never starts pushing to PRs or paying
for agents unasked; `orch init` and `orch start` write `1` into a new
project's config.

```yaml
retry:
  conflict:
    max_attempts: 1   # agent dispatches to resolve a conflicting PR
```

On a conflict orch rebuilds the task's worktree from its PR branch (its work
kept) and merges the freshly fetched `dispatch.base_branch` into it — a merge,
not a rebase, since orch squash-merges PRs. A clean merge is pushed and CI is
polled again, with no agent and without spending an attempt. With
`verify.enabled` the clean merge is verified first (#522): the checks and the
E2E run on the merged worktree, off the run loop and without the LLM review,
which already read the agent's diff (but see [how orch merges](#how-orch-merges)); a pass is pushed, a failure goes to the
agent with the failure in its feedback file — an attempt of this budget, the
`ci_conflict_retry` event carrying `verify_failed: true` — and past
`max_attempts` blocks the task naming the failing check. A merge that stops
on conflicts dispatches the agent in that worktree, its prompt listing the
conflicting files and the base commits that touched them; local verify runs as
usual before the push to the same PR. Past `max_attempts` the task is blocked
as before, the reason naming the files. `max_attempts: 0` (or no key) turns
the whole thing off, clean merges included: nothing is pushed or dispatched
and a conflicting PR blocks its task exactly as before #438. Each attempt is a
`ci_conflict_retry` event in the task's activity. The count lives in the
running `orch run`, so a new run grants the attempts again.

`max_attempts: 0` means **never retry this class** — which is why an absent
key and an explicit zero are different things.

A config with only the scalars behaves exactly as it did before per-class
rules existed.

### `budget` and budget presets

```yaml
budget:
  per_dispatch_usd: 5.0  # default 5.0; see below for what writing it changes

budgets_config: budgets.yaml
budgets_preset: conservative
typical_dispatch_tokens: 400000   # what orch init writes; absent loads as 200000
```

Two different guardrails:

- **The rolling window** (`budgets.yaml`) rations each provider's tokens across
  a run. It is **orch's own guardrail, per project, not your provider plan's
  quota**: it counts only this project's dispatches, while a ChatGPT or Claude
  subscription's 5-hour limit is the account's, shared with your other
  projects and your terminal. Set `token_budget` and `window_hours` below what
  your plan allows — the presets are a starting point to calibrate — and the
  provider may still cut you off first (#417), unless the provider is budgeted
  with `source: provider` (below). Every
  dispatch's tokens are summed per provider over the preset's
  `window_hours`: input and output (reasoning included: codex and agy count it
  in their output, and orch adds opencode's, which it reports apart) at full
  weight, prompt-cache reads at 10%
  and cache writes at 125% of an input token (what Anthropic bills for them;
  claude and opencode report the breakdown). Spend rows keep the raw counts,
  and the Budget page shows both; `orch report usage` splits them by kind,
  model, task and attempt. When the weighted sum reaches `threshold_pct` of `token_budget`, orch
  stops sending that provider new tasks — see [what happens when a provider is
  capped](#what-happens-when-a-provider-is-capped); when every configured
  provider is capped the run sleeps until the earliest reset (`budget_pause`). A provider the preset does not name is never gated;
  the packaged presets name all eight backends (gemini and muse since #543, pi
  after #637, acp), and `orch doctor`'s `budget.coverage` warns about a provider
  the project dispatches to that its own `budgets.yaml` leaves out — a project
  keeps the file `orch init` wrote, so a backend added later is missing from
  it until someone adds it. A
  gemini that has `--output-format stream-json` (0.59 does; orch checks
  `gemini --help` once per process) is run with it and reports its real tokens,
  cache reads apart and its thinking counted as output. A dispatch whose
  provider reports no usage at all (an older gemini, a silent opencode) is
  estimated at four characters a token of its prompt and its output, marked
  estimated; one with no prompt or output to measure counts as
  `typical_dispatch_tokens`, not as zero.
- **`budget.per_dispatch_usd`** is a per-task limit (default 5.0). A task that
  has already cost that much does not get the attempt-3 escalation — that is
  all the default does. **Only when the key is written in config.yaml** is it
  also passed to claude as `--max-budget-usd` on each attempt (the YAML key's
  presence decides, not its value: writing `5.0` sends the cap). `orch init`
  leaves it commented out. It is not a project-wide USD limit; orch has none.

`budgets_config` is looked for next to config.yaml first, then at the project
root; `orch init` writes the packaged presets to `.orchestrator/budgets.yaml`.
A missing file means no window guardrail: `orch doctor` warns, and the
dashboard's Budget page says so. `orch run`, `orch doctor`, MCP and the
dashboard all read `budgets_config` and `budgets_preset` the same way; there
is no flag or environment variable for the preset. `typical_dispatch_tokens`
(400000 in a new project — a claude dispatch weighs ~320k weighted tokens at
the median and ~390k on average; a config without the key loads Python's
200000) is what `orch estimate` assumes with no history and what doctor's
`budget.preset_sanity` compares each provider's **cap** (`threshold_pct` of
`token_budget`) with, twice over, until the project has five recorded
dispatches to a provider — then their median decides. The warning's
remediation is the exact `orch budget set <provider> --tokens N`.

#### The packaged presets

`orch init` writes these to `.orchestrator/budgets.yaml`. claude and codex are
gated on the plan's own quota (`source: provider`, below), which both CLIs
report; their token window is the fallback until the first report. A project
keeps the file it was given: upgrading orch does not rewrite it, so a project
from before this change keeps 800,000 at 60% for claude until you run, for
example, `orch budget set claude --source provider --threshold 85 --tokens 5000000`.

| Preset | For | claude (5h) | codex (3h) | opencode, agy, gemini, muse, pi, acp (24h) |
|---|---|---|---|---|
| `conservative` (default) | orch runs while you mostly don't use the plan | plan quota at 85%; fallback 5,000,000 at 85% | plan quota at 85%; fallback 1,000,000 at 85% | 2,000,000 at 70% |
| `aggressive` | the plan is orch's | plan quota at 95%; fallback 10,000,000 at 95% | plan quota at 95%; fallback 2,000,000 at 95% | 4,000,000 at 95% |
| `shared` | you code on the same plan while orch runs | plan quota at 60% (~40% kept for you); fallback 5,000,000 at 60% | plan quota at 60%; fallback 1,500,000 at 60% | 2,000,000 at 60% |

Before this release every preset gave claude 800,000 at 60/90/40% and codex
400,000 at 60/90/40%, on the token window: claude paused at 480,000 weighted
tokens per 5 hours in the default preset — about one of today's dispatches.

#### What happens when a provider is capped

- Its ready tasks stay `todo`: nothing new is dispatched to it, and what is
  running finishes. Each waiting task gets one `budget_skip` event
  (`extra.reset_at`, `extra.reason`, and `extra.fix`).
- `orch run` prints one line on stderr per provider per capped episode (again
  only after the provider dispatched or the announced reset passed):
  ``note: budget — claude over threshold: 4,300,000 tokens used, cap 4,250,000 (85% of 5,000,000) in its 5h window; claude's ready tasks wait until about 14:20 (in 2h 14m). To dispatch sooner: `orch budget set claude --tokens 10000000`, or edit /path/.orchestrator/budgets.yaml.``
  The suggested budget holds what the window has spent plus two
  `typical_dispatch_tokens`, and at least twice the current cap; a claude or
  codex token window also offers `--source provider`. Capped by the plan's own
  quota, the fix is a higher `--threshold`; with the plan itself at 100% the
  line says nothing in budgets.yaml changes it.
- `orch status` shows `waiting for claude budget until 14:20` as the task's
  LAST EVENT and the same reason and fix under the table; `--json` has
  `defer_reason: blocked-by-budget:<provider> until <reset>`.
- Other providers keep dispatching. Only when every configured provider is
  capped does the run sleep until the earliest reset (`budget_pause`).

To change a provider's window without opening the file, `orch budget set
<provider> --tokens N --window-hours H --threshold PCT --source tokens|provider`
edits the active preset in place (comments kept), and the dashboard's Providers
and quota page offers the same as **Edit limits**. `orch budget show` prints
each provider's window and what decides it.

#### `source: provider` — gate on the plan's own windows (#577)

```yaml
presets:
  conservative:
    codex:
      window_hours: 5
      token_budget: 400000
      threshold_pct: 90
      source: provider   # optional; default tokens
```

| Key | Default | Meaning |
|---|---|---|
| `source` | `tokens` | `tokens`: the gate compares this project's weighted token window with `threshold_pct` of `token_budget`, as above. `provider`: it compares the plan's own windows, as the provider's CLI last reported them, with `threshold_pct` — claude's `rate_limit_event` (5-hour, weekly) and codex's session rollout (`$CODEX_HOME/sessions/YYYY/MM/DD/rollout-*-<thread id>.jsonl`, `~/.codex/sessions` by default; its `token_count` events carry `rate_limits.primary` = 5 hours and `secondary` = weekly, `used_percent` and `resets_at`). The fullest window decides; a deferred provider waits until that window's `resets_at`. A report counts while its window has not reset since; with none fresh (no dispatch yet, a provider that reports nothing, every window reset) the token window decides. Any other value is refused when the file loads. |

The report arrives with each finished dispatch (the outcome event's
`extra.quota`), so it lags by whatever is in flight, and it counts every use
of the account, not only orch's — which is the point: the reporter of #577 had
a codex task deferred at "507,223 tokens used, cap 360,000" while the plan
stood at 7% of its 5-hour window.

### `dashboard`

```yaml
dashboard:
  profile: operator              # operator | stakeholder | both
  token: ""                      # REQUIRED when profile is not operator
  show_spend_to_stakeholder: false
  language: es                   # en | es | pt — what the client reads
```

| Key | Default | What it does |
|---|---|---|
| `language` | `es` | The language of everything a client reads: the executive summary, the blocker reasons, the client page and `orch report pdf`. `en`, `es` or `pt` (Brazilian Portuguese; `pt-BR` is accepted). Any other value is refused when the config loads — it used to become Spanish without a word. The operator dashboard does not follow it: it starts in the browser's language (en, es or pt, else English) and has its own language button. |
| `summary_language` | — | The older name of `language`, still read. When both are set, `language` wins. |

A non-operator profile with an empty token is refused at startup: it would
401 every request, which is a confusing way to find out. See
[`DASHBOARD-PROFILES.md`](DASHBOARD-PROFILES.md).

### `notifications`

A side channel, not a record: the event log is still the source of truth for
what happened. Both channels are off by default, and a notifier with neither
configured costs nothing — `orch run` builds one either way rather than
branching on whether you wanted it.

```yaml
notifications:
  slack_webhook: ""      # empty disables the channel
  discord_webhook: ""
  timeout_s: 5
  budget_alerts: true    # Go only; nothing is sent without a webhook
  budget_alert_pct: 80   # share of a provider's cap, not of token_budget
  progress:              # Go only (#625): the report of a live `orch run`
    enabled: false       # never on without consent
    every_min: 3         # 1 to 1440 (a day)
    only_on_change: false
```

| Key | Default | What it does |
|---|---|---|
| `slack_webhook` | `""` (off) | Incoming-webhook URL. Posted as `{"text": ...}` |
| `discord_webhook` | `""` (off) | Webhook URL. Posted as `{"content": ...}` |
| `timeout_s` | `5` | Per-POST timeout. A webhook that does not answer is given up on, never waited out |
| `budget_alerts` | `true` | Announce a provider's budget window near and at its cap during `orch run`. On by default because it only does anything once a webhook is set and `budgets.yaml` exists |
| `budget_alert_pct` | `80` | When the first budget alert goes out, as a percentage of the provider's **cap** (`threshold_pct` of `token_budget`, the point where the gate starts deferring). Must be in (0, 100]; anything else is refused when the config loads |
| `progress.enabled` | `false` (absent) | Send a progress report every `every_min` minutes while `orch run` works, to these webhooks and to the run's stdout. **Never on without consent**: `orch init`'s wizard and `orch start` ask once, when they create the project, and write the answer. Absent means "never asked": the report is off, and an `orch run` with a webhook says so in one line on stderr, without asking. An explicit `false` means "said no" and ends that line. `orch notify progress on\|off` switches it |
| `progress.every_min` | `3` | Minutes between reports. The floor is **1**: anything lower is refused when the config loads (a report is read by a person in a channel, and a shorter interval floods it). The ceiling is **1440**, a day |
| `progress.only_on_change` | `false` | Skip a report when nothing changed since the last one a channel took (counts, running and blocked tasks, spend; the ETA and the budget windows move with the clock alone and do not count). Off by default: a fixed heartbeat is how a quiet run is told from a dead one |

**A webhook URL is a credential.** Anyone holding it can post to your channel,
so it belongs in a config file you do not commit — and orch never writes one to
a log line, not even truncated, which is why a failed POST logs the channel
(`channel=text`), the host and the reason rather than the URL.

**What a message may carry.** A blocked task's reason is what an agent or a tool
wrote, so every message — blocked, stalled, stuck agent, CI, budget, progress,
run summary, digest and test — goes through the same steps before it leaves:

- **Secrets.** A line that holds a credential in a format orch knows is withheld
  and says so (`withheld: it holds a GitHub token`), or loses the credential
  (`[redacted]`). Reasons are cleaned before they are cut, so no part of a token
  is left behind. The home directory is written `~`.
- **`key = value` pairs.** The value after a name like `password`, `pwd`, `token`,
  `secret`, `api_key` or `credentials`, or after a flag like `--token`, becomes
  `[redacted]` when it looks like a credential. For a password that is any value,
  except a plain word followed by more words after a colon (`wrong password: user
  admin`). For the others it is 8 characters or more with both letters and
  digits. A value over 256 characters always goes. What names something stays: a variable (`STRIPE_API_KEY`), a file with
  an extension or a path starting with `~/`, `./` or a system directory, and a
  hyphenated name (`stripe-webhook-v2`). So `needs secret: STRIPE_API_KEY in .env`
  arrives as written.
- **What gets through.** A token of letters only, of digits only or under 8
  characters, a password spelled like a variable or a file, a `..._pass` of up to
  three digits (it reads as a count), and any format orch does not know. This is a safety net, not a guarantee.
- **No pings.** `&`, `<` and `>` are escaped for Slack, and Discord is told to
  notify nobody (`allowed_mentions`), so a reason with `<!channel>` or
  `@everyone` in it shows as text.
- **Length.** Discord refuses a message over 2,000 characters, so a longer one is
  cut to fit and says so. A progress report drops the detail of blocked tasks
  first, then running ids; its counts, spend, ETA and budget always stay.

The summary a run prints when it ends, `orch report summary` and the dashboard
are the operator's own views and are not cleaned. A progress report prints the cleaned
text it sends.

Only the things an operator would otherwise have to go looking for are
announced:

| When | Message |
|---|---|
| a task is blocked | `:no_entry: orch: task ``F1.T3`` blocked — <first line of the reason>` |
| a task is blocked after CI kept failing | `:warning: orch: task ``F1.T3`` blocked after 3 CI attempt(s) (<pr url>)` |
| a live `orch run` made no progress for 30 minutes (Go only, #255), once per stall | `:hourglass: orch: no progress for 30m0s — waiting on CI on F1.T3 (<pr url>)` |
| a small task is handed to another route (F29): a failed verify or attempts, a timeout, a red CI, or its agent cut as stuck | ``:arrow_right: orch: task `F1.T3` goes from `pi/qwen` to `claude/sonnet`: it went silent after 12m0s``; a cut agent gets no "looks stuck" |
| the hand-over limit is reached (F29), once a run | ``:octagonal_sign: orch: hand-over cap reached (3 in this run): task `F1.T9` is blocked and the run starts no more tasks. Handed over: `F1.T3`, `F1.T5`, `F1.T7`. A new `orch run` goes on`` |
| a running agent is silent and shows no work for `watch.stall_after_s` (Go only), once per stall | ``:hourglass: orch: task `F1.T3` (opus) looks stuck: silent for 10m0s, last doing: Bash make build — stop it with `orch task stop --id F1.T3` (without `--hold` the task is dispatched again at once) `` |
| a running agent repeats one tool call that has a target and does not write a file or a to-do list, with no file of its worktree changed between (Go only), once per attempt; the time is how long the attempt has run | ``:repeat: orch: task `F1.T3` (opus) looks stuck: repeating the same call for 25m0s: Bash go test ./... — stop it with `orch task stop --id F1.T3` (without `--hold` the task is dispatched again at once) `` |
| a provider's weighted budget window reaches `budget_alert_pct` of its cap (Go only) | `:warning: orch: claude is at 80% of its budget cap (384,000 of 480,000 tokens in its 5h window).` |
| it reaches the cap and new dispatches to it wait (Go only) | `:octagonal_sign: orch: claude reached its budget cap (481,200 of 480,000 tokens in its 5h window). New claude dispatches wait until about 2026-09-16 14:05 UTC. 2 task(s) waiting.` |
| every `progress.every_min` minutes of a live `orch run`, when `progress.enabled` (Go only, #625) | `:bar_chart: orch progress: 7/16 done` then `running (2): F2.T1, F2.T3`, `blocked (1):` with `  F1.T4 — <first line of the reason>` per task (ten at most, 120 characters each), `spend: $1.40 billed + ~$0.35 estimated`, `ETA: ~1h20m (low confidence)` (`past the estimate for what is running` when only overdue tasks are left) and, with `budgets.yaml`, `budget: claude 45% of cap, codex capped` |
| an `orch run` loop ends (Go only, #456) | `orch: Run <id> finished: 3 done, 1 blocked.` then the rest of `orch report summary`: what was built, why each blocked task stopped, and the next steps with their commands |

The budget alerts use the same weighted count the gate does (see
[`budget`](#budget-and-budget-presets)), add ", part of it estimated" when a
provider that reports no usage was counted as `typical_dispatch_tokens`, and go
out at most once per provider and level per window length — even across a
restarted `orch run`, which reads the `budget_alert` events the earlier run
wrote. A window that drops back below the line and climbs again inside the
same window length is not announced a second time. `orch notify test --budget`
sends an example.

**The progress report** (`progress`, Go only, #625) is the one periodic
message: a run with it on prints the same text on stdout and posts it every
`every_min` minutes, built without a model from what `orch status` counts (the
database's statuses), the blocked tasks' last note, the spend, `orch
estimate`'s ETA for what is left of the run (`--only`, and what `--max-tasks`
still allows), less the time the running tasks have already run, and the budget
windows. It stops when the
loop does; the run-finished summary is unchanged. **It is switched live**: the
run stats `config.yaml` on every tick and, when its modification time moves,
takes `notifications.progress` again — that block only; every other key is
fixed when the run starts, the webhooks included, and a file that does not load,
is empty or is missing keeps the value the run had. So `orch notify progress off`
(or `orch config set`, or editing the file) stops a running `orch run` at its
next tick, and turning it on starts the first report one interval later; the
dashboard's Settings page does not have this key. With no webhook the
report goes to stdout only: `orch notify progress on` says so rather than
failing, and so does a run that starts with the report on, in one `note:` line
on stderr. **`orch run` never asks**, in a terminal or not: with
`progress.enabled: true` it sends the report, because the consent is the key and
not the terminal; with the key absent or `false` it sends nothing. While the key
is absent and a webhook is set, a run prints one `note:` line on stderr naming
`orch notify progress on` and `off`.

**With `orch run --task-locks`, every instance sends its own report** to the same
channel, and the first line names it (`7/16 done (run 1a2b3c4d)`). The counts and
the spend are the project's. The ETA is for all the work left (within that
instance's `--only` and `--max-tasks`) at that instance's pace, as if no other
were working: it is not the instance's share, so with several at work the real
end comes sooner.

The report is posted from the dispatch loop, like every message here, so a
webhook that hangs holds a tick for up to `timeout_s` per channel, once per
report.

Not successes, and not retries: a task that will try again has not given up,
and a message per attempt is how a team mutes the channel — after which the
blocks go unseen too. The reason is cut to its first line and 200 characters;
the full text is in `orch events` and in the task's log.

Failures are silent by design — a 500, a 404, a refused connection or a hang
is logged once and the dispatch loop carries on. A broken webhook never
reaches it.

Two commands use these channels directly rather than through a run:
`orch notify test` proves a webhook before a run depends on it (exit 0 when a
channel accepted, 1 when none did), and `orch notify digest --send` posts the
stakeholder digest. `digest` is worth cron-ing and orch will not do it for
you — it has no daemon:

```
0 9 * * MON  orch notify digest --send --project-root /path/to/project
```

The digest's wording, its `--language` override of
`dashboard.language`, and the one figure it rounds are in
[`CLI.md`](CLI.md)'s `notify digest` row.

### `presentation`

```yaml
presentation:
  status_labels:
    backlog: Planificado
    todo: Por hacer
    in_progress: En progreso
    in-progress: En progreso
    done: Entregado
    blocked: Bloqueado
    skipped: Omitido
```

Display only. Internal status values never change. Both `in_progress` and
`in-progress` are listed because the two spellings appear in different
surfaces.

#### `presentation.branding` — new (G8.4)

White-label. What a client sees on the three surfaces built for them: the
stakeholder snapshot, the bundle that renders it, and `orch report pdf`. An
agency sets this once and sends a link with their own mark on it.

```yaml
presentation:
  branding:
    name: "Acme Digital"              # replaces the project name for the CLIENT
    logo: assets/acme.png             # a local file, or a data: URI
    accent_color: "#ff6600"           # #rgb or #rrggbb
    footer: "Confidential — Acme Digital"
```

Every field is optional, and **the whole block is optional in a way that is
tested**: with none of it set, the snapshot JSON and the PDF are byte-identical
to what they produced before this feature existed. Nothing you already publish
changes by upgrading.

| Key | Notes |
|---|---|
| `name` | What the client reads. The project's own `meta.project` is untouched — this replaces it in client-facing headers only. |
| `logo` | A path to a local file, or a `data:` URI. A path is **read and embedded at build time**: the snapshot has to stand alone, because a viewer holding that JSON cannot reach your filesystem. **PNG or JPEG only** — the PDF renderer draws raster images, and a logo that appeared on the web but not on the printed page would be worse than one that says which formats work. Capped at 128 KiB, since the logo travels inside a document a live viewer re-fetches on a timer. The format is detected from the file's own bytes, so a PNG named `.jpg` works and a text file named `.png` is refused at startup. |
| `accent_color` | `#rgb` or `#rrggbb`. Anything else is a **startup error**, not a value quietly ignored: branding that does not apply is invisible, and you would go looking at the browser, the PDF and your cache before suspecting the spelling. |
| `footer` | One line at the bottom of the page. |

### `publish` — new (G6.3)

Where the stakeholder snapshot goes. Read by [`orch publish`](CLI.md); every
key here is the default for the flag of the same name, and a flag that is not
passed never overwrites it.

```yaml
publish:
  interval_s: 60         # seconds between --watch checks (default 30)
  to: dir                # dir | git | cloud
  dir: public            # output directory for `to: dir`, relative to the project root
  git_branch: gh-pages   # branch replaced and pushed for `to: git`
```

| Key | Notes |
|---|---|
| `interval_s` | How often `--watch` rebuilds the snapshot and compares it. It re-publishes only when the **content** changed — `generated_at` is excluded from the comparison, or every tick would be a change and `to: git` would grow one commit per interval. |
| `to` | `dir` writes the site to a directory; `git` replaces a branch with it and pushes; `cloud` uploads it to your orch-cloud Worker (G8.1, [`CLOUD.md`](CLOUD.md)). **There is no `publish.cloud_url` key, on purpose**: the Worker's URL and every token live in `~/.orch/credentials`, written by `orch cloud login`, because `config.yaml` is committed and a Worker belongs to an operator, not to a project. CI uses the `ORCH_CLOUD_URL` and `ORCH_CLOUD_PUBLISH_TOKEN` env vars instead. `dir` and `git_branch` are ignored for `to: cloud`. |
| `dir` | Relative paths resolve against the project root, not the working directory — `orch publish --project-root ../other` is a normal thing to type. |
| `git_branch` | The branch is treated as **output, not history**: every publish replaces its whole tree, so an asset a previous export emitted and this one does not is gone rather than left serving. It is created as an **orphan** the first time, so the published site shares no history with the source and a static host serving it never serves your repository. |

### `tunnel`

Share the dashboard from its **Share** panel, through one of two programs,
picked each time you start a share:

- **Cloudflare quick tunnel** (`cloudflared`): a public
  `https://<random>.trycloudflare.com` address, with no Cloudflare account,
  login or DNS. `orch dashboard --tunnel` starts this one.
- **Tailscale** (`tailscale`): `serve` makes the dashboard reachable only
  inside your tailnet; `funnel` makes it public. Both use your node's
  `https://<machine>.<tailnet>.ts.net` name and run in the foreground, so
  stopping the share removes it. Tailscale must be installed and logged in
  (`sudo tailscale up`), the tailnet needs HTTPS certificates on, and
  `funnel` also needs Funnel allowed in the tailnet's policy — when it is
  not, tailscale prints the link to allow it, and the panel shows that
  output.

A program that is missing is shown with the install steps for your system
(and `orch dashboard --tunnel` prints cloudflared's when it is missing). The
panel also shows the repository and branch this dashboard serves and its
local address.

```yaml
tunnel:
  enabled: false
  url_parse_timeout_s: 30   # how long to wait for the provider's URL line
```

| Key | Notes |
|---|---|
| `enabled` | The whole configuration. Nothing is published until you start the tunnel. |
| `url_parse_timeout_s` | Seconds before the status reports `url_parse_timeout` (the tunnel keeps running, and a URL that arrives later clears it). `0` or unset means 30. |

**Every request through the tunnel needs a token.** While the tunnel is up,
a request that does not come straight from this machine (a loopback peer, a
loopback `Host`, and none of the headers Cloudflare or a proxy add) must
carry one of the tokens minted when the tunnel started, which are in the two
links orch prints and the Share panel shows: the **full dashboard** link's
token opens everything; the **client** link's token — like the project's
stakeholder token — reaches only the stakeholder allow-list. Both links open
the same dashboard; on the client's, `/api/whoami` answers `stakeholder`, so
the client sees only the pages on the allow-list, and cannot turn the link
into your view by editing the path. Both
change on every start, so stopping the tunnel revokes them. The operator
profile, which asks nothing of the person at the keyboard, is never what a
stranger with the URL gets.

**Removed: `provider`, `command`, `args`, `url_regex`, `stop_timeout_s`.**
autossh (Pinggy) and bore are gone. A config that still sets `provider`,
`command`, `args` or `url_regex` under `tunnel:` is **refused at load** with
the fix (delete them, keep `enabled: true`) — a warning would let `--tunnel`
start something other than what the file asks for. `stop_timeout_s` only
warns: the stop grace period is fixed.

Quick-tunnel limits worth knowing: the address changes on every start;
Cloudflare caps a quick tunnel at 200 concurrent requests and offers it for
testing, not production; it does not carry server-sent events, so a
dashboard opened through it refreshes every 15 s instead of live; and a
`config.yml`/`config.yaml` in `~/.cloudflared/` (or `/etc/cloudflared/`)
stops it from starting — `orch doctor` and the Share panel say so. For a
stable address, run a named Cloudflare Tunnel yourself
([`DASHBOARD-PROFILES.md`](DASHBOARD-PROFILES.md)).

### `telemetry` — new (G8.6)

Anonymous error reports and the usage ping. A project can only turn them off:

```yaml
telemetry:
  enabled: false
```

Whether anything is sent at all, and to which collector, is your choice on your
computer, in `~/.orch/telemetry.json` ([personal files](#personal-files);
`orch telemetry` shows and changes it; on a server, the desktop app connected to
it has a say too, [Servers](TELEMETRY.md#servers)).
`telemetry.enabled: true` and `telemetry.endpoint` in `config.yaml` still load
and are ignored, with a warning. The standard `DO_NOT_TRACK` environment
variable always wins. See [`TELEMETRY.md`](TELEMETRY.md) for what each one
sends, field by field.

### `sync` — new (G8.7)

Which GitHub issues `orch sync issues` ingests. **Go only** — Python has no
`sync` verb, so no Python config has ever carried this key.

```yaml
sync:
  issues_label: orch:task   # the label a human puts on "this is work for orch"
```

`--label` overrides it per run. The label is namespaced on purpose: a tracker
already uses `bug` and `enhancement` for its own triage, and orch must not
claim one of those.

`auto-reported` is **refused** here and on the flag, with the reason printed:
that is the label orch puts on issues it *files itself*, so ingesting it would
turn orch's own bug reports into tasks for orch, and every run would add more.

### `report_findings` — new

```yaml
report_findings:
  enabled: false   # what `orch init` writes unless you say yes; absent = false
```

Turns on the MCP tool `orch_report_finding` (see [`MCP.md`](MCP.md)): an agent
that hits a bug in orch, or sees an improvement or a missing feature, **queues**
it for you (#536). Nothing is public until you send it: `orch findings` (or the
dashboard's System › Findings page) shows each report exactly as it would be
filed, secrets already redacted, and `orch findings send ID` files it as an
`auto-reported` issue on Guria-Studio/orch with your `gh` login; `dismiss`
drops it. `orch run` ends by saying how many wait. It also adds a closing,
optional "Feedback about orch itself" block to every dispatch prompt, so
agents are asked for those ideas rather than only reporting what blocked them. **Off in new projects,
and off when the key is absent**: `orch init` (its wizard) and `orch start` ask once — "Send orch
the bugs your agents find in it? You review each one before it is sent." — **no** by default, write the
answer and say how to turn it on; `--yes`, a batch `init` and input that runs out keep the no;
`orch init --report-findings` writes `true` (`--no-report-findings`, the default, is still accepted).
Turned on, nothing leaves the machine by itself: reports wait, redacted, in the project's `orch.db` until
you send one. (#399 had made it on by default; it is off again so a first project opts its operator into
nothing.) A config without the block — any project from before, or written
by hand — stays off, so upgrading orch never starts publishing under your account. Not the Python line's `findings:` block, which
was removed and still warns.

### `portal` — new

```yaml
portal:
  documents:            # globs relative to the project root
    - docs/prd/*.md
    - docs/arch/*.md
    - specs/f*.md
```

The markdown files the client page (`orch publish`) lets a client read, in
the order listed. The default is what the orch-plan pipeline writes. Each
document is shown by its first `# ` heading (or its file name), with YAML
frontmatter stripped and **never with its path**. A glob or a file that
resolves outside the project is ignored, a file over 256 KB is skipped, and
the whole set stops at 2 MB. `documents: []` publishes none. Specs name tasks
(`### F1.1.T1`), so drop `specs/f*.md` if those should stay internal.

### `verify` — new

```yaml
verify:
  enabled: true         # what `orch init` writes; absent = false
  commands: []          # [] = what `orch ci setup` detects
  review: true
  reviewer: ""          # "" = another installed provider than the task's; never the task's own
  review_model: ""      # reviewer's model; "" = its CLI's own default
  ocr_provider: openrouter  # with reviewer: ocr; see "Open Code Review" below
  checklist: ""         # "" = .orch/review.md, then .github/orch-review.md, then the built-in one
  app:                  # the task's own app, for E2E; empty start = none
    start: ""           # e.g. docker compose up -d --build
    url: ""             # e.g. http://localhost:$((3000 + ORCH_TASK_SLOT))
    stop: ""            # e.g. docker compose down -v --remove-orphans
    ready_timeout_s: 120
    probes: []          # content checks once it answers; see below (#520)
  e2e: []               # run against the app, with ORCH_APP_URL set
  e2e_smoke: []         # turns on E2E by moment: smoke and full suite at closing tasks
  e2e_tests: ["tests/e2e/**", "e2e/**", "**/*.e2e.*", "**/playwright.config.*"]  # default; see below
  e2e_report: ""        # Playwright's JSON report, relative to the worktree
  max_attempts: 2
  timeout_s: 600
  judge:                # a second opinion beside the review; see "verify.judge"
    destination: ""     # only a suggestion: each person turns it on
```

**On in new projects, off when the block is absent**: `orch init` writes
`enabled: true` and `review: true`, blank or from a template, and a config
without the block (any project from before) stays off, so upgrading orch never
starts running checks and reviews on a project that did not ask. With it on,
`orch ci setup` adds no AI review job unless you pass `--review`, because the
same diff is already reviewed before the push.

A local gate between an agent's clean exit and the push, in the task's own
worktree. **Worktree mode only**: without `dispatch.worktree_mode` orch prints
a note and verifies nothing.

1. **Commands.** Each runs at the worktree root through `sh -c`, in order,
   bounded by `timeout_s`, in a process group of its own: a timeout kills the
   whole group (#541), the servers and test workers it started included.
   `commands: []` runs what `orch ci setup` detects:
   install, lint, typecheck, test and build, per package, where the repository
   has them, only for the packages the task's change touches (#498): each
   changed file belongs to the deepest package that holds it, so an app-only
   task does not run, or fail on, the firmware's toolchain. A changed file
   outside every package (shared code, a root config) runs them all. A
   detected command whose tool is not installed is skipped. So
   is a configured one (`commands`, `app.start`, `e2e`) that `sh` cannot find
   (exit 127, e.g. a typo): it is the config, not the agent's work, and the
   run log warns with the key to fix. Without `app.start`, the E2E is skipped.
   The same mistake is said before the run (#440): `orch doctor` fails a
   `config.commands` check per configured command (these keys, plus
   `app.stop` and `dispatch.worktree_setup`) whose first word is not on PATH,
   or, for a path, not in the repository — `verify.app.start: "tue" not found
   on PATH` — `orch run` prints it as a warning before the first dispatch, and
   the dashboard's Tools page lists it.
2. **Review.** With `review: true`, after the commands pass, a provider reads
   (unless [`guard.secrets: block`](#guard--new-484) finds a secret in it, and
   then nobody does; `warn` and `off` send it anyway)
   the task's diff against the base, read-only (without the work of the
   [dependencies orch merged into its branch](#dependencies-review)), and
   applies the checklist,
   the same review `orch ci review` runs, plus what the task asked for: its
   title, description and its section of the spec (`specRef`, read from the
   worktree under `spec_root`, its "Done when" included); a change that does
   not do the task is a blocking finding (#539). The default reviewer is the
   first installed of claude, gemini, codex and opencode that did not write
   the task. A `reviewer` that did write the task never reviews its own work:
   another installed provider does, with a warning. Only a blocking finding
   fails the work. A blocking finding that quotes the same text as what should
   be there and what is (`expected` and `actual`, exactly equal and not blank)
   asks for no change: it is kept as a minor finding that says
   why (#1072). A review that fails or answers something that does not
   parse is asked once more, in what is left of `timeout_s`; one that ran past
   it is not (#992). A reviewer that cannot review gives way to the next
   installed provider that did not write the task (#1002): one over its
   [budget](#budget-and-budget-presets) window, not logged in, out of quota,
   without the model or not installed, at once; one that fails twice, then.
   The next one is asked once, on its CLI's default model, within what is left
   of `timeout_s` (and not at all with less than half of it left), so the
   review never waits longer for it. A provider turned off with `orch provider
   disable` reviews nothing, as it is dispatched nothing: not when orch picks
   the reviewer, not in another's place, and not as `verify.reviewer`, which
   gives way to the next one until it is turned back on. An answer that does
   not parse twice and a timeout end the review instead. With no review
   completed the work is **review unavailable**: not failed for it, but not
   counted as reviewed either. The `verify_passed` event carries
   `review_unavailable`, the PR body says the change was not reviewed and why,
   and `orch metrics` counts the attempt as unavailable, not as a pass. The
   run's summary and `orch status` say how many tasks that happened to, and
   the most common reason. `orch doctor` (`verify.reviewer`) and `orch run`,
   before the first dispatch, warn about what can be known by then: a
   `reviewer` that is not installed or that orch cannot review with (anything
   but `claude`, `gemini`, `codex`, `opencode` and `ocr`; also when it wrote
   every task), saying who reviews in its place or that nobody does, and a
   provider whose tasks only it could review (#624). A login or a budget that
   fails, or a provider turned off, is known when the reviewer is asked.
   The review's spend is recorded like
   a task attempt's, under `<task>-verify-<attempt>` (#470), so it counts
   against the reviewer's budget window and shows in `orch report usage` and
   the dashboard's Usage page. `orch estimate` does not count it as a task's
   attempt.

<a id="dependencies-review"></a>**A dependency's work is not reviewed as the
task's** (#1068). Where orch merged an unmerged dependency's branch into the
task's, the review, `dispatch.tdd`, the rules that apply and Open Code Review
compare the branch with the base plus those merges, so only what the task did
is left, its edits to the dependency's files included; the reviewer is told in
one line that the dependency's work is there. The checks still run on the
whole branch, and `ORCH_CHANGED_FILES` lists all of it. The rules that keep a
secret or a protected file from a reviewer also still read all the branch adds
over the base. The dependencies' merges are made again for the comparison, as
[a land is merged](#how-orch-merges), so whatever the worktree's own merge did
besides is reviewed as the task's. Where the two cannot be told apart (they conflict, git is older than 2.38, or the agent rewrote the
history with a squash or a rebase), the whole diff is reviewed and the
reviewer is told which files the dependency changed; `dispatch.tdd` and the
rules then count them too. A task dispatched by an older orch is reviewed as
before.

Every command runs with the agent's own environment: `ORCH_TASK_ID`,
`ORCH_TASK_SLOT` and, with `dispatch.isolate_compose`, the task's
`COMPOSE_PROJECT_NAME`. So two tasks verifying at once do not share
containers, and their ports can follow the slot as in
[`dispatch`](#dispatch). They also get `ORCH_CHANGED_FILES`, the paths the task's
branch changes against the base (a merged dependency's included), one per line,
so a project's own verify script can check only the areas the change touches:
`case "$ORCH_CHANGED_FILES" in *fw/*) idf.py build ;; esac`.

**The base** of a task's change is a commit orch reads itself, not a ref: every
worktree shares one repository, so an agent can point `main` or `origin/main` at
its own work. It is what `origin` answers when orch fetches or merges the base,
and again before verify, moving as far as the task has taken it in;
with no push (`vcs.provider: local`), the work branch as it was at the task's
first dispatch, moved only by orch's own lands, until a person moves the task
back to todo. So what someone else commits or accepts during a run is not charged
to tasks dispatched after it; a task already dispatched that merges it in is.
Offline, or when `origin` does not answer in 20 s, orch says so and goes on with
what it last knew. With `vcs: local`, a person's own commit on the work
branch in the middle of a run is counted in the tasks already running that merge
it; it ends with those tasks. The guard reads the commits that are neither in that base nor
on `origin`, and `orch task salvage --accept` and Accept compare against the
recorded base too. A task whose commits change nothing against the base is
**review unavailable**, not a pass. `origin` is asked at the address it had when the
run started, after your `url.<base>.insteadOf` rewrites: a change of origin,
yours too, is taken by the next run. An origin that leads back to this repository is never
asked. When an earlier run asked a remote and `origin` is now a local path, orch
does not ask it for any task and says so; if you moved it there on purpose, run
`orch approve origin` once; it takes effect from the next run. Runs of orch
before v0.41.0 recorded no origin, so they do not count as an earlier run. A
`::` address (`ext::`, a remote helper) is a program on this machine: it is not
asked without that approval. A land you remove from the work branch moves no base any
more. An agent that writes the rest of the git
configuration (`core.sshCommand`, a credential helper) can make orch run its
command, outside the sandbox, and not only mislead the comparison; one that runs
unsandboxed can also create a real bare repository on this machine, or serve
one. It can commit on the work branch itself or write orch's database.
`dispatch.sandbox` (Linux only) keeps the git configuration read-only to the
agent, but does not stop the writes to the branch or the database: `refs` and
the database directory stay writable to it.

**The task's app and E2E.** After the commands pass, `app.start` brings up
the app of the task's worktree, and verify waits up to `ready_timeout_s` for
`app.url` to answer below 500 (a 404 counts as up). The shell expands
`url` with the task's environment, so `$((3000 + ORCH_TASK_SLOT))` gives each
task its own port. Then each `e2e` command runs with `ORCH_APP_URL` set to
that URL, and `app.stop` always runs at the end, even after a failure. An app
that does not start, or never answers, is sent back like a failing test. If
the cause is the machine and not the change, the agent can block the task and
say so. `e2e` without `app` runs too, for a suite that starts its own server
(Playwright's `webServer`).

**Closing tasks and `e2e_smoke` (F30).** A package is the
`F<n>.<pkg>` of a task id `F<n>.<pkg>.T<n>`, and a phase is the task's
`phase`. A package's closing task depends, directly or through others, on
every other task of its package; a phase's, on every other task of its phase.
There is no new field in `tasks.json`, and a task with an id of another form
closes nothing.

Finished work asks for nothing: a package or phase whose tasks are all `done`
(by the last run's statuses) needs no closing task, and a phase's need not
depend on a finished package, nor on a `done` task with an id of another form.
A task sent back to the queue brings the need back.

`e2e_smoke` is a list of commands like `e2e`: `orch doctor` and `orch run`
report a program that is not installed, and the IDE asks before running them
in a cloned project. A non-empty one also makes `orch validate` check the
closing tasks:

- a **warning** (`e2e.closer_missing`) for each package or phase that has none;
- an **error** (`e2e.closer_route`) for a closing task whose route has
  `task_size: small` or whose backend is neither `claude` nor `codex`;
- **advice** (`e2e.closer_model`, exit code unchanged) for a `claude` closing
  task whose `cli_model` is not Sonnet.

**E2E by moment.** With `e2e_smoke` set, a phase has all its closing tasks
when it has one of its own and each of its packages has one. In such a phase:

| The task | Runs | Recorded `suite` |
|---|---|---|
| closes its phase (and maybe its package) | `e2e`, or `e2e_smoke` when `e2e` is empty | `full` (`smoke`) |
| closes its package only | `e2e_smoke` | `smoke` |
| any other | no E2E; the app is not started and its probes do not run | none |

In a phase that lacks a closing task, and for a task with an id of another
form, every task runs `e2e` as before (`e2e_smoke` when `e2e` is empty), and
`orch run` prints one line saying so. The choice is made by the statuses of the
moment the verify starts, the same way for a first run, a resumed one and the
re-verify before a merge. `suite` is on the `e2e_report` event and the
evidence's `e2e`. Without `e2e_smoke` every task runs `e2e`, and there is no
`suite`.

**A failing E2E test.** Only with `e2e_smoke`. An E2E command that fails marks
the task. The mark ends only with a passed verify in which every E2E command of
the moment really ran: a block, a send-back, a new run, an accept, or a command
that is not found (exit 127) leaves it. While marked, the next verify looks,
before any command, for a file that matches `e2e_tests` and exists on the base,
or any `playwright.config.*` (a new one too), that differs from where the branch
left the base and is not as it was when the test failed. One such file blocks
the task for you, with no send-back, and the reason says which test failed,
which files changed, and what to do: if the change is right, commit it on the
base and set the task to todo; if not, set it to todo and the agent starts over.

With `e2e_report`, a passing run also has to show as passed (a retry counts,
a skip does not) every test that failed since the last good pass, told apart by
file, titles and project: `test.only` elsewhere, a removed test or a report
that cannot be read blocks the task for you, unless the base changed that file
since. A test that failed in the full suite and is missing from a smoke run
keeps the mark without blocking. 50 failed tests are recorded per suite; more
are not looked for. Only the last report written is read, so several commands
writing one report file hide each other's tests. **Without `e2e_report` orch
cannot see which tests ran.**

What it does not see: a change that is not committed (a file git ignores), a
helper or fixture outside `e2e_tests`, the `package.json` script a command runs,
a new `test.only` when there is no report,
and a base ref the agent moved in the worktree.

#### Open Code Review (`reviewer: ocr`)

```yaml
verify:
  reviewer: ocr
  review_model: deepseek/deepseek-v3.2   # required: an OpenRouter model id
  ocr_provider: openrouter               # default
```

[Open Code Review](https://github.com/alibaba/open-code-review) (`ocr`, 1.15.1 or
newer, optional) reviews the change in place of another AI CLI. `review_model`
is required with it, and `ocr_provider` names a provider in **orch's own OCR
settings**, `~/.orch/ocr`: your `~/.opencodereview` is never used, so its MCP
servers, addresses and rules do not reach orch's runs. Set the key there
yourself; orch never reads it:

```sh
OCR_HOME="$HOME/.orch/ocr" ocr config provider
```

or set `OPENROUTER_API_KEY` in the environment orch runs in (the provider still
needs its entry in those settings).

Nothing is sent until you run `orch approve ocr` in the project (see *Personal
files*). Then, for each task:

- **What it reads.** A temporary copy holding two commits, before and after,
  without `guard.protected_paths`, any `.env*` or `*.env`, private-key and credential
  files, `.opencodereview/`, `.gitattributes` and `.gitignore`. Its tools can
  read any other tracked file of the project, changed or not. It does not read
  test files or file types it does not know; the record lists what it skipped
  (`not_read`).
- **What else it is told.** The task's title and description, its spec's
  section, the checklist and the project's rules. OCR reads the last three from
  the commit the task started from (the merge base of its branch and the base),
  so a change cannot write its own brief. It leaves out what that commit does
  not hold (a file not committed included), a protected or secret-looking file,
  and any symbolic link in the repository, on the file or on a folder above it,
  even one that stays inside: the read-only reviewer follows that one and OCR
  does not. The exception to the commit is a path you wrote that leaves the
  repository (`verify.checklist: ../x`, `spec_root: ../shared`, a `specRef`):
  it is read from your own checkout as it is now, unless it is a secret file.
  The record says what was left out (`brief_left_out`); a checklist left out
  gives way to the next default one, else the built-in one.
- **What the other reviewers read.** The read-only reviewer, also OCR's
  fallback and second reviewer, reads those three from the task's working dir,
  uncommitted files included, and a path outside the repository from your own
  checkout. It follows the symbolic links described above under `spec_root`,
  and refuses `.git`, secret files and a link out of the repository that the
  task made. `guard.protected_paths` does not stop it reading them.
- **What is never sent.** A change that holds a known secret format, on any
  line of the diff or of the task's text, or that touches a protected or
  secret-looking file. No other reviewer is asked either: the work is
  `review_unavailable`.
- **The second reviewer.** When OCR skips a file that somebody must read (too
  large, a vendored or ignored directory), another provider reviews the change
  too (`second_reviewer`). Its diff is cut at 200,000 bytes: a file OCR skipped
  that does not fit is recorded as not read, and the work is `review_unavailable`.
- **The fallback.** Not approved, not installed, too old, the writer's own
  model, a change to `.opencodereview/`, nothing to read, or a run that failed:
  another installed provider reviews, and `review_fallback` says why. After a
  timeout there is no time left, and the work is `review_unavailable`.
- **Findings.** `critical` and `high` send the task back; `medium`, `low` and
  no severity are kept as minor.

`orch run` says where the code goes, or that `orch approve ocr` is missing.
`orch doctor` (`verify.reviewer`) says the same, warns when `ocr` is missing,
old or another program, and says whether a key is set: it has `ocr` review
nothing (`--from HEAD --to HEAD`, in an empty repository), which sends nothing
and costs nothing. It does not check that the key works; with an `api_key_cmd`
in those settings, that command runs.

A run uses `--effort low`. Its cost is not part of orch's spend or budgets. OCR
keeps each conversation, with code, under `~/.orch/ocr/sessions`; orch removes
its own after every run. What an orch that was killed left there, and its
temporary copy (`orch-ocr-*`), `orch run` removes once it is a day old.

**Content probes (#520).** Answering is not serving: a panel that returns 200
with "not built" passes the wait above. `app.probes` reads what the app
serves once it answers, before any `e2e` command:

```yaml
verify:
  app:
    probes:
      - path: /
        status: 200                 # absent = any status below 400
        contains: ["Orders"]        # all must appear in the body
        not_contains: ["not built", "Cannot GET"]
```

Each probe is one `GET <url><path>`; the first that fails sends the work back
like a failing test, naming the path, the status and the text that was or was
not there. Probes need `app.start` and `app.url`; without `probes` nothing
changes. Their results go into the task's evidence (`probes`).

**The app starts with the task's environment — make what it touches
disposable (#506).** `app.start` runs in the task's worktree with its `.env`
and environment, once per verify of every task. orch cannot tell what the app
does when it boots, so check it before turning `app` on. The usual boot-time
side effects:

- **Migrations that run on start** (TypeORM's `migrationsRun: true`, an
  entrypoint that runs `prisma migrate deploy`, Django's `migrate` in the
  start script). Against a shared or staging database, every verify migrates
  it, and a migration that fails outside a transaction leaves the schema half
  applied.
- **Schedulers and background jobs** that start with the app and act on real
  data.
- **Outbound calls to real providers**: payments, email, SMS, webhooks.

Point the app at a database and services that exist only for the task.
`dispatch.isolate_compose` gives each task its own compose project, which
isolates only the containers **inside** that project: a database the `.env`
points to outside it (a hosted one, another compose project, the host's own)
is shared by every task and by you.

**E2E results.** With `e2e_report` set to the file Playwright's JSON reporter
writes, verify reads it after the E2E commands, pass or fail, and keeps the
attempt's results under
`.orchestrator/state/<project>/e2e/<run>/<task>/attempt-<n>/`. That
directory holds a `report.json` in orch's own shape and the files each test
left: screenshots, videos, traces. Each attempt is recorded as an
`e2e_report` event with its counts. When the tests fail, the agent is told
which ones, where they failed (`file:line`), the step each one was in, the
first lines of the error, and the screenshot and trace it left in the
worktree, instead of the raw output. Playwright's report is removed from the
worktree after reading, so it is never committed. The dashboard's
**Delivery → Tests** page shows every run, newest first, with each failing
test's evidence. Keep `test-results/`
gitignored, as `npm init playwright` does. A recipe:

```ts
// playwright.config.ts
export default defineConfig({
  reporter: [['line'], ['json', { outputFile: 'e2e-report.json' }]],
  use: {
    baseURL: process.env.ORCH_APP_URL,
    screenshot: 'only-on-failure', trace: 'retain-on-failure',
    // orch sets ORCH_E2E_VIDEO from evidence.video (#520); it never edits this file.
    video: (process.env.ORCH_E2E_VIDEO ?? 'retain-on-failure') as 'on' | 'off' | 'retain-on-failure' | 'on-first-retry',
  },
});
```

```yaml
verify:
  e2e: [pnpm exec playwright test]
  e2e_report: e2e-report.json
```

Work that fails is not pushed. The task goes back to its agent in the same
worktree, with the failure in `.orch-ci-feedback.md` and the prompt telling it
to read that file first. After `max_attempts` send-backs (it counts send-backs, not tries), the task is blocked
with the failure as its reason. Each failed attempt is a `verify_failed` event
(`sent_back: false` on the one that blocked the task), with the review's
findings uncut under `findings` (`severity`, `file`, `line`, `title`, `detail`)
and the rejected commit under `head_sha`;
each passed attempt is a `verify_passed` event with the `commands` that ran,
their `duration_s`, and the `reviewer` and `review_model`. Both carry
`review_duration_s` when a review was asked for, every try included and
completed or not. The dashboard's Changes tab and `orch report summary` read
them.

Every new attempt of the task gets the last `verify_failed` in its prompt, also
after a person resets it or orch is restarted, until a `verify_passed`, a PR is
opened for the task, or it was done and a person takes it up again. A
send-back whose `.orch-ci-feedback.md` already says all of it gets one line
pointing there instead. The prompt has the blocking findings with their detail (2000 characters each, 12000
in all; every finding is named), and whether the rejected commit is in its
worktree or on which salvage branch. A failed command has no findings: the
prompt gets the reason the event keeps, its first 500 characters. Work set
aside for a secret or a protected file is not quoted. The block reason names
the blocking findings by title and points at `orch events <task> --json`.

Before either, a `verify_started` event marks the moment the agent exited and
the verify began, with `agent_exited_at` and `agent_duration_s` (#992). What the
attempt cost is recorded at that moment too, so it counts against the budget
window while the work is verified, and stays if orch dies in the middle. The
attempt's `success` event is written only after the verify, dated at the
agent's exit; if orch died before it, the next `orch run` writes it, with
`recovered: true` (#1006). The `attempt` of `verify_started` is the dispatch's
number, while on `verify_passed` and `verify_failed` it is the verify's round
(the task's send-backs in this run plus one), so the two can differ for the
same work.

Work left unverified that way is not paid for twice: the next `orch run` with
`verify.enabled` takes over the worktree and verifies it when the task's turn
comes, without running an agent (it still counts as a task for `--max-tasks`).
The outcome completes the dead run's attempt, and the task is done in the run
that verified it. The task starts over with a new dispatch instead when:

- its worktree is gone, is on another branch, holds no work or work that cannot
  be committed, or was made by an orch older than this one or for a CI retry;
- its title, description, `specRef`, `files` or `dependencies` changed since its
  agent was asked. Its status, comments, phase, model and estimate do not
  matter, and an edit to the text of the spec itself is not noticed;
- its provider has no concurrency cap in this run, or the run does not verify.

A status you set after the agent finished wins, also while the work waits for a
slot: `todo` starts the task over, `done` and `blocked` leave it alone. Once the
verify has started it is like any other: `blocked` keeps the work unpublished,
and the rest is overwritten by the verdict. After three takeovers that also died
(a verify that brings orch down, say), the task blocks instead of paying for
another review, and the worktree is kept.

Starting a task over does not delete work: what a dead run left in the worktree,
committed or not, goes to an `orch/<id>-salvage-*` branch (`orch task salvage`).
So do commits its agent made on a detached HEAD or on a branch of its own. When git cannot commit the work, because
of a stale `index.lock` or because a directory in it is a git repository of its
own, the task blocks with the worktree's path and the work stays there (#1006).
The same goes for an agent that has just finished: work that cannot be committed
is not verified, pushed or removed, and the task blocks saying why (#1026). So
does work committed somewhere other than `orch/<id>`, and a worktree left at an
earlier commit of it: run `git switch orch/<id>` there and set the task to todo. A commit that fails is
tried once more, for the pre-commit hooks that fix files and fail.

**Evidence (#520).** Every verified attempt also leaves a manifest of what
was checked, at a path that does not change from run to run:

```
.orchestrator/state/<project>/evidence/<task>/
  evidence.json                   # the attempt that was pushed (or landed)
  history/<run>-attempt-<n>.json  # every verified attempt, passed or failed
```

It holds the `verdict` (`passed`, `failed`, `review_unavailable`), the
commit verified and its base (`head_sha`, `base_sha`), each check with its
`kind` (`tests`, `typecheck`, `lint`, `build`, `install`, `e2e`) and
duration, the review (reviewer, blocking count, `duration_s`, findings
without their detail), the change in numbers (`diff`: files, `+`/`−` lines,
the most changed files), and the E2E run: counts, its directory, every file a
test left (`media`, with sizes) and the `walkthroughs` of the tests tagged
`@evidence` (`test('…', { tag: '@evidence' }, …)`): their `test.step`
titles and video. Write those step titles in the client's language; orch
does not translate them. Paths are relative to the state directory (media to
`e2e.dir`). The `verify_passed`/`verify_failed` events point at their
manifest under `evidence`. `orch status --json` shows each task's
`evidence`, and the task page of the dashboard (operator only) shows it with
the walk-through's video.
Without the block, or with `enabled: false`, a clean exit is pushed as before.

#### `verify.judge` — new

A small, fast decision model answers yes or no questions about each finished
change. It is an opinion: it blocks nothing.

**Each person turns it on for themselves.** Whether it runs, where and with
which model are kept per project folder in your own `~/.orch/judge.json`
(`orch judge use`, or Settings > Judge in the desktop app), never in the
project. In `config.yaml`, `destination` and `model` are only the team's
suggestion, preselected for someone who has not chosen; alone they turn nothing
on. The other keys are the project's, and it can only **lower** them (below).

```yaml
verify:
  judge:
    destination: ""     # suggestion: openrouter | typesafe | own | 9router
    model: ""           # suggestion; "" = the destination's first
    context_tokens: 0   # 0 = the model's default; 1000..250000; a project can only lower it
    timeout_s: 20       # 1..120; the wait when no review runs beside it; only lower than 20 counts
    max_requests: 4     # 1..16; the most an attempt sends, findings included; only lower than 4 counts
    block: false        # not available yet: true is refused
```

| Destination | Goes to | Default model (other suggestions) |
|---|---|---|
| `openrouter` | OpenRouter, then the model's maker | `typesafe/jev-1.16` (`perplexity/pplx-decider-v1.3:free`) |
| `typesafe` | TypeSafe, with your TypeSafe key | `jev-1.16.0` (`jev-1.14.0`) |
| `own` | the address you gave this machine | `kev-latest` (Ollama's `clef-flash`, `clef`) |
| `9router` | your 9router, by default `http://localhost:20128`, then the provider the model's prefix names | `openrouter/typesafe/jev-1.13` (`oc/jev-1.13-free`) |

The model is open: orch checks only that it looks like a model id, and `orch
judge test` checks that it answers. By default a request holds 11000 tokens for
a Jev model (30000 on `typesafe`), 200000 for pplx-decider and 7000 for any other
(never more than 32000 on `typesafe`). Jev's is that low because OpenRouter runs
a request with more than about 32,000 bytes of text in TypeSafe's long-context
mode, slower and less accurate at the same price per token
([OpenRouter](https://openrouter.ai/docs/guides/community/jev) and
[TypeSafe](https://docs.typesafe.ai/models), read 2026-12-27).

**Limits.** A `config.yaml` travels with its repository, so it can only lower
these: a number above the default counts for nothing. To raise them for
yourself, add them to your own `~/.orch/judge.json`, within the maximums above:

```json
{"limits": {"context_tokens": 100000, "timeout_s": 60, "max_requests": 8}}
```

`orch judge status` and `orch doctor` say the limits in use. The judge runs beside
the local verify, so it needs `verify.enabled` and `dispatch.worktree_mode` (or
`orch run --worktree-mode`); both commands say when one is off.

There is **no address or key here**: a project's file cannot say where code or
a key goes. Your own addresses and every key are in `~/.orch/judge.json`, and
nothing is sent until you approve the project's destination, address and model
with `orch approve judge` ([personal files](#personal-files)); changing any of
the three asks again.

The model has to speak the *System One* protocol (questions in, a probability
out). An ordinary chat model, or an OpenAI-compatible chat endpoint, does not
work. A 9router without the `/v1/systemone` route (added 2026-09-22) has to be
updated.

Prices, limits and data terms, **as read on 2026-12-26** from public pages (Jev's
price and sizes again on 2026-12-27):

| Destination and model | Price | Limits | Data |
|---|---|---|---|
| `openrouter`, Jev | US$0.042 per million input tokens (US$0.021 for Jev 1.16 until 2026-12-31); output free. At most about US$0.002 per attempt on `openrouter` and US$0.005 on `typesafe` with the default limits, `max_requests` counted; usually far less | above about 32,000 bytes of text it runs in TypeSafe's long-context mode, slower and less accurate | orch asks for no data collection and the zero-retention endpoint |
| `openrouter`, pplx-decider `:free` | free | 20 requests a minute, 50 a day (1,000 after buying 10 credits) | orch asks for no data collection; what the free endpoint keeps was not found |
| `typesafe` | as Jev above; the answer carries no cost, so orch shows "cost not reported" | 32000 tokens per question | TypeSafe says it does not train on it without your consent (business accounts: their own agreement) and keeps nothing only if you asked them for zero retention |
| `own`, `9router` | whatever serves it | theirs | stays or goes where you point; with 9router, to the provider you connected there |

**Known limits.** A verify that runs again after orch was restarted asks the
judge again, and sends the change again. Without the sandbox
(`dispatch.sandbox`, Linux only), an agent running as you can read your files,
`~/.orch/judge.json` and its keys included. What looks like a secret is found
line by line, so a token split across two lines or two fields is not
recognised.

**When something looks like a secret** nothing is sent, and the record names the
field, never the text: the evidence's `judge.secret_in` and a line of `orch
status`. The providers' published example keys (AWS's
`AKIAIOSFODNN7EXAMPLE` and the like), matched exactly, do not count. A review
finding that holds one is not asked about; the others are.

**What is kept.** The opinion is the `judge` field of the attempt's
`verify_passed` or `verify_failed` event and of its evidence manifest: who was
asked, each question with its answer (or why there is none), and what it cost.
A re-verify keeps the first one. Its spend is a row of backend `judge`, counted
as its task's. A `judge` entry in `budgets.yaml`, with the keys of any provider,
caps it: over the cap it is not asked, and no task waits for it.

### `evidence` — new (#520)

```yaml
evidence:
  pr_comment: true          # what `orch init` writes; absent = false (no comment)
  video: retain-on-failure  # default; ORCH_E2E_VIDEO for the E2E: on | retain-on-failure | on-first-retry | off
  keep_attempts: 3          # default; verified attempts kept per task
  max_bytes_per_task: 0     # 0 = 200 MiB of E2E files per task; < 0 = no cap
  publish:
    video: false            # default; true shows the walk-through video on the client page
    max_video_bytes: 0      # 0 = 4 MiB; a bigger video is left out, its screenshot shows
```

What the local verify proved about a task is kept as its evidence manifest
(see *Evidence* under `verify`).

**On the client page.** Each `done` deliverable with evidence shows how it
was checked, in the client's language: the kinds of check, whether another
model reviewed it, how many walk-throughs passed, and the steps of its first
passing E2E test tagged `@evidence` (`test.step` titles, written in the
client's language; orch does not translate them). Tag the one or two tests
that tell the story, not all of them. With `publish.video: true` the page
also plays that test's video (and shows its screenshot as the poster):
`orch publish --to dir|git` copies them into the site under
`evidence/<hash>/`, and the dashboard serves them to the stakeholder token.
Off by default: a video cannot be scanned for what it shows, so use seeded
test data, never real customer data. `--to cloud` publishes the steps without
the media for now. Recording needs Playwright's `video` on for that test; see
the Playwright recipe under `verify` (*E2E results*): orch exports
`ORCH_E2E_VIDEO` from `evidence.video` to every `verify.e2e` command, and a
config that reads it records video for passing tests too with
`video: on`.

**Retention.** When `orch run` ends, each task keeps its `keep_attempts`
newest verified attempts (manifest in `history/` and E2E directory under
`e2e/`); past `max_bytes_per_task` of E2E files the oldest go next. The
attempt that was pushed (`evidence.json`) is never pruned and counts toward
`keep_attempts`. A task's E2E directories no manifest names (from before
evidence existed) are pruned with the rest. The run prints what it freed:
`evidence: pruned 4 old attempts (38.2 MiB; evidence.keep_attempts: 3)`.

**On the PR.** When the pushed attempt opens its PR, and on every
later verified attempt pushed to it (an agent's CI or conflict retry), orch keeps one
comment on it, marked `<!-- orch:evidence -->` and edited in place: a row
per kind of check with their count and time, the app probes, the E2E counts,
the review's verdict, the diff in numbers and the commit, the `@evidence`
walk-throughs with their steps, and the review's minor findings folded
under *Review notes*. Videos and screenshots stay on your machine (the
comment says so). Every text in it goes through the same redaction as
`orch findings` (project path, home directory, token shapes); a text where
the pre-PR guard sees a secret is left out whole. GitHub only for now.

### `update` — new (#448)

```yaml
update:
  check_clis: true   # default
```

`orch doctor` (`backend.<name>.version`), `orch run` (a `note:` line at start)
and the dashboard's Tools page compare each agent CLI's installed version with
its npm package's latest release, read once a day per package and cached in
`~/.orch/cli-versions.json`, and print the command that updates it for how it
was installed. A registry that cannot be reached, or a CLI with no feed (agy,
muse), is "unknown": no warning, never an error. orch never updates a CLI
itself; after updating, `orch router refresh` shows the routes its new models
bring. `false` turns the comparison off; `ORCH_NO_UPDATE_CHECK=1` turns it off
along with orch's own update notice.

### `knowledge` — new (#451)

```yaml
knowledge:
  enabled: true        # what `orch init` / `orch start` write; absent = false
  max_in_prompt: 5     # lessons a dispatch prompt carries; 0 or absent = 5
  auto_capture: true   # orch drafts lessons itself; absent = true
  curate_every: 0      # curate after this many new lessons (#452); 0 or absent = never
```

The project's memory. A lesson is one markdown file under `.orch/knowledge/`
— front matter `id`, `title`, `area` (paths or globs), `tags`, `source`
(`agent` | `verify` | `review` | `conflict` | `operator`), `task`, `created`,
then a body of a few lines: what happened and what worked. They are versioned
and reviewed in PRs like `tasks.json` and the specs; the FTS5 index in
`orch.db` (migration 011) is a cache rebuilt from the files on every search.

- **Prompt.** Each dispatch carries a `Project knowledge` block with up to
  `max_in_prompt` lessons from the task's own working dir (its worktree: the
  base branch plus its merged dependencies): first those whose `area` covers
  one of the task's `files` or its spec file, then those its title and
  description find by BM25; each lesson is cut at 15 lines / 600 characters
  and the block at 4,000. A line in the constraints invites the agent to record
  what it learned with `orch_learn`. With no lessons picked the block is not
  rendered, and with `enabled` off the prompt is byte-identical to before.
- **Agents** record a lesson with the MCP tool `orch_learn` and search with
  `orch_knowledge_search` ([`MCP.md`](MCP.md)). The file is written in the
  task's worktree, so it is committed with the work and reaches the base
  through the task's PR.
- **orch** (`auto_capture`, worktree mode) drafts a lesson in the task's
  branch when an attempt the local verify rejected is followed by one that
  passes (`source: verify`: what was rejected, and the agent's note), and when
  the agent resolves a conflicting PR (`source: conflict`: the files, the base
  commits, the agent's note). The PR's reviewer keeps, edits or drops it.
- **The operator** uses `orch knowledge add|list|show|rm|stats`
  ([`CLI.md`](CLI.md)); `stats` compares first-try success and retries per
  task before and since the first lesson.
- **Curation** (#452). `orch knowledge curate` dispatches one task that merges
  duplicates, rewrites contradictions and deletes stale lessons, as a PR (or a
  local merge) that may touch only `.orch/knowledge/` ([`CLI.md`](CLI.md)).
  With `curate_every: N`, `orch run` runs it at its end once N lessons were
  created since the last curation started. It does not ask: setting
  `curate_every` is the operator's consent to that spend, so the estimate is
  printed but not confirmed. Lessons are counted by their `created` date,
  which has no time, so a lesson created the day a curation ran counts from
  the next day. Off by default and in every config without the key. A blocked
  curation is retried with a new `orch knowledge curate`, which is what the
  run summary's next step says (it is not in `tasks.json`, so `orch run`
  never picks it up again).
- **Rules** (#505). A file with `kind: rule` in its front matter is an
  operator's rule, not a lesson: a short constraint every task touching its
  `area` must follow, such as "Controller → service → repository; never call a
  provider's HTTP client from a controller". Every rule whose `area` covers one
  of a task's `files` goes into the prompt, in a `Project rules (must follow)`
  block above the lessons, **outside** `max_in_prompt` (each cut like a
  lesson). The local [`verify`](#verify--new) review gets the rules whose
  `area` covers a file in the diff appended to its checklist, and a change
  that breaks one is a blocking finding. A rule with no `area` reaches no task.
  Only the operator writes one (`orch knowledge add --kind rule`, or the file
  by hand with `source: operator`): `orch_learn` refuses it, and
  `orch knowledge curate` leaves rules alone. `orch knowledge list` shows each
  file's kind. In `area`, `**` matches any number of directories, for lessons
  too.

  ```markdown
  ---
  id: banking-layering
  title: Banking API layering
  kind: rule
  area: ["src/app/src/controllers*/**", "src/app/src/services/**"]
  source: operator
  ---
  Controller → app service → core repository. Never call a provider HTTP client from a controller.
  ```

**On in new projects, off when the key is absent**, like `retry.conflict`: a
config written before #451 never starts writing files into the repository.

### `gate` — new (#503)

```yaml
gate:
  critical_paths: []   # [] = the built-in Supabase layout
```

In `orch run --mode semi`, a task is offered to you before it is dispatched
when it is critical: a premium-tier model, an estimate of 10 hours or more, or
a declared file (`files` in `tasks.json`) on a critical path. With
`critical_paths` empty, those paths are the built-in ones:
`supabase/migrations/`, `supabase/functions/*/index.ts` and
`packages/*/lib/{auth,billing,security}/`.

`critical_paths` **replaces** that list with your project's own. A project
that still wants the built-in paths lists them too. Each entry is a path, a
directory ending in `/`, or a glob whose `**` matches any number of
directories:

```yaml
gate:
  critical_paths:
    - "src/core/src/migrations/**"
    - "src/shared/src/middlewares/auth*.ts"
    - "infra/"
```

The prompt names the entry that matched: `touches src/core/src/migrations/**`.

### `guard` — new (#484)

```yaml
guard:
  secrets: block   # default; block | warn | off
  debug: warn      # default; block | warn | off
  protected: block # default; block | warn | off — only acts on protected_paths
  protected_paths: []
```

The pre-PR guard reads the diff of a task's own work (not what its dependency
merges brought in) after its agent exits cleanly, after the local
[`verify`](#verify--new) passes, and before orch pushes it. Worktree mode only. Where the branch is
pushed, it also reads for secrets the commits the task adds to its base that no
remote has: one a later commit deletes is still published by the push.

The guard reads text. A file marked binary or `-diff` is read all the same, but
a secret inside a compressed, encrypted or UTF-16 file is not seen.

Large binaries are slow to read: a commit of 60 MB of random bytes took about
1.5 s to check, one of 300 MB about 16 s and 1.8 GB of memory. A run gives git 2
minutes to read the task's changes and 1 to read its commits. If the commits are
not read, the task blocks, with nothing pushed and the work on its branch. **If
only the changes are not read, the run logs a warning and goes on** with the
commits, read for secrets only; a local merge has none to read, so that work
lands unchecked. `orch task accept` and `task salvage --accept` give each read 1
minute and merge nothing when one fails. A run skips the guard with `secrets`
and `debug` `off` and no `protected_paths`; those two commands still read.

- **`secrets`**: private keys, known token formats (GitHub, AWS, Slack,
  Anthropic, OpenAI, Google, Stripe live) on added lines, and any `.env` /
  `.env.*` file the work changes (`.env.example`, `.sample`, `.template` and
  `.dist` are left alone). No entropy check, so a secret in an unknown format
  gets past it.
- **`debug`**: `console.log(`, a lone `debugger`, `breakpoint()` /
  `pdb.set_trace()`, `binding.pry`, `dbg!(`.
- **`protected`** (#504): any change to a file `protected_paths` names
  (added, edited, deleted or renamed) is one finding for the whole file,
  naming the entry that matched:
  `.vscode/launch.json: a protected file (guard.protected_paths: .vscode/launch.json)`.
  It is for credentials no token format matches, like a database password in
  a tracked `launch.json` or per-customer config overlays. Entries are matched
  like [`gate.critical_paths`](#gate--new-503): a path, a directory ending in
  `/`, or a glob with `**`. With `protected_paths` empty it does nothing.

`block` keeps the work off the remote and blocks the task with the findings
as its reason; the work stays committed in the local `orch/<task>` branch, so
take a leaked secret out of its history before unblocking it. `warn` lets the
work through and lists the findings in the PR body. A finding names the file,
the line and the kind of thing found, never the matched text. Files outside
the task's `files` list are already named in the PR body for every task.

The guard runs after the local review, so with `secrets: block` it also decides
what the reviewer may see: a change it would block for a secret is not sent to
any reviewer, and neither is one where a key in a known format is on any line of
the diff that would be sent (removed and context lines too) or in the task's
title, description or spec section. The project's commands still run, and the work is recorded as
[review unavailable](#verify--new) with `the change looks like it holds a
secret, so it was not sent for review`. A key only on a removed or context
line, or in the task's text, does not block the task: it is just not reviewed.
The formats are the guard's own, with no list of exceptions, so a made-up key in
one of them, in a test fixture next to a changed line, costs that task its
review. With `warn` or `off` the review runs as for
any change: the diff, secret included, goes to the reviewer. `orch ci review`
does not check; in CI the code is already on the remote.

### `watch` — new (#487)

```yaml
watch:
  enabled: true        # default
  stall_after_s: 600   # default; 0 leaves stalls unreported
  liveness: true       # default; false judges by the log alone (#524)
  min_cpu_pct: 2       # default; % of one core that counts as working
  data_dirs: []        # default; more dirs whose growth counts as work
```

While `orch run` has attempts running it reads the tail of each one's log
(`<state>/logs/<task>.log`) every 30 seconds. A silent log is not enough to
call an agent stuck: one downloading data or running a long build writes
nothing for an hour. So with `liveness` on (#524), while the log is silent the
watch also looks at:

- **the agent's processes**: its process group and whatever its processes
  started in groups of their own (pi starts every command so) using more than `min_cpu_pct` of one core, or moving more than
  1 MB per 30 s through reads and writes, sockets included. Linux reads
  `/proc`; macOS asks `ps`, which gives CPU but not I/O.
- **its files**: anything in the task's worktree (or the project, without
  worktrees) growing or changing, `.git` and orch's state left out, and the
  same in each `data_dirs` entry (relative to the project root, or absolute)
  — for a download cache outside the repo.

It records these events, which `orch events` and the task page show:

- **`agent_waiting`**: the log has been silent for `stall_after_s` but the
  agent showed work within the last `stall_after_s`. The event carries the
  evidence, as in `downloading data: +163 MB in 1h0m0s` (or `writing files`,
  `receiving data`, `computing: 4m10s of CPU`), and is refreshed every
  `stall_after_s` while the wait lasts. The dashboard shows it on Now, under
  the running agent ("waiting: downloading data"), and the client page shows
  it on the deliverable. It is not an alert. The words are a reading of the
  figures, not of the agent's intent: "downloading" is files growing while
  its processes read as much, which a large local copy also does.
- **`agent_stalled`**: no output and no sign of life for `stall_after_s`. An
  agent waiting on a prompt it cannot get in a headless run looks like this.
  It is recorded again only after the agent shows work and then stops again.
  With `liveness: false` it is the log alone, as before #524. An agent that
  has exited is never stalled or looping, however long its work then takes to
  verify (#992).
- **`agent_resumed`**: the log of an agent flagged `agent_stalled` or
  `agent_waiting` grew again (the event says how long it was silent), or a loop
  ended (it says which call is no longer repeated). Until then, the dashboard
  shows a stalled task as stalled on Now (under attention, with `orch task
  stop`), on its board card and in the list (#533), and a looping one as
  looping.
- **`agent_looping`**: one tool call (the same tool on the same command,
  file or pattern; a search is its pattern and path, a read past the start of
  a file its path and line) fills 5 of the attempt's last 20, **with no file
  changed between them**. orch looks at the attempt's worktree every 30 s, and
  calls made before the last change it saw are not counted, so running the
  tests, editing (with a tool or with `sed`) and running them again is not a
  loop. Tests that write caches or reports inside the worktree change it, so
  their runs are not a loop either. `.git`, `node_modules`, `.orchestrator`,
  orch's feedback file and whatever a link points at are not looked at. Nor is
  anything a loop when orch cannot see the whole worktree (over 100,000
  entries without `node_modules`, or a part it cannot read). Without worktree
  mode the whole project is looked at, so another agent's changes count too.
  Recorded once per loop: it ends when the files change or the call fills at
  most 2 of the last 20, and one that starts later is recorded and sent
  again. If the agent goes silent during a loop and
  then goes on with it, the loop is recorded again and not sent.
  A repeated call of a tool that writes (`Edit`, `Write`, `TodoWrite` and their
  like), or one whose target orch does not read (it is only the tool's name),
  reads the same for different work: five edits of one file are not a loop. It
  is recorded once per attempt with `vague: true`, whether files change or
  not, and it is no alert: nothing shows the task as looping and nothing is
  sent.
  Only the current attempt's part of the log is read.
  It reads the CLIs that stream their steps (claude, codex, opencode, muse, pi); gemini
  and agy write one object at the end, and an ACP agent's calls are not read: the
  stall check alone covers them.

`agent_stalled` and `agent_looping` are also sent to the webhooks of
[`notifications`](#notifications), once per episode, with what the agent was
doing when its log tells; `agent_waiting`, `agent_resumed` and a vague
`agent_looping` send nothing.
`enabled: false` turns the messages off with the watch.

**When an agent is stopped.** Only on a
[`task_size: small`](#model_routeryaml--the-routes) route, and with
[`supervision.cut_stuck_small`](#supervision--new-f29) on (the default): orch
ends a stalled agent, or a looping one, and hands its task over, keeping its
work. The attempt fails with class `stuck` and the reason `cut by orch: silent
for …` or `cut by orch: repeating …`; the `escalate` event carries the cause
(`stalled` or `looping`) and the last call in `doing`, and you get the
hand-over message in place of "looks stuck". With no route to hand to, at
`max_handovers`, or when the hand-over cannot be recorded, the task is blocked.
A task marked done or blocked while the agent ran stays so, and a model server
that is down is waited for.

**When an agent is not cut.** orch would rather wait for the timeout than stop
an agent that is working:

- **Before the model's first output** in the attempt (text, thought or a tool
  call), however long the silence: a model still reading the prompt looks like
  this, and `timeout` ends it. agy, and a gemini CLI without `stream-json`, write
  nothing until they finish, so their agents are never cut for silence.
- **A slow local model.** On a route with its own `server` the model computes in
  the server's process, so its agent looks idle. It is cut for silence only
  after **twice** `stall_after_s` (20 minutes by default); the `agent_stalled`
  event at the first says so (`cut_after_s`). With a slower GPU than that,
  raise `stall_after_s`, or set `cut_stuck_small: false`.
- **With `watch.liveness: false`**, never for silence: the log alone does not
  tell a stuck agent from a busy one. A loop is still cut.
- **While it shows work** (`agent_waiting`), and not until its processes and
  files have been looked at twice, 30 seconds or more apart.
- A loop only by a `vague` repeat, or with files changing between the calls, is
  not cut.
- **An ACP agent, for a loop**: orch does not read its calls. Silence still cuts
  it.
- With `watch.enabled: false` or `cut_stuck_small: false`, never.

**An agent whose command only waits is cut.** An `ssh` command, a container, a
remote job or a download outside the worktree does its work where the watch does
not look, so the agent looks silent. For such a project raise
`watch.stall_after_s`, add the download's directory to `watch.data_dirs`, or set
`cut_stuck_small: false`.

A cut ends everything the agent started: its process group, and what runs in
groups of its own; what ignores SIGTERM gets SIGKILL after 10 seconds, and the
task is not handed over while one of them is alive (if SIGKILL does not end it,
the task is blocked, naming the process). A process whose parents had all exited
before the cut is not found. If the cut left git's `index.lock` in the task's
worktree, orch removes it (only there, and only one written during the attempt)
and hands the work over.

On any other route neither a stall nor a loop stops the attempt: `orch task stop
--id ID` does, and `timeout` still ends it. Keep `stall_after_s` under the
task's timeout (half of it on a route with a `server`) or the timeout fires
first.

### `supervision` — new (F29)

What orch does when a [`task_size: small`](#model_routeryaml--the-routes) route
cannot do its task: hand it to another route. All keys are optional.

```yaml
supervision:
  handover_to: []        # default; route keys, tried in order
  small_attempts: 2      # default; minimum 1
  max_handovers: 3       # default; per orch run; 0 means no cap
  cut_stuck_small: true  # default; needs watch.enabled
```

| Key | What it does |
|---|---|
| `handover_to` | The route keys of `model_router.yaml` a small task goes to when its own model cannot do it, tried in order |
| `small_attempts` | How many failures a small route gets for a task before the hand-over. A value below 1 is read as 1 |
| `max_handovers` | How many hand-overs one `orch run` makes. At the cap the task is blocked and the run starts no more tasks. 0 means no cap, and a value below 0 is read as 0 |
| `cut_stuck_small` | Stops a small task's agent that is stuck, and hands the task over. It needs [`watch.enabled`](#watch--new-487) |

A target is a route key: one in `handover_to`, or a small route's
`escalation_model`. Two checks cover them, on projects with a small route:

- `orch validate` reports an **error** when a small route's `escalation_model`
  is a small route, and when a key of `handover_to` is not a route or is small.
- `orch doctor` warns (`config.handover`), naming the key, when a written target
  is neither a `claude` nor a `codex` route.

At run time a target that is small or is not a route is skipped.

**When a task is handed over.** Only a task on a small route is, once per
task. A *try* is a failure that counts against that route: a failed local
verify, or a `transient`, `parser`, `other` or `version_drift` failure (the last
once no `fallback_cli_model` is left). Conflict and CI dispatches are not tries,
and a new run starts the count over.

| What happened | What orch does |
|---|---|
| A try below `small_attempts` | The same route again |
| The try that reaches it | Hand-over. `verify.max_attempts` (send-backs) and `retry.<class>.max_attempts` lower the number when they allow fewer |
| A timeout | Hand-over at once, with no longer attempt first |
| A stalled or looping agent | Cut and handed over at once ([`watch`](#watch--new-487)), with `cut_stuck_small` |
| A PR still red after `retry.ci_failed.max_attempts` (else `vcs.ci_max_retries`) | Hand-over on the same PR, and the target gets the limit again. A limit of 0 blocks. A conflicting PR is not a cause |
| `rate_limit` | No hand-over: the route's `failover`, else the usual retries and then blocked |
| `permission`, `budget`, id spoof, blocked by the agent or the guard, stopped by you, `server_down` | As on any route, no hand-over |

**Where it goes**, the first that applies: the small route's `escalation_model`;
`handover_to`; a `claude` route whose `cli_model` says `sonnet`, then a `codex`
one, neither with a `server` of its own. Among several, the first whose provider is on and within its budget. With
none, the task is blocked, saying to set one of the two keys. From then on no
`failover` of that task goes to a small route. The target has its own attempts
and time, and the next agent works on what the last one left. Work in which
the guard finds something it blocks is not carried: the next agent starts
without it, and it stays on the local salvage branch. An attempt that was
resolving a merge and ends unresolved, failed, stopped or with its model
server down, is not committed: the next agent gets the merge to resolve. An attempt that ends with a rebase, cherry-pick, revert, bisect
or am open has failed: its work is set aside on salvage branches, named in a
note on the task, and the next attempt starts a new worktree: from the PR's branch when the task has an open PR, else
from the base. What an autostash or a stopped rebase held is kept too; if the work cannot be set aside, the task is
blocked, saying to finish or abort the operation. A run that ends before that attempt aborts the merge: the task then
runs again the same way, and its finished work stays on a salvage branch,
where `orch task salvage --id <id>` lists it and `--accept` takes it without
paying for another attempt. The task's note says so. Work
is not published while it adds conflict markers closed with the base branch's
name, committed or not; markers the base already has, or written under other
names, are content.

**The cap.** One `orch run` hands over at most `max_handovers` tasks. The next
one is blocked with `hand-over cap reached (<n> in this run)`, and the run starts
nothing more, not even for a red CI or a conflict: running agents finish, and it
ends `stuck`, exit 1, waiting for no CI, budget or server. Tasks not started stay
`todo`, the last lines and the notification name the tasks handed over, and a new
`orch run` counts from zero. A third-attempt escalation of a normal route does
not count.

### `radar` — new (#482)

```yaml
radar: warn   # default; warn | serialize | off
```

The conflict radar looks for parallel tasks that will step on each other,
before the merge does.

- **Before dispatch**: a task about to start whose `files` overlap those of a
  task already running is reported with a `files_overlap` event naming the
  running task and the shared entries. `warn` dispatches it anyway;
  `serialize` holds it until the other task is no longer running (a
  stalled-run notice names the wait `files-overlap:<task>`); the event is
  recorded once per wait, not per tick. A task with no `files`
  is never held. Two paths overlap when they are equal or one is a directory
  (`src/`) holding the other; a glob against a path is matched exactly, and
  two globs overlap when one's directory before the first wildcard contains
  the other's, so `src/*.go` and `src/*.ts` count as overlapping.
- **After the PR opens** (`vcs.auto_pr`): the task's branch is merged, without
  a checkout (`git merge-tree`, git 2.38 or later), against the branch of every
  other task whose PR is open and waiting on CI, and each pair that conflicts
  is recorded as a `branch_conflict` event naming the other task, its PR and
  the files. Whichever of the two merges second will need its branch brought
  up to date (`retry.conflict` does that once it conflicts with the base).
  Nothing is held or blocked by this.

`off` turns both off. The events show in `orch events` and on the task page.

### `merge_queue` — new (#522)

```yaml
merge_queue:
  enabled: false                # default: each green PR merges as its CI passes
  reverify: when_base_moved     # when_base_moved (default) | never
```

Two green PRs can each pass `verify` and CI against the base they started
from and still break `main` together. With `enabled: true` (and
`github.auto_merge` on — without it orch merges nothing and the dashboard's CI
page says so) a green PR does not merge at once: it enters a queue, and orch
merges the queue **one PR at a time**:

- **Order**: phase first, then how many tasks depend on the task, directly or
  not (more first: it unblocks more work), then when it entered the queue.
  There is no priority field (#522 decision 1).
- **The head is brought up to date**: orch merges the current base into its
  branch. If that changes the branch (the base moved since the PR was last
  verified), the local verify runs again on the result — its checks and E2E,
  **not** the LLM review, which already read the agent's diff (decision 5) —
  and the merged branch is pushed; CI runs again and the PR merges at a later
  poll, against the base it was verified on. With `reverify: never`, or
  without `verify.enabled`, the merge is pushed and CI alone judges it. A merge
  the repository's settings made other than [orch's own](#how-orch-merges) is
  verified with the review, `reverify: never` included. With git older than
  2.38 orch cannot make that comparison: every merge of the base that is not a
  fast-forward counts as different, so the review always runs again.
- **Serial**: while the head's CI runs again, nothing behind it merges.
- **Out of the queue**: a head whose base merge conflicts goes the
  `retry.conflict` way (#438); a re-verify that fails, or a `semantic_checks`
  rule in `block` mode, sends the task back to its agent (spending a
  `retry.conflict` attempt; past `max_attempts` it is blocked). It enters
  again, at the back, once its PR is green again.
- **Survives restarts**: the queue is a table in `orch.db` (migration 017), so
  a new `orch run` keeps the order.
- **GitHub's own merge queue**: if the base branch has it on, orch detects it
  (once per run) and leaves the order to GitHub (`gh pr merge --auto` puts the
  PR in GitHub's queue); orch only runs its semantic checks before (decision 3).

Events: `queue_enqueued`, `queue_merged`, `queue_ejected` (with the reason);
the head brought up to date is a `ci_conflict_retry` with `queue: true`. The
dashboard's **Delivery → CI** page lists the queue in merge order and the
last PRs that left it. `vcs.provider: local` does not use it: a local land
already re-verifies against a base that moved (#602).

ponytail: a merge made outside orch between orch's last check and its `gh pr
merge` is not seen; GitHub's "require branches to be up to date" closes that.

### `semantic_checks` — new (#522)

```yaml
semantic_checks:                # default: none (orch init writes migration rules, below)
  - name: migrations
    kind: sequence              # identity from the NAME of each file a branch adds
    paths: ["db/migrations/*.sql"]   # globs, repo-relative; ** crosses directories
    key: '^(\d+)_'             # regex over the file NAME; group 1 is the identity
    contiguous: true            # new numbers must follow the base's highest, no gap
    mode: block                 # block | warn (default) | off
  - name: endpoints
    kind: unique_key            # identity from each LINE a branch adds
    paths: ["internal/**/*.go"]
    pattern: '"(?:GET|POST|PUT|PATCH|DELETE) (/[^"]*)"'   # group 1 is the identity
    mode: warn
  - name: custom
    kind: command               # your own check
    run: scripts/check-collisions.sh
    mode: block
```

Collisions git cannot see: two tasks that each add migration `005` under
different file names merge cleanly and break the database after both are in;
two tasks that each register `GET /api/tests` compile and route to whichever
wins. Only what a branch **adds** is looked at (relative to where it left the
base), so what was already there never fires a rule.

- **`sequence`** reads an identity from the name of every file a branch adds
  under `paths` (files the base already has at the same path are not the
  branch's), and reports one the base already uses, one another open branch
  also adds, and — with `contiguous` — a number that does not follow the
  base's highest.
- **`unique_key`** runs `pattern` over every line the branch adds to a file
  under `paths` and reports an identity the base already has on a line of a
  file under `paths` (found with `git grep` in the base's tree), or that
  another open branch also adds. A key the branch also removes — a line moved
  or edited in place — is not new and never fires. Regexes over code have
  false positives: start with `warn`.
- **`command`** runs `run` with `sh -c` in the repository, with
  `ORCH_BASE_SHA`, `ORCH_HEAD_SHA` and `ORCH_OTHER_HEADS` (the other open
  branches' SHAs, space-separated) set. A non-zero exit is one collision whose
  reason is what it printed (500 characters at most); exit 0 is none. 5-minute
  limit. `paths` is not used.

**Migration rules `orch init` writes.** A new project whose repository already
has migrations gets a `semantic_checks` block for its stack, `mode: block`:
Alembic (`alembic.ini`'s `script_location`, else `alembic/`) as a `unique_key`
over `versions/*.py` keyed on `down_revision` — two new migrations naming the
same parent are two heads; Django, one `sequence` per `<app>/migrations`
(`^(\d{4})_`, `contiguous`); Supabase (`supabase/migrations/*.sql`); and
numbered SQL in `db/migrations/` or `migrations/`. A repository with none
(most often one scaffolded before its code exists) gets no block; add one when
the migrations appear.

Where it runs:

- **When a PR opens**: against the base and the branches of the other task PRs
  waiting on CI. Always a warning: a `semantic_collision` event naming the
  rule, the key, both files and the other task's PR (`at: pr_open`).
- **Before orch auto-merges a green PR** (`github.auto_merge`): against the base
  as it is now. A `block` rule keeps the PR open and sends the task back to
  its agent — the base merged into its kept work, the collisions in its
  feedback file — as a `retry.conflict` attempt; past `max_attempts` the task
  is blocked naming the collision. `warn` records the event (once) and merges.
  Without auto-merge every collision is a warning: a person merges.
- **Before a local land** (`vcs.provider: local`): against the base; `block`
  blocks the task with the reason, its work kept on `orch/<task-id>` (renumber,
  then `orch task-status <id> todo`).

A rule that is unusable (no name, an unknown kind or mode, no `paths` for
`sequence`/`unique_key`, a `key`/`pattern` that does not compile or has no
group, a `command` without `run`) is refused when the config loads. A check
that cannot run (a branch missing, git failing, a command that cannot start
or runs past its limit) is logged and finds nothing.

### `acp` — new

Routes any agent that speaks the [Agent Client Protocol](https://agentclientprotocol.com)
— the 46 of the [ACP registry](https://agentclientprotocol.com/get-started/registry)
(Claude through `claude-agent-acp`, Codex through `codex-acp`, Gemini CLI,
OpenCode, pi, Copilot, Cursor, goose…) or any local ACP command — with one
backend, `acp`:

```yaml
# model_router.yaml
acp/codex-acp/gpt-5.6-luna:
  backend: acp
  cli_model: codex-acp/gpt-5.6-luna   # <agent id>[/<model>]
  tier: standard
# config.yaml (optional)
acp:
  agents:
    opencode: [opencode, acp]         # the command that runs an agent id
```

`cli_model` is the agent's id and, after the first slash, the model to set
(a model id may itself hold slashes: `opencode/opencode/big-pickle`). The id
is looked up in `acp.agents`, else in the registry snapshot orch ships
(`internal/acp/registry.json`, refreshed before each release by
`scripts/update-acp-registry.sh`; orch makes no runtime call to the
registry), which runs it with `npx`, `uvx` or its binary on PATH; an id
neither knows fails the dispatch with the list of ids. An agent newer than
the snapshot, or a pinned version of one, goes in `acp.agents`. `orch init --model acp=<agent>/<model>` writes such a route; the
model is checked when the session opens, against the choices the agent
offers, since an agent lists them only then.

`acp.agents` names a program that runs with your permissions, and a cloned
repository's `config.yaml` is its author's: the desktop app shows the exact
command and asks before a chat first runs a folder's own command, per folder,
and asks again when the command changes (see `desktop/README.md`, *Agent
commands from a folder's config*; the question names the folder files the
command runs, which it trusts by name, not by content, and a linked worktree
shares its repository's answers). `orch run` and `orch acp run` do not ask;
they hold to [your approval](#approving-an-acp-agent) instead. A folder on a server is asked about the same way: the server's
daemon starts a folder's own command only once the desktop sends it as
allowed. Registry agents (`npx`, `uvx`) are never asked about although they
run in the folder; that README section lists what is not covered.

Each dispatch runs orch's own bridge, `orch acp run --config <the run's
config.yaml> --agent <cli_model>`, in the task's worktree (with `orch run
--config <file>`, `acp.agents` is read from that file): it starts the agent, opens a session with orch's MCP
server (so the agent reports through orch's tools), sets the model and the
route's `effort` (as the agent's `thought_level` option, when it offers one;
otherwise it says so and runs at the default), sends the prompt and answers
every permission request with `allow_once` — nobody is there to ask; a
request that offers no `allow_once` is cancelled, never answered with a
lasting `allow_always`. A `config.yaml` that exists but does not load stops
the dispatch instead of falling back to the registry. The
session's updates go to the task's log; the run succeeds when the turn ends
with `end_turn`. ACP reports no token counts, so the budget window estimates
them from the prompt and the output; a cost the agent reports in USD is
recorded as spend.

#### Approving an ACP agent

In an unattended run orch allows **everything** an ACP agent asks for,
including what you refused for claude, and the project's files choose both
which tasks go to an agent (the router) and the command that runs it
(`acp.agents`). So, in a folder where you have answered the
[claude permissions](#dispatch), or decided anything about an
ACP agent (approved, removed or left one), orch starts an ACP agent only once
you approved it. A decision on an agent does not answer the claude permissions.

```bash
orch approve acp <agent>            # shows what you approve; type yes
orch approve acp <agent> --revoke   # takes the approval back
orch approve acp <agent> --leave    # leaves it unapproved: its tasks wait
```

An agent that cannot be approved can still be left; it stays left until its
command can be approved.

Until then its tasks wait: no attempt is spent, nothing is marked as failed,
the other tasks go on, and a run with nothing else left ends saying which
command approves it. That holds for a first attempt, a retry, a hand-over, an
escalation and `orch acp run` itself. In a folder where you have answered
nothing, the run only warns, as before. `orch doctor` and
`orch claude-permissions` list the agents; the approval is kept in
`~/.orch/approvals.json`, and no flag, `orch init` or `orch start` gives it.
For a project on a server, approve on the server.

**Chat is not held.** A conversation with an ACP agent (the app's chat) shows
you each request the agent makes and waits for your answer. What you refused
for claude is not applied there either: you answer. Planning runs on claude,
and reviews do not run on ACP.

**Sandboxed dispatches.** With `dispatch.sandbox` the agent's process cannot
read your approvals. The run checks them itself and hands the bridge the pin of
the command it checked; the bridge starts only that command.

**What the approval covers**: the agent's id; the command as resolved, from
`acp.agents` or the registry snapshot; the project's folder and `origin`; the
content of the files outside the project that the command names; and, for
`npx`, `npm`, `pnpm`, `yarn` and `bun`, the `.npmrc` of the project's folder.
Any change asks again. A command that runs a file of the project (`./agent.sh`,
`node agent.js`) cannot be approved: the file could change after your yes, and
each task runs its own checkout's copy.

An interpreter, a shell, a build tool, a package manager or a wrapper such as
`env` can be approved only when orch can tell that what it runs is outside the
project:

- a file outside the project, given by its absolute path as the first argument
  (`node /opt/agent/main.js`, `sh /opt/agent/run.sh`, `java -jar /opt/a.jar`);
  the approval pins its content;
- a package of an exact version through `npx`, `uvx`, `pnpm dlx` or `bunx`.

`bun`, `deno`, `tsx`, `ts-node` and `lua` load code that their working folder
names, so they cannot be approved in either form.

**Where a package runner starts.** orch starts `npx`, `uvx`, `pnpm dlx` and
`bunx` in an empty folder of its own, `~/.orch/acp-run/<random>`, with a
`package.json` of `{}`, so they take no package or setting from the project's
folder or from a shared temporary one. orch removes it at the end, and at a
later start those a crash left. It refuses to use `acp-run` when it is a link,
belongs to another user or others can write it. With `dispatch.sandbox` the
agent is given its own folder only. The agent's session still works in the
task's folder, and chat starts these runners the same way. So a relative path
among their arguments cannot be approved.

So `node .`, `npm start`, `make agent`, `go run .` or `env NODE_OPTIONS=... node`
cannot be approved. **For any other program orch cannot know whether it reads or
runs files of the project**; what you approve says so.

**What it does not cover**:

- A registry agent run with `npx` or `uvx` is pinned to a package **version,
  not to its content**: it is downloaded when it runs, its dependencies are
  not pinned.
- A program found on `PATH`, a registry binary agent included: its name, not
  its content.
- What a command loads by itself: a script that calls another, a module named
  with `-m`, the text of `sh -c`, and the settings the agent reads from the
  folder.

### Misc

```yaml
strict_files_phases: []        # phases where `files[]` is enforced
default_timeout_multiplier: 1.5  # timeout = estimateHours × this
```

---

## `model_router.yaml` — the routes

`.orchestrator/model_router.yaml` maps each `tasks.json` model key to a
backend CLI, its `cli_model`, a `tier` (premium | standard | cheap), and
optionally `fallback_cli_model`, `escalation_model`, `failover`, `effort`,
`service_tier`, `task_size` and `server`. The field list is in the packaged file's header
(`internal/scaffold/defaults/model_router.yaml`); `orch router` maintains it.

**`effort` per backend (#576).** The reasoning effort the route's CLI runs at;
unset, the CLI's own default. `orch validate` (and every command that loads
the router) refuses a level the backend does not take, naming the ones it does.

| Backend | Levels | Passed as |
|---|---|---|
| `codex` | `low`, `medium`, `high`, plus any higher level (`xhigh`, `max`, `ultra`, …) codex's model catalog lists for the route's `cli_model` | `-c model_reasoning_effort="<level>"` |
| `agy` | `low`, `medium`, `high` | `--effort <level>` |
| `muse` | `low`, `medium`, `high` | `--reasoning-effort <level>` |
| `pi` | `off`, `minimal`, `low`, `medium`, `high`, `xhigh` | `--thinking <level>` |
| `acp` | whatever the agent offers (codex-acp: `low` … `ultra`) | the session's `thought_level` option; not offered → the agent's default, with a warning |
| `claude`, `gemini`, `opencode` | `low`, `medium`, `high` (accepted, not passed) | — |

The codex catalog is `$CODEX_HOME/models_cache.json` (`~/.codex/` when
`CODEX_HOME` is unset), which codex writes and refreshes as it runs; orch only
reads it, offline, and only for a route asking for more than `high`. Its
`supported_reasoning_levels` per model decide, so a level codex adds later
needs no orch release. No catalog, or a model it does not list, leaves
`low | medium | high`, and the error names the file it looked for:

```
entry 'codex/gpt-5.6-luna' field `effort` must be one of 'low' | 'medium' | 'high' | 'xhigh' | 'max' for codex model 'gpt-5.6-luna' (codex's model catalog, ~/.codex/models_cache.json), got 'ultra'
```

**`failover` (#439).** An ordered list of other route keys in the same file
(`failover: [codex/gpt-5.4, gemini/gemini-2.5-flash]`). When the route's
provider runs out of quota — a `rate_limit` failure, or claude's
`rate_limit_event` saying the window is rejected — the retry goes to the
first entry whose provider is not exhausted, with no backoff and in the same
worktree, instead of waiting out `retry.rate_limit`. The provider stays
exhausted until its reset (claude's `resetsAt`, else
`retry.rate_limit_backoff_seconds`, or `retry.rate_limit.backoff_seconds`
when set), and later tasks of the run on that route dispatch straight to the
failover. A target without a `failover` of its own continues down the rest of
the list. The spend row, the `dispatch`/`retry` events and the dashboard name
the backend that ran. An entry that is not a route, or the route itself, is a
load error. Without `failover` nothing changes.

**`task_size` (F28).** `task_size: small` says that the route takes small tasks
only. It is for a model that executes a well-defined task and does not plan, such
as an open-weight one:

```yaml
pi/qwen:
  backend: pi
  cli_model: ollama/qwen3-coder   # one that `pi --list-models` shows
  tier: cheap
  task_size: small
```

`small` is the only value; any other is a load error, and an empty `task_size:`
is the same as no field. It is not `tier`: a tier says what a route costs, and a
cheap model can be able to do a normal task. orch never writes the field, neither
in a packaged route nor in one it infers, because only you know what a model can
handle. A route without it takes normal tasks and works as before.

The size belongs to the route, not to the task. When a `failover` or an
`escalation_model` moves a task to another route, that attempt has the size of the
route it lands on.

**A small task stays in its files.** With `verify.enabled`, an attempt on a small
route whose task lists `files` fails the verify when its change touches another
path; a rename counts as both its names. An entry may be a file, a directory or a
glob (`**` for any depth), written from the project's root or the repository's;
`.`, `./` and `**` are the whole project, and a line or an anchor after a path is
ignored. A list with only words in it, none a path, is not checked. Also allowed:
the lockfiles of `package.json`, `go.mod`, `Cargo.toml` and `pyproject.toml`, new
files whose name says they are tests (`_test.go`, `.test.`, `.spec.`,
`test_*.py`) or that are added under a `testdata/` or `__snapshots__/` directory,
and what orch itself leaves in the worktree (`.orch-ci-feedback.md`,
`.orch-package.diff`, `.orch/knowledge/`, `.orchestrator/`). Only the task's own
commits count, from where its work started: not what a merge of the base or of a
dependency brought, nor what the base orch recorded for the task already has
(without one, the local base or `origin`'s). Where orch does not know that start
(no worktree) or a squash or rebase left it out of the branch's history, the list
is not checked: the verify result says so, on the task and in the app. A task with no `files`, and an
attempt on any other route, are not held to a list.

**`server` (F29).** Where the model server of the route answers, so that orch can
tell a server that is down from a task that failed.

```yaml
pi/qwen:
  backend: pi
  cli_model: llamacpp/qwen3-coder
  tier: cheap
  task_size: small
  server: http://127.0.0.1:8080/v1   # optional
```

It is an `http` or `https` URL with no user or password in it, or `none` to never
probe the route; anything else is a load error that names the route. Without it, a
`pi` route takes its provider's `baseUrl` from pi's `models.json`, and a route of
another backend has no server.

orch reads that address, and the provider's `api`, and nothing else of the file:
never the key. The provider is `cli_model` up to the first `/`. The file is in
`$PI_CODING_AGENT_DIR`, else `~/.pi/agent`; a changed file is read again while the
run lives. The route has no server when the file or the provider is not there, or
`baseUrl` is missing, has a `$`, has a user or password, or is not `http`/`https`;
when `api` is written and does not start with `openai`; when the file is over 4 MiB;
or when `PI_CODING_AGENT_DIR` is a relative path, which pi resolves in each task's
directory. A `baseUrl` written on one model of the provider is not looked at. Write
`server:` to say another address, or `server: none` and orch neither reads the file
for that route nor probes it.
When the address in the file changes while a run lives, the new one is asked, a
pause of the old one ends with `route_resumed`, and an attempt already running is
judged by the address it started with.

Down is: no answer (refused, timeout, DNS, TLS), ngrok's error header, or a 502,
503, 504, 520 to 527 or 530, which a proxy or tunnel gives with nothing behind it.
Any other status is up, so a tunnel that answers 404 for a server that is gone is
not seen as down. When the environment's proxy applies and the server is down
through it, it is asked again without (pi may not use the proxy), within the same
5 s; either answer counts. `server: none` turns the check off.

**The pause.** Before a dispatch, `orch run` asks `GET <server>/models` (5 s, no
redirects, no key) unless the server answered well in the last 10 s; the task
waits for the answer, off the run loop. A server that is down, as above, pauses
every route with that address (a final slash makes no difference):
their tasks wait, spending no attempt, and are not handed to another route; the
other routes go on. The run stays open, records `route_paused` and notifies. It
asks again every 15 s, and two good answers in a row resume the routes
(`route_resumed`, and another notification). A server paused again within 10
minutes of resuming is recorded but not announced a second time, unless it is
still down 10 minutes later; only a pause that was announced says the server
answers again. The address is
printed only as `scheme://host[:port]`. Nothing is kept between runs: a new run
asks again. In semi mode the operator is asked about a task once its server
answers, and again if the task or its route changes before it starts.
`orch estimate` asks nothing. `model_router.yaml` is read when the run starts,
so a changed `server` needs a new run.

**After a failed attempt.** When an attempt on such a route fails or times out,
orch reads the error the CLI reports as such and probes the server. A line of the
output is not read, because it may be your own tests': where a CLI gives no
structured error (agy never does), only the probe decides. It is the server's failure (`server_down`) when the message is a 401, a
403, `unauthorized`, `forbidden` or `invalid api key`; when the probe is not up;
or when the message is a refused, failed or cut connection (`ECONNRESET`,
`socket hang up`, `terminated`), a 500, 502, 503 or 504, or `out of memory`. A `server_down` attempt is not the task's: it spends no try,
is not handed over, keeps its worktree and runs again 15 s later with the same
attempt number. It counts in no success rate of its route, nor as a failed
attempt in the receipt and `orch bench`. A probe that is not up pauses the
server at once; so does a rejected key, recorded as `the server rejects the key`
in place of the agent's message; three `server_down` in a row with the probe up
pause it as failing. A pause for the key or for failing ends by itself after 10
minutes: `orch` records `route_resumed` and tries again.

One task gets 5 `server_down` attempts in a row with the server answering. After
those, such a failure is the task's own: it spends a try and is treated as any
failure, so a task that always fails that way ends blocked and the run ends.
Other tasks do not reset the count. While the server does not answer nothing is
counted, and a rejected key never counts: the route stays paused, resuming every
10 minutes, until you fix it. After a restart of the run the counts start over.

A server behind a public tunnel needs a key, set in the agent's own configuration; orch never reads it.

**A small task's prompt carries its section of the spec (F28).** On a small route
the prompt has the task's own section of the spec, whole, up to 8,000 characters,
and tells the agent not to open the file. A longer section stays in its file, and
so does one that would take the whole prompt over its limit of 24,000: the agent
is then told to read only that section. If you edited the task's description after
`orch atomize`, the description goes in front of the section, and nothing tells
the agent which of the two is right. So to change something in a task, or to take
it out, edit the spec too; otherwise the prompt has both versions, or the old one.

**A small route runs with skills off (F28).** Skills cost a model context on every
request, and a small task has what it needs in its own text. So a route with
`task_size: small` launches its CLI with every skill off, where the CLI can do it:
yours, the ones the CLI brings and **the project's own too**. A task that needs a
skill of the project goes on a route without `task_size`, where nothing changes.

| Backend | Skills off | What orch adds to the launch | Checked on |
|---|---|---|---|
| `pi` | all | `--no-skills` | 1.7.0 |
| `codex` | all | `-c skills.include_instructions=false` | 0.180.0 |
| `opencode` | all | a last rule in the `permissions` of `OPENCODE_CONFIG_CONTENT`: `{"action":"skill","resource":"*","effect":"deny"}` | 2.5.1 |
| `claude` | all | `--disable-slash-commands --disallowedTools Workflow` | 2.1.358 |
| `muse` | some | `--no-foreign-personal-context`: the skills and personal rules it takes from other CLIs. Its own skills and its built-in ones stay on | 1.5.5, its `--help` only |
| `gemini` | none | nothing: only its settings files turn skills off, and orch does not edit them | 0.72.0, its documentation |
| `agy` | none | nothing: it documents no option for it | 1.6.4, its documentation |
| `acp` | none | nothing: it depends on the agent behind the bridge | — |

The four that say *all* were measured: the CLI ran against a local server, and the
request it sent had no skill in it. A small route on the other four still runs its
task, with the skills the table says stay on.

What stays on: the MCP servers, where the CLI has them, and the project's
`CLAUDE.md` or `AGENTS.md`. On claude, your permission rules, environment and
hooks stay too; it also loses the `Workflow` tool, whose description grows when
skills are off. The skill files stay on disk, so an agent could still open one by
its path.

An `OPENCODE_CONFIG_CONTENT` of your own is kept, and orch's rule goes after yours,
because opencode applies the last one that matches. The rules of a single agent go
after all of these, so a skill that `agents.build.permissions` (or the older
`agent.build.permission`) allows, in your `opencode.json` or the project's, stays
on. If the `permissions` of your `OPENCODE_CONFIG_CONTENT` is not a list, the
dispatch fails and says so.

**Where a new project's routes come from (#397).** `orch init` and `orch
start` begin from orch's packaged routes for the CLIs on PATH, and ask each
installed CLI that can list its models which ones it runs now:

| CLI | Model list | |
|---|---|---|
| `opencode` | `opencode models` | one `provider/model` per line, only the providers you configured |
| `agy` | `agy models` | `id<TAB>name` per line |
| `codex` | `codex debug models` | the bundled catalog, JSON; the models it shows (`visibility: list`) |
| `pi` | `pi --list-models --no-extensions --offline` | a `provider model …` table, on stderr when stdin is not a terminal; only providers with a key appear. Extensions are off here and in every pi dispatch (`--no-extensions`): a repository's `.pi/extensions` would otherwise run at pi's startup. No packaged route runs pi: choose its model with `--model pi=<provider/model>` |
| `claude`, `gemini`, `muse` | none | packaged routes as they are |

The list only **removes**: a packaged route whose `cli_model` its CLI does
not list is not a tier default and is not seeded (an `escalation_model` that
pointed at it is dropped with it). Tier, effort and fallbacks still come from
the packaged route. Listed models with no route are printed, not added. A
CLI that lists models while no packaged route runs any of them (an opencode
account with only its free models, say) gets no model: orch cannot tell
what they cost, so it never picks one. Init's summary says so and how to
choose: `orch init --model opencode=<model>` (one it lists, repeatable per
CLI), or the wizard, which shows the list and asks (Enter skips). The chosen
route — keyed `<cli>/<model name>`, standard tier — goes into the project's
`model_router.yaml`, template or not, and fills the tier defaults no other
CLI fills. `orch doctor --smoke --model opencode=<model>` smokes it. Each CLI gets 5 seconds; one that fails, hangs or prints nothing readable keeps
its packaged routes, and the summary says so. Discovery writes no config key
and nothing to turn off: offline, it is the packaged router as before.

"Listed" is not "works" — an account may not reach a model its CLI lists —
so afterwards it is a hint, not a gate: `orch doctor`'s `models.available`
warns about routes whose model their CLI no longer lists, and never fails a
run.

## Recipes (F31)

A recipe is a one-time write of the keys and routes above; no file records
which one a project got, so change a piece where it lives.

| Key | `simple` | `economic` | `own` |
|---|---|---|---|
| Planner and closer route | none added | `claude/sonnet`, or a packaged standard `codex` route without claude | same |
| Small route (`tier: cheap`, `task_size: small`) | none | `opencode`, the model you pick | `pi`, the `provider/model` you pick |
| `verify.reviewer`, `review_model`, `ocr_provider` | not written: another installed CLI reviews, and with only one nobody does | `ocr`, your model, `openrouter` | `ocr`, your model, your provider's name |
| `concurrency.per_provider` | — | `opencode: 3` | `pi: 1` |
| `budgets.yaml`, every preset | — | `opencode` 20000000 tokens a day | no `pi` entry |
| `vcs.provider`, `dispatch.base_branch`, `vcs.pr_base` | — | `local`, `orch/work`, the branch you were on | same |
| The sample task | — | on the small route | same |

With neither claude nor codex installed, `economic` and `own` are refused, and
so is the same model to do and to review. With `economic`, put a credit limit
on the OpenRouter key: orch cannot check that it has one. Open Code Review
needs its own setup and `orch approve ocr`; until then another AI reviews.

At `orch init` the work branch (`--work-branch`, default `orch/work`) is
created where you are and **not checked out**: finished tasks land on it and
your folder stays as it is. One that exists is reused. With no commit, or no git
repository, no branch is made and init prints the command that makes it.

On an existing project only packaged values are replaced: routes are added,
never edited; the review keys only when `verify.reviewer` is empty;
`per_provider` when absent, 2 or 3; a budget entry only where the preset still
holds the packaged one; `vcs.*`, `dispatch.base_branch` and `tasks.json`
never (the lines to set by hand are printed).

---

## Personal files

Four files in your home say what may be sent or run in your name on this
machine. They are yours: no project holds them, and no project config can set
what is in them (a `hooks` key in `config.yaml` is an unknown key).

| File | Holds | Written by | Refused when |
|---|---|---|---|
| `~/.orch/approvals.json` | what you approved | `orch approve ocr`, `orch approve hooks`, `orch approve origin` | not a regular file, not yours, any permission for group or others (it is written 0600) |
| `~/.orch/judge.json` | your judge choice per project, your keys, and the addresses of `own` and `9router` | `orch judge`, the desktop app | as `approvals.json` (it is written 0600) |
| `~/.orch/hooks.yaml` | your commands | you, in an editor | not a regular file, not yours, writable by group or others, does not parse |
| `~/.orch/telemetry.json` | whether this computer sends [telemetry](TELEMETRY.md), and where | `orch telemetry on` / `off`, the desktop app, or you, in an editor | not a regular file, not yours, writable by group or others |

Each is also refused when `~/.orch` is not yours or is writable by group or
others, or when `HOME` is not an absolute path. A refused file approves
nothing, orch says why, and `orch approve` does not overwrite it.
`approvals.json` inside the project it would approve counts for nothing.

**`orch approve`** shows what you are about to approve and writes only when you
type `yes`. It refuses with no terminal and when `ORCH_TASK_ID` is set, and no
flag skips that.

- `orch approve ocr` shows the project's folder, its `origin` and the sentence
  `Open Code Review will send this project's code to <OpenRouter | the provider
  <name> of orch's own OCR settings> (model <id>).` (the settings are orch's own,
  `~/.orch/ocr`), from `verify.ocr_provider` and
  `verify.review_model`. The approval is for that folder, with symlinks
  resolved: another clone, or the same one moved, asks again, and so does
  another provider, model or `origin`. The `origin` is kept without user or
  password, as it is written: changing it from ssh to https asks again. Only
  http, https, ssh, git and file URLs, `host:path` and local paths are kept
  readable; any other address (a remote helper's `name::address`, one with a
  query) is kept as a digest.
- `orch approve origin` lets orch ask a local `origin` what the remote has, for
  this project, until the address changes.
- `orch approve hooks` shows each hook's events, command and timeout, and
  whether it is approved or new or changed. From a folder inside a project
  that holds your `~/.orch`, it refuses. A hook whose program was removed is
  shown as not there and not asked about.

### `hooks.yaml`

Anyone can write their own hooks. Each person's live only on their machine and
are approved there, and a project never brings any.

A complete one, told when a run ends. Write the script, readable and runnable:

```sh
#!/bin/sh
# /Users/me/bin/orch-ended: keeps the event orch sends.
cat >> "$HOME/orch-ended.log"
```

name it in `~/.orch/hooks.yaml`:

```yaml
hooks:
  - events: [run_ended]
    command: ["/Users/me/bin/orch-ended"]
```

then `chmod +x /Users/me/bin/orch-ended`, and in a project, at a terminal, run
`orch approve hooks`, read what it shows and type `yes`. The next `orch run`
prints `hooks: 1 approved, 0 waiting`, and the log gets one line when it ends.
One approval counts in all your projects; change the hook or its script and
approve it again.

More of the format:

```yaml
hooks:
  - events: [needs_attention, run_ended]
    command: ["/usr/local/bin/my-notify", "--quiet"]
    timeout_s: 30        # default 30, at most 300
```

| Event | Fires when | `reason` |
|---|---|---|
| `needs_attention` | a task is blocked, also on its CI or its agent's question; the run is stalled; an agent looks stuck; the hand-over cap is reached | `question`, `ci`, `stalled`, `looping` or none |
| `agent_cut` | an attempt cut as `stalled` or `looping` is handed to another route | the cut |
| `task_handed_over` | a task is handed to another route | the cause |
| `server_down`, `server_back` | a model server stops or answers again | `down`, `key`, `failing` |
| `run_ended` | `orch run`'s run returns, however it ended; `status` says how | |

A killed `orch` runs none. The webhooks and notifications are sent first and
never wait for a hook. `orch run` never waits for one either, except that
before it exits it gives those still running their timeout. It says how many
are approved and how many wait, and each is checked again
before it runs. `orch bench`, `orch knowledge curate` and `orch doctor`'s smoke
test run none. An entry is skipped, with a
warning, when `command[0]` is not an absolute path, it names no event, or one
is unknown. An unknown key makes the file not parse.

A hook's approval covers its events, argv, timeout and the content of every
argv element that is an absolute path to a file, so a script named by its full
path is covered too (`["/bin/sh", "/Users/me/x.sh"]`). **Not covered**: a
script named by a relative path, a program found through `PATH`
(`/usr/bin/env x`), the interpreter a script's `#!` line names, and the files a
script calls. The hash is taken before the hook runs, not as it runs: a file
changed in between is not seen.

### How a hook runs

- Without a shell, in your home folder, started by its path, in its own
  process group.
- **Environment**: orch's own, secrets included, without `ORCH_TASK_ID`,
  `ORCH_PROJECT_ID` and `ORCH_PROJECT_ROOT`, plus `ORCH_HOOK_EVENT`. Names
  that come from the project are only in the JSON.
- **stdin**: one JSON object, `{"version":1,"event","project","project_root",
  "run_id","task_id","reason","from","to","server","status"}`. A field is left
  out when it is empty or has characters outside its set. `reason` is one of
  `question`, `stalled`, `looping`, `verify`, `timeout`, `ci`, `down`, `key`,
  `failing`; `status` one of `completed`, `failed`, `interrupted`. No title,
  note, error or finding is sent.
- Its output is discarded. At most 4 hooks run at once; more are dropped.
- At `timeout_s` its process group gets SIGTERM. SIGKILL follows when the
  command itself dies, or 2 seconds later if it does not: what it started
  gets no more time than it takes. A process that left the group (`setsid`, a
  daemon) survives the timeout, and what the command leaves running after it
  exits by itself is not stopped.
- Each hook's last result (event, time, `ok`, `exit <n>`, `timeout` or
  `not started`) is kept in `~/.orch/hooks-status.json`.

### What an approval is worth

These checks stop accidents and a cloned repository's settings, **not a hostile
agent running as the same user**, which without a sandbox (macOS has none) can
fake a terminal, unset the variable or write the file. It can also ask the
remote workspace daemon, which runs unconfined, for a terminal.

A cloned project's own `verify.commands` run as you. An approval guards against
the project's settings, not against code of it that you already run.

With `dispatch.sandbox` (Linux), the agent's own process cannot open any
of them, nor `~/.orch/credentials`. That does not reach code the agent leaves behind to be run later outside
the sandbox: your project's `verify.commands`, `verify.e2e` and `verify.app`
run unconfined, as do git hooks or tool settings in a folder the sandbox lets
the agent write (its CLI's config, `~/.cache`).

---

## Keys that are ignored

orch carries on. It does **not** fail: a config written by an older version
must keep working, which is the whole point of the compatibility contract. It
warns once per key when it loads the file, except about
`retry.<class>.escalate_model`, which only `orch doctor` reports.

| Key | Why it is gone |
|---|---|
| `findings.*` | The findings feature was removed |
| `dashboard.board_url` | The ExcaliDash embed was removed |
| `dashboard.kanban` | Kanban defaults moved into the SPA |
| `dashboard.tunnel` | The tunnel moved to a top-level `tunnel:` block, where `enabled: true` is all it needs |
| `tunnel.stop_timeout_s` | The tunnel stops within a fixed grace period |
| `dashboard.server` | Host and port are CLI flags |
| `retry.<class>.escalate_model` | It never did anything; the route changes the model (`escalation_model`, `fallback_cli_model`). `orch doctor` reports it (`config.retry`), and exits 1 like on any warning |

Anything else unrecognised gets a generic warning naming the path. That is
usually a typo — `wortree_mode` parses fine as YAML and does nothing.

Delete the keys when convenient. Nothing breaks if you leave them.

---

## Environment variables

Config lives in `config.yaml`. These few things are environment variables
instead, because they belong to one invocation rather than to the project.

| Variable | What it does |
|---|---|
| `ORCH_FAKE_PROVIDER` | Replay canned CLI output instead of running any coding CLI |
| `ORCH_NO_UPDATE_CHECK` | Turns off orch's own update notice and gate and the agent CLIs' version check (`update.check_clis`) |
| `ORCH_NPM_REGISTRY` | The npm registry the agent CLIs' version check reads (default `https://registry.npmjs.org`), for a mirror |
| `DO_NOT_TRACK` | Disables telemetry (G8.6) regardless of your choice in `~/.orch/telemetry.json` — see [`TELEMETRY.md`](TELEMETRY.md) |

### `ORCH_FAKE_PROVIDER`

Set it to a directory and no provider CLI is executed: every dispatch replays
a file from that directory instead. Nothing is sent to an API and nothing is
spent, while the rest of the dispatch path — the fork, the process group, the
prompt on stdin, the timeout, the parse, the classification, the spend and
event rows — runs exactly as it does in anger.

The directory holds one file per canned response, per backend:

```
<dir>/<backend>/<task id>.out      what the CLI would have printed
<dir>/<backend>/<task id>.exit     its exit code, as decimal text (default 0)
<dir>/<backend>/<task id>.sleep    seconds to sleep first (default 0)
```

A file named `_default` answers any task the directory has no specific file
for, so one response can cover a whole run:

```
mkdir -p /tmp/fake/claude
echo '{"type":"result","subtype":"success","is_error":false,"total_cost_usd":0,"usage":{}}' \
    > /tmp/fake/claude/_default.out
ORCH_FAKE_PROVIDER=/tmp/fake orch run
```

`.sleep` is what makes a timeout reproducible: a response that sleeps longer
than a task's timeout (`estimateHours × default_timeout_multiplier`) drives
the real SIGTERM → 10s → SIGKILL escalation against a real process.

A task with no matching `.out` file and no `_default.out` is an error, not an
empty response. A fake run that silently dispatched nothing would look green
while testing nothing.

---

## Files orch writes outside the project

Everything a project needs lives in it (`tasks.json`, `.orchestrator/`,
`.orch/`, `.claude/settings.json`, `.mcp.json`) and in its worktrees next to it
(`<project>.worktrees/`). A few commands write into **other tools' own
directories** in your home, because that is the only place those tools read.
Each says so with a line naming the path, at the moment it writes:

| Path | Written by | What |
|---|---|---|
| `~/.claude/skills/<name>/SKILL.md` (or `--path`) | `orch install-skills` (default target), `orch start` before claude plans | orch's embedded skills, for Claude Code. `✓ installed claude skills in <dir>: …`; `install-skills` lists each file, `--dry-run` too, before writing. A copy you edited is kept unless `--force`. |
| `$CODEX_HOME/skills/<name>/SKILL.md` (`~/.codex/skills` when unset) | `orch install-skills --target codex`, `orch start` before codex plans | The same skills, for codex. |
| `~/.gemini/antigravity-cli/settings.json` | `orch agy-permissions`; `orch init` / `orch start` when the project routes to agy (unless `--no-permissions`) | agy's allow rules for orch's report scripts (`permissions.allow`). Shown and asked first (written without asking under `--yes` or batch `init`), then `Added <rules> to <path>.` agy reads permissions only from this file, so they apply to every agy session. |

orch's own state outside the project is under `~/.orch/`: the update check's
cache (`update-check.json`) and the agent CLIs' latest versions
(`cli-versions.json`), `telemetry.json` (your choice), `telemetry/` and
`install_id` for [telemetry](TELEMETRY.md#files-on-disk), `telemetry-notice`
once you have been told where the usage ping is turned on, `credentials` after `orch cloud login` /
`orch cloud setup`, your [personal files](#personal-files) (`approvals.json`
after `orch approve`, `hooks-status.json` after a hook runs), and the desktop app's `bin/`, `workspace/` and `run/`.
Those are not announced on each write; `ORCH_NO_UPDATE_CHECK=1` stops the two
caches.

---

## Related

- [`history/SQLITE-BACKEND.md`](history/SQLITE-BACKEND.md) — historical: the SQLite backend as the Python line introduced it; `orch migrate` is in [`CLI.md`](CLI.md)
- [`DASHBOARD-PROFILES.md`](DASHBOARD-PROFILES.md) — profiles, tokens, tunnels
- [`PREFLIGHT.md`](PREFLIGHT.md) — what `orch doctor` checks
- [`TELEMETRY.md`](TELEMETRY.md) — what orch sends, field by field, and how to turn it off
