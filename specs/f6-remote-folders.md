---
type: spec
project_id: orch
phase: 6
version: 0.1
depends_on:
  - docs/prd/002-remote-workspace.md
  - docs/arch/002-remote-workspace.md
  - specs/f5-remote-terminal.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-06
title: Remote folders
---

# F6 — Remote folders

Milestone M2 of `docs/prd/002-remote-workspace.md` (FR-22..FR-34, FR-52;
NFR-5, NFR-7, NFR-14, NFR-15), built as the architecture
`docs/arch/002-remote-workspace.md` lays it out (components C1, C2 files,
git and search, C4 folder registry, C6, C9 router and upload, C12; decisions
D2, D3, D13, D18, D20, D23; *Work breakdown* F6). A folder on a connected
server opens in the window beside local ones, labelled by its host, with the
file tree, editing, quick open, search and Source Control served by the
server, confined there, and read-only while the server is offline.

Rules every task here follows (`.orch/knowledge/`, the arch's *Interfaces*):

- **Seam.** Bound methods route by root through `desktop/router.go` and call
  `workspace.Host`; the page passes qualified roots (`remote://<sid>/abs`)
  where it passed paths, and bound signatures do not change outside the
  skeleton (D2).
- **Confinement.** Every entry point — files, git, search, a terminal's
  directory, an upload — goes through `admit(root)`: an `os.Root` on a folder
  the person added (on the server: the daemon's folder registry) or a
  verified task worktree, on the side that serves it. The desktop checks a
  remote root against its own list first; the server checks again (NFR-5).
- **Git.** git runs only through `Git.git` / `runGit` with the
  `gitSubcommands` allow-list and the read hardening; moving the code does
  not change the list.
- **Moves.** Code moves from `desktop/` to `internal/workspace/local/` with
  its tests and behaviour unchanged (NFR-15): unit tests of the moved
  internals move with them; the desktop's tests of its bound methods stay
  and pass unchanged. One service per task, so a regression bisects to it.
- **Caps and timeouts.** Every walk, read, git call and stream has a named
  cap and a timeout and reports truncation; the remote client adds per-call
  deadlines (git 10 s read / 30 s write / 2 min commit, files 10 s) that
  send `$/cancel`.
- **Coded messages** in en, es and pt (`parts/remote.ts`); existing `files.*`
  and `git.*` codes travel unchanged.
- **Tests.** Test-first (review checklist rule 24): write the *Done when*
  tests and see them fail before implementing. No `time.Sleep`, no
  `setTimeout` waits, no wall-clock asserts. Server-side tests use a
  loopback daemon on a `t.TempDir()` `HOME` (pipe dialer); git tests use the
  isolated `HOME` pattern of `desktop/git_test.go:259-270`.
- **Frontend.** Logic in pure `src/*.ts` with sibling tests; components thin;
  jsdom per file (`// @vitest-environment jsdom`); Monaco only through
  `shell/monacoSetup.ts` in its lazy chunk.
- **Bindings.** Regenerate with `wails3 generate bindings -clean=true -ts -i`
  from `desktop/` and commit `desktop/frontend/bindings/` with any bound
  change; never by hand.

Checks. Root module: `go test -race ./internal/workspace/...` and `make lint`
(the project's local verify runs only the desktop commands, so a task
touching the root module runs these itself). Desktop: `cd desktop &&
CGO_ENABLED=0 go test -tags purego ./...`, `go vet` for darwin and linux.
Frontend: `cd desktop/frontend && pnpm typecheck && pnpm test`.

No browser E2E package (a Wails window, as in F1–F5): the loopback daemon
tests and F6.6's raw-RPC suite are the integration tests.

Order: F6.1 is a chain; then F6.2, F6.4 and F6.7 run in parallel; F6.3 after
F6.2; F6.5 after F6.4; F6.6 after F6.2, F6.3.T1, F6.4 and F6.5; F6.8 after
F6.7 (its Go isolation test after the services).

## F6.1 — Package: skeleton

### F6.1.T1 — Files, Git and Search types move to the seam; models re-exported

Implements C1's `types_*.go` and decision D3 of
docs/arch/002-remote-workspace.md: move the result types of the desktop's
`Files`, `Git` and `Search` (`Entry`, `FileContent`, `WriteResult`,
`ImportResult`, `CopyResult`, `Caps`, `Checkout`, `GitStatus`, `GitDiff`,
`DiscardFacts`, `GitCommitResult`, `TaskSource`, `TaskDiffList`,
`TaskDiffEntry`, `TaskDiffSides`, `WorktreeList`, `PathList`, `SearchEvent`,
`DirList` and what they nest) into `internal/workspace/types_files.go`,
`types_git.go`, `types_search.go` with JSON tags unchanged; `package main`
keeps `type X = workspace.X` aliases. Declare the `Files`, `Git` and
`Search` parts of `Host` in `workspace.go` as *Interfaces* describes (the
bound methods with `ctx` first and a host path; plus `Trashed`, `Upload`,
`Browse`). Regenerate the bindings: the models move to
`bindings/github.com/Guria-Studio/orch/internal/workspace/models.ts`. Add
`desktop/frontend/src/models.ts` re-exporting the desktop's and the
workspace's models, and rewrite the import line of the 37 files that import
`…/desktop/models` to `src/models` (the import line only).

Rules: no bound signature changes; a mechanical move — no behaviour change
(NFR-15); bindings regenerated, never edited.

Done when: the desktop's Go tests pass unchanged; `pnpm typecheck` and `pnpm
test` pass; `rg "desktop/models" desktop/frontend/src` finds only
`src/models.ts`. Add `desktop/frontend/src/models.test.ts` asserting that a
moved type (`Entry`) and a desktop-only one (`Prefs`) are both exported
from `src/models.ts` (a compile-time check with a runtime no-op).

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Mechanical type move and import rewrite; standard tier.
- **Dependencies**: F5.7.T4, F5.7.T5, F5.8.T4, F5.8.T5
- **Files**:
  - `internal/workspace/workspace.go`
  - `internal/workspace/types_files.go`
  - `internal/workspace/types_git.go`
  - `internal/workspace/types_search.go`
  - `desktop/files.go`
  - `desktop/files_ops.go`
  - `desktop/gitinfo.go`
  - `desktop/git.go`
  - `desktop/taskdiff.go`
  - `desktop/worktrees.go`
  - `desktop/search.go`
  - `desktop/paths.go`
  - `desktop/frontend/bindings/`
  - `desktop/frontend/src/models.ts`
  - `desktop/frontend/src/models.test.ts`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/chat.ts`
  - `desktop/frontend/src/chatStore.ts`
  - `desktop/frontend/src/composer.ts`
  - `desktop/frontend/src/quickOpen.ts`
  - `desktop/frontend/src/scm.ts`
  - `desktop/frontend/src/scm.test.ts`
  - `desktop/frontend/src/shares.ts`
  - `desktop/frontend/src/shares.test.ts`
  - `desktop/frontend/src/taskDiff.ts`
  - `desktop/frontend/src/taskDiffView.ts`
  - `desktop/frontend/src/worktrees.ts`
  - `desktop/frontend/src/shell/FileEditor.tsx`
  - `desktop/frontend/src/shell/Files.tsx`
  - `desktop/frontend/src/shell/GitDiff.tsx`
  - `desktop/frontend/src/shell/Settings.tsx`
  - `desktop/frontend/src/shell/Shares.tsx`
  - `desktop/frontend/src/shell/Sidebar.tsx`
  - `desktop/frontend/src/shell/Skills.tsx`
  - `desktop/frontend/src/shell/SourceControl.tsx`
  - `desktop/frontend/src/shell/TaskChanges.tsx`
  - `desktop/frontend/src/shell/TaskDiffEditor.tsx`
  - `desktop/frontend/src/shell/TaskDiffTab.tsx`
  - `desktop/frontend/src/shell/TaskPage.tsx`
  - `desktop/frontend/src/shell/Usage.tsx`
  - `desktop/frontend/src/shell/Usage.test.ts`
  - `desktop/frontend/src/shell/Worktrees.tsx`
  - `desktop/frontend/src/shell/fileMenu.ts`
  - `desktop/frontend/src/shell/usageSpend.ts`
  - `desktop/frontend/src/shell/usageSpend.test.ts`

### F6.1.T2 — Admission moves to the local side, terminals included

Implements C2's *Admission is injected* of docs/arch/002-remote-workspace.md
and decision D20's groundwork: move `Files.open`'s admission
(`desktop/files.go:499-558`) and the task-worktree resolver
(`desktop/worktrees.go:114-204`) into `internal/workspace/local/admit.go`
and `local/worktrees.go` with their tests; `admit(ctx, root)` asks
`Options.Roots` (on the Mac `Projects.portfolioRoots`, unchanged) and
returns an `os.Root` on an admitted folder or a verified task worktree, with
today's coded refusals (`files.not_added`, `files.not_a_worktree`,
`files.worktree_gone`). `local.Terminals.Open` now admits a non-empty `dir`
through `admit` itself; the desktop's `Files.open` and the terminals'
`allowedDir` call the local host instead of their own copy. FR-29, NFR-5,
NFR-15.

Rules: confinement via `Files.open` semantics on the serving side; no
behaviour change for local folders (the desktop's files and worktree tests
pass unchanged); no path built outside `os.Root`.

Done when: these tests pass — in `internal/workspace/local/admit_test.go`:
an added folder is admitted; a path outside every root, a symlink pointing
out of a root, and a `..` escape are refused with `files.not_added`; in
`internal/workspace/local/worktrees_test.go` (moved): both worktree layouts
resolve and every C1 refusal of arch 001 holds; in
`internal/workspace/local/terminals_test.go`: `Open` in a folder not in
`Roots` is refused with `files.not_added`; `desktop/files_test.go`,
`desktop/worktrees_test.go` and `desktop/terminal_test.go` pass unchanged.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: Moving the confinement core; premium tier.
- **Dependencies**: F6.1.T1
- **Files**:
  - `internal/workspace/local/admit.go`
  - `internal/workspace/local/admit_test.go`
  - `internal/workspace/local/worktrees.go`
  - `internal/workspace/local/worktrees_test.go`
  - `internal/workspace/local/host.go`
  - `internal/workspace/local/terminals.go`
  - `internal/workspace/local/terminals_test.go`
  - `desktop/files.go`
  - `desktop/worktrees.go`
  - `desktop/worktrees_test.go`
  - `desktop/terminal.go`

### F6.1.T3 — Folder registry, folders.sync and fs.browse in the daemon

Implements C4's *Folder registry* of docs/arch/002-remote-workspace.md and
decision D13: `~/.orch/workspace/folders.json` holds `{clients: {<client
id>: [<abs path>…]}}`; `folders.sync {client, folders[]}` replaces the
calling Mac's list after validating each path (absolute, clean, an existing
directory; else refused with its code) and answers `{admitted[],
refused[{path, code}]}`; the admitted set is the union and becomes the
daemon's `local.Options.Roots` (`daemon/hostopts.go`); `term.open` now
accepts a registered folder or one of its task worktrees through `admit`.
`fs.browse {path}` lists directories only (no files), from the SSH user's
home or a typed path, outside the confinement, for the folder picker. FR-22,
FR-29, NFR-5.

Rules: confinement on the server — the registry is the only source of what
the daemon admits; the file is written atomically (temp + rename, 0600 in a
0700 dir); `fs.browse` never returns a file name or content.

Done when: these tests pass in `internal/workspace/daemon/folders_test.go` —
`folders.sync` with a temp dir admits it and a relative path, a file and a
missing path are refused with their codes; two clients' lists are unioned
and one client's sync does not drop the other's; the registry survives a
daemon restart; `fs.browse` of a dir with files and subdirs returns only the
subdirs; `term.open` in a synced folder starts there and in an unsynced one
is refused with `files.not_added`.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: The server's source of admission; premium tier.
- **Dependencies**: F6.1.T2
- **Files**:
  - `internal/workspace/daemon/folders.go`
  - `internal/workspace/daemon/folders_test.go`
  - `internal/workspace/daemon/handlers.go`
  - `internal/workspace/daemon/hostopts.go`
  - `internal/workspace/daemon/handlers_term.go`
  - `internal/workspace/wire/methods.go`

### F6.1.T4 — Files, git, search and upload stubs; List and Read end to end

Implements the per-service stubs of the F6 skeleton of
docs/arch/002-remote-workspace.md (*Work breakdown* F6.1) and C6's remote
parts: `daemon/handlers_files.go`, `handlers_git.go`, `handlers_search.go`,
`handlers_upload.go` registered in `handlers.go`, and `remote/files.go`,
`remote/git.go`, `remote/search.go`, `remote/upload.go` wired in
`remote/client.go` and `local/host.go`. Real now: `files.List` and
`files.Read` (the local host's current `List`/`Read` behind `admit`); every
other method answers `remote.protocol {detail: "not implemented"}` until
F6.2–F6.5 fill it. These file names are the contract the later packages
fill; keep them. FR-23 (first path), NFR-5.

Rules: confinement on the server through `admit`; the remote client's
10 s file deadline sends `$/cancel`; no sleeps.

Done when: these tests pass in `internal/workspace/remote/files_test.go`
(pipe dialer, synced temp folder) — `Files().List` and `Files().Read` return
the server's entries and text; a path outside the folder is refused with
`files.not_added`; a `Write` answers `remote.protocol`; a read whose handler
blocks past the injected deadline returns `remote.timeout` and the handler
sees its context cancelled.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Stubs and one real path over fixed contracts; standard tier.
- **Dependencies**: F6.1.T3
- **Files**:
  - `internal/workspace/daemon/handlers.go`
  - `internal/workspace/daemon/handlers_files.go`
  - `internal/workspace/daemon/handlers_git.go`
  - `internal/workspace/daemon/handlers_search.go`
  - `internal/workspace/daemon/handlers_upload.go`
  - `internal/workspace/remote/client.go`
  - `internal/workspace/remote/files.go`
  - `internal/workspace/remote/files_test.go`
  - `internal/workspace/remote/git.go`
  - `internal/workspace/remote/search.go`
  - `internal/workspace/remote/upload.go`
  - `internal/workspace/local/host.go`

### F6.1.T5 — The desktop routes folders by root; Browse, AddFolder, RemoveFolder

Implements C9's *Router* for folders and the folder methods of `Servers` of
docs/arch/002-remote-workspace.md, plus the `Files.CancelImport`
declaration of *Bound methods*: every bound method of `Files`, `Git` and
`Search` starts with `parseRoot` and calls the local host or the server's
client (a remote root must be a folder of that server in the Mac's
`remoteFolders`, or a task worktree under one, before anything is sent);
`Servers.Browse`, `AddFolder` (validates through `folders.sync`, returns the
qualified root), `RemoveFolder` real; `remoteFolders` saved per Mac; after
every connect the client calls `folders.sync` with this Mac's
`clientId`; `Files.CancelImport(root)` declared (a stub until F6.3.T2).
Regenerate and commit the bindings. FR-22, FR-29, FR-31.

Rules: bound signatures unchanged except the new `CancelImport`; the server
checks again; coded refusals; local roots behave as today (NFR-15).

Done when: these tests pass in `desktop/remote_folders_test.go` (pipe
dialer) — `AddFolder` of a temp dir on the in-process daemon returns
`remote://<sid>/<dir>`, and `Files.List`/`Files.Read` with that root return
the server's files; `AddFolder` of a missing path is refused and adds
nothing; a qualified root not in `remoteFolders` is refused before any call
is sent; after `RemoveFolder` the root is refused; `Browse` lists only
directories; local `Files.List` is unchanged (the existing tests pass).

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Routing every bound method over a fixed seam; standard tier.
- **Dependencies**: F6.1.T4
- **Files**:
  - `desktop/router.go`
  - `desktop/router_test.go`
  - `desktop/servers.go`
  - `desktop/servers_test.go`
  - `desktop/settings.go`
  - `desktop/files.go`
  - `desktop/git.go`
  - `desktop/search.go`
  - `desktop/taskdiff.go`
  - `desktop/remote_folders_test.go`
  - `desktop/frontend/bindings/`

### F6.1.T6 — Coded messages of remote folders in en, es and pt

Implements the copy of the codes F6 introduces (docs/arch/002-remote-workspace.md
*Coded messages*; NFR-16): `remote.not_a_folder {path}` (the folder no
longer exists or cannot be read on the server), `remote.too_large {cap}`
(a drop over the cap, naming it), `trash.volume_not_writable {volume}`
(nothing moved; delete it from a terminal on the server),
`trash.volume_other_owner {volume}` (nothing moved; an admin gives the trash
of that volume to root), and the upload
progress and cancel labels, in `desktop/frontend/src/i18n/parts/remote.ts`.

Rules: en, es and pt with the same placeholders.

Done when: `pnpm typecheck` and `desktop/frontend/src/i18n/i18n.test.ts`
pass. Copy only: no other test.

- **Model**: claude/sonnet
- **Estimate**: 1h
- **Reason**: Translation copy; standard tier.
- **Dependencies**: F6.1.T1
- **Files**:
  - `desktop/frontend/src/i18n/parts/remote.ts`

### F6.1.T7 — Remote folders listed in the window

Implements the F6.1 frontend skeleton of docs/arch/002-remote-workspace.md
(C12): the window lists the Mac's `remoteFolders` (from settings) beside
local folders, each under a label naming its host (`hostLabel`), opening the
Files panel on its qualified root; a server's folders stay listed while it
is offline (the offline behaviour is F6.8's). FR-22, FR-31.

Rules: thin components over `hosts.ts`; coded errors through `src/coded.ts`;
jsdom per file, no setTimeout waits.

Done when: these tests pass — in `desktop/frontend/src/hosts.test.ts`: a
folder list mixing `/Users/me/app` and `remote://ab12cd34/srv/app` groups
them under "This Mac" and the server's name, and the same path on two
servers is two entries; in `desktop/frontend/src/shell/Sidebar.test.tsx`
(jsdom): a remote folder shows under its server's name and opening it passes
the qualified root.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: UI listing over fixed contracts; standard tier.
- **Dependencies**: F6.1.T5, F6.1.T6
- **Files**:
  - `desktop/frontend/src/hosts.ts`
  - `desktop/frontend/src/hosts.test.ts`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/shell/Sidebar.tsx`
  - `desktop/frontend/src/shell/Sidebar.test.tsx`

## F6.2 — Package: files on the server

### F6.2.T1 — Files and file operations move to the local side

Implements the `files.go`, `files_ops.go` row of C2's move table of
docs/arch/002-remote-workspace.md: the bodies of `Files.List`, `Find`,
`Read`, `Write` (with its conflict check), `Image`, `Import`, `Create`,
`Rename`, `Duplicate`, `Paste` and `Trash` move to
`internal/workspace/local/files.go`, `files_ops.go` and `trash.go` (the
trash with `Options.TrashDir`, the Mac passing `~/.Trash`, behaviour
unchanged), with their unit tests; the desktop's bound methods delegate
through the router. `Reveal`, `OpenWith`, `Capabilities` and `Machine` stay
desktop-only. FR-23, NFR-15.

Rules: confinement through `admit`; caps unchanged (`files.go:219-222`);
moved tests verbatim; the desktop's bound-method tests pass unchanged.

Done when: these tests pass — `internal/workspace/local/files_test.go` (the
moved cases: list, read, write conflict, create, rename, duplicate, paste,
trash to a temp `TrashDir`, every refusal); `desktop/files_test.go` passes
unchanged.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Behaviour-preserving move; standard tier.
- **Dependencies**: F6.1.T5
- **Files**:
  - `internal/workspace/local/files.go`
  - `internal/workspace/local/files_ops.go`
  - `internal/workspace/local/trash.go`
  - `internal/workspace/local/files_test.go`
  - `desktop/files.go`
  - `desktop/files_ops.go`
  - `desktop/files_test.go`

### F6.2.T2 — Branch, checkout and mentions move to the local side

Implements the `gitinfo.go` and `prompt.go:171-209` (`FindMentions`) rows of
C2's move table of docs/arch/002-remote-workspace.md: `Files.Branch`,
`Files.Checkout` and `Files.FindMentions` move to
`internal/workspace/local/gitinfo.go` and `local/mentions.go` with their
tests; the desktop delegates. FR-23, FR-48 groundwork, NFR-15.

Rules: git only through `runGit` and the allow-list; confinement through
`admit`; mention walks capped as today; moved tests verbatim.

Done when: these tests pass — `internal/workspace/local/gitinfo_test.go`
(moved), `internal/workspace/local/mentions_test.go` (a mention inside the
folder is found, one resolving outside is not); `desktop/gitinfo_test.go`
and `desktop/prompt_test.go` pass unchanged.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Small behaviour-preserving move; standard tier.
- **Dependencies**: F6.2.T1
- **Files**:
  - `internal/workspace/local/gitinfo.go`
  - `internal/workspace/local/gitinfo_test.go`
  - `internal/workspace/local/mentions.go`
  - `internal/workspace/local/mentions_test.go`
  - `desktop/gitinfo.go`
  - `desktop/gitinfo_test.go`
  - `desktop/prompt.go`

### F6.2.T3 — Every Files method through the daemon; a vanished folder says so

Implements C2/C6 for files of docs/arch/002-remote-workspace.md: fill
`daemon/handlers_files.go` and `remote/files.go` for every `Files` method of
the seam; a registered folder that no longer exists or cannot be read
answers `remote.not_a_folder {path}` (FR-30) instead of a generic error.
FR-23, FR-24, FR-29, FR-30.

Rules: confinement on the server through `admit`; the 10 s file deadline;
same size limits as local; no sleeps.

Done when: these tests pass in `internal/workspace/daemon/files_remote_test.go`
(loopback daemon, synced temp folder) — a write then a read round-trips; a
write with a stale `expected` gives the conflict result and leaves the
server file unchanged; create, rename and duplicate act on the server; after
`mv` of the folder, a read answers `remote.not_a_folder`; a symlink out of
the folder is refused.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Handler plumbing over a tested core; standard tier.
- **Dependencies**: F6.2.T2
- **Files**:
  - `internal/workspace/daemon/handlers_files.go`
  - `internal/workspace/daemon/files_remote_test.go`
  - `internal/workspace/remote/files.go`

## F6.3 — Package: upload and the server trash

### F6.3.T1 — Uploads on the server side

Implements C9's *Upload* server half and the `upload.*` wire methods of
docs/arch/002-remote-workspace.md: `upload.begin {root, rel, size}` admits
the target folder and opens a hidden temporary name in it; bytes arrive as
upstream `DATA` under credit; `upload.commit {upload, sha256}` checks the
digest and renames to the final name with the never-overwrite naming of
`desktop/files.go:344-351`; `upload.cancel` and a dropped connection remove
the temporary. FR-28.

Rules: confinement through `admit`; nothing partial ever under the final
name; caps named (100 MiB per drop); no sleeps.

Done when: these tests pass — in `internal/workspace/local/upload_test.go`:
a 30 MiB upload commits with the same sha256; a wrong digest leaves no
file; cancel leaves no temporary; an existing name gets the " (1)" form; in
`internal/workspace/remote/upload_test.go` (pipe dialer): an upload whose
link is cut midway leaves no temporary on the daemon side.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Streaming write with cleanup; standard tier.
- **Dependencies**: F6.2.T3
- **Files**:
  - `internal/workspace/local/upload.go`
  - `internal/workspace/local/upload_test.go`
  - `internal/workspace/daemon/handlers_upload.go`
  - `internal/workspace/remote/upload.go`
  - `internal/workspace/remote/upload_test.go`

### F6.3.T2 — Files.Import uploads to a remote root, with progress and cancel

Implements C9's *Upload* desktop half of docs/arch/002-remote-workspace.md:
`Files.Import` on a remote root reads the dropped Mac files itself, refuses
a drop over 100 MiB with `remote.too_large {cap}` before sending anything,
streams each file (`upload.begin` → `DATA` → `upload.commit`), emits
`upload` events `{root, rel, done, total}`, and `Files.CancelImport(root)`
cancels it (the server removes the temporary). Local roots keep today's
`Import`. FR-28, NFR-15.

Rules: the Mac files are read only from the dropped paths; coded refusals;
no sleeps — wait on events.

Done when: these tests pass in `desktop/upload_test.go` (pipe dialer) — a
drop of two files arrives on the server with the same checksums and
progress events end at total; a 101 MiB drop is refused with
`remote.too_large` and no `upload.begin` is sent; `CancelImport` midway
leaves no file on the server; a local `Import` behaves as before.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Desktop wiring over a tested server half; standard tier.
- **Dependencies**: F6.3.T1
- **Files**:
  - `desktop/upload.go`
  - `desktop/upload_test.go`
  - `desktop/files.go`

### F6.3.T3 — Trash volume resolution and safe trash directories

Implements decision D18's *Which trash*, *Finding the volume root* and
*Creating it safely* of docs/arch/002-remote-workspace.md in
`internal/workspace/local/trashvol.go`: compare `st_dev` of the item and of
`~/.orch/trash` (created 0700); else walk up from the item's parent while
`st_dev` matches to find the mount point (`/` ends the walk); create
`<root>/.orch-trash` `01777` when missing and `<uid>/` inside it `0700`;
before use, `Lstat` checks `.orch-trash` is a real directory owned by root or
the uid, sticky when its group or others may write to it, and `<uid>/` a real
directory owned by the uid with mode 0700; anything else is refused with
`trash.volume_not_writable {volume}`, or `trash.volume_other_owner {volume}`
when `.orch-trash` belongs to another ordinary user. `<uid>/` gets a
`.gitignore` with `*` when it has none. The device lookup is a seam
(`statDev func(path string) (uint64, error)`) so tests build a second
"volume" inside a temp dir. FR-52, NFR-12.

Rules: never follow a symlink; never create anything but those two
directories and that `.gitignore`; the Mac's trash is untouched (this runs only with
`PerVolumeTrash`).

Done when: these tests pass in `internal/workspace/local/trashvol_test.go` —
same device → `~/.orch/trash`; another device → `<root>/.orch-trash/<uid>/`
created with modes 01777 and 0700; the walk-up stops at the device boundary
and at `/`; an existing `.orch-trash` that is a symlink, or owned by another
uid, is refused; a `<uid>` dir with mode 0755 is refused; a
read-only volume root is refused with `trash.volume_not_writable`.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Shared-directory creation with ownership checks; premium tier.
- **Dependencies**: F6.2.T3
- **Files**:
  - `internal/workspace/local/trashvol.go`
  - `internal/workspace/local/trashvol_test.go`

### F6.3.T4 — The server trash: rename only, an index, a clear refusal

Implements decision D18's *Always a rename*, *Refusal* and *Index* of
docs/arch/002-remote-workspace.md: with `PerVolumeTrash` (set only by the
daemon in `daemon/hostopts.go`, with `TrashDir = ~/.orch/trash`),
`Files.Trash` keeps its signature, confirmation and refusals (the folder
itself, `cleanRel`), appends `{from, to, volume, dev, at}` to
`~/.orch/trash/index.jsonl` before the `rename(2)` and marks it done after;
names taken in the destination get " (1)", " (2)"…, and the rename never
replaces one taken meanwhile; `EXDEV` or a failed
volume check refuses with `trash.volume_not_writable` and moves nothing;
`Trashed(ctx)` lists the index, skipping lines whose `to` is gone. FR-52.

Rules: never a copy; never an erase; the Mac's `~/.Trash` path unchanged
(the moved local tests pass as they were).

Done when: these tests pass in `internal/workspace/local/trash_test.go` —
an item on the home device lands in `~/.orch/trash` with its inode
unchanged and an index line; an item on the second fake volume lands in its
`.orch-trash/<uid>/`; `EXDEV` from rename (injected) refuses and leaves the
item in place; two items with one name get " (1)"; `Trashed` lists items on
both volumes with their original paths and a rename back restores one; the
project folder itself is refused.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: Data-safety of deletes on servers; premium tier.
- **Dependencies**: F6.3.T3
- **Files**:
  - `internal/workspace/local/trash.go`
  - `internal/workspace/local/trash_test.go`
  - `internal/workspace/daemon/hostopts.go`

## F6.4 — Package: git on the server

### F6.4.T1 — git.go moves to the local side

Implements the `git.go` row of C2's move table of
docs/arch/002-remote-workspace.md: `Git.Status`, `Diff`, `Stage`,
`Unstage`, `StageAll`, `UnstageAll`, `StageHunk`, `UnstageHunk`,
`PrepareDiscard`, `Discard`, `Commit`, `runGit`, `gitSubcommands` and the
hardening move to `internal/workspace/local/git.go` with `git_test.go`
(its isolated `HOME` pattern, `desktop/git_test.go:259-270`, reused); the
desktop delegates. FR-26, NFR-15.

Rules: git only through `runGit` with the allow-list, unchanged; the
timeouts of `desktop/git.go:64-76`; confinement through `admit`; moved
tests verbatim.

Done when: `internal/workspace/local/git_test.go` (the moved cases) passes;
`desktop/git_test.go` passes unchanged; a new case proves a subcommand
outside `gitSubcommands` is still refused through the local host.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Large behaviour-preserving move; standard tier.
- **Dependencies**: F6.1.T5
- **Files**:
  - `internal/workspace/local/git.go`
  - `internal/workspace/local/git_test.go`
  - `desktop/git.go`
  - `desktop/git_test.go`

### F6.4.T2 — The task diff moves to the local side

Implements the `taskdiff*.go` row of C2's move table of
docs/arch/002-remote-workspace.md: `TaskSource`, `TaskDiff`, `TaskDiffFile`
and their helpers move to `internal/workspace/local/taskdiff.go`,
`taskdiff_list.go`, `taskdiff_file.go` with their tests; the desktop
delegates. FR-40 groundwork, NFR-15.

Rules: git only through `runGit`; caps (`maxTaskDiffFiles`, `maxRead`)
unchanged; moved tests verbatim.

Done when: the moved `internal/workspace/local/taskdiff_test.go`,
`taskdiff_list_test.go` and `taskdiff_file_test.go` pass; the desktop's
taskdiff tests pass unchanged.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Behaviour-preserving move; standard tier.
- **Dependencies**: F6.4.T1
- **Files**:
  - `internal/workspace/local/taskdiff.go`
  - `internal/workspace/local/taskdiff_list.go`
  - `internal/workspace/local/taskdiff_file.go`
  - `internal/workspace/local/taskdiff_test.go`
  - `internal/workspace/local/taskdiff_list_test.go`
  - `internal/workspace/local/taskdiff_file_test.go`
  - `desktop/taskdiff.go`
  - `desktop/taskdiff_list.go`
  - `desktop/taskdiff_file.go`
  - `desktop/taskdiff_test.go`
  - `desktop/taskdiff_list_test.go`
  - `desktop/taskdiff_file_test.go`

### F6.4.T3 — Git through the daemon, with per-call deadlines

Implements C2/C6 for git of docs/arch/002-remote-workspace.md: fill
`daemon/handlers_git.go` and `remote/git.go` for every `Git` method of the
seam, with the client deadlines (10 s reads, 30 s writes, 2 min commit) that
send `$/cancel`. Git runs with the server's git and identity. FR-26, FR-40,
NFR-7.

Rules: git only through `runGit` and the allow-list on the server;
confinement through `admit`; no sleeps (injected deadlines).

Done when: these tests pass in `internal/workspace/daemon/git_remote_test.go`
(loopback daemon, a real repo in a synced temp folder, isolated `HOME` with
`user.name` set) — status shows a modified file; staging one hunk and
committing produces a commit whose author is the server's `user.name`; the
server's `git status` matches after each action; a commit whose handler is
held past the injected deadline returns `remote.timeout` and its context is
cancelled; a path outside the folder is refused.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Handler plumbing over a tested core; standard tier.
- **Dependencies**: F6.4.T2
- **Files**:
  - `internal/workspace/daemon/handlers_git.go`
  - `internal/workspace/daemon/git_remote_test.go`
  - `internal/workspace/remote/git.go`

## F6.5 — Package: search on the server

### F6.5.T1 — Search, paths, grep and snippet move to the local side

Implements the `search.go`, `paths.go`, `grep.go`, `grepwalk.go`,
`snippet.go` row of C2's move table of docs/arch/002-remote-workspace.md:
`Search.Paths`, `Search.Start` / `Cancel` and their engines move to
`internal/workspace/local/` with their tests; `Start` takes an `emit
func(SearchEvent)`; the desktop delegates and keeps emitting `search`
events. FR-25 groundwork, NFR-15.

Rules: caps and timeouts unchanged (the 16 MiB path list, the batch caps);
git only through `runGit`; walks skip `.git` and `node_modules`; moved tests
verbatim.

Done when: the moved `internal/workspace/local/search_test.go`,
`paths_test.go`, `grep_test.go`, `grepwalk_test.go`, `snippet_test.go`
pass; the desktop's search tests pass unchanged.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Behaviour-preserving move of several files; standard tier.
- **Dependencies**: F6.4.T1
- **Files**:
  - `internal/workspace/local/search.go`
  - `internal/workspace/local/paths.go`
  - `internal/workspace/local/grep.go`
  - `internal/workspace/local/grepwalk.go`
  - `internal/workspace/local/snippet.go`
  - `internal/workspace/local/search_test.go`
  - `internal/workspace/local/paths_test.go`
  - `internal/workspace/local/grep_test.go`
  - `internal/workspace/local/grepwalk_test.go`
  - `internal/workspace/local/snippet_test.go`
  - `desktop/search.go`
  - `desktop/paths.go`
  - `desktop/grep.go`
  - `desktop/grepwalk.go`
  - `desktop/snippet.go`
  - `desktop/search_test.go`
  - `desktop/paths_test.go`
  - `desktop/grep_test.go`
  - `desktop/grepwalk_test.go`
  - `desktop/snippet_test.go`

### F6.5.T2 — Search through the daemon: bulk paths, streamed batches

Implements C2/C6 for search of docs/arch/002-remote-workspace.md:
`search.paths {root}` returns the `PathList` as one bulk, deflated message;
`search.start` streams `search.batch` notifications that the desktop
re-emits as `search` events; `search.cancel` stops it; the desktop keeps
single-flight across hosts (a new search on any host cancels the running
one). FR-25, NFR-7, NFR-10.

Rules: batches with named size and time caps; bulk queue for large
messages; confinement through `admit`; no sleeps.

Done when: these tests pass in `desktop/search_remote_test.go` (pipe dialer,
synced temp folder) — `Search.Paths` on a remote root returns the server's
files; a search streams its matches as `search` events with the same ids as
locally and ends with a done event; starting a second search on another
host cancels the first; `Search.Cancel` stops a remote search.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Streaming over a tested wire; standard tier.
- **Dependencies**: F6.5.T1
- **Files**:
  - `internal/workspace/daemon/handlers_search.go`
  - `internal/workspace/remote/search.go`
  - `desktop/search.go`
  - `desktop/search_remote_test.go`

## F6.6 — Package: confinement on the server

### F6.6.T1 — Raw-RPC confinement suite against the daemon

Implements NFR-5's acceptance and the *Risks / Confinement gaps* mitigation
of docs/arch/002-remote-workspace.md: a suite that talks to a loopback
daemon with raw `wire` calls, bypassing the desktop and the remote client,
and replays every PRD 001 FR-4 case (absolute paths, `..`, symlinks out, a
sibling folder, a worktree of a project not in the registry, a forged
worktree), plus `fs.browse` returning no files, a terminal opened outside
the folders, and an upload targeting outside them. Every case is refused and
nothing is read or written. Fix any gap it finds in `local/admit.go`.
FR-29, NFR-5.

Rules: confinement via `Files.open` semantics on the serving side; the
suite runs on Linux (root CI) and macOS (desktop job); no sleeps.

Done when: `internal/workspace/daemon/confine_test.go` passes with one
subtest per case, each asserting the coded refusal and that a canary file
outside the folder was not read (its atime-independent content check:
the response carries none of it) and not changed.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: Security suite for server-side confinement; premium tier.
- **Dependencies**: F6.2.T3, F6.3.T1, F6.4.T3, F6.5.T2
- **Files**:
  - `internal/workspace/daemon/confine_test.go`
  - `internal/workspace/local/admit.go`

## F6.7 — Package: remote folders in the shell

### F6.7.T1 — Copy for remote folders in the shell

Implements the copy of C12's remote-folder UI of
docs/arch/002-remote-workspace.md (NFR-16): the folder picker (browse, type
a path, add, a missing path), the scope label form `{server}: {path}`, the
file menu's "local-only" reason for Reveal and Open With, the server-trash
confirmation, and host labels, in en, es and pt in
`desktop/frontend/src/i18n/parts/remote.ts`.

Rules: en, es and pt with the same placeholders; the only F6.7 task that
edits `parts/remote.ts`.

Done when: `pnpm typecheck` and `desktop/frontend/src/i18n/i18n.test.ts`
pass. Copy only: no other test.

- **Model**: claude/sonnet
- **Estimate**: 1h
- **Reason**: Translation copy; standard tier.
- **Dependencies**: F6.1.T7
- **Files**:
  - `desktop/frontend/src/i18n/parts/remote.ts`

### F6.7.T2 — Remote folder picker

Implements C12's remote folder picker of docs/arch/002-remote-workspace.md:
from a connected server's entry, browse its directories from the SSH user's
home with `Servers.Browse` or type a path, and add it with
`Servers.AddFolder`; a missing path shows the coded message and adds
nothing. Pure logic (path joining, breadcrumbs, typed-path validation) in
`src/remoteFolderPicker.ts`. FR-22.

Rules: thin component; coded errors; jsdom per file, `findBy*`, no
setTimeout waits.

Done when: these tests pass — in
`desktop/frontend/src/remoteFolderPicker.test.ts`: breadcrumbs of
`/home/me/src` are three steps; a relative typed path is refused before any
call; in `desktop/frontend/src/shell/RemoteFolderPicker.test.tsx` (jsdom,
bound calls mocked): browsing lists directories; choosing `/srv/app` calls
`AddFolder` and closes; an `AddFolder` refusal shows its coded text.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A dialog over fixed bound methods; standard tier.
- **Dependencies**: F6.7.T1
- **Files**:
  - `desktop/frontend/src/remoteFolderPicker.ts`
  - `desktop/frontend/src/remoteFolderPicker.test.ts`
  - `desktop/frontend/src/shell/RemoteFolderPicker.tsx`
  - `desktop/frontend/src/shell/RemoteFolderPicker.test.tsx`
  - `desktop/frontend/src/shell/Servers.tsx`

### F6.7.T3 — Host labels on folders and file tabs; one Monaco model per host

Implements C12's host labels and `modelUri` use of
docs/arch/002-remote-workspace.md and the tradeoff of D2: the Files panel
header names the folder's host; a remote file tab's label carries the
server's name; `shell/FileEditor.tsx` builds its model URI with
`modelUri(root, path)` instead of `Uri.file` (`FileEditor.tsx:103`), so the
same path on two hosts is two models and its disposal rule keeps working.
FR-31.

Rules: Monaco only through `shell/monacoSetup.ts` in its lazy chunk
(`src/bundle.test.ts` keeps passing); jsdom per file.

Done when: these tests pass in `desktop/frontend/src/shell/TabBar.test.tsx`
(jsdom) — tabs of `/srv/app/a.go` on two servers render two tabs labelled
with each server; a local tab has no server label; `src/bundle.test.ts`
passes; `pnpm typecheck` passes.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Labelling and a URI switch; standard tier.
- **Dependencies**: F6.7.T1
- **Files**:
  - `desktop/frontend/src/shell/FileEditor.tsx`
  - `desktop/frontend/src/shell/TabBar.tsx`
  - `desktop/frontend/src/shell/TabBar.test.tsx`
  - `desktop/frontend/src/shell/Files.tsx`

### F6.7.T4 — The file menu on remote roots

Implements FR-27 and the FR-52 gesture in C12 of
docs/arch/002-remote-workspace.md: on a remote file or folder the menu does
not offer *Reveal in Finder* or *Open With* as actions and says they are
local-only; *Move to Trash* stays, with a confirmation that names the
server's trash. Local files keep both actions.

Rules: logic in the pure `shell/fileMenu.ts` with its test; copy from
`parts/remote.ts`.

Done when: these tests pass in `desktop/frontend/src/shell/fileMenu.test.ts`
— a remote file's menu has no enabled Reveal or Open With and shows the
local-only reason; its trash item confirms with the server's name; a local
file's menu is unchanged (the existing cases pass).

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: A pure menu rule; standard tier.
- **Dependencies**: F6.7.T1
- **Files**:
  - `desktop/frontend/src/shell/fileMenu.ts`
  - `desktop/frontend/src/shell/fileMenu.test.ts`

### F6.7.T5 — Scope labels in quick open and search

Implements FR-25's scope label in C12 of docs/arch/002-remote-workspace.md:
quick open and the search panel name a remote scope `devbox: /srv/app`
(`scopeLabel(root, servers)` in `hosts.ts`); local scopes are unchanged.

Rules: pure helper with its test; thin components.

Done when: these tests pass in `desktop/frontend/src/hosts.test.ts` —
`scopeLabel` of `remote://ab12cd34/srv/app` with server `devbox` reads
`devbox: /srv/app`; a local root reads as today; `pnpm typecheck` passes.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: A small label helper; standard tier.
- **Dependencies**: F6.7.T1
- **Files**:
  - `desktop/frontend/src/hosts.ts`
  - `desktop/frontend/src/hosts.test.ts`
  - `desktop/frontend/src/shell/QuickOpen.tsx`
  - `desktop/frontend/src/shell/SearchPanel.tsx`

## F6.8 — Package: offline and isolation

### F6.8.T1 — The offline guard and locked editor buffers

Implements decision D23 and C12's `canAct` use of
docs/arch/002-remote-workspace.md in pure modules: a `remoteGuard(action,
root, servers)` in `servers.ts` that every action site calls (save, git,
search, quick open, new terminal) and that yields `remote.offline {server,
state, since}` for a server that is not connected; `editor.ts` marks a
remote buffer read-only while its server is offline, keeps its text and
dirty state, and allows saving again after reconnect through FR-23's
conflict check. FR-33, FR-34.

Rules: pure modules with sibling tests; nothing cached to disk.

Done when: these tests pass — in `desktop/frontend/src/servers.test.ts`:
each guarded action on an offline server's root is refused with its params,
and allowed for local roots and connected servers; in
`desktop/frontend/src/editor.test.ts`: an edited remote buffer stays dirty
with its text through offline and back, is read-only while offline, and
saving after reconnect goes through the conflict check.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Pure state rules; standard tier.
- **Dependencies**: F6.7.T1
- **Files**:
  - `desktop/frontend/src/servers.ts`
  - `desktop/frontend/src/servers.test.ts`
  - `desktop/frontend/src/editor.ts`
  - `desktop/frontend/src/editor.test.ts`

### F6.8.T2 — Offline in the editor and the file tree

Implements D23 in C12's editor and Files panel of
docs/arch/002-remote-workspace.md: while a server is offline its editor
tabs keep their text and turn read-only (Monaco `readOnly`), save shows the
offline message, and the file tree keeps the last listing with an offline
badge. FR-33, FR-34.

Rules: thin components over `editor.ts`/`servers.ts`; Monaco only through
its lazy chunk; jsdom per file, no setTimeout waits.

Done when: these tests pass in
`desktop/frontend/src/shell/Files.offline.test.tsx` (jsdom) — with the
server offline, the last listing stays visible with the badge, and *New
file* shows the coded offline message without a bound call; `pnpm
typecheck` passes.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: UI over a tested guard; standard tier.
- **Dependencies**: F6.8.T1, F6.7.T3
- **Files**:
  - `desktop/frontend/src/shell/FileEditor.tsx`
  - `desktop/frontend/src/shell/Files.tsx`
  - `desktop/frontend/src/shell/Files.offline.test.tsx`

### F6.8.T3 — Offline in Source Control, quick open and search

Implements D23 in C12's Source Control, diff, quick open and search of
docs/arch/002-remote-workspace.md: Source Control keeps the last status with
an offline badge and refuses Stage, Commit and Discard with the offline
message; quick open and ⇧⌘F on an offline server's scope show the message
and send nothing. FR-33.

Rules: logic in `gitStatus.ts` (with a new sibling test) and `servers.ts`'s
guard; thin components.

Done when: these tests pass in `desktop/frontend/src/gitStatus.test.ts` —
an offline server's last status is kept and marked offline; an action on it
yields `remote.offline`; a local status is unchanged; `pnpm typecheck`
passes.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: UI over a tested guard; standard tier.
- **Dependencies**: F6.8.T1, F6.7.T5
- **Files**:
  - `desktop/frontend/src/gitStatus.ts`
  - `desktop/frontend/src/gitStatus.test.ts`
  - `desktop/frontend/src/shell/SourceControl.tsx`
  - `desktop/frontend/src/shell/GitDiff.tsx`
  - `desktop/frontend/src/shell/QuickOpen.tsx`
  - `desktop/frontend/src/shell/SearchPanel.tsx`

### F6.8.T4 — A stalled server delays only its own calls

Implements C6's per-server isolation of docs/arch/002-remote-workspace.md
(NFR-14, FR-32): a test drives two remote clients and the local host; one
server's link stops answering (frames held, not closed) while the other
server's `Files.Read` and a local read complete; the stalled calls end at
their deadlines with `remote.timeout`. Fix what it finds in
`remote/client.go` (shared locks, a global queue).

Rules: no wall-clock asserts — the stall is a held pipe and the deadlines
are injected contexts; each client owns its goroutines.

Done when: `internal/workspace/remote/isolation_test.go` passes — with
server A stalled, 50 reads on server B and 50 local reads complete while A's
read is still pending; A's read returns `remote.timeout` at its injected
deadline.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Concurrency isolation across connections; premium tier.
- **Dependencies**: F6.2.T3, F6.4.T3, F6.5.T2
- **Files**:
  - `internal/workspace/remote/isolation_test.go`
  - `internal/workspace/remote/client.go`
