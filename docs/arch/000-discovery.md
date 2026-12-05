---
type: discovery
project_id: orch
generated_by: orch-discover
generated_at: 2026-12-05
commit: 5e05bd7
---

# orch desktop — discovery

**Scope: `desktop/` only** — the Wails v3 Go app (`desktop/*.go`, its own Go
module) and its React SPA (`desktop/frontend/`). The rest of the repository
(`cmd/`, `internal/`, `web/`) is out of scope and appears here only where
`desktop/` depends on it. Everything below describes the committed tree at
`5e05bd7` (read through `git show HEAD:<path>` / `git archive HEAD`), not the
working tree: `desktop/README.md`, `desktop/frontend/src/editor.test.ts` and the
editor/files sources were being edited, uncommitted, while this was written.
`scripts/desktop-dev.sh` is **untracked** and is cited as such.

This discovery feeds the plan "Orca-style IDE features for orch desktop":
(1) quick open ⌘P, fuzzy over full project paths; (2) project-wide content
search ⌘⇧F, jumping to the result; (3) side-by-side diff of a task's worktree
against its base branch's merge-base, in Monaco's diff editor. Sections 3 and 5
go deeper on the parts those features land on.

## 1. Components and deployables

| Component | Entrypoint | Built by | Started by |
| --- | --- | --- | --- |
| Desktop app (Go, Wails v3) | `desktop/main.go:30` (`func main`) | `wails3 task package` → `desktop/Taskfile.yml:28-31` → `desktop/build/darwin/Taskfile.yml:34` (`common:build:frontend`) | `wails3 dev` (`desktop/Taskfile.yml:38-41`, Vite on port 9245 by default, `desktop/Taskfile.yml:13`); the packaged `bin/orch.app` (`desktop/README.md:91-93`) |
| SPA (React, embedded) | `desktop/frontend/src/main.tsx:26` → `src/App.tsx:46` | `pnpm build` = `tsc && vite build` (`desktop/frontend/package.json:9`) into `frontend/dist/app` (`desktop/frontend/vite.config.ts:19-20`) | embedded with `//go:embed all:frontend/dist` (`desktop/main.go:24-25`), served at `/` via `fs.Sub(dist, "frontend/dist/app")` (`desktop/main.go:44`) |
| TS bindings | `desktop/frontend/bindings/**` (committed) | `wails3 generate bindings -f … -clean=true -ts -i` (`desktop/build/Taskfile.yml:176-191`), a dep of `build:frontend` (`desktop/build/Taskfile.yml:89`) | imported by the SPA (`desktop/frontend/tsconfig.json:24` includes `bindings`; Vite plugin `wails("./bindings")`, `vite.config.ts:22`) |
| Dev launcher (untracked) | `scripts/desktop-dev.sh` | — | checks prerequisites, installs the pinned Wails CLI, refuses a second session, then runs `wails3 dev` (`scripts/desktop-dev.sh:2-8`) |
| macOS signing | `desktop/scripts/sign-macos.sh` | CI only, on push to main (`.github/workflows/desktop.yml:66-80`) | — |

There is no network listener: the portfolio API and the page share Wails'
asset handler in-process (`desktop/main.go:63`, `desktop/main.go:138-155`).

**Bound services** (each `application.NewService`, `desktop/main.go:51-62`):
`ChatService` (`chat.go`, `chat_store.go`, `agents.go`, `prompt.go`), `Projects`
(`projects.go`, `settings.go`, `init.go`, `usage*.go`), `Files` (`files.go`,
`files_ops.go`, `gitinfo.go`, `prompt.go:177`), `Terminals` (`terminal.go`),
`Browser` (`browser.go`), `Tunnels` (`tunnels.go`), `Vault` (`vault.go`,
`vault_token.go`), `Skills` (`skills.go`), `Git` (`git.go`), and Wails'
`notifications.NotificationService`.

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
| TypeScript | 5.9.3 (spec `^5.6.3`) | `package.json:34`, `pnpm-lock.yaml:66-68` |
| Vite | 8.4.0 (spec `^8.2.4`) | `package.json:35`, `pnpm-lock.yaml:69-71` |
| Vitest | 5.1.2 | `package.json:36`, `pnpm-lock.yaml:72-74` |
| Tailwind | ^4.0.0 (Vite plugin) | `package.json:28-33`, `vite.config.ts:3` |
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
  `internal/skills` (`skills.go:13`), `internal/tunnel` (`tunnels.go:20`).
  It does **not** import `internal/worktree`, `internal/state` or
  `internal/vcs` directly.
- **The portfolio is the hub.** `Projects` holds one `http.Handler` built by
  `cli.PortfolioHandler(ctx, expanded, nil)` (`projects.go:112-121`), the same
  handler as `orch dashboard --portfolio`. Every project's dashboard API is
  reachable from the page under `/api/…` and `/p/<id>/…`
  (`main.go:142-155`); the asset handler rewrites `RemoteAddr` to
  `127.0.0.1:0` so the dashboard's loopback-only writes accept the window's
  requests (`main.go:143-149`).
- **"Folders added to orch" = whatever the portfolio matched.**
  `Projects.folders()` asks the in-process handler for `GET /api/portfolio`
  through `httptest` and returns `projects[].root` + `unavailable[].root`
  (`files.go:516-549`). Every `Files`, `Git` and `Browser` file call starts
  with `Files.open(root)`, which refuses a root not in that list and then
  returns `os.OpenRoot(root)` (`files.go:499-507`). So **each bound file call
  performs one in-process portfolio request** before touching the disk.
- **Settings** live in `<UserConfigDir>/orch/desktop.json`
  (`projects.go:53-59`): `projects` (folders or globs) plus `Prefs`
  (`settings.go:16-48`). Conversations are JSON files under
  `orch/conversations/` (`chat_store.go:40`).

### 3.2 Wiring hubs and aliases

- Go service registration: `desktop/main.go:51-62`; events emitted with
  `app.Event.Emit` through `chat.emit` shared with terminals and tunnels
  (`main.go:69-72`); typed events registered in `init()`
  (`chat.go:67`, `terminal.go:42`).
- **Binding generation.** Every exported method of a registered service
  becomes a TS function under
  `frontend/bindings/github.com/Guria-Studio/orch/desktop/<service>.ts` that
  calls `$Call.ByID(<numeric id>, …args)` and returns a
  `$CancellablePromise` (e.g. `Find` → `$Call.ByID(2782586046, root, query)`,
  `frontend/bindings/…/desktop/files.ts:67-69`). Go doc comments become the
  JSDoc. Structs become classes/types in `models.ts`. Generated by
  `wails3 generate bindings … -ts -i` (`desktop/build/Taskfile.yml:191`) and
  **committed** (`desktop/README.md:16` at HEAD; `.github/workflows/desktop.yml:42-43`).
  No bound method takes a `context.Context` (search over `desktop/*.go`), so a
  cancelled promise does not stop the Go work.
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
| `List` | `List(root, rel string) ([]Entry, error)` — `files.go:184` | `rel` "" is the root (`clean`, `files.go:509-514`); drops `.git` only; folders first, then case-insensitive name (`files.go:200-215`). `Entry{Name, Path (slash, relative), Dir}` (`files.go:29-33`). |
| `Find` | `Find(root, query string) ([]Entry, error)` — `files.go:227` | Trims + lowercases the query; empty → `nil, nil` (`files.go:228-231`). `fs.WalkDir(r.FS(), ".")` (`files.go:238`); unreadable folders are skipped silently (`files.go:239-241`); skips dirs named in `skipFind = {".git", "node_modules"}` (`files.go:219`, `files.go:242-244`); matches **files only, by basename substring** (`files.go:245`); stops at `maxFind = 200` (`files.go:222`, `files.go:247-249`); results in walk (lexical) order, unranked. No `.gitignore` handling. A "ponytail" note: walks the tree on every call (`files.go:226`). |
| `FindMentions` | `FindMentions(root, query string) ([]Entry, error)` — `prompt.go:177` | Same walk and skips; matches files **and folders**; by basename, or by **full relative path when the query contains `/`** (`prompt.go:187-199`); cap `maxMentions = 50` (`prompt.go:171`, `prompt.go:202-204`). Used by the composer's @-menu (`shell/composerUI.tsx:80`). |
| `Read` | `Read(root, rel string) (FileContent, error)` — `files.go:258` | First `maxRead = 1 MiB` (`files.go:47`, `files.go:276`); `Truncated` when larger; `Version` = sha256 of the bytes only when not truncated (`files.go:280-283`, `files.go:63-66`); NUL in the first 8 KiB → `Binary`, no text (`files.go:284-287`); a folder → `"<rel> is a folder"` (`files.go:273-275`). |
| `Write` | `Write(root, rel, text, expected string) (WriteResult, error)` — `files.go:79` | `cleanRel(rel, false)` (`files_ops.go:105-118`); refuses text > 1 MiB and files > 1 MiB (`files.go:84-86`, `files.go:100-101`); optimistic concurrency: if the disk version ≠ `expected` returns `{Conflict:true, Version: disk}` with **no error** (`files.go:114-116`); writes via temp file + rename keeping the mode (`files.go:141-180`), or in place through a symlink (`files.go:117-119`, `files.go:128-139`). Known race between check and rename (`files.go:77-78`). |
| `Image` | `Image(root, rel string) (string, error)` — `files.go:305` | data URL for the extensions in `imageTypes` (`files.go:293-297`), ≤ 20 MB (`files.go:300`). |
| `Import` | `files.go:351` | copies dropped absolute paths in; never overwrites, never follows symlinks (`files.go:344-350`). |
| `Branch`, `Checkout`, `Machine` | `gitinfo.go:15`, `gitinfo.go:32`, `gitinfo.go:59` | Read `.git/HEAD` without running git; a linked worktree's `.git` file is followed to its gitdir; `Worktree` true when the gitdir's parent is named `worktrees` (`gitinfo.go:38-55`). |
| `Create`, `Rename`, `Duplicate`, `Paste`, `Trash`, `Reveal`, `OpenWith`, `Capabilities` | `files_ops.go:159`, `:199`, `:253`, `:264`, `:402`, `:485`, `:499`, `:86` | All through the same `os.Root` (`files_ops.go:16-19`); nothing overwrites; Trash/Reveal/OpenWith are macOS-only (`files_ops.go:54-57`, `:486-488`, `:500-502`); commands run as argv via the `runCommand` seam (`files_ops.go:71-73`). |

**Confinement.** `cleanRel` rejects NUL, absolute paths and `..`
(`files_ops.go:105-118`); `os.Root` additionally refuses any path that
resolves out of the folder, including through symlinks (`files.go:499-501`).
`Read`, `List` and `Find` do **not** call `cleanRel` (they pass `clean(rel)`
straight to the Root, `files.go:190`, `files.go:264`), relying on `os.Root`
alone.

### 3.4 The `Git` service (depth)

`type Git` (`git.go:33-46`), built by `newGit(p)` (`git.go:48-60`).

- **How git runs.** `runGit` looks up `git` on `PATH` (`exec.LookPath`;
  missing → coded `git.missing`, `git.go:215`, `git.go:266-270`), runs it as an
  argv with `exec.CommandContext`, no shell (`git.go:273`), `cmd.Dir = root`,
  a sanitized env (`gitEnv`: drops every `GIT_*` but identity/config ones and
  `LC_ALL`, then adds `GIT_TERMINAL_PROMPT=0`, `GIT_OPTIONAL_LOCKS=0`,
  `LC_ALL=C`, `git.go:217-240`), stdout capped (the process is cancelled past
  `MaxOut`, `git.go:242-262`, `git.go:279-287`), stderr capped at 64 KiB,
  `WaitDelay` 2 s (`git.go:282`). A deadline → coded `git.timeout`
  (`git.go:293-294`). Non-zero exit is **not** an error: `gitOut.Code` carries
  it (`git.go:290-292`); `failure()` renders stderr/stdout, ≤ 400 runes
  (`git.go:389-401`). The runner is the injectable `g.run` (`git.go:36`).
- **Global flags** on every call: `--no-pager --literal-pathspecs -c
  core.fsmonitor=false -c color.ui=false`; for reads also
  `--no-optional-locks -c diff.external=` (`git.go:353-383`).
- **Allow-list.** `checkGitArgs` runs before anything: subcommands limited to
  `status, diff, log, rev-parse, add, restore, rm, reset, apply, commit`
  (`git.go:299-302`); flags refused for any subcommand: `--hard --merge --keep
  --force -f --force-with-lease --no-verify --amend --allow-empty --all -a
  --interactive -i --patch -p --edit -e` (`git.go:306-312`); `reset` must be
  `--mixed`, `rm` `--cached`, `restore` must say `--staged|--worktree` and never
  `--source` (`git.go:319-351`). **`show`, `cat-file`, `grep`, `ls-files`,
  `merge-base` are not allowed.** (`diff --merge-base` is not denied by the flag
  list.)
- **Limits** (`git.go:64-76`): read timeout 10 s, write 30 s, commit 2 min;
  status output 8 MiB; diff 1 MiB (`maxDiffBytes`, past it `TooLarge`); 5000
  lines per hunk; 5000 untracked; 5000 paths per call; status shared for
  300 ms; discard token 60 s.
- **Root.** Every call validates `root` through `Files.open` (`git.go:454`,
  `git.go:522`). `Status` treats a folder whose top has no `.git` (dir or file)
  as `IsRepo:false` with no error (`git.go:516-531`) — "only a repository's top
  folder counts" (`git.go:518-519`). A linked worktree's `.git` file passes
  the `Lstat` check.
- **Paths.** `gitRelPath` refuses empty, NUL, absolute, `..`, leading `-`, and
  anything under `.git` (`git.go:405-426`); `containedIn` refuses a path whose
  existing prefix resolves outside the Root (`git.go:428-445`).
- **Status** — `Status(root string) GitStatus` (`git.go:520`): `git status
  --porcelain=v2 --branch -z --untracked-files=all` (`git.go:553`), parsed by
  `parseStatusV2` (`git.go:575`). Model: `GitStatus` (`git.go:92-110`),
  `GitChange` (`git.go:82-88`).
- **Diff** — `Diff(root, rel string, staged bool, context int) (GitDiff,
  error)` (`git.go:778`): context clamped to 1..100 (`git.go:770-772`); takes a
  fresh status (`usableStatus`, `git.go:659-671`); a conflicted file → coded
  `git.file_conflicted` (`git.go:793-795`); a path not in the status → empty
  diff, no error (`git.go:796-799`); untracked files are diffed in Go from
  their content (`git.go:837-898`); otherwise `git diff [--cached] -M
  --no-color --no-ext-diff --no-textconv --src-prefix=a/ --dst-prefix=b/
  -U<n> -- <rel> [<orig>]` (`git.go:804-815`). So it is **only** working tree
  vs index, or index vs HEAD; it returns **hunks** (`GitHunk`/`GitLine`,
  `git.go:116-133`) plus `PatchHeader`, `DiffHash`, `Added`, `Deleted`
  (`git.go:137-151`), never the two full file versions. Hunks are parsed by
  `parseUnifiedDiff` (`git.go:681-747`).
- **Writes**: `Stage` (`git.go:915`), `Unstage` (`git.go:927`), `StageAll`
  (`git.go:946`), `UnstageAll` (`git.go:959`), `StageHunk`/`UnstageHunk`
  (`git.go:991`, `git.go:997`; they require the `diffHash` echoed back),
  `PrepareDiscard`/`Discard` (two-step with a token, `git.go:1048`,
  `git.go:1152`), `Commit` (`git.go:1211`, failures returned as values in
  `GitCommitResult`, `git.go:155-165`). Writes are serialized per root and
  invalidate the status cache (`git.go:503-512`).

### 3.5 Task worktrees and the base branch

- **Layout (orch side).** A task's worktree is `<project>.worktrees/<task-id>`
  next to the project (`internal/worktree/worktree.go:110-129`), on branch
  `orch/<task-id>` (`internal/worktree/worktree.go:147-150`); the pre-#249
  layout was `<project>/.worktrees/` (`internal/worktree/worktree.go:121-123`).
- **What the desktop knows.** Nothing structural: the task payload the SPA
  reads (`/p/<id>/api/tasks`, `src/api.ts:83`) has no worktree path or branch
  field (`src/api.ts:20-42`). The editor infers "inside a task worktree" from
  the path alone — any ancestor folder named `*.worktrees` two levels up
  (`src/editor.ts:37-45`) — and warns before the first save
  (`src/shell/FileEditor.tsx:31-53`). `Files.Checkout` can tell a linked
  worktree from a main checkout (`gitinfo.go:29-56`).
- **Base branch.** `dispatch.base_branch`, default `"main"`
  (`internal/config/config.go:457`, `internal/config/load.go:70`,
  `internal/config/load.go:283-284`). The SPA sees it through the dashboard's
  `/api/ci` payload (`src/delivery.ts:87-91`, `src/delivery.ts:121`) and
  `/api/config/effective` (`src/projectConfig.ts:5-6`).
- **The existing task diff** is the dashboard's, not the desktop's:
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
  `diff{root,path,staged}`, `chat`, `task`, `tasks`, `agents`, `skills`,
  `vault`, `new`, `browser`, `terminal`, `init`, `setup`
  (`src/tabs.ts:5-18`); identity is `tabKey` (`src/tabs.ts:20-42`,
  `file:<root>:<path>`, `diff:<staged|work>:<root>:<path>`); `openTab` focuses
  an existing key (replacing its fields) or inserts after the active tab
  (`src/tabs.ts:48-60`); `closeTab`, `replaceTab` (`src/tabs.ts:64-80`). State
  lives in `App` (`src/App.tsx:50`); tab bodies are chosen in `App.tsx`
  (`src/App.tsx:444-458` for `diff` and `file`). **A file tab has no line or
  position field**, and `FileEditor` never calls `revealLine`/`setPosition`
  (search over `shell/FileEditor.tsx`, `shell/Files.tsx`, `tabs.ts`).
- **Keyboard** — one `window` `keydown` listener in `App`
  (`src/App.tsx:262-289`), active only with `metaKey`: ⌘O add folder, ⌘N new
  conversation, ⌘W close tab, ⌥⌘B right panel, ⌘B sidebar, ⌘, settings, **⌘K
  focuses the sidebar search** (`App.tsx:272-274`), ⇧⌘[ / ⇧⌘] cycle tabs,
  ⇧⌘↑/↓ cycle conversations. **⌘P and ⇧⌘F are unbound.** No command palette
  exists (the only fuzzy ranker is the composer's, below). Other `keydown`
  listeners are local Escape handlers (`shell/Files.tsx:382`,
  `shell/NewTab.tsx:49`, `shell/TestsView.tsx:312`). Inside Monaco, ⌘S is
  bound with `ed.addCommand` (`shell/FileEditor.tsx:114`).
- **Fuzzy matching** exists, client-side only: `fuzzyScore` (prefix >
  substring > subsequence, `src/composer.ts:8-27`), `rankPaths` (name first,
  then path, `src/composer.ts:72-81`), used for the @-mention menu over
  `Files.FindMentions` results (`shell/composerUI.tsx:65-80`).
- **File tree search** — the Files panel's box calls `Files.Find` debounced
  150 ms, Enter opens the first hit (`shell/Files.tsx:258-300`).
- **Monaco** — `shell/monacoSetup.ts`: workers bundled with `?worker`
  (editor, json, css, html, ts; default `EditorWorker`, which is what
  computes diffs) (`monacoSetup.ts:8-37`), TS diagnostics limited to syntax
  (`monacoSetup.ts:39-43`), theme `orch-dark` (`monacoSetup.ts:45-74`). Loaded
  only by `FileEditor` through `lazy(() => import("./FileEditor"))`
  (`shell/Files.tsx:582-584`), so Monaco is its own chunk. Models use
  `monaco.Uri.file(`${root}/${path}`)` (`shell/FileEditor.tsx:96-98`). No
  `createDiffEditor` anywhere in `src/`.
- **Diff view** — `shell/GitDiff.tsx` is **not** Monaco: it renders
  `Git.Diff` hunks itself (unified or split, `DiffMode`, `scm.ts:174-175`;
  `pairRows`, `scm.ts:100`), with shiki tokens (`GitDiff.tsx:2`, `:6-7`),
  10 lines of context (`GitDiff.tsx:32`), 1500 rows per page
  (`GitDiff.tsx:34`), and stage/unstage per file and hunk
  (`GitDiff.tsx:136-137`). The task Changes panel reuses the same
  hunk shapes from the dashboard patch (`src/taskDiff.ts:27-53`,
  `shell/TaskChanges.tsx:10-12`).
- **Data polling** — portfolio + tasks every 10 s (`src/api.ts:90-98`); git
  status on focus, on `GIT_CHANGED_EVENT`, and every 15 s while the SCM panel
  is open (`src/gitStatus.ts:5-50`).
- **i18n** — `src/i18n/{en,es,pt}.ts` + `src/i18n/parts/*.ts`; a missing
  translation fails `tsc` (`desktop/README.md:82` at HEAD).

## 4. Integrations

| Provider / system | What | File |
| --- | --- | --- |
| System `git` | Source Control, diffs, commits | `desktop/git.go:266-297` |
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
| Wails notifications / tray / dialogs | system notifications, tray label, folder picker | `desktop/main.go:42,116-129`, `desktop/watch.go:96-118`, `desktop/projects.go:215-222` |
| User's shell / PTY | terminal tabs | `desktop/terminal.go:46-110` |

## 5. Conventions, confirmed

- **Go tests** — package `main`, files `*_test.go` beside the code (19 files;
  e.g. `git_test.go` 22 `Test` funcs, `files_test.go` 9). Fixtures in
  `t.TempDir()`; a real `Projects` with the folder added
  (`git_test.go:269-281`); git tests use the real binary with an isolated
  HOME/config and skip when git is absent (`git_test.go:256-267`), and wrap the
  `g.run` seam to log argv (`git_test.go:282-287`). OS-specific behaviour is
  skipped elsewhere (`files_test.go:591`, `files_test.go:644`). Fixture
  project: `desktop/testdata/project/`.
- **Seams for tests** — package-level vars/fields: `Git.run`/`now`/`trash`
  (`git.go:35-39`), `trashDir`/`appDirs`/`runCommand` (`files_ops.go:51-74`),
  `orchCommand` (`init.go:14`).
- **Frontend tests** — Vitest, pure modules only: `src/*.test.ts` beside
  `src/*.ts` (38 test files, all `.ts`, none `.tsx`; e.g. `src/tabs.test.ts`,
  `src/taskDiff.test.ts`, `src/composer.test.ts`). Logic is kept out of
  components so it can be tested: `src/editor.ts:1-4` vs
  `src/shell/FileEditor.tsx`; `src/scm.ts` vs `src/shell/GitDiff.tsx`.
- **Errors** — person-facing errors are `*Coded` with a stable namespaced
  snake_case code and an English sentence (`coded.go:5-22`), e.g.
  `git.timeout`, `git.not_a_repo` (`git.go:294`, `git.go:668`). Expected
  outcomes are values, not errors (`WriteResult.Conflict`, `files.go:49-57`;
  `GitCommitResult`, `git.go:153-165`; untracked `GitStatus.IsRepo:false`).
- **Bound method docs** start with "X is bound:" and state limits
  (`files.go:224-226`, `git.go:774-777`) — they become the bindings' JSDoc.
- **Subprocesses** — always argv, never a shell string, with `#nosec G204`
  justifications (`git.go:273`, `files_ops.go:72`, `init.go:39`); bounded by
  timeouts.
- **Bounded results everywhere** — every walk/read has a named cap
  (`maxFind`, `maxMentions`, `maxRead`, `maxImage`, `maxDiffBytes`,
  `maxUntracked`: `files.go:47,222,300`, `prompt.go:171`, `git.go:64-76`).
- **"ponytail:" comments** mark known shortcuts with their fix
  (`files.go:77-78`, `files.go:226`, `files_ops.go:399-401`, `App.tsx:70-71`,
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
`Projects` (`git_test.go:276-279`), which calls `cli.PortfolioHandler`, which
fails without the embedded dashboard SPA (`internal/cli/portfolio.go:278-281`).

## 7. Docs vs implementation

| Topic | Doc says | Code does |
| --- | --- | --- |
| Services | `desktop/README.md:14` (HEAD): "the app and its services (`ChatService`, `Projects`)" | ten services registered (`desktop/main.go:51-62`) |
| Tests | `desktop/README.md:39-44` (HEAD): `go test` and `pnpm typecheck` | CI also runs `go vet` for darwin and `pnpm test` (Vitest) (`.github/workflows/desktop.yml:41,44`) |
| Toolchain | `CLAUDE.md` *Go toolchain*: "`go.mod`'s directive is the only source" (`go 1.25.0`) | `desktop/go.mod:3` declares `go 1.26.0`, and CI reads it with `go-version-file: desktop/go.mod` (`.github/workflows/desktop.yml:28`) |
| Main entry doc | `desktop/main.go:1-3`: "conversations with ACP agents …, a tray icon, and system notifications" | accurate but now also files/editor, Git, terminals, browser, tunnels, vault, skills (`main.go:51-62`) |
| Find limit | `files.go:224-225` "up to 200" | `maxFind = 200` (`files.go:222`) — agrees |
| Source Control | `desktop/README.md:80` (HEAD) "Only a repository's top folder is read" | agrees (`git.go:516-531`) |

No disagreement found between the binding JSDoc and the Go comments (they are
generated from them).

## 8. Gaps

1. **No tracked secrets** in `desktop/` (`git ls-files desktop` for `.env*`,
   `*.pem`, `*.key`, `*.p12`, `*.p8`, `launch.json`, credentials: only
   `desktop/vault_token.go`, which is code). The vault token is written at
   runtime to a 0600 file beside `desktop.json` (`desktop/README.md:77` at HEAD;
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
5. **Every `Files`/`Git` call re-reads the portfolio** in-process
   (`files.go:502-507`, `files.go:524-548`): cheap per call today, but a
   per-keystroke search multiplies it.
6. **`Find` walks the whole tree per call**, unranked, basename-only, no
   `.gitignore`, no cancellation (`files.go:219-254`; no bound method takes a
   context).
7. **`Files.Write` check-then-rename race** (`files.go:77-78`).
8. **Quitting does not ask about unsaved editor tabs** (`src/App.tsx:69-71`).
9. **Trash is a plain rename**: no "Put Back", refused across volumes
   (`files_ops.go:397-401`, `:456-459`).
10. **Task identity is path-guessed**: no worktree path/branch in the task
    payload (`src/api.ts:20-42`); `inTaskWorktree` matches any `*.worktrees`
    ancestor (`src/editor.ts:41-45`).
11. **Two git runners with different hardening**: the desktop's
    (`git.go:353-383`) and the dashboard's task-diff runner the desktop calls
    through `/p/<id>/api/task/{id}/diff` (`internal/dashboard/reviewroutes.go:104-106`).
12. **Polling, not events**, for the portfolio (`src/api.ts:90`).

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
4. **Creates the tray icon and menu** (`main.go:116-129`).
5. **Starts a 15 s poller** of the portfolio that updates the tray label and,
   on changes, asks for notification permission once and sends system
   notifications (`main.go:131`, `watch.go:94-118`; off with
   `Prefs.NotificationsOff`, `settings.go:24`).
6. **The SPA at load**: reads saved conversations (`App.tsx:151-153` →
   `chat_store.go:130`; no agent is started); polls `/api/portfolio` and each
   `/p/<id>/api/tasks` every 10 s (`api.ts:91-98`); the sidebar's Usage panel
   calls `Projects.CLIUsage` and `Projects.UsageSpend` every 60 s
   (`shell/Usage.tsx:126-143`), which read Codex/Pi logs and OpenCode's SQLite
   read-only (`usage_spend.go:601-602`) and — **only when
   `Prefs.ClaudeLiveUsage` is on** — run `security find-generic-password` and
   call `https://api.anthropic.com/api/oauth/usage` at most once a minute
   (`usage.go:101-105`, `usage_claude.go:46-48`, `usage_claude.go:184-193`).
   `Vault.Status` makes no request (`vault.go:476-492`).
7. **On shutdown**: stops every tunnel (`main.go:73-74`), agent
   (`chat.go:280-282`), shell (`terminal.go:170-171`), and closes the DBs
   (`projects.go:224-233`).

Agents, terminals, `orch init`, tunnels and the vault fetch start only on a
person's action.

## 10. Unknowns for the client

1. **Which roots do search and quick open cover?** `Files.open` refuses any
   folder not matched by the portfolio (`files.go:502-507`), and task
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
4. **May the Git allow-list grow** (`git.go:299-302`) to read-only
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
   `App`'s window listener sees them (`App.tsx:262-289`)? Needs a run to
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
   desktop/main.go` (sections 3.3, 3.4, 3.1: `Files.open` `files.go:499-507`,
   `checkGitArgs` `git.go:319-351`, file route `browser.go:485-536`,
   `RemoteAddr` rewrite `main.go:143-149`).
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
   goes through `Files.open` (an `os.Root` on a folder the person added) and
   never builds an absolute path itself" — `files.go:499-507`, section 3.3.
7. **Rule** (area `desktop/git*.go`): "git runs only through `Git.git` /
   `runGit`; a new subcommand is added to `gitSubcommands` explicitly, as a
   read with the read hardening, never with a denied flag" — `git.go:299-383`,
   section 3.4.
8. **Rule** (area `desktop/*.go`, `desktop/frontend/bindings/**`): "After
   adding or changing a bound method, regenerate with `wails3 generate
   bindings` and commit `frontend/bindings/` in the same change" —
   `desktop/README.md:16` (HEAD), `build/Taskfile.yml:191`, section 8.2.
9. **Rule** (area `desktop/**`): "A message a person sees is a `*Coded` (or a
   value with `Error`+`ErrorCode`) and its text exists in `en`, `es` and `pt`"
   — `coded.go:5-22`, `desktop/README.md:82` (HEAD), section 5.
10. **Rule** (area `desktop/frontend/src/**`): "Logic goes in a pure
    `src/*.ts` with a sibling `*.test.ts`; components stay thin; Monaco is
    imported only through `shell/monacoSetup.ts` inside a lazy chunk" —
    `src/editor.ts:1-4`, `shell/Files.tsx:582-584`, `monacoSetup.ts:6-7`,
    section 5.
11. **Rule** (area `desktop/*.go`): "Every walk, read or git call has a named
    cap and a timeout, skips `.git`/`node_modules`, and reports truncation in
    its result" — `files.go:219-222`, `prompt.go:171`, `git.go:64-76`,
    section 5.

To apply, once confirmed (example for 1, 3, 4):

```bash
orch config set gate.critical_paths "desktop/files.go, desktop/files_ops.go, desktop/git.go, desktop/browser.go, desktop/main.go, desktop/usage_claude.go, desktop/vault.go, desktop/vault_token.go, desktop/tunnels.go"
orch config set guard.protected_paths ".github/workflows/desktop.yml, desktop/scripts/sign-macos.sh"
orch config set verify.commands "make web, cd desktop && CGO_ENABLED=0 go test -tags purego ./..., cd desktop/frontend && pnpm typecheck && pnpm test"
```
