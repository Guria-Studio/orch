---
type: arch
project_id: orch
version: 0.2
depends_on:
  - docs/prd/005-orca-style-sidebar.md
generated_by: orch-arch
generated_at: 2026-12-18
title: Orca-style sidebar — architecture
---

# Orca-style sidebar — architecture

> 0.2 (2026-12-18): Quality (#889) is among the rail's view icons (FR-1 of PRD
> 0.3, D4, D8, C7, `RailProps`); the Agents view's filter is `Main.tsx:149`;
> *Work breakdown* file lists and the interfaces they touch now match
> `specs/f12`–`f14`, the source of truth for file ownership.

Scope: `desktop/` (Go module and `desktop/frontend/`), one new file in
`internal/vcs/`, and the overview method of the workspace seam
(`internal/workspace/`, its local side, the wire, the daemon and the remote
client). `web/`, the dashboard routes and `tasks.json` do not change. Line
numbers are the tree at `629d186f` on `develop`. Facts already established
in `docs/arch/000-discovery.md` are cited by section (§3.x); this design
extends `docs/arch/001-ide-navigation-and-task-review.md` (C9, the worktree
list) and `docs/arch/002-remote-workspace.md` (C1, C6, C9, C12, FR-35) and
says where it departs from them.

The PRD's five open questions were deferred by the user to this design; each
one that changes the design is a decision below (D4–D8), with the option
recommended and the one rejected.

## Context

The left sidebar is one panel (`src/shell/Sidebar.tsx`): a title strip, a
search box that filters folders by name and conversations by title
(`Sidebar.tsx:49-52`, `:73-75`), four navigation items (Tasks, Quality,
Agents with the sum of `in_progress` as badge, Skills; `Sidebar.tsx:184-194`,
`App.tsx:129`), a foldable *Projects* list with local folders first and
server folders under their server's name with a status dot and Connect
(`Sidebar.tsx:196-227`, 002 FR-35), the usage panel and a footer with
Settings and the share badge (`Sidebar.tsx:229-237`). ⌘B unmounts the whole
panel (`App.tsx:473`, `:706`). A folder row is a folder icon, the name and a
conversation count with a pulse while one is busy (`Sidebar.tsx:101-109`).
An orch project's task worktrees are 001 C9's list, folded by default and read
with `Files.Worktrees` only when unfolded or on window focus
(`shell/Worktrees.tsx:17-40`, `:45-46`); a row is the task id and two links.

What the window already holds, every 10 s, is the task data: `useProjects`
polls `/api/portfolio` and each project's `/api/tasks`, locally in process
and on each server through the bridge (`src/api.ts:117-176`, §3.6), and a
task carries `status`, `last_updated`, `pr_url`, `ci_status`, `stalled` and
`question` (`src/api.ts:30-52`, `internal/dashboard/view.go:136-152`). The
conversations, with `busy` and each item's `at`, live in the page's reducer
(`src/chat.ts:36-60`). What it does not hold, for any folder: the checkout's
branch and the worktrees' branches (read only on demand), when a branch last
moved, and any open pull request — `internal/vcs` can only find *one* PR for
*one* head (`openPRFor`, `internal/vcs/github.go:96-108`), and the desktop
does not import it (§3.1).

The PRD moves navigation to an icon rail with an attention indicator and an
agents counter row (M1), groups projects by host with a main-checkout row
(M2), and shows active worktrees as rows with branch, agents, PRs and last
activity, folding the rest (M3). This design adds one batched, per-host
*overview* of the git-side facts (C1–C4), joins it in the page with the task
and conversation data the page already has (C10), and persists view state
and the last model in `localStorage` (C11).

```
 page (React)                                         Go (desktop)                 host (Mac or server)
 useProjects ── /api/portfolio, /p/…/api/tasks ──▶ portfolio / bridge   (unchanged, 10 s)
 useConversations ◀── chat events                   (unchanged)
 useSidebarSnapshot ── Sidebar.Snapshot(roots) ──▶ C4 ─ local roots ──▶ C1 local.Files.Overview
       (10 s, panel shown)                              └ per server ───▶ C3 files.Overview ─▶ daemon ─▶ C1
                                                                         C1 ─▶ C2 vcs.ListOpenPRs (≤ 1 / root / 60 s)
 useSidebar = buildSidebar(workspaces, overviews, conversations, servers) ─▶ ProjectTree
            + lastKnown (localStorage) + hostFold / hidingHint (localStorage)
 Rail ◀── railAttention(tasks)        AgentsPanel ◀── agentCounters(tasks)
```

## Components

### C1 — Folder overview on a host (Go, `internal/workspace/local/overview.go`, `prs.go`, `headactivity.go`; types in `internal/workspace/types_overview.go`, new)

Responsibility: for a batch of added folders on one host, everything the
sidebar shows that comes from git and the forge, read cheaply.

- **Admission.** Each asked root must be a folder `Roots` names (projects or
  others, `rootsOf`, `local/admit.go:37-38`); a task worktree is not a valid
  root (its facts come with its project). A refused root yields an entry with
  `ErrorCode: files.not_added`, never a failed batch. At most
  `MaxOverviewRoots` roots per call.
- **Checkout.** `Files.Checkout`'s logic, reading `.git` without a process
  (`local/gitinfo.go:23-47`); a non-repository is `Repo: false`, no error
  (FR-17).
- **Worktrees.** For a root among `projects`, `ListWorktrees` as today
  (`local/worktrees.go:50-86`): task id, verified root, branch from its HEAD,
  layout, `Truncated` at `MaxWorktrees`. A plain folder has none.
- **Last movement (`HeadAt`).** The mtime of the git dir's `logs/HEAD`
  (written on every commit, checkout, reset, merge), else of `HEAD`, for the
  checkout and for each worktree's own git dir — two `Lstat`s, no git
  process (D10).
- **Open pull requests.** `PRLister.Summary(root)` (below): the cached
  listing for the folder, never waiting for the forge.
- **`PRLister`** (`prs.go`) owns one entry per folder root: the last listing,
  when it was taken, its state. `Summary` returns the entry and, when it is
  older than `PRMinInterval` (60 s) and no refresh is in flight, starts one in
  a goroutine (single-flight per root). A refresh resolves the forge —
  `config.Load(root).VCS` for an orch project (`provider: local` is `off`),
  else origin's host via `vcs.DescribeRepo` (`github.com` → GitHub, a host
  naming `gitlab` → GitLab with that host, anything else `unsupported`) — and
  calls C2 in the folder with the host's login environment (`Options.Env`).
  One listing serves the project's checkout and all its worktrees, so the cost
  is one forge query per folder per 60 s whatever the worktree count (NFR-3).
- Owns: the PR cache (memory only, per process: the Mac's desktop and each
  daemon have their own). Calls: `Admit`/`rootsOf`, `ListWorktrees`,
  `internal/config`, `internal/vcs`.

`local.Files.Overview(ctx, roots)` is the seam method on the local side, over
`Options.Roots` and `Options.PRs`; both the desktop (C4) and the daemon (C3)
reach it through a `local.Files` built with those options.

### C2 — Open pull request listing (Go, `internal/vcs/prs.go`, new)

Responsibility: one forge query listing a repository's open PRs/MRs with
their head branch. GitHub: `gh pr list --state open --json
number,url,title,headRefName,isCrossRepository --limit 100` in the folder;
GitLab: `glab mr list --output json --per-page 100` (opened by default) with
`GITLAB_HOST`, reading `iid`, `web_url`, `title`, `source_branch`,
`source_project_id`, `target_project_id`. PRs from forks
(`isCrossRepository`, or source ≠ target project) are dropped, so a fork's
`main` never counts on the checkout row. A missing binary is the package's
typed `*CLIError` (`internal/vcs/vcs.go:208`); a failed auth is told apart
by `checkAuth` only when the listing itself failed. Run with a context and
`prListTimeout`, with the environment the caller passes (the daemon's login
`PATH`, D22 of 002). Parsing is tested against real captures under
`internal/vcs/testdata/gh/<version>/pr-list-open.json` and a new
`testdata/glab/<version>/mr-list-open.json` (with its own `README.md`), as the package's other parsers
are (`testdata/gh/README.md`).

### C3 — Overview on the server (Go, wire method, daemon handler, remote client)

- Wire: `files.Overview {roots: string[]} → FolderOverview[]`
  (`internal/workspace/wire/methods.go`), one call per server per refresh.
- Daemon (`internal/workspace/daemon/handlers_overview.go`, new): serves it
  with the daemon host's `local.Files` (registry `Roots`, the daemon's own
  `PRLister` built in `hostOptions` with the probed `Env`). Each root is
  admitted by C1 against the registry; the handler is added to the
  confinement test's method table (`daemon/confine_test.go:277`).
- Remote client (`internal/workspace/remote/overview.go`, new): calls the
  method and qualifies every absolute path in the answer — `Root` and each
  worktree `Root` — with `qualifyPath` (`remote/qualify.go:30-35`), as
  `Worktrees` already is (`remote/files.go:145-150`).
- An older daemon without the method answers `remote.protocol`; C4 reports
  the host as not current and the page keeps its last-known rows (C11).
  #887 keeps the server's orch at the app's version, so this is a transient.

### C4 — `Sidebar` service (Go, `desktop/sidebar.go`, new, bound)

Responsibility: one bound call per refresh for every folder the sidebar
shows, on every host. `Snapshot(roots)`:

1. splits roots by host with `router.folder` (`desktop/router.go:95-117`): a
   local root goes to a `local.Files` built over `Projects.roots` with the
   service's `PRLister` and the app's environment; a remote root's path goes
   to its server's batch; a remote root refused by `folderAllowed` becomes an
   entry with `files.not_added`;
2. runs the local batch and each server's batch concurrently, each server
   under `overviewDeadline`;
3. returns the folders in the order asked, plus one `HostState` per host
   asked: `ok`, or the coded reason (`remote.offline`, `remote.protocol`,
   the deadline as `remote.timeout`).

It keeps no state besides the Mac's `PRLister`. It does not read tasks or
conversations (D1). It is registered in `desktop/main.go` beside `Files`.

### C5 — Snapshot hook (frontend, `src/sidebarSnapshot.ts`, new)

`useSidebarSnapshot(roots, {enabled, connectedKey})` calls
`Sidebar.Snapshot` every `SNAPSHOT_PERIOD_MS` (10 s, the app's period,
`src/api.ts:172`) while the panel is shown, once when it is shown, on window
focus, and when a server connects (the same `connectedKey` trigger as
`App.tsx:126-129`). The latest call wins (a sequence number, as
`useWorktrees` does, `Worktrees.tsx:19-27`). `mergeSnapshot` keeps, for a
host whose `HostState` is not ok, the entries it had, marked with the time
the host stopped answering — the in-session half of FR-19.

### C6 — Task-derived signals (frontend, `src/attention.ts`, `src/agentsPanel.ts`, new)

Pure functions over the `ProjectTasks[]` the window already holds — no new
read (NFR-1).

- `needsOperator(task)`: `"question"` when the task is `blocked` with a
  `question` (an `orch_ask` blocks the task, `internal/project/ask.go:68`,
  `:76-80`), `"stalled"` when it is `in-progress` and `stalled`, else null.
- `railAttention(projects)`: one item per task, first reason of question >
  stalled > `ci_failing` (`ci_status === "failure"` and not `done`, the rule
  of `home.ts:89`), newest `last_updated` first.
- `agentCounters(projects)`: `working` = in-progress and not stalled;
  `waiting` = in-progress and stalled, plus blocked with a question (D9).

### C7 — Icon rail (frontend, `src/shell/Rail.tsx`, `src/shell/AttentionButton.tsx`, new; `App.tsx`)

A fixed-width column (`--rail-w`, new in `src/index.css`) at the window's
left edge, rendered outside `leftOpen` so ⌘B never hides it (FR-2). Top to
bottom: a drag cell of `--titlebar-h` (the macOS traffic lights sit over the
rail and the panel's title strip, `index.css:53-65`), then the Projects
toggle (`aria-pressed` = panel shown; ⌘B), Tasks (⇧⌘T), Quality, Agents
with the attention dot (C6), Skills, and Settings (⌘,) at the bottom. Each is a
`button` with an accessible name and a tooltip naming the view and its
shortcut; the one whose view is the active tab (`tasks`, `quality`,
`agents`, `skills`, `setup`) has `aria-current="page"` and the highlight. Clicking
opens exactly what the old items opened (`App.tsx:725-731`) and Settings
calls `setup` (`App.tsx:226`). The pane strip's left padding when the panel
is hidden becomes `max(var(--traffic-lights-w) - var(--rail-w), 0.25rem)`,
and its "Show sidebar" button (`App.tsx:767-771`) goes: the rail's Projects
icon is that control now.

`AttentionButton` is the dot: a separate, focusable button anchored to the
Agents icon's corner (hit area ≥ 16 px), shown only with items, named
"N tasks need you" (a count and a `!` glyph, not colour alone, NFR-4). It
opens a popover listing each item's project, task id, title and reason
("Question pending", "Agent stalled", "CI failing"); Enter or a click opens
the task tab (`{kind: "task", project: projectBase, task}`), Esc closes
(D8).

### C8 — Agents panel row (frontend, `src/shell/AgentsPanel.tsx`, new)

Under the search box: one button showing `agentCounters` — a filled circle
and "N working", a triangle and "N waiting" (shape plus text, NFR-4); a
counter at zero is hidden; both at zero read "No agents running". Clicking
opens the Agents view (`open({kind: "agents"})`). Replaces the Agents nav
item's badge (`Sidebar.tsx:187-193`).

### C9 — Sidebar search (frontend, `src/sidebarSearch.ts`, new)

`sidebarMatches(query, workspaces, conversations, overviews)`: null for an
empty query; otherwise, per project root, whether the project's name
matched, which conversations matched by title (the untitled fallback
included, as `folderChats` does, `Sidebar.tsx:49-52`), and which worktree
roots matched by branch or task id — over every project, local and remote,
from C5's overviews, folded or not. The tree shows a project iff it has an
entry; matched rows are shown even when folding would hide them (FR-4, read
by C10's partition in F14). ⌘K keeps its handler (`App.tsx:475-477`). Until
F14 removes it, 001 C9's `Worktrees` list takes its rows from the overviews
instead of its own `Files.Worktrees` read and unfolds itself when it holds a
match.

### C10 — Sidebar model (frontend, pure; `src/sidebarModel.ts`, `sidebarHosts.ts`, `sidebarRows.ts`, `folding.ts`, `avatar.ts`, `staleHosts.ts`, new)

`buildSidebar(input)` turns the window's data into what the tree renders;
it is the one place the sources meet (D1). `sidebarModel.ts` holds the types
and the composition only; each step is its own module so packages fill them
in parallel:

- `groupProjects` (`sidebarHosts.ts`): host groups, "This Mac" first then
  servers in the order their first folder appears (002's `groupByHost`,
  `src/hosts.ts:43-54`, extended to local roots), each with its project
  count and connection state; per project the avatar, the orch marker and
  the warning (the workspace's `reason` unless it starts with `no tasks.json`,
  a missing folder, or the host offline).
- `avatar(name)` (`avatar.ts`): initials (first letters of the first two
  words split on `-`, `_`, `.`, space or a camelCase boundary, else the first
  two letters, upper-cased) and a hue from FNV-1a of the name over a fixed
  palette of contrast-checked hues (D5).
- `checkoutRow` / `worktreeRows` (`sidebarRows.ts`): the row's branch, its
  agents, its PRs and its last activity. Agents on a worktree row: the task
  of that id when `in-progress` (working, animated) or blocked with a question
  (not animated), with `needsOperator` as its dot; plus every busy
  conversation whose `root` is the worktree. Agents on the checkout row: busy
  conversations in the folder (FR-18) and tasks needing a glyph that have no
  worktree listed (a project with worktrees off). PRs: the folder listing's
  open PRs whose branch equals the row's branch; for a task row whose listing
  is not `ok` and whose task is not `done` nor merged locally, the task's
  `pr_url` as one PR (`source: "task"`). Last activity: the latest of the
  task's `last_updated`, the row's conversations' last item `at`, and the
  row's `HeadAt` (D10). `idle` = no agent and last activity older than
  `ACTIVE_WINDOW_MS` or unknown.
- `partitionWorktrees` (`folding.ts`): active rows (an agent, or activity
  within `ACTIVE_WINDOW_MS`) are visible; the rest are hidden behind one
  "Hiding N worktrees" row unless the project is expanded; search hits are
  always visible; the hint is not shown when dismissed (C11).
- `withLastKnown` (`staleHosts.ts`): for a host that is offline or whose
  `HostState` is not ok, its group comes from the last-known model, dimmed,
  with "Last known · <time>" (FR-19).

### C11 — Persisted view state (frontend, `src/hostFold.ts`, `src/hidingHint.ts`, `src/lastKnown.ts`, new)

All in `localStorage` under `orch.sidebar.*`, the store the window already
uses for its view state (`orch.sidebar` width, `src/useResize.ts:6-34`;
`orch.usage.collapsed`, `shell/Usage.tsx:107`; `orch.desktopUpdate.dismissed`,
`src/updates.ts:9`) (D2). Each reader tolerates a missing, foreign or
corrupt value (it reads as the default) and never throws.

- `hostFold.ts`: the folded host ids (FR-7).
- `hidingHint.ts`: per project root, the worktree ids it had and the ones
  hidden when × was pressed; the hint shows again when a worktree id appears
  that was not among them, or one becomes hidden that was not (D6).
- `lastKnown.ts`: the last built `SidebarModel` with `savedAt`, written at
  most every 10 s after a build with fresh data, capped at `LAST_KNOWN_MAX`
  bytes (the largest projects' hidden rows are dropped first). Read
  synchronously at startup, so the first frame draws rows (NFR-2).

### C12 — Project tree (frontend, `src/useSidebar.ts`, `src/rovingRows.ts`; `src/shell/ProjectTree.tsx`, `HostGroup.tsx`, `ProjectRow.tsx`, `SidebarRow.tsx`, `AgentGlyphs.tsx`, `PRBadge.tsx`, `CheckoutChats.tsx`, `HidingRow.tsx`, new; `Sidebar.tsx`)

- `useSidebar(input)` memoises `buildSidebar`, starts from `lastKnown` until
  the first build with loaded projects, applies `withLastKnown`, and saves.
- `ProjectTree` replaces `folderRow` (`Sidebar.tsx:66-149`): host groups
  (fold from the header, count, 002's status dot and Connect kept from
  `HostStatus`, `Sidebar.tsx:250-282`), project rows (avatar, name, orch
  marker — a small orch glyph plus the accessible text "orch project" —,
  warning badge with the reason as tooltip, the hover "New conversation
  here" and, for a plain folder, "Set up orch here" kept from
  `Sidebar.tsx:112-140`), then the checkout row (home icon, branch or none),
  the visible worktree rows and the hiding row.
- `SidebarRow`: branch (task id in the tooltip for a worktree row), agent
  glyphs (the agent's logo via `AgentLogo`/`brandFor`,
  `shell/AgentPicker.tsx:15`, a spinning ring while working, a `!` badge for
  attention), the PR badge (icon + count; one PR opens with
  `Browser.OpenExternal`, `desktop/browser.go:373`; several open a menu of
  `#number title`), the relative time (`ago`, `src/api.ts:180-188`), and
  for an idle row an idle icon and dimming. Click opens the folder as the
  active root — `onOpenWorktree` for a worktree, `onWorkspace` for a
  checkout, as today (FR-15) —; the context menu (`shell/ContextMenu.tsx`)
  offers Open, Open terminal (`onOpenTerminal`, 001 FR-29) and, with PRs,
  Open pull request. The row whose root is `activeRoot` is highlighted with
  `aria-current` (FR-16). The checkout row's chevron lists the folder's
  conversations (`CheckoutChats`, the old folder row's list,
  `Sidebar.tsx:116-129`).
- `rovingRows.ts`: one roving `tabIndex` across the tree's rows (Tab enters
  the tree at the active or first row; ↑/↓ move; →/← unfold/fold a host,
  project or checkout; Enter opens; Shift+F10 or the context-menu key opens
  the menu), with a visible focus ring (NFR-5).

## Data model

No database, file format or migration changes. `desktop.json` is untouched.

| Entity | Fields (key) | Owner | Lifetime |
| --- | --- | --- | --- |
| `FolderOverview` | root, checkout{branch, repo, worktree}, headAt, orch, worktrees[{taskId, root, branch, legacy, headAt}], truncated, prs, errorCode/params | C1 on the host that has the folder | computed per call |
| PR cache entry | root → {summary, readAt, inFlight} | C1 `PRLister`, one per process (desktop; each daemon) | memory |
| `SidebarSnapshot` | at, folders[], hosts[{host, ok, errorCode, params}] | C4 | per call |
| `Overviews` | byRoot, hosts, staleSince per host | C5 | page memory |
| `SidebarModel` | groups → projects → checkout / worktrees / hidden rows | C10 | page memory; last one in `orch.sidebar.lastKnown.v1` |
| Folded hosts | host ids | C11 | `orch.sidebar.foldedHosts` |
| Hiding hint dismissal | project root → {seen ids, hidden ids} | C11 | `orch.sidebar.hidingDismissed` |
| Expanded "Hiding N", unfolded checkout rows, folded projects | roots | C12 | session only (as `closed` today, `Sidebar.tsx:59`) |

The last-known model holds branch names and folder paths, as `desktop.json`
already does, and no task text beyond what a row shows (task id, an agent
label). 001 FR-5 ("opened worktrees are never saved") is unaffected: rows are
not opened worktrees, and opening one still goes through the session-only
`opened` map (`App.tsx:102`).

## Interfaces

Fixed in each phase's skeleton (F*.1); later packages fill bodies without
changing them. Bindings are regenerated (`wails3 generate bindings`) and
committed in the skeleton that changes a bound signature.

### Go: types (`internal/workspace/types_overview.go`, F12.1; desktop aliases in `desktop/seam_types.go`)

```go
type FolderOverview struct {
    Root      string             `json:"root"`      // as asked; qualified (remote://<sid>/…) by the remote client
    Checkout  Checkout           `json:"checkout"`  // Branch "" detached-unreadable or not a repo; Repo false for no git
    HeadAt    string             `json:"headAt"`    // RFC 3339 UTC, mtime of logs/HEAD else HEAD; "" unknown (F13)
    Orch      bool               `json:"orch"`      // an orch project: Worktrees were read
    Worktrees []WorktreeOverview `json:"worktrees"` // [] for a plain folder
    Truncated bool               `json:"truncated"` // more than MaxWorktrees
    PRs       PRSummary          `json:"prs"`       // State "off" until F13
    ErrorCode string             `json:"errorCode,omitempty"` // files.not_added, files.* — this folder only
    Params    map[string]string  `json:"params,omitempty"`
}
type WorktreeOverview struct {
    TaskID string `json:"taskId"`
    Root   string `json:"root"`   // absolute, verified; qualified for a remote one
    Branch string `json:"branch"`
    Legacy bool   `json:"legacy"`
    HeadAt string `json:"headAt"` // as FolderOverview.HeadAt, the worktree's own git dir
}
type PRSummary struct {
    // "ok" | "pending" (never listed yet) | "off" (no forge: vcs.provider local, no origin)
    // | "no_cli" | "no_auth" | "unsupported" (origin neither GitHub nor GitLab) | "error"
    State     string   `json:"state"`
    Provider  string   `json:"provider,omitempty"` // "github" | "gitlab"
    ReadAt    string   `json:"readAt,omitempty"`   // RFC 3339 UTC of the listing shown
    Open      []OpenPR `json:"open"`               // same-repository open PRs/MRs, any head
    Truncated bool     `json:"truncated,omitempty"`
    Detail    string   `json:"detail,omitempty"`   // last stderr line on "error"/"no_auth", ≤ 200 chars
}
type OpenPR struct {
    Number int    `json:"number"` // PR number / MR iid
    URL    string `json:"url"`
    Title  string `json:"title"`
    Branch string `json:"branch"` // head / source branch
}
```

### Go: seam, wire, local side

```go
// internal/workspace/workspace.go — added to Files (F12.1)
Overview(ctx context.Context, roots []string) ([]FolderOverview, error)

// internal/workspace/wire/methods.go (F12.1)
MethodFilesOverview = "files.Overview" // {roots} → FolderOverview[]

// internal/workspace/local/overview.go (F12.1)
const MaxOverviewRoots = 200
func (f Files) Overview(ctx context.Context, roots []string) ([]workspace.FolderOverview, error)
// error only for len(roots) > MaxOverviewRoots (remote.protocol) or a Roots failure;
// per-folder problems are entries' ErrorCode.

// internal/workspace/local/host.go — Options gains (F12.1 declares, F13.1 wires)
PRs *PRLister // nil: every PRSummary is {State: "off"}

// internal/workspace/local/headactivity.go (F13.1 stub, F13.5 body)
func headActivity(gitDir string) time.Time // zero when unknown
func folderHeadAt(root string) string      // resolves a checkout's or linked worktree's git dir; RFC 3339 UTC, "" unknown

// internal/workspace/local/prs.go (F12.1 empty `type PRLister struct{}`, F13.1 stub, F13.5 body)
const PRMinInterval = 60 * time.Second
type ListPRsFunc func(ctx context.Context, dir string, cfg vcs.Config, env []string) (vcs.PRList, error)
type PRListerOptions struct {
    List  ListPRsFunc        // vcs.ListOpenPRs; tests count calls
    Env   []string           // the host's login environment (Options.Env)
    Clock func() time.Time
}
func NewPRLister(o PRListerOptions) *PRLister
func (l *PRLister) Summary(root string, orch bool) workspace.PRSummary // never blocks on the forge
```

`Summary` contract: the first call for a root returns `{State: "pending"}`
and starts a listing; a listing is started only when the last one began
`PRMinInterval` ago or more and none is in flight; the entry keeps the last
`ok` listing across a later failure (`State` becomes the failure, `Open` and
`ReadAt` stay), so a transient forge error does not erase the counts.

```go
// internal/vcs/prs.go (F13.1 stub, F13.5 body)
const MaxOpenPRs = 100
const prListTimeout = 20 * time.Second
type OpenPR struct{ Number int; URL, Title, Branch string }
type PRList struct {
    PRs       []OpenPR
    Truncated bool // MaxOpenPRs reached
}
func ListOpenPRs(ctx context.Context, dir string, cfg Config, env []string) (PRList, error)
// *CLIError for a missing binary or failed auth; other errors are the CLI's.
```

### Go: bound service (`desktop/sidebar.go`, F12.1)

```go
type HostState struct {
    Host      string            `json:"host"`      // "local" | server id
    OK        bool              `json:"ok"`
    ErrorCode string            `json:"errorCode,omitempty"` // remote.offline | remote.protocol | remote.timeout | …
    Params    map[string]string `json:"params,omitempty"`    // remote.offline carries since
}
type SidebarSnapshot struct {
    At      string                     `json:"at"`      // RFC 3339 UTC
    Folders []workspace.FolderOverview `json:"folders"` // asked order; a not-ok host's folders are absent
    Hosts   []HostState                `json:"hosts"`   // one per host asked, "local" first
}
const overviewDeadline = 5 * time.Second // per server batch
func (s *Sidebar) Snapshot(roots []string) SidebarSnapshot // value-style, never an error
```

### Coded messages

None new. Reused: `files.not_added` (`i18n/parts/worktrees.ts`),
`remote.offline`, `remote.protocol` and `remote.timeout`, all already in
`parts/remote.ts`. PR states are not errors: their
tooltips are copy in `parts/rows.ts` (F13).

### Frontend contracts

```ts
// src/sidebarSnapshot.ts (F12.1)
export const SNAPSHOT_PERIOD_MS = 10_000;
export type Overviews = {
  byRoot: Map<string, FolderOverview>;      // project / folder root → overview
  hosts: Map<string, HostState>;
  staleSince: Map<string, string>;          // host → ISO time it stopped answering
};
export function mergeSnapshot(prev: Overviews, next: SidebarSnapshot): Overviews;
export function useSidebarSnapshot(roots: string[], o: { enabled: boolean; connectedKey: string }): Overviews;

// src/attention.ts (F12.1 signatures, F12.3 bodies)
export type AttentionReason = "question" | "stalled" | "ci_failing";
export type AttentionItem = { projectBase: string; projectName: string; projectRoot: string; taskId: string; title: string; reason: AttentionReason; at: string };
export function needsOperator(t: Task): "question" | "stalled" | null;
export function railAttention(projects: ProjectTasks[]): AttentionItem[];
// src/agentsPanel.ts
export type AgentCounters = { working: number; waiting: number };
export function agentCounters(projects: ProjectTasks[]): AgentCounters;

// src/sidebarSearch.ts (F12.1 signature, F12.4 body)
export type ProjectHits = { self: boolean; conversations: Set<string>; worktrees: Set<string> /* worktree roots */ };
export type SearchHits = Map<string /* project root */, ProjectHits>;
export function sidebarMatches(query: string, workspaces: Workspace[], conversations: Conversation[], overviews: Overviews): SearchHits | null;

// src/sidebarModel.ts (F13.1; F14.1 adds the worktree fields' producers)
export const ACTIVE_WINDOW_MS = 24 * 60 * 60 * 1000; // fixed (D7)
export type Avatar = { initials: string; hue: number };
export type AgentGlyph = {
  key: string; kind: "task" | "chat"; brand: string /* brandFor id */; label: string;
  working: boolean; attention: "question" | "stalled" | null; taskId?: string; conversationId?: string;
};
export type RowPR = { number: number; url: string; title: string; source: "forge" | "task" };
export type SidebarRow = {
  key: string; kind: "checkout" | "worktree"; root: string; projectRoot: string;
  branch: string; repo: boolean; taskId?: string;
  agents: AgentGlyph[]; prs: RowPR[]; lastAt: string; idle: boolean;
};
export type ProjectEntry = {
  root: string; name: string; host: HostId; orch: boolean; warning: string | null; avatar: Avatar;
  checkout: SidebarRow; worktrees: SidebarRow[]; hidden: SidebarRow[]; showHint: boolean;
  conversations: string[]; prState: PRSummary["state"]; prDetail?: string;
};
export type HostGroupModel = { host: HostId; label: string; state?: ConnState; projects: ProjectEntry[]; stale: boolean; since?: string };
export type SidebarModel = { groups: HostGroupModel[] };
export type Dismissal = { seen: string[]; hidden: string[] }; // worktree task ids when × was pressed (D6)
export type Dismissals = Record<string /* project root */, Dismissal>;
export type SidebarInput = {
  workspaces: Workspace[]; overviews: Overviews; conversations: Conversation[];
  servers: ServersState; hits: SearchHits | null; expanded: ReadonlySet<string>;
  dismissed: Dismissals; now: number; localLabel: string;
};
export function buildSidebar(input: SidebarInput): SidebarModel;
// steps, each in its own module
export function groupProjects(input: SidebarInput): HostGroupModel[];                                   // sidebarHosts.ts
export function avatar(name: string): Avatar;                                                           // avatar.ts
export function checkoutRow(w: Workspace, o: FolderOverview | undefined, input: SidebarInput): SidebarRow; // sidebarRows.ts
export function worktreeRows(w: Workspace, o: FolderOverview | undefined, input: SidebarInput): SidebarRow[]; // sidebarRows.ts (F14)
export function partitionWorktrees(rows: SidebarRow[], o: { now: number; expanded: boolean; dismissal?: Dismissal; hits?: ProjectHits }): { visible: SidebarRow[]; hidden: SidebarRow[]; showHint: boolean }; // folding.ts (F14)
export function withLastKnown(model: SidebarModel, last: SidebarModel | null, overviews: Overviews, servers: ServersState): SidebarModel; // staleHosts.ts (F14)

// src/hostFold.ts (F13)        key "orch.sidebar.foldedHosts"      JSON string[] of host ids
export function readFoldedHosts(s: Storage | null): Set<string>;
export function writeFoldedHosts(s: Storage | null, hosts: ReadonlySet<string>): void;
// src/hidingHint.ts (F14)      key "orch.sidebar.hidingDismissed"  JSON Dismissals (types in sidebarModel.ts)
export function hintDismissed(d: Dismissal | undefined, all: string[], hidden: string[]): boolean;
export function readDismissals(s: Storage | null): Dismissals;
export function dismiss(s: Storage | null, projectRoot: string, all: string[], hidden: string[]): Dismissals;
// src/lastKnown.ts (F13)       key "orch.sidebar.lastKnown.v1"     JSON { savedAt: string; model: SidebarModel }
export const LAST_KNOWN_MAX = 512 * 1024; // bytes
export function readLastKnown(s: Storage | null): { savedAt: string; model: SidebarModel } | null;
export function saveLastKnown(s: Storage | null, model: SidebarModel, now: number): void;
// src/useSidebar.ts (F13)
export function useSidebar(input: Omit<SidebarInput, "now">): { model: SidebarModel; fromLastKnown: boolean };
// src/rovingRows.ts (F14)
export function useRovingRows(container: RefObject<HTMLElement>): void; // rows carry data-row="<key>"
```

Component props (shared between the skeleton that renders them and the
package that fills them):

```ts
// shell/Rail.tsx (F12.1)
type RailProps = {
  view: "tasks" | "quality" | "agents" | "skills" | "settings" | null;
  panelShown: boolean; onTogglePanel: () => void;
  onView: (v: "tasks" | "quality" | "agents" | "skills") => void; onSettings: () => void;
  attention: AttentionItem[]; onOpenTask: (projectBase: string, taskId: string) => void;
};
// shell/AttentionButton.tsx (F12.1 stub) — { items: AttentionItem[]; onOpenTask }
// shell/AgentsPanel.tsx (F12.1 stub)     — { counters: AgentCounters; onOpen: () => void }
// shell/ProjectTree.tsx (F13.1)          — { model: SidebarModel; activeRoot: string; chatId: string; view: View;
//   conversations: Conversation[]; servers: ServerInfo[]; onWorkspace; onOpenWorktree; onOpenTerminal;
//   onConversation; onNewConversation; onInitOrch; onConnectServer?; onToggleHost(host); onToggleProject(root);
//   foldedHosts; foldedProjects; openCheckouts: ReadonlySet<string>; onToggleCheckout(root);
//   onExpandHidden(root); onDismissHint(root) }
// shell/SidebarRow.tsx (F13.1)           — { row: SidebarRow; active: boolean; expanded?: boolean; onToggle?: () => void;
//   onOpen: () => void; onOpenTerminal: () => void; prState?; prDetail? /* checkout row's PR note */ }
// Roving markup (F14.1): every tree row carries data-row="<key>" and tabIndex={-1}; a row that folds
//   carries aria-expanded and a child button marked data-row-toggle.
```

`Sidebar` loses `running` and `onSetup`, gains `overviews`, `projects`
(for `agentCounters`) and the tree's callbacks; it holds the tree's view
state (folded hosts, folded projects, open checkouts, F13.1; the expanded
"Hiding N" set and the dismissals, F14.1), since those are `useSidebar`'s
inputs; `App` renders `Rail` beside
it and passes `railAttention(list)` (F12.1).

### i18n parts (each registered in `src/i18n/{en,es,pt}.ts` by its phase's skeleton, created with empty dictionaries)

`parts/rail.ts` (F12.2: rail names and tooltips), `parts/agentsPanel.ts`
(F12.3: counters, the attention dot's name, popover title and reasons), `parts/projects.ts` (F13.2: host
headers, avatar/orch marker labels, warnings; F14.5: "Last known"),
`parts/rows.ts` (F13.3: row labels, PR states and badge, idle; F14.2:
task-agent labels), `parts/hiding.ts` (F14.3). F14.4 adds "Open pull
request" to the existing `parts/worktrees.ts`; F12.4 changes the search
placeholder in `parts/shell.ts`. The typecheck that fails on a
missing translation (`i18n/index.ts:6-10`) enforces NFR-7.

## Decisions

- **D1 — Where a row's status is computed.** Chosen: split by who already
  has the data. A Go snapshot of the git-side facts — checkout, worktrees,
  their last movement and the folder's open PRs — one bound call per refresh
  for every folder, one wire call per server (C1–C4); the page joins it with
  the task data `useProjects` already polls and the conversations it already
  holds, in the pure `buildSidebar` (C10). Rejected: (a) *one Go aggregator
  of worktrees + tasks + conversations + PRs per project* — Go would have to
  read `/api/tasks` for every project a second time (doubling task-data
  reads, against NFR-1) or be handed the page's copy, and a conversation's
  `busy` exists only in the page's reducer, fed by events (`src/chat.ts:36-60`),
  so Go would mirror state it does not own; (b) *the page joining the
  existing bindings* — `Files.Worktrees` plus `Files.Checkout` per folder per
  tick is 2N bound calls each doing one or two in-process portfolio lookups
  (§3.1), N wire calls per server, there is no PR source among them, and
  those bindings do not route remote roots (`desktop/worktrees.go:26-28`,
  `desktop/gitinfo.go:12-21`, unlike `desktop/files.go:53-58`). NFR-2: the
  batch is cheap on disk (stats, no process) and the 1 s launch bound is met
  from C11's last-known model, not from any read.
- **D2 — Where view state and the last-known rows persist.** Chosen:
  `localStorage`, `orch.sidebar.*` keys, the store the window uses for its
  other view state (C11). Rejected: `desktop.json` through `Projects.Prefs`
  — a Go write per fold click for state that is not a setting, and Prefs is
  what Settings edits; a Go-side cache file for the last-known rows — the
  page owns the joined model (D1), so Go would persist half of it.
- **D3 — Pull request source (PRD open question 4).** Chosen: one listing of
  a folder's open PRs per 60 s (`vcs.ListOpenPRs`, C2), cached by C1 on the
  host that has the folder — the Mac's `gh`/`glab` for a local folder, the
  server's for a server folder, through the daemon (C3) — matched to rows by
  head branch on the page; the task's `pr_url` only as a stand-in for a task
  row while the listing is not `ok`. A folder whose origin is neither GitHub
  nor GitLab, or with `vcs.provider: local`, shows no count, and the checkout
  row's PR note (`PRBadge`) says why in its tooltip. Rejected: (a) `pr_url` alone — it stays after the
  merge and `ci_status` does not say merged, so it cannot count *open* PRs,
  and checkout rows and plain folders have none; (b) a query per branch
  (`gh pr list --head`, as `openPRFor` does) — N queries per project, against
  NFR-3; (c) the dashboard (`/api/ci` is configuration and the merge queue,
  operator-only, `internal/dashboard/ciroute.go:16-25`; a new route would not
  cover plain folders, which have no dashboard); (d) the Mac's `gh` with
  `-R <slug>` for server folders — it needs the server's origin first, and a
  self-hosted GitLab's login lives where `orch run` opens the PRs, on the
  server.
- **D4 — Rail icons (open question 1).** Chosen: only the existing views —
  Projects toggle, Tasks, Quality, Agents, Skills, Settings at the bottom —
  plus the attention dot. Rejected: Findings, a Files toggle or others — they are
  surfaces the PRD's non-goal keeps out; a later PRD can add them to the same
  rail.
- **D5 — Project avatar (open question 2).** Chosen: initials on a hue
  derived from the name (FNV-1a over a fixed palette), the same on every
  machine and every launch. Rejected for v1: a logo from the repository
  (favicon, `logo.*`, `.github/` icons) — a file search per project per host
  (a wire call per server), sources that disagree, and images in the
  last-known cache; a follow-up can add it beside the initials.
- **D6 — × on "Hiding N worktrees" (open question 3).** Chosen: dismiss the
  hint for that project, persisted (C11); it shows again when the project
  gains a worktree id it did not have when dismissed (FR-14's "until a new
  worktree appears") or a worktree becomes hidden that was not hidden then
  (the recommended "the hidden set grows"). Rejected: until restart (the hint
  returns every launch, so × does little); for good (a project then hides
  worktrees with no sign it does).
- **D7 — The 24-hour window (open question 5).** Chosen: the constant
  `ACTIVE_WINDOW_MS` in `src/sidebarModel.ts`. Rejected: a config key — it
  would be a desktop preference with a Settings row, en/es/pt copy and a
  `docs/CONFIG.md` row for a value nobody has asked to change; nothing in
  `docs/CONFIG.md` changes.
- **D8 — Where the attention indicator is clicked.** Chosen: a dot that is
  its own button, anchored to the Agents icon, opening a popover (C7).
  Rejected: a separate attention icon beyond the view icons (FR-1 gives the
  rail one icon per view, Quality included); clicking the Agents icon to
  open the list when the dot shows (the icon would do two different things,
  breaking FR-1's "opens the same view").
- **D9 — What the agents counters count.** Chosen: green = in-progress and
  not stalled; yellow = in-progress and stalled, plus blocked with an open
  question. The code blocks a task while its question is open
  (`internal/project/ask.go:68`) and an answer moves it to `todo`
  (`ask.go:106`), so counting only in-progress tasks would never show a
  question. Rejected: in-progress only (the PRD's assumption "green + yellow
  = the Agents view's count"): yellow could then only be "stalled". See
  *PRD tension*.
- **D10 — How "last activity" is read.** Chosen: the latest of the task's
  `last_updated` (already polled), the row's conversations' last item `at`
  (in the page), and the git dir's `logs/HEAD` mtime (a stat, C1).
  Rejected: `git log -1` per row per refresh (300 processes every 10 s at
  NFR-2's size); `/api/events` per project (a new task-data read, NFR-1); a
  commit's own date (needs a process or zlib over packs, and a checkout or
  reset is activity too).
- **D11 — The seam method is a batch.** Chosen: `Files.Overview(ctx,
  roots)` on the existing `Files` interface, one call per host per refresh.
  Rejected: reusing `files.Worktrees` / `files.Checkout` per root (2N wire
  calls per server per tick); a new `Host.Overview()` sub-service (touches
  every `Host` implementation for one method). The snapshot is a wire call,
  not an `orch.http` request through the bridge, so 002 D16's ETags do not
  apply; its body is small (about 150 bytes a row).
- **D12 — Freshness without faster polling.** Chosen: the snapshot on the
  app's 10 s period, only while the panel is shown, plus focus and server
  connect (C5); task signals from the existing poll. Rejected: the SSE
  `/api/events/stream` (the desktop does not use it, §3.7.7, and a server
  would need a stream through the bridge); a faster PR refresh (NFR-3).
- **D13 — FR-4 lands with its data in M1.** Chosen: the snapshot skeleton is
  part of F12, so search covers worktree branches and task ids on every host
  from the start, and M2/M3 build on the same contract. Rejected: reading
  `Files.Worktrees` per project on each query (N calls per keystroke, no
  remote routing).
- **D14 — No list virtualisation.** Chosen: plain rows, memoised per
  project; 300 rows is a small DOM. Rejected: a windowing dependency (a new
  dependency, NFR-6, and it complicates roving focus). F13.4's scale test
  decides; if it fails, windowing is written by hand in `ProjectTree`.
  F14.2.T1's per-row idle `<svg>` took the 10 × 30 warm render from about
  28–48 ms to 87 ms (13 ms under the 100 ms bound; 133–143 ms inside the full
  suite), so rows stay lean: no per-row `<svg>` for state icons (the idle
  icon is a CSS mask like the row icon), and windowing remains the fallback if
  the strict guard (`pnpm test:perf`) fails.

### Assumptions (no alternative worth a decision)

- A task matches a worktree by task id (`<P>.worktrees/<id>`); a worktree
  whose task is not in `tasks.json` is a row with git facts only.
- A PR matches a row when its head branch equals the row's branch.
- The local group's label is `remote.host.local` ("This Mac", translated).
- Relative times use `ago` as the rest of the app (`{n}m` in English,
  `{n}min` in es/pt); the PRD's "30min" is the Spanish/Portuguese spelling.
- The usage panel and the share badge stay in the panel; only Settings moves.
- 001 C9's "Worktrees" list is superseded in the sidebar (F14.1); the task
  page keeps `useWorktrees` (`shell/TaskPage.tsx:73`).

## Risks

- **`gh` or `glab` not found on a server** because the daemon's own `PATH`
  is not the login one. *Mitigation:* C2 takes the probed environment
  (`daemon/hostopts.go:27`); a missing CLI is `no_cli`, shown in the checkout
  row's PR note tooltip, never an error.
- **Forge latency or rate limits** (10 projects = 10 listings a minute).
  *Mitigation:* listings never block a snapshot; single-flight per root; the
  last `ok` listing survives a failure; a test counts `List` calls and
  asserts ≤ 1 per root per 60 s under a 1 s refresh.
- **`logs/HEAD` missing** (`core.logAllRefUpdates=false`, a bare-ish setup).
  *Mitigation:* fall back to `HEAD`'s mtime; unknown is `""` and the row then
  takes its time from tasks and conversations only.
- **The traffic lights overlap the rail** on macOS. *Mitigation:* the rail's
  first cell is a drag region of `--titlebar-h`; F12.2 checks the layout with
  `scripts/ui-dom.py` (`docs/UI-CHECKS.md`) with the panel shown and hidden.
- **Corrupt or oversized `localStorage` values.** *Mitigation:* versioned key,
  guarded parse, size cap; a bad value reads as none.
- **An older daemon** without `files.Overview` (`remote.protocol`).
  *Mitigation:* the host shows last-known rows labelled as not current; #887
  aligns versions on connect.
- **Join cost or rendering at 300 rows.** *Mitigation:* `buildSidebar` is
  O(projects × (tasks + worktrees + conversations)) with maps; F13.4 times a
  10 × 30 synthetic model (build < 20 ms, first render < 100 ms in vitest's
  jsdom as a regression guard) and F14.4 checks a click handler responds
  within 100 ms.
- **Search vs folding.** A hidden row that matches must show (FR-4 with
  FR-14). *Mitigation:* `partitionWorktrees` takes the hits; a test covers a
  hidden, dismissed row matched by branch.
- **Removing the nav items** breaks `Sidebar.test.tsx` and the README's
  sidebar text. *Mitigation:* F12.1 updates the tests; F12.2 the README.

### PRD tension

- **FR-5 acceptance vs the code.** A pending question blocks the task
  (`internal/project/ask.go:68`) and the Agents view lists in-progress tasks
  only (`shell/Main.tsx:149`), so "four in progress, one with a pending
  question" cannot occur, and answering moves the task to `todo`
  (`ask.go:106`), not back to green, until the engine dispatches it again.
  D9 counts the question as yellow; green + yellow then equals the Agents
  view's count plus the open questions. The acceptance should read: "three
  in progress and one blocked on a question show green 3 and yellow 1;
  answering removes the yellow one at once, and it counts green once
  dispatched again".
- **FR-11 on a question.** The task's agent is not running while its
  question is open; its glyph stays on the row, not animated, with the
  attention dot, until the answer.
- **M2 needs M3's indicators.** FR-9 and FR-17 (M2) ask for FR-12's and
  FR-13's indicators on the checkout row, so the PR listing and `HeadAt`
  land in F13, and NFR-3 applies from M2, not M3.
- **The Problem's remote worktree rows.** The PRD reads the worktree list as
  showing the server's name for a remote row. The list's binding does not
  reach servers today: `Files.Worktrees`, `Files.Branch` and
  `Files.Checkout` call the local side directly without `router.folder`
  (`desktop/worktrees.go:26-28`, `desktop/gitinfo.go:12-21`), so a server
  project's list and the task page's "Open worktree" (`shell/TaskPage.tsx:73`)
  get `files.not_added`. This design does not depend on them; routing them
  (three methods, as `Files.List` does) is a separate fix, proposed, not
  planned here.
- **Discovery §3.1** says the desktop does not import `internal/vcs`. After
  F13 it does, transitively through `internal/workspace/local` (C1, C2); the
  daemon links it too.

Nothing in the PRD was found unbuildable.

## Requirement coverage

| Requirement | Component(s) |
| --- | --- |
| FR-1 | C7 `Rail.tsx`, `App.tsx` wiring; nav items removed from `Sidebar.tsx` |
| FR-2 | C7 (rail outside `leftOpen`, Projects toggle), `App.tsx` ⌘B |
| FR-3 | C6 `railAttention`, C7 `AttentionButton` popover → task tab |
| FR-4 | C9 `sidebarMatches` over C5 overviews; ⌘K handler; C10 `partitionWorktrees` shows hits (F14) |
| FR-5 | C6 `agentCounters`, C8 `AgentsPanel` → Agents view (D9) |
| FR-6 | C10 `groupProjects`, C12 `HostGroup` (002 FR-35 dot and Connect kept) |
| FR-7 | C11 `hostFold.ts`, C12 `HostGroup` |
| FR-8 | C10 `avatar`, warning in `groupProjects`, C12 `ProjectRow` |
| FR-9 | C1 checkout + `HeadAt`, C10 `checkoutRow`, C12 `SidebarRow` |
| FR-10 | C1 worktrees, C10 `worktreeRows` + `ACTIVE_WINDOW_MS`, C12 |
| FR-11 | C6 `needsOperator`, C10 agent glyphs, C12 `AgentGlyphs` |
| FR-12 | C1 `PRLister`, C2 `ListOpenPRs`, C3 on servers, C10 branch match, C12 `PRBadge` |
| FR-13 | C1 `HeadAt`, C10 last activity and `idle` (D10), C12 |
| FR-14 | C10 `partitionWorktrees`, C11 `hidingHint.ts` (D6), C12 `HidingRow` |
| FR-15 | C12 `SidebarRow` click → `onOpenWorktree` / `onWorkspace`, context menu → `onOpenTerminal` |
| FR-16 | C12 `SidebarRow` `active` from `activeRoot` |
| FR-17 | C1 (no worktrees for a plain folder, `Repo: false` without git), C10 `checkoutRow`, C12 |
| FR-18 | C10 busy conversations on the checkout row, C12 `CheckoutChats` |
| FR-19 | C3, C4 `HostState`, C5 `mergeSnapshot`, C10 `withLastKnown`, C11 `lastKnown.ts`, C12 dimming and note |
| NFR-1 | C5 10 s period, C6 from the existing poll (no new task read), D12 |
| NFR-2 | C1 stat-only reads, C10 memoised join, C11 last-known first frame, D14, F13.4 scale test |
| NFR-3 | C1 `PRLister` (one listing per folder per 60 s, single-flight), C2 single query, D3 |
| NFR-4 | C7, C8, C12 accessible names, tooltips, shapes beside colour (`!`, triangle, idle icon, spinner) |
| NFR-5 | C7 buttons in tab order, C12 `rovingRows.ts`; ⌘B/⌘K/⌘O/⌘P/⇧⌘F handlers untouched (`App.tsx:286-299`, `:467-477`) |
| NFR-6 | No new dependency: `gh`/`glab` are the CLIs orch already drives; no windowing library (D14) |
| NFR-7 | i18n parts per package, registered by each skeleton; typecheck enforces |

## Work breakdown

Phases start at F12: `specs/` holds `f1-task-worktrees.md` …
`f11-show-agent-data.md` and `tasks.json` has ids `F0`–`F11` only, so F12,
F13 and F14 are free. Root-module packages run `go test ./internal/workspace/...
./internal/vcs/...` and `make lint`; desktop Go packages `cd desktop &&
CGO_ENABLED=0 go test -tags purego ./...`; frontend packages `cd
desktop/frontend && pnpm typecheck && pnpm test`
(`.github/workflows/desktop.yml:40-44`). Shared files of a phase belong to
its skeleton: `internal/workspace/workspace.go`, `types_overview.go`,
`wire/methods.go`, `local/host.go`, `daemon/hostopts.go` and the handler
registration, `desktop/main.go`, `desktop/seam_types.go`, bound signatures and
`desktop/frontend/bindings/`, `src/App.tsx`, `src/shell/Sidebar.tsx`,
`src/sidebarModel.ts`, `src/index.css`, `src/i18n/{en,es,pt}.ts`. Each
skeleton creates, as stubs, the files its later packages fill, and the i18n
part of each package with empty dictionaries, registered. Each skeleton
depends on the previous phase's last packages, because `App.tsx`,
`Sidebar.tsx` and the i18n index files are shared across skeletons. The
specs split each skeleton into tasks (F12.1: Go seam, desktop service,
frontend contracts, shell; F13.1 and F14.1: two each) and name every task's
exact files; where this list and a spec differ, the spec wins.

### F12 — Icon rail, agents panel and search (M1: FR-1..FR-5; NFR-1, NFR-4, NFR-5, NFR-6, NFR-7)

- **F12.1 — skeleton**: the seam's `Files.Overview` with the types of
  *Interfaces*; `local.Files.Overview` with admission, checkout and worktrees
  (`HeadAt` "", `PRs` `{State: "off"}`); `Options.PRs` declared; the wire
  constant; `remote/overview.go` and `daemon/handlers_overview.go` as stubs
  answering `remote.protocol` "not implemented", registered; `desktop/sidebar.go`
  with `Snapshot` (split by host, local batch, server batches, `HostState`,
  deadline) registered in `main.go`; aliases; bindings regenerated;
  `sidebarSnapshot.ts` complete (hook, `mergeSnapshot`); `attention.ts`,
  `agentsPanel.ts`, `sidebarSearch.ts` with their signatures and trivial
  bodies; `Rail.tsx` with six bare buttons (Quality included) wired through `App.tsx` (rail
  outside `leftOpen`, `railAttention(list)` passed, ⌘B unchanged), stub
  `AttentionButton.tsx` and `AgentsPanel.tsx` rendered; nav items and the
  footer's Settings removed from `Sidebar.tsx`; `--rail-w` in `index.css`;
  `parts/rail.ts` and `parts/agentsPanel.ts` registered. Tests that cross the
  path: Go — a real `git worktree add` under `<P>.worktrees/T1`, then
  `Sidebar.Snapshot([P, plainFolder, notAdded])` returns P's checkout
  branch, T1's branch and root, the plain folder with no worktrees and
  `files.not_added` for the third, and a remote root on an unknown server
  gives a not-ok `HostState`; TS — `mergeSnapshot` keeps a not-ok host's
  entries; `Rail.test.tsx` clicks Agents and gets `onView("agents")`;
  `Sidebar.test.tsx` updated (no Tasks/Quality/Agents/Skills rows). Files/dirs:
  `internal/workspace/workspace.go`, `internal/workspace/types_overview.go`,
  `internal/workspace/wire/methods.go`, `internal/workspace/local/host.go`,
  `internal/workspace/local/prs.go` (only `type PRLister struct{}`, so
  `Options.PRs` compiles), `internal/workspace/local/overview.go`,
  `internal/workspace/local/overview_test.go`,
  `internal/workspace/remote/overview.go`,
  `internal/workspace/daemon/handlers_overview.go`,
  `internal/workspace/daemon/handlers.go` (`overviewHandlers()` added to the list at `:272`),
  `desktop/sidebar.go`, `desktop/sidebar_test.go`, `desktop/main.go`,
  `desktop/seam_types.go`, `desktop/frontend/bindings/`,
  `desktop/frontend/src/sidebarSnapshot.ts`,
  `desktop/frontend/src/sidebarSnapshot.test.ts`,
  `desktop/frontend/src/attention.ts`, `desktop/frontend/src/agentsPanel.ts`,
  `desktop/frontend/src/sidebarSearch.ts`,
  `desktop/frontend/src/shell/Rail.tsx`,
  `desktop/frontend/src/shell/Rail.test.tsx`,
  `desktop/frontend/src/shell/AttentionButton.tsx`,
  `desktop/frontend/src/shell/AgentsPanel.tsx`,
  `desktop/frontend/src/shell/Sidebar.tsx`,
  `desktop/frontend/src/shell/Sidebar.test.tsx`,
  `desktop/frontend/src/App.tsx`, `desktop/frontend/src/index.css`,
  `desktop/frontend/src/i18n/parts/rail.ts`,
  `desktop/frontend/src/i18n/parts/agentsPanel.ts`,
  `desktop/frontend/src/i18n/en.ts`, `desktop/frontend/src/i18n/es.ts`,
  `desktop/frontend/src/i18n/pt.ts`.
- **F12.2 — icon rail** (FR-1, FR-2, NFR-4, NFR-5): icons, tooltips with
  shortcuts, `aria-current`/`aria-pressed`, highlight, focus ring, drag cell
  and traffic-light spacing, the pane strip padding when the panel is hidden
  (through a `--rail-w`-aware class already in `index.css` from F12.1), copy;
  tests: six buttons with names, the active one marked, Settings calls
  `onSettings`, Projects toggles; README's sidebar paragraph. Files/dirs:
  `desktop/frontend/src/shell/Rail.tsx`,
  `desktop/frontend/src/shell/Rail.test.tsx`,
  `desktop/frontend/src/i18n/parts/rail.ts`, `desktop/README.md`. Depends
  on: F12.1.
- **F12.3 — attention and agents panel** (FR-3, FR-5, NFR-1, NFR-4): bodies
  of `needsOperator`, `railAttention`, `agentCounters` (D9) with tests from
  the PRD's examples (a failing CI, a question, a stalled agent, a done task
  with failed CI not listed); the dot and its popover (keyboard, Esc, open
  task); the counters row with shapes and text; copy. Files/dirs:
  `desktop/frontend/src/attention.ts`,
  `desktop/frontend/src/attention.test.ts`,
  `desktop/frontend/src/agentsPanel.ts`,
  `desktop/frontend/src/agentsPanel.test.ts`,
  `desktop/frontend/src/shell/AttentionButton.tsx`,
  `desktop/frontend/src/shell/AttentionButton.test.tsx`,
  `desktop/frontend/src/shell/AgentsPanel.tsx`,
  `desktop/frontend/src/shell/AgentsPanel.test.tsx`,
  `desktop/frontend/src/i18n/parts/agentsPanel.ts` (the popover's copy too).
  Depends on: F12.1.
- **F12.4 — search** (FR-4): `sidebarMatches` and tests (project name,
  untitled conversation, branch substring, task id, remote project, no
  match); the old folder rows and the `Worktrees` list filter by the hits,
  the list reads its rows from the overviews and unfolds on a match; the
  search box's placeholder names branches. Files/dirs:
  `desktop/frontend/src/sidebarSearch.ts`,
  `desktop/frontend/src/sidebarSearch.test.ts`,
  `desktop/frontend/src/shell/Sidebar.tsx`,
  `desktop/frontend/src/shell/Sidebar.test.tsx`,
  `desktop/frontend/src/shell/Worktrees.tsx`,
  `desktop/frontend/src/i18n/parts/shell.ts`. Depends on: F12.1.
- **F12.5 — overview on the server** (FR-4 remote half; groundwork for
  FR-19): the remote client call with path qualification, the daemon handler
  over the registry and the daemon host's `local.Files`, the confinement
  table entry; tests: a loopback daemon on a temp `HOME` answers a project's
  worktrees with `remote://` roots, a root not in the registry comes back
  `files.not_added`, and `Sidebar.Snapshot` over a fake server that drops
  reports `remote.offline`. Files/dirs:
  `internal/workspace/remote/overview.go`,
  `internal/workspace/remote/overview_test.go`,
  `internal/workspace/remote/qualify.go`,
  `internal/workspace/remote/qualify_test.go`,
  `internal/workspace/daemon/handlers_overview.go`,
  `internal/workspace/daemon/overview_test.go`,
  `internal/workspace/daemon/confine_test.go`, `desktop/sidebar_remote_test.go`
  (its own file, not the skeleton's `sidebar_test.go`). Depends on: F12.1.

### F13 — Projects by host with checkout rows (M2: FR-6, FR-7, FR-8, FR-9, FR-17, FR-18; NFR-2, NFR-3, NFR-4..NFR-7)

- **F13.1 — skeleton**: `sidebarModel.ts` types and `buildSidebar`'s
  composition calling stub `groupProjects`, `avatar`, `checkoutRow`;
  `useSidebar.ts` (memo, no last-known yet) and stub `lastKnown.ts`,
  `hostFold.ts`; `ProjectTree.tsx` replacing `folderRow` in `Sidebar.tsx`
  with bare `HostGroup.tsx`, `ProjectRow.tsx`, `SidebarRow.tsx`,
  `CheckoutChats.tsx`, `AgentGlyphs.tsx`, `PRBadge.tsx` (each a minimal
  render of its props); Go: `headactivity.go` and `prs.go` stubs
  (`headActivity` zero, `Summary` `pending`), `Overview` filling `HeadAt`
  and `PRs` through them, `Options.PRs` wired in the desktop's `Sidebar` and
  in `daemon/hostopts.go`, `vcs.ListOpenPRs` declared returning an empty
  list; `parts/projects.ts` and `parts/rows.ts` registered. Tests that
  cross the path: Go — `Snapshot` returns `prs.state` `pending` then the
  stub's listing; TS — `buildSidebar` puts a local and a server folder under
  two groups and a project's checkout row carries the overview's branch,
  rendered by `ProjectTree`. Files/dirs: `desktop/frontend/src/sidebarModel.ts`,
  `desktop/frontend/src/sidebarModel.test.ts`,
  `desktop/frontend/src/sidebarHosts.ts`, `desktop/frontend/src/avatar.ts`,
  `desktop/frontend/src/sidebarRows.ts`, `desktop/frontend/src/useSidebar.ts`,
  `desktop/frontend/src/lastKnown.ts`, `desktop/frontend/src/hostFold.ts`,
  `desktop/frontend/src/shell/ProjectTree.tsx` (with the fold props),
  `desktop/frontend/src/shell/HostGroup.tsx`,
  `desktop/frontend/src/shell/ProjectRow.tsx`,
  `desktop/frontend/src/shell/SidebarRow.tsx`,
  `desktop/frontend/src/shell/CheckoutChats.tsx`,
  `desktop/frontend/src/shell/AgentGlyphs.tsx`,
  `desktop/frontend/src/shell/PRBadge.tsx`,
  `desktop/frontend/src/shell/Sidebar.tsx`,
  `desktop/frontend/src/shell/Sidebar.test.tsx`,
  `desktop/frontend/src/App.tsx`,
  `desktop/frontend/src/i18n/parts/projects.ts`,
  `desktop/frontend/src/i18n/parts/rows.ts`,
  `desktop/frontend/src/i18n/en.ts`, `desktop/frontend/src/i18n/es.ts`,
  `desktop/frontend/src/i18n/pt.ts` (F13.1.T2);
  `internal/workspace/local/headactivity.go` (with the `folderHeadAt`
  helper), `internal/workspace/local/prs.go` (filled from F12.1's empty
  type), `internal/workspace/local/overview.go`,
  `internal/workspace/local/overview_test.go`,
  `internal/workspace/local/host.go`, `internal/workspace/daemon/hostopts.go`,
  `internal/workspace/daemon/overview_test.go`, `internal/vcs/prs.go`,
  `desktop/sidebar.go`, `desktop/sidebar_test.go` (F13.1.T1).
  Depends on: F12.2, F12.3, F12.4 (F13.1.T2); F12.1.T2, F12.5 (F13.1.T1).
- **F13.2 — host groups and project rows** (FR-6, FR-7, FR-8, NFR-4):
  `groupProjects` (order, counts, local header, warnings: invalid
  `tasks.json`, missing folder, server offline), `avatar` (initials rules,
  stable hue; tests that `orch`, `my-app`, `fooBar`, `x` give fixed results),
  `hostFold.ts` with tests (corrupt value), the group header (fold, count,
  status dot and Connect kept), the project row (avatar, orch marker with
  text, warning badge with tooltip, hover actions kept), copy. Files/dirs:
  `desktop/frontend/src/sidebarHosts.ts`,
  `desktop/frontend/src/sidebarHosts.test.ts`,
  `desktop/frontend/src/avatar.ts`, `desktop/frontend/src/avatar.test.ts`,
  `desktop/frontend/src/hostFold.ts`, `desktop/frontend/src/hostFold.test.ts`,
  `desktop/frontend/src/shell/HostGroup.tsx`,
  `desktop/frontend/src/shell/ProjectRow.tsx`,
  `desktop/frontend/src/shell/HostGroup.test.tsx`,
  `desktop/frontend/src/i18n/parts/projects.ts`. Depends on: F13.1.
- **F13.3 — checkout row** (FR-9, FR-17, FR-18, FR-12/FR-13 on the checkout
  row, NFR-4): `checkoutRow` (branch, `repo`, busy conversations as glyphs,
  PRs by branch, last activity, idle) with tests (plain git folder on
  `feature/x`, a folder without git, a busy conversation, a fork's `main`
  absent, PR state tooltips); the row (home icon, branch, glyphs, PR badge
  with one-PR open and several-PR menu, time, idle icon and dimming) and the
  conversations list under its chevron; copy. Files/dirs:
  `desktop/frontend/src/sidebarRows.ts`,
  `desktop/frontend/src/sidebarRows.test.ts`,
  `desktop/frontend/src/shell/SidebarRow.tsx`,
  `desktop/frontend/src/shell/SidebarRow.test.tsx`,
  `desktop/frontend/src/shell/CheckoutChats.tsx`,
  `desktop/frontend/src/shell/AgentGlyphs.tsx`,
  `desktop/frontend/src/shell/PRBadge.tsx`,
  `desktop/frontend/src/i18n/parts/rows.ts`. Depends on: F13.1.
- **F13.4 — last-known rows and scale** (NFR-2): `lastKnown.ts` (versioned
  key, guarded parse, `LAST_KNOWN_MAX` with trimming), `useSidebar` starting
  from it and saving at most every 10 s; tests: a relaunch (fresh hook,
  `projects` not loaded) renders the saved rows on first render, a corrupt
  value is ignored, a 10 × 30 synthetic model builds and renders within the
  guard bounds (build and render; the click bound is F14.4's). Files/dirs:
  `desktop/frontend/src/lastKnown.ts`,
  `desktop/frontend/src/lastKnown.test.ts`,
  `desktop/frontend/src/useSidebar.ts`,
  `desktop/frontend/src/useSidebar.test.tsx`,
  `desktop/frontend/src/sidebarScale.test.tsx`. Depends on: F13.1.
- **F13.5 — last movement and pull requests** (FR-12, FR-13 data, NFR-3):
  `headActivity` (logs/HEAD, HEAD fallback, linked worktree git dirs) with
  tests on a real repository; `vcs.ListOpenPRs` for GitHub and GitLab with
  real captures (`testdata/gh/<version>/pr-list-open.json`,
  `testdata/glab/<version>/mr-list-open.json`, fork rows dropped,
  truncation, missing binary → `*CLIError`) using the package's fake
  binaries (`testdata/fakebin/`); `PRLister` (single-flight, 60 s, keep last
  `ok` on failure, provider resolution from `config.yaml` or origin) with a
  test that 60 one-second refreshes cause one listing. Files/dirs:
  `internal/workspace/local/headactivity.go`,
  `internal/workspace/local/headactivity_test.go`,
  `internal/workspace/local/prs.go`, `internal/workspace/local/prs_test.go`,
  `internal/workspace/local/prs_overview_test.go`,
  `internal/vcs/prs.go`, `internal/vcs/prs_test.go`, `internal/vcs/testdata/`
  (gh and glab captures, `testdata/glab/README.md`, fake-binary cases).
  Depends on: F13.1.

### F14 — Rich worktree rows with folding (M3: FR-10..FR-16, FR-19; NFR-1..NFR-5, NFR-7)

- **F14.1 — skeleton**: `buildSidebar` calls a minimal `worktreeRows` (in
  `sidebarRows.ts`) and stub `partitionWorktrees`; stub `withLastKnown`
  (applied in `useSidebar` by F14.5); `ProjectTree` renders worktree rows and
  a bare `HidingRow.tsx` and calls a stub `useRovingRows`; `Sidebar.tsx`
  holds the expanded set and reads dismissals through stub `hidingHint.ts`;
  host header, project, checkout, worktree and hiding rows get the roving
  markup (`data-row`, `tabIndex`, `aria-expanded`, `data-row-toggle`); `SidebarRow` gets `active`, `onOpen`, `onOpenTerminal`;
  `staleHosts.ts` stub; the `Worktrees` list leaves the sidebar
  (`useWorktrees` stays for the task page); `parts/hiding.ts` registered.
  Test that crosses the path: an overview with worktree `T7` on `orch/T7`
  and task `T7` in progress gives a row reading `orch/T7` under its project,
  and clicking it calls `onOpenWorktree` with T7's root. Files/dirs:
  `desktop/frontend/src/sidebarModel.ts`,
  `desktop/frontend/src/sidebarModel.test.ts`,
  `desktop/frontend/src/sidebarRows.ts`,
  `desktop/frontend/src/folding.ts`, `desktop/frontend/src/hidingHint.ts`,
  `desktop/frontend/src/staleHosts.ts` (F14.1.T1);
  `desktop/frontend/src/rovingRows.ts`,
  `desktop/frontend/src/shell/ProjectTree.tsx`,
  `desktop/frontend/src/shell/ProjectTree.worktrees.test.tsx`,
  `desktop/frontend/src/shell/HidingRow.tsx`,
  `desktop/frontend/src/shell/SidebarRow.tsx`,
  `desktop/frontend/src/shell/HostGroup.tsx`,
  `desktop/frontend/src/shell/ProjectRow.tsx`,
  `desktop/frontend/src/shell/Worktrees.tsx`,
  `desktop/frontend/src/shell/Sidebar.tsx`,
  `desktop/frontend/src/shell/Sidebar.test.tsx`, `desktop/frontend/src/App.tsx`,
  `desktop/frontend/src/i18n/parts/hiding.ts`,
  `desktop/frontend/src/i18n/en.ts`, `desktop/frontend/src/i18n/es.ts`,
  `desktop/frontend/src/i18n/pt.ts` (F14.1.T2). Depends on: F13.2, F13.3,
  F13.4, F13.5.
- **F14.2 — task agents and activity on worktree rows** (FR-10, FR-11,
  FR-12, FR-13): `worktreeRows` (task join, working vs question vs stalled,
  busy conversations in the worktree, PRs by branch and the `pr_url`
  stand-in, last activity, idle), running tasks with no worktree on the
  checkout row; tests from the PRD's examples (T7 in progress, a question,
  two days idle, two PRs, a merged PR gone after the next listing); glyph
  visuals for task agents (logo from the task's model, not-animated
  question); copy. Files/dirs: `desktop/frontend/src/sidebarRows.ts`,
  `desktop/frontend/src/sidebarRows.test.ts`,
  `desktop/frontend/src/shell/AgentGlyphs.tsx`,
  `desktop/frontend/src/shell/AgentGlyphs.test.tsx`,
  `desktop/frontend/src/i18n/parts/rows.ts`. Depends on: F14.1.
- **F14.3 — folding and the hiding row** (FR-14, FR-4 with folding):
  `partitionWorktrees` and `hidingHint.ts` (D6) with tests (two active and
  six inactive, ›, ×, a new worktree brings the hint back, a hidden and
  dismissed row matched by search shows); `HidingRow` (› and × with names);
  copy. Files/dirs: `desktop/frontend/src/folding.ts`,
  `desktop/frontend/src/folding.test.ts`,
  `desktop/frontend/src/hidingHint.ts`,
  `desktop/frontend/src/hidingHint.test.ts`,
  `desktop/frontend/src/shell/HidingRow.tsx`,
  `desktop/frontend/src/shell/HidingRow.test.tsx`,
  `desktop/frontend/src/i18n/parts/hiding.ts`. Depends on: F14.1.
- **F14.4 — open, highlight, menu and keyboard** (FR-15, FR-16, NFR-5,
  NFR-4): row click and Enter, context menu (Open, Open terminal, Open pull
  request), active-root highlight with `aria-current`, `useRovingRows`
  (Tab, ↑/↓, →/←, Enter, Shift+F10); tests: one highlighted row after a
  click, the menu's terminal gets the worktree root, arrow navigation across
  host groups, ⌘B/⌘K/⌘O/⌘P/⇧⌘F still reach their handlers; README's
  sidebar section; the 300-row click bound added to F13.4's
  `sidebarScale.test.tsx`. Files/dirs: `desktop/frontend/src/shell/SidebarRow.tsx`,
  `desktop/frontend/src/shell/SidebarRow.test.tsx`,
  `desktop/frontend/src/sidebarScale.test.tsx`,
  `desktop/frontend/src/i18n/parts/worktrees.ts` (F14.4.T1);
  `desktop/frontend/src/rovingRows.ts`,
  `desktop/frontend/src/rovingRows.test.tsx`, `desktop/README.md`
  (F14.4.T2). Depends on: F14.1.
- **F14.5 — remote rows when the server is away** (FR-19): `withLastKnown`
  (offline or not-ok host → its last-known group, `stale`, `since`;
  reconnect → live), `useSidebar` applying it, dimming and the "Last known ·
  <time>" note on the group and its rows; tests: a running task on `devbox`
  shows like a local one, disconnecting keeps the rows dimmed with the note,
  a relaunch with `devbox` offline shows the saved rows, reconnecting
  replaces them. Files/dirs: `desktop/frontend/src/staleHosts.ts`,
  `desktop/frontend/src/staleHosts.test.ts`,
  `desktop/frontend/src/useSidebar.ts`,
  `desktop/frontend/src/useSidebar.stale.test.tsx`,
  `desktop/frontend/src/shell/HostGroup.tsx`,
  `desktop/frontend/src/shell/HostGroup.stale.test.tsx`,
  `desktop/frontend/src/shell/ProjectRow.tsx`,
  `desktop/frontend/src/i18n/parts/projects.ts`. Depends on: F14.1.

Within a phase, the packages after the skeleton own disjoint files. A file
owned by a package in one phase may be owned by another in a later phase
(`Sidebar.tsx`, `sidebarRows.ts`, `SidebarRow.tsx`, `HostGroup.tsx`,
`ProjectRow.tsx`, `AgentGlyphs.tsx`, `useSidebar.ts`, `sidebarScale.test.tsx`,
`parts/rows.ts`, `parts/projects.ts`, `local/prs.go`, `local/overview.go`),
never by two packages of the same phase. Phases are ordered F12 → F13 → F14;
each skeleton task depends on the last task of every earlier-phase package
whose files it edits or whose output it reads, so any two tasks sharing a
file have a dependency path.
