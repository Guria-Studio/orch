---
type: discovery
project_id: orch
generated_by: orch-discover
generated_at: 2026-12-05
commit: 34f36d2
---

# orch desktop — discovery

**Scope: `desktop/` only** — the Wails v3 Go app (`desktop/*.go`, its own Go
module) and its React SPA (`desktop/frontend/`). The rest of the repository
(`cmd/`, `internal/`, `web/`) is out of scope and appears here only where
`desktop/` depends on it. Everything below describes the committed tree at
`34f36d2` (`origin/develop`, read in a clean worktree), and every `path:line`
is at that commit. `scripts/desktop-dev.sh` is **untracked** in the main
checkout and absent from `origin/develop`; it is cited as such.

**History.** First written at `5e05bd7` for plan 001 "Orca-style IDE features"
(quick open ⌘P, project search ⇧⌘F, side-by-side task diff;
`docs/prd/001-ide-navigation-and-task-review.md`,
`docs/arch/001-ide-navigation-and-task-review.md`). Updated at `34f36d2` after
`git log 5e05bd7..origin/develop -- desktop/` (#654–#683: task worktrees in the
confinement, quick open, project search, task diff). `internal/`, `cmd/`,
`.github/` and `Makefile` did not change in that range
(`git diff --stat 5e05bd7 34f36d2 -- internal cmd .github Makefile` is empty).

**This update feeds the plan "remote workspace"** (decided by the user
2026-12-05): like VS Code Remote-SSH, files, git, terminals, `orch run` and the
agents run on a server; the desktop app on the Mac is only the interface.
Transport is SSH with the user's `~/.ssh/config` and keys, the same over a
Tailscale IP or Tailscale SSH; no tsnet dependency. Section **3.7** is the
deep read for it: every bound method, what it touches, and what would have to
cross the wire.

## 1. Components and deployables

| Component | Entrypoint | Built by | Started by |
| --- | --- | --- | --- |
| Desktop app (Go, Wails v3) | `desktop/main.go:30` (`func main`) | `wails3 task package` → `desktop/Taskfile.yml:28-31` → `desktop/build/darwin/Taskfile.yml:34` (`common:build:frontend`) | `wails3 dev` (`desktop/Taskfile.yml:38-41`, Vite on port 9245 by default, `desktop/Taskfile.yml:13`); the packaged `bin/orch.app` (`desktop/README.md:132-134`) |
| SPA (React, embedded) | `desktop/frontend/src/main.tsx:26` → `src/App.tsx:53` | `pnpm build` = `tsc && vite build` (`desktop/frontend/package.json:9`) into `frontend/dist/app` (`desktop/frontend/vite.config.ts:19-20`) | embedded with `//go:embed all:frontend/dist` (`desktop/main.go:24-25`), served at `/` via `fs.Sub(dist, "frontend/dist/app")` (`desktop/main.go:45`) |
| TS bindings | `desktop/frontend/bindings/**` (committed) | `wails3 generate bindings -f … -clean=true -ts -i` (`desktop/build/Taskfile.yml:176-191`), a dep of `build:frontend` (`desktop/build/Taskfile.yml:89`) | imported by the SPA (`desktop/frontend/tsconfig.json:24` includes `bindings`; Vite plugin `wails("./bindings")`, `vite.config.ts:22`) |
| Dev launcher (untracked) | `scripts/desktop-dev.sh` | — | checks prerequisites, installs the pinned Wails CLI, refuses a second session, then runs `wails3 dev` (`scripts/desktop-dev.sh:2-8`) |
| macOS signing | `desktop/scripts/sign-macos.sh` | CI only, on push to main (`.github/workflows/desktop.yml:66-80`) | — |

There is no network listener: the portfolio API and the page share Wails'
asset handler in-process (`desktop/main.go:65`, `desktop/main.go:141-158`).

**Bound services** (each `application.NewService`, `desktop/main.go:52-64`):
`ChatService` (`chat.go`, `chat_store.go`, `agents.go`, `prompt.go`), `Projects`
(`projects.go`, `settings.go`, `init.go`, `usage*.go`), `Files` (`files.go`,
`files_ops.go`, `gitinfo.go`, `prompt.go:177`), `Terminals` (`terminal.go`),
`Browser` (`browser.go`), `Tunnels` (`tunnels.go`), `Vault` (`vault.go`,
`vault_token.go`), `Skills` (`skills.go`), `Git` (`git.go`, `taskdiff*.go`),
`Search` (`search.go`, `paths.go`, `grep.go`, `grepwalk.go`, `snippet.go`;
new, `main.go:43`, `main.go:62`), and Wails'
`notifications.NotificationService`. `Files.Worktrees` lives in
`worktrees.go:57`. 97 bound methods in all (the committed bindings under
`frontend/bindings/github.com/Guria-Studio/orch/desktop/*.ts`; table in 3.7).
`Files` and `Git` are separate instances per registration: `main.go:55` and
`main.go:61` register fresh ones, and `Search` holds its own pair
(`main.go:43`); they share only the `*Projects` pointer.

## 2. Stack, confirmed

| Piece | Version | Source |
| --- | --- | --- |
| Go (desktop module) | `go 1.26.0` directive | `desktop/go.mod:3` |
| Go (root module, for comparison) | `go 1.25.0` | `go.mod:3` |
| Wails | v3.1.0 | `desktop/go.mod:8`; CLI pinned in CI `go install …/wails3@v3.1.0` (`.github/workflows/desktop.yml:64`) |
| orch module | `v0.0.0` via `replace … => ../` | `desktop/go.mod:6`, `desktop/go.mod:45` |
| creack/pty | v1.1.24 | `desktop/go.mod:7` |
| modernc.org/sqlite | v1.58.0 (OpenCode spend, read-only) | `desktop/go.mod:9`, `desktop/usage_spend.go:602` |
| @wailsio/runtime | 3.1.0 | `desktop/frontend/package.json:15`, `pnpm-lock.yaml:14-16` |
| React / react-dom | 18.3.1 | `package.json:20-21`, `pnpm-lock.yaml:29-31` |
| monaco-editor | 0.58.0 | `package.json:19`, `pnpm-lock.yaml:26-28` |
| shiki | 4.6.0 | `package.json:25`, `pnpm-lock.yaml:44-46` |
| @xterm/xterm | 5.5.0 | `package.json:17` |
| TypeScript | 5.9.3 (spec `^5.6.3`) | `package.json:37`, `pnpm-lock.yaml:75-77` |
| Vite | 8.4.0 (spec `^8.2.4`) | `package.json:38`, `pnpm-lock.yaml:78-80` |
| Vitest | 5.1.2 | `package.json:39`, `pnpm-lock.yaml:81-83` |
| jsdom / @testing-library/react (component tests, new) | 29.1.1 / 16.3.3 | `package.json:30-35`, `pnpm-lock.yaml:57-59`, `pnpm-lock.yaml:69-71` |
| Tailwind | ^4.0.0 (Vite plugin) | `package.json:28-36`, `vite.config.ts:3` |
| Node / pnpm (CI) | 20 / 9 | `.github/workflows/desktop.yml:31,34` |
| Package manager | pnpm, own workspace root | `desktop/frontend/pnpm-workspace.yaml:1-5`, `desktop/Taskfile.yml:12` |

## 3. Observed architecture

### 3.1 Layers

```
SPA (React)  ──$Call.ByID──▶  bound Go services (desktop/*.go)
     │                              │
     └──fetch /api/…, /p/<id>/…──▶  Projects.ServeHTTP ──▶ internal/cli.PortfolioHandler
                                                              └─ per project: internal/dashboard.Server
```

- **Go → orch internals.** The desktop imports orch's `internal/` packages
  (legal because its module path `github.com/Guria-Studio/orch/desktop` sits
  under the orch module, `desktop/go.mod:1`): `internal/cli`
  (`projects.go:18`), `internal/acp` and `internal/chat` (`chat.go:15-16`,
  `prompt.go:16-17`), `internal/config` (`chat.go:17`), `internal/pricing`
  (`usage_spend.go:19`), `internal/providers` (`usage.go:12`),
  `internal/skills` (`skills.go:13`), `internal/tunnel` (`tunnels.go:20`),
  and since #656 `internal/worktree` (`worktrees.go:12`, `taskdiff.go:17`;
  only its path helpers `Dir`/`LegacyDir`/`BranchName`, no git process). It
  does **not** import `internal/state` or `internal/vcs` directly: every
  database access goes through the portfolio handler (3.7.5).
- **The portfolio is the hub.** `Projects` holds one `http.Handler` built by
  `cli.PortfolioHandler(ctx, expanded, nil)` (`projects.go:112-121`), the same
  handler as `orch dashboard --portfolio`. Every project's dashboard API is
  reachable from the page under `/api/…` and `/p/<id>/…`
  (`main.go:145-158`); the asset handler rewrites `RemoteAddr` to
  `127.0.0.1:0` so the dashboard's loopback-only writes accept the window's
  requests (`main.go:146-152`).
- **"Folders added to orch" = whatever the portfolio matched.**
  `Projects.folders()` asks the in-process handler for `GET /api/portfolio`
  through `httptest` and returns `projects[].root` + `unavailable[].root`
  (`files.go:525-558`). Every `Files`, `Git`, `Search` and `Terminals` call
  starts with `Files.open(root)`: an added folder opens as `os.OpenRoot(root)`,
  anything else must be a verified task worktree of an added orch project
  (`files.go:502-507` → `worktrees.go:114-122`, widened by #656/#658). The
  browser's file route, `Browser.Listening` and the task diff's project root use
  the strict `openAdded` instead: added folders only (`files.go:509-516`,
  `browser.go:245`, `browser.go:516`, `taskdiff.go:190`). So **each bound file
  call performs one or two in-process portfolio requests** before touching the
  disk (`folders()`, then `portfolioRoots()` again in `taskWorktree`).
- **Settings** live in `<UserConfigDir>/orch/desktop.json`
  (`projects.go:53-59`): `projects` (folders or globs) plus `Prefs`
  (`settings.go:16-48`). Conversations are JSON files under
  `orch/conversations/` (`chat_store.go:40`).

### 3.2 Wiring hubs and aliases

- Go service registration: `desktop/main.go:52-64`; events emitted with
  `app.Event.Emit` through `chat.emit` shared with terminals, search and
  tunnels (`main.go:71-75`); typed events registered in `init()`
  (`chat.go:67`, `terminal.go:41`, `search.go:78`). Event list in 3.7.7.
- **Binding generation.** Every exported method of a registered service
  becomes a TS function under
  `frontend/bindings/github.com/Guria-Studio/orch/desktop/<service>.ts` that
  calls `$Call.ByID(<numeric id>, …args)` and returns a
  `$CancellablePromise` (e.g. `Find` → `$Call.ByID(2782586046, root, query)`,
  `frontend/bindings/…/desktop/files.ts:67-69`). Go doc comments become the
  JSDoc. Structs become classes/types in `models.ts`. Generated by
  `wails3 generate bindings … -ts -i` (`desktop/build/Taskfile.yml:191`) and
  **committed** (`desktop/README.md:16`; `.github/workflows/desktop.yml:42-43`).
  No bound method takes a `context.Context` (search over `desktop/*.go`), so a
  cancelled promise does not stop the Go work; the one exception by design is
  project search, which the page stops with an explicit `Search.Cancel(id)`
  (`search.go:321-328`).
- **Error shape.** A bound method returning `*Coded` reaches the page as a
  RuntimeError whose `cause` is `{"code", "params"}`; struct results carry
  `Error` + `ErrorCode` siblings instead (`desktop/coded.go:5-22`,
  `coded.go:49-55`; e.g. `GitStatus.ErrorCode`, `git.go:107-109`). The page
  translates codes via `src/i18n` (`scm.ts:29-30`).
- **Frontend aliases.** No `paths` alias (`tsconfig.json:1-25`). Cross-tree
  relative imports into the dashboard SPA: `src/board.ts:5`
  (`../../../web/src/lib/graphLayout`) and `src/projectConfig.ts:1`
  (`../../../web/src/lib/settingsSections`); Vite dev serving is widened for it
  (`vite.config.ts:14-16`).

### 3.3 The `Files` service (depth)

All methods are on `type Files struct{ projects *Projects }` (`files.go:24-26`).

| Method | Signature | Behaviour, limits, errors |
| --- | --- | --- |
| `List` | `List(root, rel string) ([]Entry, error)` — `files.go:184` | `rel` "" is the root (`clean`, `files.go:518-523`); drops `.git` only; folders first, then case-insensitive name (`files.go:200-215`). `Entry{Name, Path (slash, relative), Dir}` (`files.go:29-33`). |
| `Find` | `Find(root, query string) ([]Entry, error)` — `files.go:227` | Trims + lowercases the query; empty → `nil, nil` (`files.go:228-231`). `fs.WalkDir(r.FS(), ".")` (`files.go:238`); unreadable folders are skipped silently (`files.go:239-241`); skips dirs named in `skipFind = {".git", "node_modules"}` (`files.go:219`, `files.go:242-244`); matches **files only, by basename substring** (`files.go:245`); stops at `maxFind = 200` (`files.go:222`, `files.go:247-249`); results in walk (lexical) order, unranked. No `.gitignore` handling. A "ponytail" note: walks the tree on every call (`files.go:226`). |
| `FindMentions` | `FindMentions(root, query string) ([]Entry, error)` — `prompt.go:177` | Same walk and skips; matches files **and folders**; by basename, or by **full relative path when the query contains `/`** (`prompt.go:187-199`); cap `maxMentions = 50` (`prompt.go:171`, `prompt.go:202-204`). Used by the composer's @-menu (`shell/composerUI.tsx:80`). |
| `Read` | `Read(root, rel string) (FileContent, error)` — `files.go:258` | First `maxRead = 1 MiB` (`files.go:47`, `files.go:276`); `Truncated` when larger; `Version` = sha256 of the bytes only when not truncated (`files.go:280-283`, `files.go:63-66`); NUL in the first 8 KiB → `Binary`, no text (`files.go:284-287`); a folder → `"<rel> is a folder"` (`files.go:273-275`). |
| `Write` | `Write(root, rel, text, expected string) (WriteResult, error)` — `files.go:79` | `cleanRel(rel, false)` (`files_ops.go:105-118`); refuses text > 1 MiB and files > 1 MiB (`files.go:84-86`, `files.go:100-101`); optimistic concurrency: if the disk version ≠ `expected` returns `{Conflict:true, Version: disk}` with **no error** (`files.go:114-116`); writes via temp file + rename keeping the mode (`files.go:141-180`), or in place through a symlink (`files.go:117-119`, `files.go:128-139`). Known race between check and rename (`files.go:77-78`). |
| `Image` | `Image(root, rel string) (string, error)` — `files.go:305` | data URL for the extensions in `imageTypes` (`files.go:293-297`), ≤ 20 MB (`files.go:300`). |
| `Import` | `files.go:351` | copies dropped absolute paths in; never overwrites, never follows symlinks (`files.go:344-350`). The sources are paths **on the Mac** (a Finder drop, `main.go:112-117`). |
| `Worktrees` (new, #660) | `Worktrees(projectRoot string) (WorktreeList, error)` — `worktrees.go:57` | an added orch project only (`worktrees.go:59-62`); lists `<P>.worktrees/*` then legacy `<P>/.worktrees/*` with `os.ReadDir`, each verified by `verifyWorktree`, no git process (`worktrees.go:63-90`); cap `maxWorktrees = 500` (`worktrees.go:17`). |
| `Branch`, `Checkout`, `Machine` | `gitinfo.go:15`, `gitinfo.go:32`, `gitinfo.go:59` | Read `.git/HEAD` without running git; a linked worktree's `.git` file is followed to its gitdir; `Worktree` true when the gitdir's parent is named `worktrees` (`gitinfo.go:38-55`). |
| `Create`, `Rename`, `Duplicate`, `Paste`, `Trash`, `Reveal`, `OpenWith`, `Capabilities` | `files_ops.go:159`, `:199`, `:253`, `:264`, `:402`, `:485`, `:499`, `:86` | All through the same `os.Root` (`files_ops.go:16-19`); nothing overwrites; Trash/Reveal/OpenWith are macOS-only (`files_ops.go:54-57`, `:486-488`, `:500-502`); commands run as argv via the `runCommand` seam (`files_ops.go:71-73`). |

**Confinement.** `cleanRel` rejects NUL, absolute paths and `..`
(`files_ops.go:105-118`); `os.Root` additionally refuses any path that
resolves out of the folder, including through symlinks (`files.go:499-501`).
`Read`, `List` and `Find` do **not** call `cleanRel` (they pass `clean(rel)`
straight to the Root, `files.go:190`, `files.go:264`), relying on `os.Root`
alone.

**Task worktrees (#656/#658).** `Files.open` admits, besides an added folder,
a path that passes `locateWorktree` + `verifyWorktree`
(`worktrees.go:141-204`): (1) absolute and clean; (2) its parent is
`worktree.Dir(P)` or `worktree.LegacyDir(P)` of an added **orch project** P,
its base name a task id (`worktrees.go:36-40`); (3) parent and root are real
directories, not symlinks (`worktrees.go:173-185`); (4) the root is opened
through its parent's `os.Root`, so the handle is the directory checked
(`worktrees.go:187-197`); (5) its `.git` is a regular file `gitdir: X` with X
directly under `P/.git/worktrees` (`worktrees.go:223-246`); (6) that entry's
`gitdir` back-pointer names `<root>/.git` (`worktrees.go:248-268`). Refusals
are coded `files.not_added`, `files.not_a_worktree`, `files.worktree_gone`
(`worktrees.go:42-52`). Every check is a local `Lstat`/`EvalSymlinks`/`os.Root`
call on absolute paths.

### 3.4 The `Git` service (depth)

`type Git` (`git.go:33-46`), built by `newGit(p)` (`git.go:48-60`).

- **How git runs.** `runGit` looks up `git` on `PATH` (`exec.LookPath`;
  missing → coded `git.missing`, `git.go:219`, `git.go:286-290`), runs it as an
  argv with `exec.CommandContext`, no shell (`git.go:293`), `cmd.Dir = root`,
  a sanitized env (`gitEnv`: drops every `GIT_*` but identity/config ones and
  `LC_ALL`, then adds `GIT_TERMINAL_PROMPT=0`, `GIT_OPTIONAL_LOCKS=0`,
  `LC_ALL=C`, `git.go:221-244`), stdout capped (the process is cancelled past
  `MaxOut`, `git.go:246-282`, `git.go:296-300`; or streamed to an `OnOut`
  callback, new for `ls-files`/`grep`, `git.go:201-204`), stderr capped at 64 KiB,
  `WaitDelay` 2 s (`git.go:302`). A deadline → coded `git.timeout`
  (`git.go:313-314`). Non-zero exit is **not** an error: `gitOut.Code` carries
  it (`git.go:310-312`); `failure()` renders stderr/stdout, ≤ 400 runes
  (`git.go:477-489`). The runner is the injectable `g.run` (`git.go:36`).
- **Global flags** on every call: `--no-pager --literal-pathspecs -c
  core.fsmonitor=false -c color.ui=false`; for reads also
  `--no-optional-locks -c diff.external=` (`git.go:427-471`).
- **Allow-list.** `checkGitArgs` runs before anything: subcommands limited to
  `status, diff, log, rev-parse, add, restore, rm, reset, apply, commit` and,
  since plan 001, the hardened reads `grep, ls-files, show, merge-base`
  (`git.go:319-323`); flags refused for any subcommand: `--hard --merge --keep
  --force -f --force-with-lease --no-verify --amend --allow-empty --all -a
  --interactive -i --patch -p --edit -e` (`git.go:367-373`); `reset` must be
  `--mixed`, `rm` `--cached`, `restore` must say `--staged|--worktree` and never
  `--source` (`git.go:380-425`). The four hardened reads take only the flags
  of `gitReadFlags` (`git.go:335-344`; `grep` also `--threads=N`,
  `git.go:344`), never `--output`, `-O`, `--no-index`, `--textconv`,
  `--ext-diff` or `-f<file>` (`refusedReadFlag`, `git.go:348-363`), and only
  as reads (`gitCtx`, `git.go:455-470`); a write never runs as a read
  (`gitWrites`, `git.go:327`). `cat-file` stays out.
- **Context.** `gitCtx(ctx, …)` (`git.go:455`) lets a caller cancel git
  (search, quick open); `git(…)` is `gitCtx` with `context.Background()`
  (`git.go:447-449`).
- **Limits** (`git.go:64-76`): read timeout 10 s, write 30 s, commit 2 min;
  status output 8 MiB; diff 1 MiB (`maxDiffBytes`, past it `TooLarge`); 5000
  lines per hunk; 5000 untracked; 5000 paths per call; status shared for
  300 ms; discard token 60 s.
- **Root.** Every call validates `root` through `Files.open` (`git.go:542`,
  `git.go:610`). `Status` treats a folder whose top has no `.git` (dir or file)
  as `IsRepo:false` with no error (`git.go:604-619`) — "only a repository's top
  folder counts" (`git.go:606-607`). A linked worktree's `.git` file passes
  the `Lstat` check.
- **Paths.** `gitRelPath` refuses empty, NUL, absolute, `..`, leading `-`, and
  anything under `.git` (`git.go:493-514`); `containedIn` refuses a path whose
  existing prefix resolves outside the Root (`git.go:516-533`).
- **Status** — `Status(root string) GitStatus` (`git.go:608`): `git status
  --porcelain=v2 --branch -z --untracked-files=all` (`git.go:641`), parsed by
  `parseStatusV2` (`git.go:663`). Model: `GitStatus` (`git.go:92-110`),
  `GitChange` (`git.go:82-88`).
- **Diff** — `Diff(root, rel string, staged bool, context int) (GitDiff,
  error)` (`git.go:866`): context clamped to 1..100 (`git.go:858-860`); takes a
  fresh status (`usableStatus`, `git.go:747-759`); a conflicted file → coded
  `git.file_conflicted` (`git.go:881-883`); a path not in the status → empty
  diff, no error (`git.go:884-887`); untracked files are diffed in Go from
  their content (`git.go:925-986`); otherwise `git diff [--cached] -M
  --no-color --no-ext-diff --no-textconv --src-prefix=a/ --dst-prefix=b/
  -U<n> -- <rel> [<orig>]` (`git.go:892-903`). So it is **only** working tree
  vs index, or index vs HEAD; it returns **hunks** (`GitHunk`/`GitLine`,
  `git.go:116-133`) plus `PatchHeader`, `DiffHash`, `Added`, `Deleted`
  (`git.go:137-151`), never the two full file versions. Hunks are parsed by
  `parseUnifiedDiff` (`git.go:769-835`).
- **Writes**: `Stage` (`git.go:1003`), `Unstage` (`git.go:1015`), `StageAll`
  (`git.go:1034`), `UnstageAll` (`git.go:1047`), `StageHunk`/`UnstageHunk`
  (`git.go:1079`, `git.go:1085`; they require the `diffHash` echoed back),
  `PrepareDiscard`/`Discard` (two-step with a token, `git.go:1136`,
  `git.go:1240`), `Commit` (`git.go:1299`, failures returned as values in
  `GitCommitResult`, `git.go:155-165`). Writes are serialized per root and
  invalidate the status cache (`git.go:591-600`).
- **Task diff (new, #679–#683)** — `TaskSource`, `TaskDiff`, `TaskDiffFile`
  (`taskdiff.go:139`, `:146`, `:157`). `resolveTask` requires an added orch
  project through `openAdded` (`taskdiff.go:189-200`), reads its base branch
  from `.orchestrator/config.yaml` through that root with a 5 s deadline and
  `O_NONBLOCK` (`taskdiff.go:29-49`, `taskdiff.go:265-330`), then takes the
  live worktree (`liveWorktree`, `worktrees.go:128-139`) or else the branch
  `orch/<id>` / `origin/orch/<id>` (`taskdiff.go:211-215`). The list runs
  `rev-parse`, `merge-base`, `diff --name-status -z -M` and, for a live
  worktree, `ls-files --others --exclude-standard --exclude=node_modules/`
  (`taskdiff_list.go:48`, `:161`, `:174`, `:193`), cap 1000 files
  (`taskdiff_list.go:13`); a file's sides come from `git show <sha>:<path>`
  and, live, from the worktree through `Files.open` (`taskdiff_file.go:119`,
  `taskdiff_file.go:171`). The page never hands a root: it passes the project
  root and task id, and Go resolves the rest (`taskdiff.go:154-156`).

### 3.5 Task worktrees and the base branch

- **Layout (orch side).** A task's worktree is `<project>.worktrees/<task-id>`
  next to the project (`internal/worktree/worktree.go:110-129`), on branch
  `orch/<task-id>` (`internal/worktree/worktree.go:147-150`); the pre-#249
  layout was `<project>/.worktrees/` (`internal/worktree/worktree.go:121-123`).
- **What the desktop knows.** The task payload the SPA reads
  (`/p/<id>/api/tasks`, `src/api.ts:83`) still has no worktree path or branch
  field (`src/api.ts:20-42`). Since #660 the desktop lays the paths out itself
  with `internal/worktree`'s helpers and verifies them on disk:
  `Files.Worktrees` (`worktrees.go:57-91`) feeds the sidebar's Worktrees list
  (`src/shell/Worktrees.tsx:16-21`); opened worktrees live for the session
  only, never in `desktop.json` (`src/worktrees.ts:8-9`). The editor still
  infers "inside a task worktree" from the path alone
  (`src/editor.ts:41-44`) and warns before the first save
  (`src/shell/FileEditor.tsx:38`); Source Control asks once per session
  before its first write in one (`src/scmGuard.ts:3-12`). `Files.Checkout`
  can tell a linked worktree from a main checkout (`gitinfo.go:29-56`).
- **Base branch.** `dispatch.base_branch`, default `"main"`
  (`internal/config/config.go:457`, `internal/config/load.go:70`,
  `internal/config/load.go:283-284`). The SPA sees it through the dashboard's
  `/api/ci` payload (`src/delivery.ts:87-91`, `src/delivery.ts:121`) and
  `/api/config/effective` (`src/projectConfig.ts:5-6`).
- **Two task diffs now.** The desktop's own (`Git.TaskDiff`, 3.4: live
  worktree first, full file sides, Monaco) behind *Changes side by side*
  (`desktop/README.md` "Task diff"; `src/shell/TaskDiffTab.tsx:51`), and the
  dashboard's, still used by the task page's Changes panel:
  `GET /p/<project>/api/task/{id}/diff` (`src/taskDiff.ts:4-20`,
  `src/taskApi.ts:7`, fetched in `src/shell/TaskChanges.tsx:32`). The handler
  (`internal/dashboard/reviewroutes.go:57-101`) resolves the branch as the
  first of `orch/<id>`, `origin/orch/<id>` and the base as the first of
  `origin/<base>`, `<base>` (`reviewroutes.go:85-94`), then runs
  `git diff --no-color --no-ext-diff --merge-base <baseRef> <branch> --` **in
  the project root** (`reviewroutes.go:95`): it diffs the **committed branch
  tip**, not the worktree's uncommitted state. 30 s timeout
  (`reviewroutes.go:36`), each file's patch cut at 256 KiB
  (`reviewroutes.go:31-33`, `reviewroutes.go:131-132`), hunks only, no full
  contents. Refusals are 404s with text the SPA pattern-matches
  (`src/taskDiff.ts:61-71`). Its `runGit` (`reviewroutes.go:103-118`) does not
  apply the desktop's hardening (`core.fsmonitor=false`, `diff.external=`,
  env scrub).

### 3.6 Frontend shell (depth)

- **Tabs** — a discriminated union `Tab` with `file{root,path}`,
  `diff{root,path,staged}`, `chat`, `task`, `tasks`,
  `taskdiff{project,task}` (new), `agents`, `skills`,
  `vault`, `new`, `browser`, `terminal`, `init`, `setup`
  (`src/tabs.ts:5-19`); identity is `tabKey` (`src/tabs.ts:21-44`,
  `file:<root>:<path>`, `diff:<staged|work>:<root>:<path>`); `openTab` focuses
  an existing key (replacing its fields) or inserts after the active tab
  (`src/tabs.ts:50-62`); `closeTab`, `replaceTab` (`src/tabs.ts:66-82`). State
  lives in `App` (`src/App.tsx:57`); tab bodies are chosen in `App.tsx`
  (`src/App.tsx:491-505` for `diff` and `file`). A file tab still has no
  line field: a search hit asks it to land on a line through the one-shot
  `requestReveal` (`src/reveal.ts:1-11`), which `FileEditor` takes with
  `revealLineInCenter` (`shell/FileEditor.tsx:130`).
- **Keyboard** — ⌘P (quick open) and ⇧⌘F (project search) are global,
  caught in the capture phase so Monaco cannot eat them (`src/shortcuts.ts:1-16`,
  `src/App.tsx:286-299`). The other chords stay on a bubbling `window`
  listener (`src/App.tsx:307-334`), active only with `metaKey`: ⌘O add folder, ⌘N new
  conversation, ⌘W close tab, ⌥⌘B right panel, ⌘B sidebar, ⌘, settings, **⌘K
  focuses the sidebar search** (`App.tsx:317-319`), ⇧⌘[ / ⇧⌘] cycle tabs,
  ⇧⌘↑/↓ cycle conversations. Quick open ranks `Search.Paths` client-side
  (`src/quickOpen.ts`, `shell/QuickOpen.tsx:45`); project search streams
  `search` events (`shell/SearchPanel.tsx:53-66`). Other `keydown`
  listeners are local Escape handlers (`shell/Files.tsx:391`,
  `shell/NewTab.tsx:49`, `shell/TestsView.tsx:312`). Inside Monaco, ⌘S is
  bound with `ed.addCommand` (`shell/FileEditor.tsx:121`).
- **Fuzzy matching** exists, client-side only: `fuzzyScore` (prefix >
  substring > subsequence, `src/composer.ts:8-27`), `rankPaths` (name first,
  then path, `src/composer.ts:72-81`), used for the @-mention menu over
  `Files.FindMentions` results (`shell/composerUI.tsx:65-80`).
- **File tree search** — the Files panel's box calls `Files.Find` debounced
  150 ms, Enter opens the first hit (`shell/Files.tsx:267-309`).
- **Monaco** — `shell/monacoSetup.ts`: workers bundled with `?worker`
  (editor, json, css, html, ts; default `EditorWorker`, which is what
  computes diffs) (`monacoSetup.ts:8-37`), TS diagnostics limited to syntax
  (`monacoSetup.ts:39-43`), theme `orch-dark` (`monacoSetup.ts:45-74`). Loaded
  by `FileEditor` and `TaskDiffEditor`, each through a retrying `lazy()`
  (`shell/Files.tsx:595-605`, `shell/TaskDiffTab.tsx:13-22`), so Monaco is
  its own chunk. Models use `monaco.Uri.file(`${root}/${path}`)`
  (`shell/FileEditor.tsx:103`) — an absolute path **as the Go side sees it**.
  The task diff uses `monaco.editor.createDiffEditor`, read-only, side by side
  (`shell/TaskDiffEditor.tsx:34-45`).
- **Diff view** — `shell/GitDiff.tsx` is **not** Monaco: it renders
  `Git.Diff` hunks itself (unified or split, `DiffMode`, `scm.ts:174-175`;
  `pairRows`, `scm.ts:100`), with shiki tokens (`GitDiff.tsx:2`, `:6-7`),
  10 lines of context (`GitDiff.tsx:33`), 1500 rows per page
  (`GitDiff.tsx:35`), and stage/unstage per file and hunk
  (`GitDiff.tsx:138-139`, now behind the worktree write guard). The task Changes panel reuses the same
  hunk shapes from the dashboard patch (`src/taskDiff.ts:27-53`,
  `shell/TaskChanges.tsx:10-12`).
- **Data polling** — portfolio + tasks every 10 s (`src/api.ts:90-98`); git
  status on focus, on `GIT_CHANGED_EVENT`, and every 15 s while the SCM panel
  is open (`src/gitStatus.ts:5-50`).
- **i18n** — `src/i18n/{en,es,pt}.ts` + `src/i18n/parts/*.ts`; a missing
  translation fails `tsc` (`desktop/README.md:82`).

### 3.7 Remote workspace: what runs where today (depth)

Everything below is a fact about `34f36d2`. Nothing in `desktop/` is remote
today: every service runs in the app's own process on the Mac, against the
Mac's disk, `PATH`, `HOME` and processes.

#### 3.7.1 Every bound method

97 methods on 10 services, plus Wails' `NotificationService` (`main.go:42`,
`main.go:63`). Columns: **FS** reads or writes files of a project, a worktree
or the agents' `HOME` (`~/.claude`, `~/.codex`…); **Proc** starts a process
or talks to a child; **DB** opens orch's state databases directly
(`state.Open` + migrations, through `cli.PortfolioHandler`); **Conf** passes
the confinement check first, which is an in-process `GET /api/portfolio`
that reads every configured project's SQLite (`files.go:533-557`,
`internal/dashboard/portfolioserver.go:233-239`); **Mac** is UI or Mac-local
only (memory, `desktop.json`, Keychain, dialogs, the system browser, the
network from the Mac).

| Service · method | Where | FS | Proc | DB | Conf | Mac | Note for a remote workspace |
| --- | --- | :-: | :-: | :-: | :-: | :-: | --- |
| **ChatService** · `Agents` | `chat.go:90` | x | | | | | reads the project's `config.yaml` (`chat.go:298-321`) |
| · `ConnectedAgents` | `agents.go:54` | x | | | | | `PATH` lookups and `stat`s under `HOME` for each CLI (`agents.go:67-102`, `usage.go:146-190`) |
| · `Open` | `chat.go:113` | x | x | | | | spawns the agent with `cwd = projectDir`; **no `Files.open` check** on `projectDir` (`chat.go:119-159`) |
| · `Resume` | `chat_store.go:167` | x | x | | | | reads the saved file on the Mac, then `open(sv.Folder, …, sv.SessionID)` (`chat_store.go:167-180`) |
| · `Send`, `Answer`, `SetOption`, `SetMode`, `Cancel` | `chat.go:203`, `:212`, `:221`, `:233`, `:255` | | x | | | | JSON-RPC over the agent's stdio |
| · `SendBlocks` | `prompt.go:139` | x | x | | | | `os.OpenRoot(dir)` + `Stat` per @-mention, then a `file://` URI of the absolute path (`prompt.go:86-100`) |
| · `Close` | `chat.go:266` | x | x | | | | stops the agent; deletes the saved file (`chat_store.go:182-193`) |
| · `State`, `Commands`, `Capabilities` | `chat.go:246`, `prompt.go:153`, `prompt.go:162` | | | | | x | session memory |
| · `Save`, `Saved` | `chat_store.go:78`, `:130` | | | | | x | JSON under `<UserConfigDir>/orch/conversations` (`chat_store.go:40-42`) |
| **Projects** · `Status`, `Prefs`, `SetLanguage`, `SetSpendBudget` | `projects.go:154`, `settings.go:55`, `:67`, `usage_spend.go:737` | | | | | x | `desktop.json` |
| · `SetPrefs` | `settings.go:84` | | | | | x | validates `Prefs.Shell` by `os.Stat` **on the Mac** (`settings.go:90-100`); the terminal then execs that path (`terminal.go:112-120`) |
| · `ChooseFolder` | `projects.go:215` | | | | | x | native folder picker: returns a Mac path |
| · `Add`, `Remove` | `projects.go:170`, `:194` | x | | x | | | reopen the whole portfolio: `state.Open` + migrate for every project (`projects.go:111-121`) |
| · `InitOrch` | `init.go:22` | x | x | x | x | | runs `orch init <root>` from the Mac's `PATH` (`init.go:33-41`), then reopens the portfolio |
| · `About` | `settings.go:131` | | x | | | x | `orch --version` from `PATH` (`settings.go:133-141`) |
| · `CLIUsage` | `usage.go:92` | x | x | | | | the CLIs' logs under `HOME`; opt-in Keychain `security` + HTTPS (`usage_claude.go:184-200`) |
| · `UsageSpend` | `usage_spend.go:174` | x | | | | | Codex/Pi logs, OpenCode's SQLite read-only (`usage_spend.go:588-602`) |
| **Files** · `List`, `Find`, `Read`, `Image`, `FindMentions`, `Branch`, `Checkout`, `Worktrees` | `files.go:184`, `:227`, `:258`, `:305`, `prompt.go:177`, `gitinfo.go:15`, `:32`, `worktrees.go:57` | x | | | x | | reads through `os.Root` |
| · `Write`, `Create`, `Rename`, `Duplicate`, `Paste` | `files.go:79`, `files_ops.go:159`, `:199`, `:253`, `:264` | x | | | x | | writes through `os.Root` |
| · `Import` | `files.go:351` | x | | | x | | **copies from Mac paths** (a Finder drop) into the root |
| · `Trash` | `files_ops.go:402` | x | | | x | x | rename into `~/.Trash`, macOS only (`files_ops.go:54-57`) |
| · `Reveal`, `OpenWith` | `files_ops.go:485`, `:499` | x | x | | x | x | macOS `open` (`files_ops.go:486-502`) |
| · `Capabilities`, `Machine` | `files_ops.go:86`, `gitinfo.go:59` | | | | | x | `runtime.GOOS`, `/Applications`; `os.Hostname()` |
| **Terminals** · `Open`, `OpenAgent` | `terminal.go:50`, `:58` | | x | | x | | a PTY (3.7.2) |
| · `Write`, `Resize`, `Close` | `terminal.go:159`, `:169`, `:178` | | x | | | | PTY I/O, `TIOCSWINSZ`, hang-up |
| **Browser** · `Listening`, `StopServer` | `browser.go:218`, `:227` | | x | | x | | `lsof` for the uid's TCP listeners and their cwd; `SIGTERM` to a pid (`browser.go:45-51`, `browser.go:250-292`) |
| · `FileURL` | `browser.go:455` | x | | | x | | token URL for `/_file/…`, served by the asset handler from an added folder (`browser.go:487-536`, `main.go:65`) |
| · `State`, `Remember`, `Forget`, `Hide`, `ClearHidden` | `browser.go:303`, `:339`, `:348`, `:359`, `:368` | | | | | x | lists in `Prefs` |
| · `OpenExternal` | `browser.go:373` | | | | | x | the Mac's browser (`main.go:74`) |
| **Tunnels** · `Capability` | `tunnels.go:203` | x | | | | | `cloudflared` on `PATH`, its config files under `HOME` |
| · `PrepareShare`, `Share` | `tunnels.go:282`, `:357` | | x | | x | | `lsof` via `Browser.Listening` (`tunnels.go:243-258`), then spawns `cloudflared` on `127.0.0.1:<port>` (`tunnels.go:415-436`) |
| · `List`, `Stop` | `tunnels.go:486`, `:577` | | x | | | | `Stop` ends the child |
| **Vault** · `SetVaultURL`, `SetVaultToken`, `ClearVaultToken`, `HasVaultToken`, `Status` | `vault.go:287`, `:312`, `:325`, `:334`, `:477` | | | | | x | `Prefs.VaultURL`, a 0600 token file beside `desktop.json` |
| · `Check`, `Graph`, `Facets`, `MatchNote`, `Note`, `Search` | `vault.go:496`, `:520`, `:531`, `:565`, `:606`, `:645` | | | | | x | HTTPS from the Mac to the vault (`vault.go:364-401`) |
| **Skills** · `List`, `Inspect`, `Install` | `skills.go:91`, `:252`, `:370` | x | | | | | `~/.claude/skills`, `~/.codex/skills` (`$CODEX_HOME`), `~/.agents/skills` of the Mac's `HOME` (`skills.go:25-37`); `Inspect` reads a local folder |
| **Git** · `Status`, `Stage`, `Unstage`, `StageAll`, `UnstageAll`, `StageHunk`, `UnstageHunk`, `PrepareDiscard`, `Discard`, `Commit` | `git.go:608`, `:1003`, `:1015`, `:1034`, `:1047`, `:1079`, `:1085`, `:1136`, `:1240`, `:1299` | | x | | x | | `git` from `PATH` in `root` |
| · `Diff` | `git.go:866` | x | x | | x | | untracked files read in Go (`git.go:925-986`) |
| · `TaskSource`, `TaskDiff`, `TaskDiffFile` | `taskdiff.go:139`, `:146`, `:157` | x | x | | x | | config read + git + worktree files (3.4) |
| **Search** · `Paths`, `Start` | `search.go:83`, `:156` | x | x | | x | | `git ls-files` / `git grep`, or a walk (`search.go:129-135`) |
| · `Cancel` | `search.go:321` | | | | | x | cancels the running search |

**Counts** (a method can be in several columns): FS 38, Proc 40, DB 3
(`Add`, `Remove`, `InitOrch`), Conf 41, Mac-only 32. So **65 of 97** touch
the project's files, a process or orch's databases and would have to run on
the server; the 32 Mac-only ones are settings, session memory, the vault, the
system browser and dialogs. Besides the methods, two **HTTP surfaces** cross
the same boundary: the portfolio API under `/api/` and `/p/` (`main.go:141-158`)
and the file route `/_file/<token>/…` (`browser.go:485-536`, `main.go:65`).

#### 3.7.2 Terminals

- **Library**: `github.com/creack/pty` v1.1.24 (`desktop/go.mod:7`),
  `pty.StartWithSize` behind the `startPTY` seam (`terminal.go:45`).
- **Command**: `Open` runs `[shell, "-l"]` — a login shell, **not** `-i`
  (`terminal.go:50-52`); the shell is `Prefs.Shell`, else `$SHELL`, else
  `/bin/zsh` (`terminal.go:111-120`). `OpenAgent` runs the agent CLI's binary
  by full path, no arguments (`terminal.go:58-71`, `agents.go:188-204`). The
  `$SHELL -i -l` call is a different thing: the one-shot PATH probe at boot
  (`watch.go:156-168`).
- **Env and cwd**: `cmd.Dir = dir`, `cmd.Env = os.Environ() + TERM=xterm-256color,
  COLORTERM=truecolor` (`terminal.go:90-92`) — the app's environment, with the
  login-shell PATH merged at boot (`watch.go:144-152`).
- **Output**: one goroutine per terminal reads 32 KiB chunks and emits a Wails
  event `terminal` `{id, data: base64}`; on EOF/EIO it reaps the process and
  emits `{id, exit: true}` (`terminal.go:33-39`, `terminal.go:122-146`). The
  page decodes with `atob` and writes to xterm (`shell/Terminal.tsx:12`,
  `shell/Terminal.tsx:51`). No flow control or backpressure: every read is one
  event.
- **Input / resize**: `Terminals.Write(id, data)` writes to the PTY;
  `Resize` calls `pty.Setsize` (`terminal.go:158-175`), wired to xterm's
  `onData`/`onResize` (`shell/Terminal.tsx:65-66`).
- **Lifetime**: ids `t1, t2…` in memory (`terminal.go:98-105`); `Close` closes
  the PTY (SIGHUP) and sends `os.Interrupt` (`terminal.go:177-211`); the tab's
  unmount calls `Close` (`shell/Terminal.tsx:79`); `ServiceShutdown` hangs up
  all (`terminal.go:186-199`). A terminal does not survive the app or a
  reload of the page: there is no reattach.

#### 3.7.3 Agents and chat (ACP)

- **Spawn**: `ChatService.open` resolves argv with `acp.Command` — the
  project's `acp.agents` from `.orchestrator/config.yaml`, else the embedded
  registry's `npx -y <pkg>` / `uvx <pkg>` / a binary on `PATH`
  (`chat.go:124-133`, `internal/acp/agents.go:50-90`) — and calls `chat.Open`
  → `acp.Start`: `exec.CommandContext`, `cmd.Dir = projectDir`, `cmd.Env =
  nil` (so the app's whole environment is inherited), its own process group
  (`internal/chat/chat.go:133-143`, `internal/acp/client.go:85-113`). Start
  timeout 2 min (`chat.go:49`).
- **Wire**: JSON-RPC 2.0, one message per line, over the agent's
  stdin/stdout (`internal/acp/client.go:1-6`, `internal/acp/client.go:210-234`).
  The client advertises **no** `fs` or `terminal` capability: the agent reads,
  writes and runs commands itself, on the machine it runs on
  (`internal/acp/session.go:34-37`, `internal/acp/client.go:8-10`). Session
  updates reach the page as Wails `chat` events (`chat.go:154-158`).
- **orch MCP**: `orch mcp` with `ORCH_PROJECT_ROOT=<projectDir>`, when `orch`
  is on `PATH` (`chat.go:323-332`): it runs beside the agent and reads that
  project's state.
- **Credentials**: none handled by the desktop. Each agent CLI uses its own
  login under `HOME` (`~/.claude`, `~/.codex`, `~/.local/share/opencode`…,
  the dirs `knownCLIs` checks, `usage.go:47-54`) or env vars it inherits.
- **Picker**: `ConnectedAgents` lists only CLIs found on this machine (`PATH`,
  install dirs under `HOME`, config dirs) without running anything
  (`agents.go:13-19`). A terminal tab can run the same CLI interactively
  (`agents.go:185-204`).
- **@-mentions** become `file://` URIs of absolute paths on the machine the
  desktop runs on (`prompt.go:99`): the agent must see the same path.

#### 3.7.4 The "watcher" (`watch.go`)

`watch.go` is **not a file watcher**. There is no fsnotify/FSEvents in
`desktop/` (search over `desktop/*.go` and `desktop/go.mod`). It holds: a
15 s ticker that reads the in-process `/api/portfolio` for the tray label and
the system notifications (`watch.go:94-119`); the tray icon
(`watch.go:121-139`); and the boot PATH probe (`watch.go:141-191`). File and
git changes reach the page by **polling**: portfolio + tasks every 10 s
(`src/api.ts:90-98`), git status on window focus, after the app's own writes
(`GIT_CHANGED_EVENT`, a DOM event) and every 15 s while Source Control is open
(`src/gitStatus.ts:8-40`); quick open's path cache is marked stale on window
focus (`src/App.tsx:303`).

#### 3.7.5 orch integration

- **Reads**: `newProjects` → `cli.PortfolioHandler` (`projects.go:102-121`,
  `internal/cli/portfolio.go:277-298`) opens every matched project
  (`project.OpenWith` → `state.Open`, `internal/cli/portfolio.go:173`,
  `internal/project/project.go:148`), which **migrates** the DB
  (`internal/state/open.go:68`) in **WAL** mode with a 5 s busy timeout
  (`internal/state/open.go:84-96`). The page fetches `/api/portfolio`,
  `/p/<id>/api/tasks`, `/api/events`, `/api/ci`, `/api/config`,
  `/api/quota`, `/api/task/<id>/…` through the same handler (`src/api.ts:79-83`,
  `src/taskApi.ts:7`, `shell/Usage.tsx:133`).
- **Writes**: the desktop gets the operator actions (`openPortfolio(…, true)`,
  `internal/cli/portfolio.go:283`): stop, note, answer, status, accept,
  config edits (`src/shell/TaskPage.tsx:204-257`,
  `src/shell/ProjectPanels.tsx:209`). They pass the dashboard's operator gate
  — operator profile, loopback `RemoteAddr`, same origin
  (`internal/dashboard/steerroutes.go:51-70`) — because the asset handler
  stamps `127.0.0.1:0` (`main.go:146-152`).
- **`orch run`**: the desktop never starts it, nor the dashboard server.
  `PortfolioHandler` has no Flow (`internal/cli/dashboard.go:480-482`: "Flow (it
  runs this orch binary, which the desktop app is not)"). A stop reaches a
  running `orch run` as an `operator_stop` event row in the DB that the run
  polls (`internal/project/steer.go:120-163`); whether a run is live is decided
  by a **flock** on the state dir's run lock and by **PIDs**
  (`internal/project/steer.go:257-288`, `internal/project/procstart.go:47-49`).
  The only orch process the desktop starts is `orch init`
  (`init.go:33-41`), plus `orch mcp` beside each chat (3.7.3).
- **Same-machine assumptions**: the DB file is opened by path
  (`internal/project/project.go:147-148`); WAL and flock need a local
  filesystem; PID liveness needs the same kernel; the portfolio's glob
  patterns are expanded on the desktop's filesystem (`projects.go:111-121`,
  `expandHome`, `projects.go:236-243`); worktree verification resolves
  absolute paths (3.3).
- The same handler already runs headless: `orch dashboard --portfolio`
  serves it on `127.0.0.1:7420` by default (`internal/cli/portfolio.go:300`,
  `internal/dashboard/config.go:62-63`), but **without** the operator
  actions (`openPortfolio(…, false)`, `internal/cli/portfolio.go:363`).

#### 3.7.6 Confinement off the Mac

- `Files.open`, `taskWorktree`, `verifyWorktree`, `promptContent` and the task
  diff's config read all use Go's `os.Root` and `os.Lstat`/
  `filepath.EvalSymlinks` on **local** absolute paths (`files.go:502-516`,
  `worktrees.go:141-270`, `prompt.go:86-98`, `taskdiff.go:316-330`). None
  of it takes an FS interface: it cannot run against a remote filesystem as
  written. It could run unchanged **on the server**, if the server process
  knew the added folders (today it learns them from the in-process portfolio,
  `files.go:526-558`).
- The page names roots as absolute paths and Monaco models as
  `file://<root>/<path>` (`shell/FileEditor.tsx:103`); a worktree is
  recognised by POSIX path segments (`src/worktrees.ts:13-15`,
  `src/editor.ts:41-44`). A Linux server's paths fit; nothing in the page
  assumes `/Users/`.
- `ChatService` is the exception: `Open`/`Agents`/`ConnectedAgents` take
  `projectDir` from the page without `Files.open` (`chat.go:113-159`,
  `agents.go:54-65`).

#### 3.7.7 Events and streaming

Go pushes with `app.Event.Emit(name, data)` (`main.go:71-75`): `chat`
(`chat.go:67`, `chat.go:154-158`), `terminal` (`terminal.go:41`,
`terminal.go:142-146`), `search` (`search.go:78`, batched every 100 ms or 200
lines, cap 2000 lines, 20 s, `search.go:96-103`), `shares-changed`
(`tunnels.go:93`), and `files-dropped` from the window (`main.go:112-117`).
The page subscribes with `Events.On` (`src/chat.ts:211`,
`shell/Terminal.tsx:51`, `shell/SearchPanel.tsx:66`, `shell/Shares.tsx:39`,
`shell/Files.tsx:120`, `shell/Thread.tsx:635`). Calls are `$Call.ByID` over
Wails' in-process IPC (3.2). The dashboard's SSE `GET /api/events/stream`
exists (`internal/dashboard/stream.go:39`, `:74`) but the desktop does not
use it: it polls (`src/api.ts:90`). Nothing here is a network stream today.

#### 3.7.8 SSH and remote bits that exist

- No SSH client, config parsing or `known_hosts` handling anywhere in
  `desktop/` or `internal/` (search for `ssh`, `x/crypto/ssh`; the only hits
  are comments: `internal/tunnel/providers.go:12`, `desktop/vault_token.go:17`,
  `internal/sandbox/sandbox.go:5`).
- `desktop/tunnels.go` shares a **local** port publicly through a Cloudflare
  quick tunnel (`cloudflared`), one `tunnel.Manager` per share, state in
  `$TMPDIR/orch-shares/<id>` (`tunnels.go:415-436`); it is not a transport.
- `internal/tunnel` also knows `tailscale serve`/`funnel` for the dashboard's
  share (`internal/tunnel/providers.go:6-9`, `:27-32`, `:71-75`; documented in
  `docs/CONFIG.md:717-723`), not used by the desktop.
- The in-app browser frames `http://127.0.0.1:<port>` of servers `lsof`
  found on the Mac (`browser.go:280-288`, `shell/BrowserView.tsx:107`).

#### 3.7.9 Platform

- **Mac-only today**: Trash/Reveal/OpenWith (`files_ops.go:54-57`,
  `:486-488`, `:500-502`); the Keychain read (`usage_claude.go:186-191`); the
  window chrome and tray template icon (`main.go:96-121`); signing and
  notarization (`.github/workflows/desktop.yml:66-80`); CI packages
  `darwin:package:universal` only and vets with `GOOS=darwin`
  (`.github/workflows/desktop.yml:41`, `:46-92`).
- **Portable to a Linux server as written**: `creack/pty` (Linux and macOS),
  `exec` with `Setpgid` (`internal/acp/client.go:93-95`), `O_NONBLOCK` config
  read (`taskdiff.go:320`), `lsof` (present on most Linux distros, flags
  `-F pcn` are the same; not verified on Linux here), git, `os.Root`.
  `desktop/build/linux/` exists (Wails' Linux packaging), but nothing in CI
  builds it.
- The desktop module imports Wails in `package main` alongside every service
  (`main.go:16-18`, `chat.go:13`, `terminal.go:13`, `search.go:11`,
  `projects.go:16`): the services are not a separate package a headless
  server binary could import today.

## 4. Integrations

| Provider / system | What | File |
| --- | --- | --- |
| System `git` | Source Control, diffs, commits; since plan 001 also quick open (`ls-files`), project search (`grep`) and the task diff (`rev-parse`, `merge-base`, `diff`, `show`) | `desktop/git.go:286-317`, `paths.go:98-99`, `grep.go:19-29`, `taskdiff_list.go:48-193`, `taskdiff_file.go:119` |
| orch CLI (`orch` on PATH) | `orch init` for a folder (2 min timeout) | `desktop/init.go:22-44` |
| orch MCP | `orch mcp` given to ACP agents when on PATH, `ORCH_PROJECT_ROOT` set | `desktop/chat.go:323-332` |
| ACP agents (Claude, Codex, Gemini, OpenCode… from `acp.agents` or the registry) | conversations | `desktop/chat.go:90-160`, `desktop/agents.go:54-131` |
| orch dashboard (in-process) | portfolio, tasks, task diff, config, CI | `desktop/projects.go:112-121`; `internal/cli/portfolio.go:277-298` |
| Anthropic `GET https://api.anthropic.com/api/oauth/usage` | opt-in live Claude usage; token from Keychain `Claude Code-credentials` or `~/.claude/.credentials.json` | `desktop/usage_claude.go:20-52`, `:184-217` |
| Codex / Pi / OpenCode local logs and DB | usage and spend | `desktop/usage.go:206-283`, `desktop/usage_spend.go:508-701` |
| NSD vault (`vaultURL` + bearer token) | notes graph and search | `desktop/vault.go:214-470`, `desktop/vault_token.go` |
| Cloudflare quick tunnel (`cloudflared`) | share a local port publicly, after confirmation | `desktop/tunnels.go:282-449` |
| `lsof` | local listeners for the browser start page | `desktop/browser.go:135-295` |
| macOS `open`, `~/.Trash`, `security` | reveal/open-with/trash; Keychain read | `desktop/files_ops.go:402-523`, `desktop/usage_claude.go:188` |
| Wails notifications / tray / dialogs | system notifications, tray label, folder picker | `desktop/main.go:42`, `desktop/main.go:119-132`, `desktop/watch.go:96-118`, `desktop/projects.go:215-222` |
| User's shell / PTY | terminal tabs | `desktop/terminal.go:50-126` |
| `orch --version` | the About page | `desktop/settings.go:131-144` |
| SSH, Tailscale | **none in `desktop/`** (no `ssh`, `tailscale` or `x/crypto/ssh` anywhere in it; `desktop/go.mod` has no `golang.org/x/crypto`). Tailscale exists only as a dashboard share provider in `internal/tunnel` (`internal/tunnel/providers.go:6-9`, `:41-42`, `:71-75`), which the desktop's Tunnels never pick: they always start `ProviderCloudflared` (`desktop/tunnels.go:430-432`) | search over `desktop/` |

## 5. Conventions, confirmed

- **Go tests** — package `main`, files `*_test.go` beside the code (28 files at `34f36d2`, 19 at `5e05bd7`;
  e.g. `git_test.go` 22 `Test` funcs, `files_test.go` 9). Fixtures in
  `t.TempDir()`; a real `Projects` with the folder added
  (`git_test.go:272-284`); git tests use the real binary with an isolated
  HOME/config and skip when git is absent (`git_test.go:259-270`), and wrap the
  `g.run` seam to log argv (`git_test.go:285-290`). OS-specific behaviour is
  skipped elsewhere (`files_test.go:591`, `files_test.go:644`). Fixture
  project: `desktop/testdata/project/`.
- **Seams for tests** — package-level vars/fields: `Git.run`/`now`/`trash`
  (`git.go:35-39`), `trashDir`/`appDirs`/`runCommand` (`files_ops.go:51-74`),
  `orchCommand` (`init.go:14`).
- **Frontend tests** — Vitest: `src/*.test.ts` beside `src/*.ts` for pure
  modules (e.g. `src/tabs.test.ts`, `src/taskDiff.test.ts`,
  `src/composer.test.ts`), and since #675 a few component tests in
  `src/shell/*.test.tsx` that opt into jsdom per file with
  `// @vitest-environment jsdom` (`shell/TaskDiffTab.test.tsx:1`). 54 test
  files, 7 of them `.tsx`. Logic is kept out of
  components so it can be tested: `src/editor.ts:1-4` vs
  `src/shell/FileEditor.tsx`; `src/scm.ts` vs `src/shell/GitDiff.tsx`.
- **Errors** — person-facing errors are `*Coded` with a stable namespaced
  snake_case code and an English sentence (`coded.go:5-22`), e.g.
  `git.timeout`, `git.not_a_repo` (`git.go:314`, `git.go:756`). Expected
  outcomes are values, not errors (`WriteResult.Conflict`, `files.go:49-57`;
  `GitCommitResult`, `git.go:153-165`; untracked `GitStatus.IsRepo:false`).
- **Bound method docs** start with "X is bound:" and state limits
  (`files.go:224-226`, `git.go:862-865`) — they become the bindings' JSDoc.
- **Subprocesses** — always argv, never a shell string, with `#nosec G204`
  justifications (`git.go:293`, `files_ops.go:72`, `init.go:39`); bounded by
  timeouts.
- **Bounded results everywhere** — every walk/read has a named cap
  (`maxFind`, `maxMentions`, `maxRead`, `maxImage`, `maxDiffBytes`,
  `maxUntracked`: `files.go:47,222,300`, `prompt.go:171`, `git.go:64-76`).
- **"ponytail:" comments** mark known shortcuts with their fix
  (`files.go:77-78`, `files.go:226`, `files_ops.go:399-401`, `App.tsx:80-81`,
  `api.ts:90`).
- **TS strictness** — `strict`, `noUnusedLocals`, `noFallthroughCasesInSwitch`,
  but `noImplicitAny: false` (`tsconfig.json:17-22`). No linter is configured
  for `desktop/frontend` (no `lint` script, `package.json:6-12`).

## 6. Quality gates

| Gate | Command | File |
| --- | --- | --- |
| CI `desktop-test` (ubuntu, on PR/push to main/develop touching `desktop/**`, `internal/**`, `web/**`) | `make web` | `.github/workflows/desktop.yml:9-15,39` |
| | `cd desktop && CGO_ENABLED=0 go test -tags purego ./...` | `.github/workflows/desktop.yml:40` |
| | `cd desktop && CGO_ENABLED=0 GOOS=darwin go vet -tags purego ./...` | `.github/workflows/desktop.yml:41` |
| | `cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test` | `.github/workflows/desktop.yml:44` |
| CI `desktop-macos` | `make web`; `go install …/wails3@v3.1.0`; `cd desktop && wails3 task darwin:package:universal`; sign + notarize on push to main only | `.github/workflows/desktop.yml:46-92` |
| Root `make test` / `make lint` | do not cover `desktop/` (separate module; no `desktop` in `Makefile`) | `Makefile` (no match), `desktop/go.mod:1` |
| Hooks | none found for desktop | — |

`make web` is required before the desktop Go tests: they build a real
`Projects` (`git_test.go:279-282`), which calls `cli.PortfolioHandler`, which
fails without the embedded dashboard SPA (`internal/cli/portfolio.go:278-281`).

## 7. Docs vs implementation

| Topic | Doc says | Code does |
| --- | --- | --- |
| Services | `desktop/README.md:14`: "the app and its services (`ChatService`, `Projects`)" | eleven services registered, `Search` new (`desktop/main.go:52-64`) |
| Task worktrees, task diff | `desktop/README.md` "Task worktrees" and "Task diff" (added in #660–#683) | agree with `worktrees.go:54-91` and `taskdiff.go:137-166` (opened worktrees never saved; both sides read-only) |
| Platform | `desktop/README.md` speaks only of the Mac (`bin/orch.app`, `desktop/README.md:132-134`; "follows the Mac's preferred languages", `desktop/README.md:82`) | agrees: no remote or Linux mode anywhere (3.7) |
| Tests | `desktop/README.md:39-44`: `go test` and `pnpm typecheck` | CI also runs `go vet` for darwin and `pnpm test` (Vitest) (`.github/workflows/desktop.yml:41,44`) |
| Toolchain | `CLAUDE.md` *Go toolchain*: "`go.mod`'s directive is the only source" (`go 1.25.0`) | `desktop/go.mod:3` declares `go 1.26.0`, and CI reads it with `go-version-file: desktop/go.mod` (`.github/workflows/desktop.yml:28`) |
| Main entry doc | `desktop/main.go:1-3`: "conversations with ACP agents …, a tray icon, and system notifications" | accurate but now also files/editor, Git, terminals, browser, tunnels, vault, skills (`main.go:52-64`) |
| Find limit | `files.go:224-225` "up to 200" | `maxFind = 200` (`files.go:222`) — agrees |
| Source Control | `desktop/README.md:80` "Only a repository's top folder is read" | agrees (`git.go:604-619`) |

No disagreement found between the binding JSDoc and the Go comments (they are
generated from them).

## 8. Gaps

1. **No tracked secrets** in `desktop/` (`git ls-files desktop` for `.env*`,
   `*.pem`, `*.key`, `*.p12`, `*.p8`, `launch.json`, credentials: only
   `desktop/vault_token.go`, which is code). The vault token is written at
   runtime to a 0600 file beside `desktop.json` (`desktop/README.md:77`;
   `vault_token.go:47`). CI signing secrets are only referenced by name
   (`.github/workflows/desktop.yml:68-74`).
2. **Bindings drift is not checked.** Bindings are committed and called by a
   numeric ID (`frontend/bindings/…/files.ts:68`); CI only typechecks against
   whatever is committed (`.github/workflows/desktop.yml:42-44`). A Go change
   without `wails3 generate bindings` can pass CI and fail at runtime.
3. **No linter for desktop.** No golangci-lint run on `desktop/` (only `go vet`,
   `desktop.yml:41`); no oxlint/`lint` script in `desktop/frontend`
   (`package.json:6-12`); root `make lint` does not reach it.
4. **Root `make test` skips desktop** (nested module); only the desktop
   workflow runs its tests.
5. **Every `Files`/`Git`/`Search`/`Terminals` call re-reads the portfolio**
   in-process (`files.go:502-516`, `files.go:533-557`), and a task-worktree
   root reads it twice (`worktrees.go:114-115`); each read is SQLite reads
   across every project (`internal/dashboard/portfolioserver.go:233-239`).
   Over a network round trip this would be the first thing to cache.
6. **`Files.Find` still walks the whole tree per call**, unranked,
   basename-only, no `.gitignore`, no cancellation (`files.go:219-254`). Quick
   open and project search no longer use it (`Search.Paths`/`Search.Start`,
   `search.go:83-191`); the Files panel's box still does.
7. **`Files.Write` check-then-rename race** (`files.go:77-78`).
8. **Quitting does not ask about unsaved editor tabs** (`src/App.tsx:79-81`).
9. **Trash is a plain rename**: no "Put Back", refused across volumes
   (`files_ops.go:397-401`, `:456-459`).
10. **Task identity is half path-guessed**: still no worktree path/branch in
    the task payload (`src/api.ts:20-42`); Go now verifies worktrees
    (`worktrees.go:141-270`), but the editor's save warning still matches any
    `*.worktrees` ancestor (`src/editor.ts:41-44`).
11. **Two git runners with different hardening**: the desktop's
    (`git.go:427-471`) and the dashboard's task-diff runner the task page's
    Changes panel still calls through `/p/<id>/api/task/{id}/diff`
    (`src/shell/TaskChanges.tsx:32`, `internal/dashboard/reviewroutes.go:104-106`),
    now beside the desktop's own task diff (3.4).
12. **Polling, not events**, for the portfolio (`src/api.ts:90`), and no
    file watcher at all (3.7.4).
13. **`ChatService` is outside the confinement**: `Open`, `Agents` and
    `ConnectedAgents` take `projectDir` from the page and use it as the
    agent's cwd and config source without `Files.open` (`chat.go:113-159`,
    `agents.go:54-65`); only @-mentions are confined to it
    (`prompt.go:86-98`).
14. **Terminals have no reattach or backpressure**: one Wails event per PTY
    read, ids in memory, every shell ends with the app (`terminal.go:98-146`,
    `terminal.go:186-199`).

## 9. Boot-time side effects

What starting `orch.app` (or `wails3 dev`) does besides drawing the window:

1. **Runs the login shell interactively**: `$SHELL -i -l -c "printf …;
   /usr/bin/printenv PATH"` with a 5 s timeout, executing the user's rc files,
   then merges its PATH into the process (`main.go:31`, `watch.go:141-168`).
2. **Reads `<UserConfigDir>/orch/desktop.json`** (`main.go:33`,
   `projects.go:53-75`).
3. **Opens every configured project and migrates its database**:
   `newProjects` → `cli.PortfolioHandler` (`projects.go:102-121`) →
   `project.OpenWith` per matched folder (`internal/cli/portfolio.go:173`) →
   `state.Open` (`internal/project/project.go:148`) → `migrate`
   (`internal/state/open.go:68`). Every project DB in the user's list is
   migrated at launch; token hashes are read from it
   (`internal/cli/portfolio.go:181`).
4. **Creates the tray icon and menu** (`main.go:119-132`).
5. **Starts a 15 s poller** of the portfolio that updates the tray label and,
   on changes, asks for notification permission once and sends system
   notifications (`main.go:134`, `watch.go:94-118`; off with
   `Prefs.NotificationsOff`, `settings.go:24`).
6. **The SPA at load**: reads saved conversations (`App.tsx:172-174` →
   `chat_store.go:130`; no agent is started); polls `/api/portfolio` and each
   `/p/<id>/api/tasks` every 10 s (`api.ts:91-98`); the sidebar's Usage panel
   calls `Projects.CLIUsage` and `Projects.UsageSpend` every 60 s
   (`shell/Usage.tsx:126-143`), which read Codex/Pi logs and OpenCode's SQLite
   read-only (`usage_spend.go:601-602`) and — **only when
   `Prefs.ClaudeLiveUsage` is on** — run `security find-generic-password` and
   call `https://api.anthropic.com/api/oauth/usage` at most once a minute
   (`usage.go:101-105`, `usage_claude.go:46-48`, `usage_claude.go:184-193`).
   `Vault.Status` makes no request (`vault.go:476-492`).
7. **On shutdown**: stops every tunnel (`main.go:76-77`), agent
   (`chat.go:280-282`), shell (`terminal.go:186-199`), and closes the DBs
   (`projects.go:224-233`).

Agents, terminals, `orch init`, tunnels, searches and the vault fetch start
only on a person's action. The `Search` service added in #667–#683 starts
nothing at boot (`main.go:43`, `search.go:43`).

## 10. Unknowns for the client

### 10.1 Remote workspace (new, for the user)

Questions only the user can answer before the remote-workspace PRD settles
anything; each names the fact that makes it matter.

1. **Server OS and arch.** Linux only (which distros; glibc or musl; amd64,
   arm64)? macOS servers too? CI builds and vets the desktop for darwin only
   (`.github/workflows/desktop.yml:41`, `:46-92`), and the server side would
   be a new build target.
2. **orch on the server: installed by the user, or pushed by the desktop?**
   (VS Code pushes its server.) The desktop links orch's `internal/`
   packages at its own commit (`desktop/go.mod:6`, `:45`): what version skew
   between the Mac app and the server's orch is acceptable, and who upgrades
   which?
3. **One server or several?** Several projects on different hosts in one
   window? Local and remote projects mixed in the same window (today one
   `desktop.json` list, `projects.go:21-27`)?
4. **Disconnects and offline.** When SSH drops or the Mac sleeps, must
   terminals, chats and agents keep running on the server and reattach
   (today a terminal and an agent end with the app, `terminal.go:186-199`,
   `chat.go:280-294`)? What does the window show while offline — the last
   data read-only, or nothing?
5. **Who starts `orch run` on the server?** The desktop never starts it today
   (`internal/cli/dashboard.go:480-482`). The user over SSH, the desktop
   (new), or a service manager (systemd)? Must it outlive the connection?
6. **Agent credentials.** Does the user log each agent CLI in on the server
   once (`~/.claude`, `~/.codex`… on the server, `usage.go:47-54`), or must the
   desktop carry the Mac's logins (Keychain, `usage_claude.go:186-191`) over?
   Should the Usage panel read the server's logs?
7. **SSH specifics.** Hosts only as `~/.ssh/config` aliases, or also
   `user@host[:port]`? `ProxyJump`, agent forwarding, passphrase / 2FA /
   keyboard-interactive prompts, `known_hosts` first-contact confirmation —
   which must work? The system `ssh` binary (honours the whole config) or a
   Go SSH library (a new dependency: a decision per `CLAUDE.md` *Stack*)?
   Tailscale SSH "check mode" opens a browser for approval: acceptable?
8. **Dev servers and sharing.** Should ports the server listens on be
   forwarded to the Mac for the in-app browser (today it frames
   `http://127.0.0.1:<port>` found by `lsof` on the Mac, `browser.go:250-292`)?
   Does *Share* (cloudflared) run on the server or the Mac?
9. **Files crossing the wire.** Is a Finder drop onto a remote folder an
   upload (today `Import` copies Mac paths, `files.go:344-351`)? Limits for
   remote reads/writes (today 1 MiB text, 20 MB images, `files.go:47`,
   `files.go:300`), quick open's up to 100 000 paths / 16 MiB
   (`paths.go:20-23`)?
10. **Where things are kept.** Conversation transcripts (today on the Mac,
    `chat_store.go:40-42`, but the ACP session they resume lives where the
    agent ran), skills (`skills.go:25-37`), the terminal shell path
    (`settings.go:90-100`): per Mac, or per server?
11. **Dashboard writes on the server.** Should the server serve the portfolio
    with the operator actions over the SSH tunnel? `orch dashboard
    --portfolio` drops them today (`internal/cli/portfolio.go:363`), and the
    operator gate demands a loopback `RemoteAddr` and same origin
    (`internal/dashboard/steerroutes.go:51-70`).
12. **Users and isolation.** One Unix user per person on the server? Shared
    servers with other people's projects, and must the confinement then hold
    against them?
13. **Notifications and tray** for remote projects: keep them (the 15 s
    poller, `watch.go:94-119`, would need the remote portfolio)?
14. **Mac-only actions on a remote folder.** Trash, Reveal in Finder, Open
    with… (`files_ops.go:402-523`): hide them, or map them (Trash → a server
    trash folder; Reveal → nothing)?

### 10.2 Plan 001 (IDE navigation) — answered by the code since

The twelve questions of the first discovery were settled by
`docs/arch/001-ide-navigation-and-task-review.md` and shipped in #656–#683:
(1) roots: an added folder or a verified task worktree (`files.go:502-507`,
`worktrees.go:108-122`); (2) the live worktree first, else the branch
(`taskdiff.go:137-142`, `taskdiff.go:211-215`); (3) `origin/<base>`, else
`<base>` (`desktop/README.md:116-117`); (4) the allow-list grew by `grep`,
`ls-files`, `show`, `merge-base`, not `cat-file` (`git.go:319-323`); (5) `git
grep` in a repository, a Go walk outside, no `rg` (`search.go:129-135`); (6)
git's `--exclude-standard`, plus `.git`/`node_modules` (`paths.go:25-34`,
`paths.go:98-99`); (7) 2000 lines, 20 s, 32 MiB (`search.go:96-103`,
`grep.go:13`); (8) a capture-phase listener (`src/shortcuts.ts:1-3`,
`src/App.tsx:286-299`); (9) a one-shot reveal (`src/reveal.ts:1-11`); (12)
Source Control keeps `GitDiff.tsx`, Monaco's diff editor is only the task
diff's (`shell/TaskDiffEditor.tsx:37`). Still open: (10) the
`dispatch.worktree_mode: false` case was not checked here; (11) platforms —
now 10.1 question 1. The original wording follows for the record.

1. **Which roots do search and quick open cover?** `Files.open` refuses any
   folder not matched by the portfolio (`files.go:502-516`), and task
   worktrees live outside the project (`internal/worktree/worktree.go:119,128`).
   Should ⌘P/⌘⇧F search only the active folder, all added folders, or also
   the project's task worktrees? Should the confinement be widened to
   `<root>.worktrees/<id>` for a project root, or must the person add the
   worktree as a folder?
2. **What is "the task's worktree" in the diff?** The dashboard diffs the
   committed `orch/<id>` tip (`reviewroutes.go:85-95`). Should the new diff
   include the worktree's **uncommitted** changes (`git diff --merge-base
   <base>` in the worktree), the branch tip, or offer both? What when the
   worktree was already removed and only the branch remains?
3. **Which base?** The dashboard prefers `origin/<base>` over the local
   `<base>` (`reviewroutes.go:90`). Same rule for the new diff?
4. **May the Git allow-list grow** (`git.go:319-363`) to read-only
   `show`/`cat-file`/`merge-base`/`grep`/`ls-files`, or must the new features
   read file contents in Go only?
5. **Content search engine**: pure Go walk, `git grep`, or `rg` as an external
   binary (a new runtime dependency is a decision per `CLAUDE.md`)?
6. **Ignore rules**: honour `.gitignore` (and `.orchestrator/`, `dist/`,
   `build/`), or keep today's `.git` + `node_modules` only (`files.go:219`)?
7. **Limits**: max results, max file size and binary rule for content search
   (today's reader: 1 MiB, NUL in 8 KiB, `files.go:47,284`); max repo size
   expected?
8. **Keyboard**: does Monaco (0.58) consume ⌘P / ⇧⌘F inside the editor before
   `App`'s window listener sees them (`App.tsx:307-334`)? Needs a run to
   confirm. Should ⌘K's sidebar search stay as is?
9. **Jump to line**: file tabs have no position (`tabs.ts:6`). Should a
   position be part of the tab's identity (two tabs for one file?) or a
   one-shot "reveal" signal?
10. **`dispatch.worktree_mode: false`** projects have no worktrees: is the
    diff feature hidden, or does it fall back to the branch?
11. **Platforms**: is Linux/Windows a target for these features, given
    Trash/Reveal/OpenWith are macOS-only (`files_ops.go:54-57`)?
12. **Diff editor**: replace `GitDiff.tsx`'s shiki view for Source Control
    too, or keep Monaco's diff editor only for the task diff?

## 11. Proposals for orch

Not applied. Each waits for the operator's yes.

1. **`gate.critical_paths`** — the confinement and process boundaries:
   `desktop/files.go, desktop/files_ops.go, desktop/git.go, desktop/browser.go,
   desktop/main.go` (sections 3.3, 3.4, 3.1: `Files.open` `files.go:499-516`,
   `checkGitArgs` `git.go:380-425`, file route `browser.go:485-536`,
   `RemoteAddr` rewrite `main.go:146-152`).
2. **`gate.critical_paths`** (credentials and exposure):
   `desktop/usage_claude.go, desktop/vault.go, desktop/vault_token.go,
   desktop/tunnels.go` (section 4: Keychain read `usage_claude.go:184-217`,
   bearer token `vault.go:246-286`, public tunnel `tunnels.go:282-449`).
3. **`guard.protected_paths`** — no tracked secrets (section 8.1); protect the
   signing path instead: `.github/workflows/desktop.yml, desktop/scripts/sign-macos.sh`
   (section 6: the step that sees the `MACOS_*`/`APPLE_*` secrets,
   `desktop.yml:66-80`).
4. **`verify.commands`** — what CI runs (section 6): `make web`, `cd desktop
   && CGO_ENABLED=0 go test -tags purego ./...`, `cd desktop &&
   CGO_ENABLED=0 GOOS=darwin go vet -tags purego ./...`, `cd desktop/frontend
   && pnpm typecheck && pnpm test`.
5. **`verify.app`** — leave **off** for desktop: starting it runs the login
   shell and migrates every project DB in the operator's `desktop.json`
   (section 9 items 1 and 3); a task's `.env` cannot redirect
   `UserConfigDir`.
6. **Rule** (area `desktop/*.go`): "Every bound method that touches a folder
   goes through `Files.open` (an `os.Root` on a folder the person added, or a
   verified task worktree) and never builds an absolute path itself" —
   `files.go:499-516`, `worktrees.go:108-122`, section 3.3.
7. **Rule** (area `desktop/git*.go`): "git runs only through `Git.git` /
   `runGit`; a new subcommand is added to `gitSubcommands` explicitly, as a
   read with the read hardening, never with a denied flag" — `git.go:319-471`,
   section 3.4.
8. **Rule** (area `desktop/*.go`, `desktop/frontend/bindings/**`): "After
   adding or changing a bound method, regenerate with `wails3 generate
   bindings` and commit `frontend/bindings/` in the same change" —
   `desktop/README.md:16`, `build/Taskfile.yml:191`, section 8.2.
9. **Rule** (area `desktop/**`): "A message a person sees is a `*Coded` (or a
   value with `Error`+`ErrorCode`) and its text exists in `en`, `es` and `pt`"
   — `coded.go:5-22`, `desktop/README.md:82`, section 5.
10. **Rule** (area `desktop/frontend/src/**`): "Logic goes in a pure
    `src/*.ts` with a sibling `*.test.ts`; components stay thin; Monaco is
    imported only through `shell/monacoSetup.ts` inside a lazy chunk" —
    `src/editor.ts:1-4`, `shell/Files.tsx:595-605`, `monacoSetup.ts:6-7`,
    section 5.
11. **Rule** (area `desktop/*.go`): "Every walk, read or git call has a named
    cap and a timeout, skips `.git`/`node_modules`, and reports truncation in
    its result" — `files.go:219-222`, `prompt.go:171`, `git.go:64-76`,
    section 5.

**New for the remote workspace (2026-12-05). NOT applied**; each waits for
the operator's yes.

12. **`gate.critical_paths`** — the rest of the process and confinement
    boundary a remote transport would cut through: `desktop/terminal.go,
    desktop/chat.go, desktop/agents.go, desktop/prompt.go,
    desktop/worktrees.go, desktop/taskdiff*.go, desktop/search.go,
    desktop/paths.go, desktop/grep*.go, desktop/init.go, desktop/projects.go`
    (3.7.1: 65 of 97 methods touch files, processes or the DBs; PTY
    `terminal.go:86-109`, agent spawn `chat.go:119-159`, worktree checks
    `worktrees.go:141-270`, portfolio reopen `projects.go:111-121`), and the
    transport's own package once it exists.
13. **Rule** (area `desktop/*.go`): "A bound method never reaches the
    machine directly: a file, a process, `PATH`, `HOME` or a hostname goes
    through one workspace seam that has a local and a remote side" — 3.7.1
    (FS 38, Proc 40), 3.7.9 (services share `package main` with Wails).
14. **Rule** (area `desktop/*.go`): "No bound method takes a root or
    `projectDir` from the page without `Files.open`; the agent's cwd
    included" — 8.13, `chat.go:113-159`.
15. **Rule** (area `desktop/*.go`, `internal/project/**`, `internal/state/**`):
    "orch's state DB is opened only on the machine that holds the project,
    never over a network filesystem: WAL, the run-lock flock and PID liveness
    assume one kernel" — `internal/state/open.go:84-96`,
    `internal/project/steer.go:257-288`, `internal/project/procstart.go:47-49`.
16. **Rule** (area `desktop/*.go`): "Output streamed to the page (terminal,
    chat, search) is batched and capped" — the search's 100 ms / 200 lines /
    2000 lines (`search.go:96-103`) as the model; the terminal emits one event
    per read with no cap (`terminal.go:122-140`).
17. **`verify.commands`** — once a server side exists, also vet it for Linux:
    `cd desktop && CGO_ENABLED=0 GOOS=linux go vet -tags purego ./...` (today
    only `GOOS=darwin`, `.github/workflows/desktop.yml:41`; the server is Linux
    per the user's decision, subject to 10.1 question 1).
18. **Rule** (area `desktop/**`): "The desktop never writes under `~/.ssh` and
    never stores an SSH secret; it uses the user's config and agent as they
    are" — the user's decision (SSH with `~/.ssh/config` and keys), and 8.1
    (no tracked secrets today).
19. **Decision to record in the architecture** (not a config key): system
    `ssh` versus a Go SSH library — `CLAUDE.md` *Stack* makes a new
    third-party dependency a decision stated in its PR; `desktop/go.mod` has
    no `golang.org/x/crypto` today.

To apply, once confirmed (example for 1, 3, 4):

```bash
orch config set gate.critical_paths "desktop/files.go, desktop/files_ops.go, desktop/git.go, desktop/browser.go, desktop/main.go, desktop/usage_claude.go, desktop/vault.go, desktop/vault_token.go, desktop/tunnels.go"
orch config set guard.protected_paths ".github/workflows/desktop.yml, desktop/scripts/sign-macos.sh"
orch config set verify.commands "make web, cd desktop && CGO_ENABLED=0 go test -tags purego ./..., cd desktop/frontend && pnpm typecheck && pnpm test"
```
