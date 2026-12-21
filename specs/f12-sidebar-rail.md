---
type: spec
project_id: orch
phase: 12
version: 0.1
depends_on:
  - docs/arch/005-orca-style-sidebar.md
  - docs/prd/005-orca-style-sidebar.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-18
title: Icon rail, agents panel and search
---

# F12 — Icon rail, agents panel and search

Milestone M1 of `docs/prd/005-orca-style-sidebar.md` (FR-1..FR-5; NFR-1,
NFR-4, NFR-5, NFR-6, NFR-7), built as `docs/arch/005-orca-style-sidebar.md`
lays it out (components C1 without PRs or `HeadAt`, C3, C4, C5, C6, C7, C8,
C9; decisions D1, D4, D8, D9, D11, D12, D13; *Work breakdown* F12). Navigation
leaves the sidebar's body for an icon rail that ⌘B never hides, with a dot
when a task needs the operator; under the search box one row counts the
agents working and waiting; and the search finds worktrees by branch or task
id on every host, from a new batched per-host folder overview
(`Sidebar.Snapshot`) that M2 and M3 build on. Where the PRD and the arch
differ on FR-5's counters, the arch's D9 wins: green is in-progress and not
stalled; yellow is in-progress and stalled plus blocked with an open
question.

Rules every task here follows (`.orch/knowledge/`, the arch's *Interfaces*):

- **Contracts are fixed by the skeleton.** The Go types of *Interfaces / Go:
  types*, the seam method `Files.Overview`, the bound `Sidebar.Snapshot`, the
  frontend signatures of *Frontend contracts* and the component props are
  written in F12.1 and later packages fill bodies without changing them.
  Bindings are regenerated (`wails3 generate bindings -clean=true -ts -i`
  from `desktop/`, or `go run
  github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0 generate bindings
  -clean=true -ts -i`) and committed with any bound change, never edited.
- **Confinement.** Every overview root is admitted on the side that serves
  it (`local.Admit` / `rootsOf` over the host's `Roots`; the daemon's folder
  registry on a server); a refused root is that entry's `files.not_added`,
  never a failed batch; a task worktree is never a valid root.
- **No new task-data read** (NFR-1): attention and counters come from the
  `ProjectTasks[]` `useProjects` already polls; the snapshot runs on the
  app's 10 s period only while the panel is shown, plus focus and server
  connect (D12).
- **Coded messages.** None new: `files.not_added`, `remote.offline`,
  `remote.protocol`, `remote.timeout` already have en/es/pt text.
- **Copy** in en, es and pt in the i18n part each task names; the
  typecheck fails on a missing translation (NFR-7). Old `shell.sidebar.*`
  navigation keys stay in `parts/shell.ts` (only F12.4 edits that file).
- **Accessibility** (NFR-4, NFR-5): every icon-only control has an
  accessible name and a tooltip; no state by colour alone (a count, a `!`,
  a circle or triangle beside the colour); everything reachable by Tab with a
  visible focus ring; ⌘B, ⌘K, ⌘O, ⌘P and ⇧⌘F keep their behaviour.
- **Tests.** Test-first (review checklist rule 24): write the *Done when*
  tests and see them fail before implementing. No `time.Sleep`, no real
  `setTimeout` waits (vitest fake timers are fine), no wall-clock asserts.
  Git fixtures use a real `git init`, a commit and `git worktree add
  <P>.worktrees/T1 -b orch/T1` with the isolated `HOME` pattern
  (`isolateGit`), `t.TempDir()` resolved with `filepath.EvalSymlinks`.
  Frontend logic lives in pure `src/*.ts` with sibling tests; components
  stay thin; jsdom per file (`// @vitest-environment jsdom`). Component
  tests assert roles and accessible names, not another package's copy.

Checks. Root module: `go test -race ./internal/workspace/...` and `make
lint`. Desktop: `cd desktop && CGO_ENABLED=0 go test -tags purego ./...` and
`CGO_ENABLED=0 GOOS=darwin go vet -tags purego ./...`. Frontend: `cd
desktop/frontend && pnpm typecheck && pnpm test`.

No browser E2E package (a Wails window, as in F1–F11): the desktop's Go tests
over a real repository and a loopback daemon (F12.1.T2, F12.5.T1) are the
integration tests.

Where this spec settles what the arch left open:

- **Quality gets a rail icon.** #889 added a Quality view to the sidebar's
  navigation (`Sidebar.tsx`'s `shell.sidebar.quality` item) at the very
  commit the arch cites. FR-1 asks for one icon per existing top-level view
  and removes every nav item from the body, so the rail has six: Projects,
  Tasks, Quality, Agents, Skills, and Settings at the bottom (PRD 0.3 FR-1,
  arch 0.2 D4, D8 and `RailProps`). `RailProps.view` and `onView` include
  `"quality"`.
- **The skeleton is four tasks** (Go seam, desktop service, frontend
  contracts, shell), a chain, so each stays within one session.
- **`PRLister` exists from F12.1** as an empty placeholder type in
  `internal/workspace/local/prs.go`, so `Options.PRs *PRLister` compiles;
  F13 gives it its body.
- **Attention popover copy** ("N tasks need you", the reasons) lives in
  `parts/agentsPanel.ts` with F12.3, which builds the popover; `parts/rail.ts`
  holds the rail's own tooltips (F12.2).
- **F12.5 owns `desktop/sidebar_remote_test.go`** for its
  `Sidebar.Snapshot`-through-a-daemon tests, so it never shares
  `desktop/sidebar_test.go` with the skeleton.

Order: F12.1.T1 → F12.1.T2 → F12.1.T3 → F12.1.T4; F12.5.T1 after F12.1.T2
(in parallel with T3 and T4); F12.3.T1 after F12.1.T3; F12.2.T1, F12.3.T2
and F12.4.T1 after F12.1.T4, in parallel; F12.6.T1 after F12.2.T1.

## F12.1 — Package: skeleton

### F12.1.T1 — Files.Overview on the seam: types, the local batch, the wire method and server stubs

Implements C1 (admission, checkout and worktrees; no PRs, no `HeadAt` yet),
the wire half of C3 and decision D11 of docs/arch/005-orca-style-sidebar.md,
exactly as *Interfaces / Go: types* and *Go: seam, wire, local side* spell
them.

Create `internal/workspace/types_overview.go` with `FolderOverview`,
`WorktreeOverview`, `PRSummary` and `OpenPR`, JSON tags as written. Add
`Overview(ctx context.Context, roots []string) ([]FolderOverview, error)` to
the `Files` interface in `internal/workspace/workspace.go`. Add
`MethodFilesOverview = "files.Overview"` (`{roots} → FolderOverview[]`) to
`internal/workspace/wire/methods.go`.

In `internal/workspace/local/overview.go`: `const MaxOverviewRoots = 200`
and `func (f Files) Overview(ctx, roots)`. It returns one entry per asked
root, in the asked order. Admission: a root must be one `rootsOf`
(`local/admit.go`) names among projects or others; anything else, a task
worktree included, is an entry with `ErrorCode: "files.not_added"` and
`Params{"root": root}` (`ErrNotAdded`'s code), the other roots still
answered. Checkout: `Files.Checkout`'s logic (`local/gitinfo.go`), no git
process; a folder without git is `Checkout.Repo: false` with no error code
(FR-17). Worktrees: for a root among projects, `Orch: true` and
`ListWorktrees` as `Files.Worktrees` uses it (`local/worktrees.go`), mapped to
`WorktreeOverview{TaskID, Root, Branch, Legacy}`, with `Truncated`; a plain
folder has `Orch: false` and `Worktrees: []`. `HeadAt` is `""` everywhere
(F13). `PRs` is `{State: "off", Open: []}` when `Options.PRs` is nil (always,
in F12). Slices are never nil, so JSON carries `[]`. A per-folder read
failure (a folder that vanished) is that entry's `files.*` code. The call
itself errors only for more than `MaxOverviewRoots` roots (coded
`remote.protocol`) or when `Roots` fails.

In `internal/workspace/local/host.go`, `Options` gains `PRs *PRLister` (nil:
every `PRSummary` is `off`), declared, not wired. Create
`internal/workspace/local/prs.go` holding only `type PRLister struct{}` with a
comment that F13 fills it (`NewPRLister`, `Summary`, `PRMinInterval` come
then).

Stubs for F12.5: `internal/workspace/remote/overview.go` adds `Overview` to
the remote client's `files` type, answering the coded `remote.protocol` with
detail "not implemented"; `internal/workspace/daemon/handlers_overview.go`
declares `func (c *conn) overviewHandlers() map[string]wire.Handler`
registering `wire.MethodFilesOverview` with a handler that answers the same;
`internal/workspace/daemon/handlers.go` adds `c.overviewHandlers()` to the
list of handler parts. No other implementer of `workspace.Files` may be left
uncompiled.

Done when: these tests pass in `internal/workspace/local/overview_test.go`,
with the `Roots` fake `admit_test.go` uses —
`TestOverviewReadsAProjectsCheckoutAndWorktrees` (project P on `main` with
`git worktree add <P>.worktrees/T1 -b orch/T1`: P's checkout branch `main`,
`Repo` true, `Orch` true, one worktree `T1` with its absolute root and branch
`orch/T1`, `HeadAt` "", `PRs.State` "off");
`TestOverviewOfAPlainFolderHasNoWorktrees` (a plain git folder on
`feature/x`: branch `feature/x`, `Orch` false, `Worktrees` empty and
marshalled as `[]`); `TestOverviewOfAFolderWithoutGit` (`Repo` false, no
error code); `TestOverviewRefusesARootNotAdded` (that entry is
`files.not_added` with its root in `Params`, the other entries answered, the
order kept); `TestOverviewRefusesATaskWorktreeAsARoot` (`<P>.worktrees/T1`
asked directly is `files.not_added`); `TestOverviewRefusesTooManyRoots`
(`MaxOverviewRoots`+1 roots is an error coded `remote.protocol`);
`TestOverviewPassesOnTheRootsError`; `TestFolderOverviewJSONShape` (keys
`root`, `checkout`, `headAt`, `orch`, `worktrees`, `truncated`, `prs`;
`errorCode` and `params` omitted when empty). `go test -race
./internal/workspace/...` and `make lint` pass.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Seam extension across types, local side, wire and stubs, reusing existing admission and worktree readers; standard tier.
- **Dependencies**:
- **Files**:
  - `internal/workspace/types_overview.go`
  - `internal/workspace/workspace.go`
  - `internal/workspace/wire/methods.go`
  - `internal/workspace/local/host.go`
  - `internal/workspace/local/prs.go`
  - `internal/workspace/local/overview.go`
  - `internal/workspace/local/overview_test.go`
  - `internal/workspace/remote/overview.go`
  - `internal/workspace/daemon/handlers_overview.go`
  - `internal/workspace/daemon/handlers.go`

### F12.1.T2 — Sidebar.Snapshot: one bound call for every folder on every host

Implements C4 of docs/arch/005-orca-style-sidebar.md, exactly as
*Interfaces / Go: bound service* spells it.

Create `desktop/sidebar.go` with `HostState`, `SidebarSnapshot`, `const
overviewDeadline = 5 * time.Second` and the bound service `Sidebar` with
`func (s *Sidebar) Snapshot(roots []string) SidebarSnapshot` (value-style,
never an error). It:

1. splits roots by host with `router.folder` (`desktop/router.go`): a local
   root goes to one local batch, run on a `local.Files` built over
   `Projects.roots` (as the desktop's other local calls are) with
   `Options.PRs` nil and the app's environment; a remote root's path goes to
   its server's batch. A router refusal with `files.not_added` (a root not
   among that server's `remoteFolders`) is that folder's entry with the code,
   nothing sent; any other router error for a server (`remote.bad_target`,
   `remote.offline` from its client) makes that server's `HostState` not ok
   with that coded error;
2. runs the local batch and each server's batch concurrently, each server
   batch under a context of `overviewDeadline`; a deadline is
   `remote.timeout`; a coded error from the server (`remote.offline`,
   `remote.protocol` — what F12.1.T1's stub answers) is its `HostState`'s
   `ErrorCode` and `Params`;
3. returns `Folders` in the order asked, a not-ok host's folders absent;
   `Hosts` one per distinct host among the asked roots, `"local"` first;
   `At` in RFC 3339 UTC. With no roots, both slices are empty, not nil.

It keeps no state and reads neither tasks nor conversations (D1). For tests,
the per-root host resolution and the deadline are fields defaulting to
`router.folder` and `overviewDeadline`, so a test can hand a server a fake
`workspace.Host`. Register it in `desktop/main.go` beside `files`
(`application.NewService`). Add `FolderOverview`, `WorktreeOverview`,
`PRSummary` and `OpenPR` aliases to `desktop/seam_types.go`. Regenerate and
commit `desktop/frontend/bindings/`.

Done when: these tests pass in `desktop/sidebar_test.go` —
`TestSnapshotReadsLocalFolders` (an orch project P from `copyProject` with
a real `git worktree add <P>.worktrees/T1 -b orch/T1`, a plain added folder
and a folder never added: P's checkout branch, T1's root and branch `orch/T1`,
the plain folder with no worktrees, `files.not_added` for the third, and a
`local` `HostState` that is ok); `TestSnapshotKeepsTheAskedOrder`;
`TestSnapshotRemoteRootNotAddedIsAFolderEntry` (a remote root outside that
server's folders is `files.not_added`, nothing sent to the fake host);
`TestSnapshotServerProtocolErrorIsANotOKHost` (a fake server answering
`remote.protocol`: its `HostState` not ok with that code, its folders absent,
the local ones present); `TestSnapshotServerPastTheDeadlineIsTimeout` (a fake
server blocking until its context ends, with the deadline field set to a few
milliseconds: `remote.timeout`, the local batch still answered);
`TestSnapshotOfNothing` (empty `Folders` and `Hosts`, marshalled as `[]`).
`desktop/frontend/bindings/` holds a `Sidebar` service with `Snapshot`.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Concurrent per-host batching with deadlines over the existing router plus bindings; standard tier.
- **Dependencies**: F12.1.T1
- **Files**:
  - `desktop/sidebar.go`
  - `desktop/sidebar_test.go`
  - `desktop/main.go`
  - `desktop/seam_types.go`
  - `desktop/frontend/bindings/`

### F12.1.T3 — Snapshot hook, attention, counters and search contracts (frontend)

Implements C5 completely and the signatures of C6 and C9 of
docs/arch/005-orca-style-sidebar.md, as *Interfaces / Frontend contracts*
spells them.

Create `desktop/frontend/src/sidebarSnapshot.ts`: `SNAPSHOT_PERIOD_MS =
10_000`, the `Overviews` type, `mergeSnapshot(prev, next)` and
`useSidebarSnapshot(roots, {enabled, connectedKey})`. `mergeSnapshot` is pure
and does not mutate `prev`: for each host whose `HostState` is ok it replaces
that host's entries in `byRoot` with the snapshot's (a root no longer
returned is dropped) and clears its `staleSince`; for a host not ok it keeps
the entries it had and sets `staleSince[host]` to the snapshot's `at`, unless
it was already stale (the first time it stopped answering is kept). A root's
host is `hostOf(root)` (`src/hosts.ts`). The hook calls the generated
`Sidebar.Snapshot` binding once when `enabled` becomes true, every
`SNAPSHOT_PERIOD_MS` while enabled, on window `focus`, and when
`connectedKey` changes (the trigger `App.tsx` uses for `useProjects`); the
latest call wins (a sequence number, as `useWorktrees` does in
`shell/Worktrees.tsx`); nothing is called while disabled.

Create, with their exact signatures and trivial bodies for later packages:
`desktop/frontend/src/attention.ts` (`AttentionReason`, `AttentionItem`,
`needsOperator` → null, `railAttention` → `[]`),
`desktop/frontend/src/agentsPanel.ts` (`AgentCounters`, `agentCounters` →
`{working: 0, waiting: 0}`) and `desktop/frontend/src/sidebarSearch.ts`
(`ProjectHits`, `SearchHits`, `sidebarMatches` → null). F12.3 and F12.4 fill
them.

Done when: these tests pass in
`desktop/frontend/src/sidebarSnapshot.test.ts` — "mergeSnapshot replaces an
ok host's entries", "drops a root an ok host no longer returns", "keeps a
not-ok host's entries and stamps staleSince", "keeps the first staleSince
across failures", "clears staleSince when the host answers again", "does not
mutate prev"; and, with the binding mocked (`vi.mock`) and fake timers, "the
hook reads once when enabled", "reads again after SNAPSHOT_PERIOD_MS", "reads
nothing while disabled", "reads on window focus", "reads when connectedKey
changes", "an older answer arriving after a newer one is ignored". `pnpm
typecheck` passes.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A polling hook with sequencing and a pure merge, plus typed stubs; standard tier.
- **Dependencies**: F12.1.T2
- **Files**:
  - `desktop/frontend/src/sidebarSnapshot.ts`
  - `desktop/frontend/src/sidebarSnapshot.test.ts`
  - `desktop/frontend/src/attention.ts`
  - `desktop/frontend/src/agentsPanel.ts`
  - `desktop/frontend/src/sidebarSearch.ts`

### F12.1.T4 — The rail beside the panel; navigation leaves the sidebar (frontend skeleton)

Implements the wiring of C7 and C8 of docs/arch/005-orca-style-sidebar.md
(*Interfaces / component props*, and the `Sidebar` / `App` paragraph below
them), Quality among the view icons (see the preamble).

Create `desktop/frontend/src/shell/Rail.tsx` with `RailProps` as the arch
spells them — `view: "tasks" | "quality" | "agents" | "skills" |
"settings" | null`, `panelShown`, `onTogglePanel`, `onView(v: "tasks" |
"quality" | "agents" | "skills")`, `onSettings`, `attention`, `onOpenTask` —
rendering bare buttons top to bottom: Projects (`aria-pressed` =
`panelShown`, calls `onTogglePanel`), Tasks, Quality, Agents (in a
`relative` wrapper that also renders `<AttentionButton items={attention}
onOpenTask={onOpenTask} />`), Skills, and Settings at the bottom. Labels come
from the existing `shell.sidebar.*` and `shell.*` keys; styling, tooltips and
`aria-current` are F12.2's. Create stubs
`desktop/frontend/src/shell/AttentionButton.tsx` (`{items, onOpenTask}`:
nothing without items, else one plain button with the count) and
`desktop/frontend/src/shell/AgentsPanel.tsx` (`{counters, onOpen}`: one
plain button showing the two numbers, calling `onOpen`).

In `desktop/frontend/src/App.tsx`: render `Rail` at the window's left edge
outside `leftOpen`, so ⌘B hides only the panel (FR-2); map the active tab to
`view` (`tasks`, `quality`, `agents`, `skills`, the setup tab as
`settings`, else null); `onView` opens what the old nav items opened (the
`onView` handler passed to `Sidebar` today); `onSettings` calls `setup`;
`onTogglePanel` toggles `leftOpen`; `attention` is `railAttention(list)`;
`onOpenTask` opens `{kind: "task", project, task}`. Call
`useSidebarSnapshot` with every shown root (local workspaces and remote
folders), `enabled: leftOpen` and the existing `connectedKey`, and pass the
result to `Sidebar` as `overviews`, with `projects={list}`. Remove the pane
strip's "Show sidebar" button and change its left padding when the panel is
hidden to `max(var(--traffic-lights-w) - var(--rail-w), 0.25rem)` through a
class defined in `index.css`. ⌘B, ⌘K (shows the panel, focuses search), ⌘O,
⌘P and ⇧⌘F keep their handlers.

In `desktop/frontend/src/index.css`: `--rail-w` and that padding class.

In `desktop/frontend/src/shell/Sidebar.tsx`: remove the Tasks, Quality,
Agents and Skills nav items and the footer's Settings button (usage panel
and share badge stay); props lose `running` and `onSetup`, gain `overviews:
Overviews` and `projects: ProjectTasks[]`; render `<AgentsPanel
counters={agentCounters(projects)} onOpen={() => onView("agents")} />` under
the search box. The folder rows and their search are unchanged (F12.4).

Create `desktop/frontend/src/i18n/parts/rail.ts` and
`desktop/frontend/src/i18n/parts/agentsPanel.ts` with empty en, es and pt
dictionaries and register both in `src/i18n/en.ts`, `es.ts` and `pt.ts`.

Done when: `desktop/frontend/src/shell/Rail.test.tsx` passes — "clicking
Agents calls onView('agents')", "clicking Quality calls onView('quality')",
"clicking Projects calls onTogglePanel", "Settings calls onSettings", "the
rail renders with panelShown false"; and
`desktop/frontend/src/shell/Sidebar.test.tsx`, updated, passes — "the body
has no Tasks, Quality, Agents or Skills item", "the footer has no Settings
button", "the agents panel row is a button under the search box" (by role,
not by its text), its existing folder and search cases unchanged. `pnpm
typecheck` and `pnpm test` pass.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: React wiring across App, Sidebar and new shells with prop contract changes; standard tier.
- **Dependencies**: F12.1.T3
- **Files**:
  - `desktop/frontend/src/shell/Rail.tsx`
  - `desktop/frontend/src/shell/Rail.test.tsx`
  - `desktop/frontend/src/shell/AttentionButton.tsx`
  - `desktop/frontend/src/shell/AgentsPanel.tsx`
  - `desktop/frontend/src/shell/Sidebar.tsx`
  - `desktop/frontend/src/shell/Sidebar.test.tsx`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/index.css`
  - `desktop/frontend/src/i18n/parts/rail.ts`
  - `desktop/frontend/src/i18n/parts/agentsPanel.ts`
  - `desktop/frontend/src/i18n/en.ts`
  - `desktop/frontend/src/i18n/es.ts`
  - `desktop/frontend/src/i18n/pt.ts`

## F12.2 — Package: icon rail

### F12.2.T1 — Icon rail: icons, tooltips with shortcuts, current view, drag cell and copy

Implements C7's rail (not the dot) of docs/arch/005-orca-style-sidebar.md;
FR-1, FR-2, NFR-4, NFR-5, with D4 (only existing views, Quality among
them; preamble).

In `desktop/frontend/src/shell/Rail.tsx`, without changing `RailProps`: a
fixed column of `var(--rail-w)`; its first cell a drag region (`drag` class)
of `var(--titlebar-h)` with no control, so the macOS traffic lights sit over
it; then the icons, each a `button` with an accessible name and a tooltip
naming the view and its shortcut when it has one — Projects ⌘B (a
panel-left icon), Tasks ⇧⌘T (ListTodo), Quality (BadgeCheck), Agents (Bot),
Skills (Puzzle) — and Settings ⌘, (Settings) pinned to the bottom; the
Projects button carries `aria-pressed`; the button whose view is `view` has
`aria-current="page"` and the highlight, at most one; every button has a
visible focus ring and Tab reaches them top to bottom. Do not touch
`AttentionButton.tsx` (F12.3) beyond keeping it rendered in the Agents
wrapper. Copy (names and tooltips) in
`desktop/frontend/src/i18n/parts/rail.ts`, en, es and pt, under `rail.*`;
leave the old `shell.sidebar.*` keys where they are. Update the sidebar
paragraph of `desktop/README.md` (navigation now in the rail, ⌘B hides only
the panel, the agents row under the search). Check the layout with the panel
shown and hidden and the traffic lights over the drag cell, and say in the
PR how it was checked (`scripts/ui-dom.py`, `docs/UI-CHECKS.md`, when it
can serve the desktop page; otherwise a screenshot of `wails3 dev`).

Done when: these tests pass in `desktop/frontend/src/shell/Rail.test.tsx`
(with `attention=[]`) — "six buttons, each with an accessible name", "the
Tasks tooltip names ⇧⌘T and the Projects one ⌘B", "the Agents tooltip says
Agents", "only the button of the current view has aria-current=page", "no
button is current when view is null", "Projects' aria-pressed follows
panelShown and a click calls onTogglePanel", "Settings is last and calls
onSettings", "the drag cell holds no button", "the rail still renders every
button with panelShown false"; plus the T4 cases still passing. `pnpm
typecheck` passes with the `rail.*` keys in es and pt.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Accessible UI polish within an existing design system; standard tier.
- **Dependencies**: F12.1.T4
- **Files**:
  - `desktop/frontend/src/shell/Rail.tsx`
  - `desktop/frontend/src/shell/Rail.test.tsx`
  - `desktop/frontend/src/i18n/parts/rail.ts`
  - `desktop/README.md`

## F12.3 — Package: attention and agents panel

### F12.3.T1 — needsOperator, railAttention and agentCounters

Implements C6 of docs/arch/005-orca-style-sidebar.md and decision D9, over
the `ProjectTasks[]` the window already polls (NFR-1); pure, no React, no
bindings, signatures unchanged from F12.1.T3.

In `desktop/frontend/src/attention.ts`: `needsOperator(t)` is `"question"`
when `t.status === "blocked"` and `t.question` is set, `"stalled"` when
`t.status === "in-progress"` and `t.stalled`, else null. `railAttention(projects)`
returns one item per task that needs the operator, reason by precedence
question > stalled > `ci_failing` (`ci_status === "failure"` and status not
`done`, the rule of `src/home.ts`), each with `projectBase: projectBase(p)`
(`src/api.ts`, so a server project carries its `/r/<server>` prefix),
`projectName: p.project_name`, `projectRoot: p.root`, `taskId`, `title` and
`at: t.last_updated`; newest `at` first. In
`desktop/frontend/src/agentsPanel.ts`: `agentCounters(projects)` counts
`working` = in-progress and not stalled, `waiting` = in-progress and stalled
plus blocked with a question, across every project.

Done when: these tests pass — in `desktop/frontend/src/attention.test.ts`:
"needsOperator: blocked with a question is question", "blocked without a
question is null", "in-progress and stalled is stalled", "in-progress and
not stalled is null", "railAttention lists an in-progress task with failing
CI as ci_failing", "a done task with failing CI is not listed", "a question
is listed", "a stalled agent is listed", "a task both stalled and failing CI
is listed once, as stalled", "items are newest first", "a server project's
item carries its /r/ projectBase", "no task needing the operator gives []";
in `desktop/frontend/src/agentsPanel.test.ts`: "three in progress and one
blocked on a question give working 3 and waiting 1" (the PRD's FR-5
example as D9 reads it), "the same task answered (now todo) drops waiting to
0", "a stalled in-progress task counts waiting", "todo, backlog, done and
blocked without a question count nothing", "counts span every project".

- **Model**: claude/haiku
- **Estimate**: 2h
- **Reason**: Fully specified pure functions with the test cases listed; cheap tier is enough.
- **Dependencies**: F12.1.T3
- **Files**:
  - `desktop/frontend/src/attention.ts`
  - `desktop/frontend/src/attention.test.ts`
  - `desktop/frontend/src/agentsPanel.ts`
  - `desktop/frontend/src/agentsPanel.test.ts`

### F12.3.T2 — The attention dot, its popover and the agents panel row

Implements C7's `AttentionButton` and C8 of
docs/arch/005-orca-style-sidebar.md, decision D8; FR-3, FR-5's display,
NFR-4, NFR-5. Props unchanged from F12.1.T4.

`desktop/frontend/src/shell/AttentionButton.tsx`: absent with no items;
otherwise its own focusable button at the corner of the Agents icon's
wrapper (which `Rail` renders `relative`), hit area at least 16 px, showing
the count and a `!` glyph (not colour alone), named "N tasks need you"
(plural). Click or Enter opens a popover (the shell's `usePopover`) listing
each item's project name, task id, title and reason ("Question pending",
"Agent stalled", "CI failing"); each item is a button; ↑/↓ move between
them; Enter or a click calls `onOpenTask(projectBase, taskId)` and closes;
Esc closes and returns focus to the dot.

`desktop/frontend/src/shell/AgentsPanel.tsx`: one button; a filled circle
and "N working", a triangle and "N waiting" (shape plus text); a counter at
zero is hidden; both at zero read "No agents running"; its accessible name
states both counts; a click calls `onOpen`. Copy for both components (the
dot's name, the popover's title and reasons, the counters) in
`desktop/frontend/src/i18n/parts/agentsPanel.ts`, en, es and pt, plurals as
`{one, other}`.

Done when: these tests pass — in
`desktop/frontend/src/shell/AttentionButton.test.tsx`: "renders nothing
without items", "names the count: 2 tasks need you", "a click opens the list
with project, task id, title and reason", "Enter on an item calls onOpenTask
with its projectBase and task id and closes", "Esc closes and focuses the
dot", "arrow keys move between items"; in
`desktop/frontend/src/shell/AgentsPanel.test.tsx`: "shows 3 working and 1
waiting with their shapes", "hides a counter at zero", "both at zero say no
agents are running", "a click calls onOpen", "the accessible name states
both counts". `pnpm typecheck` passes with es and pt.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Keyboard-operable popover and accessible counters; standard tier.
- **Dependencies**: F12.1.T4
- **Files**:
  - `desktop/frontend/src/shell/AttentionButton.tsx`
  - `desktop/frontend/src/shell/AttentionButton.test.tsx`
  - `desktop/frontend/src/shell/AgentsPanel.tsx`
  - `desktop/frontend/src/shell/AgentsPanel.test.tsx`
  - `desktop/frontend/src/i18n/parts/agentsPanel.ts`

## F12.4 — Package: search

### F12.4.T1 — Search over project names, conversations and worktree branches on every host

Implements C9 of docs/arch/005-orca-style-sidebar.md and decision D13; FR-4.
Signature unchanged from F12.1.T3.

In `desktop/frontend/src/sidebarSearch.ts`, `sidebarMatches(query,
workspaces, conversations, overviews)`: null for an empty or blank query;
otherwise, case-insensitive substring matching, a `SearchHits` entry per
project or folder root (local and remote alike) that matched: `self` when
its name matched; `conversations` the ids of its conversations
(`c.projectId === root`) whose title matched, the untitled fallback
(`tr("shell.tab.new_conversation")`, as `folderChats` does) included;
`worktrees` the roots of its overview's worktrees (`overviews.byRoot`) whose
branch or task id matched. A root with no match has no entry.

In `desktop/frontend/src/shell/Sidebar.tsx`: the folder rows filter by the
hits (a folder shows iff it has an entry, or the query is empty) and a
folder with matching conversations shows them unfolded, as today. Pass the
project's overview and its hits to `Worktrees`. In
`desktop/frontend/src/shell/Worktrees.tsx`, the sidebar list takes its rows
from the overview's worktrees (mapped to the `TaskWorktree` its callbacks
take, roots already qualified) instead of its own `Files.Worktrees` read,
filters them by the hits when searching, and unfolds itself when it holds a
match; keep `useWorktrees` exported and unchanged (the task page uses it).
The search box's placeholder names branches ("Search projects, chats,
branches"), in `desktop/frontend/src/i18n/parts/shell.ts`, en, es and pt;
⌘K's handler is untouched. Do not remove other `shell.*` keys.

Done when: these tests pass — in `desktop/frontend/src/sidebarSearch.test.ts`:
"an empty or blank query is null", "a project's name matches self", "an
untitled conversation matches its fallback title", "a branch substring
matches that worktree's root", "a task id matches its worktree", "a remote
project's worktree matches by branch", "a match is case-insensitive", "a
string nothing matches gives an empty map"; in
`desktop/frontend/src/shell/Sidebar.test.tsx`: "typing a branch shows its
project with the worktree list unfolded on that row", "typing a task id does
the same", "typing a project's name shows only that project", "a string
nothing matches shows no folder", "the worktree list renders the overview's
rows without calling Files.Worktrees" (binding mocked, call count 0). `pnpm
typecheck` passes.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Pure matcher plus reworking two existing components' data source; standard tier.
- **Dependencies**: F12.1.T4
- **Files**:
  - `desktop/frontend/src/sidebarSearch.ts`
  - `desktop/frontend/src/sidebarSearch.test.ts`
  - `desktop/frontend/src/shell/Sidebar.tsx`
  - `desktop/frontend/src/shell/Sidebar.test.tsx`
  - `desktop/frontend/src/shell/Worktrees.tsx`
  - `desktop/frontend/src/i18n/parts/shell.ts`

## F12.5 — Package: overview on the server

### F12.5.T1 — files.Overview through the daemon, qualified and confined

Implements C3 of docs/arch/005-orca-style-sidebar.md (FR-4's remote half;
groundwork for FR-19), replacing F12.1.T1's two stubs.

`internal/workspace/daemon/handlers_overview.go`: the `files.Overview`
handler decodes `{roots}` and answers with the daemon host's `local.Files`
`Overview` (the folder registry as `Roots`, so each root is admitted against
the registry; a root outside it is that entry's `files.not_added`); more
than `MaxOverviewRoots` roots is `remote.protocol`.
`internal/workspace/remote/overview.go`: the client's `Overview` calls
`wire.MethodFilesOverview` with the plain paths and qualifies every absolute
path in the answer — each `FolderOverview.Root` and each worktree's `Root` —
with `qualifyPath` (`remote/qualify.go`), as `Worktrees` already does
(`remote/files.go`); add the helper to `qualify.go` if one is needed. A
daemon without the method answers `remote.protocol`, passed on as is. In
`internal/workspace/daemon/confine_test.go`, add `files.Overview` to
`rootMethods`; its refusal is carried in the entry's `errorCode`, so
`refusesRoot` must read it there, as it does for git and search results.

Done when: these tests pass — in
`internal/workspace/remote/overview_test.go`:
`TestOverviewThroughALoopbackDaemon` (a loopback daemon on a `t.TempDir()`
`HOME`, a registered project with a real `git worktree add
<P>.worktrees/T1`: the answer's root and T1's root are `remote://<sid>/…`,
T1's branch `orch/T1`); `TestOverviewOfARootNotRegistered` (that entry is
`files.not_added`, the others answered); in
`internal/workspace/remote/qualify_test.go`: a case qualifying a
`FolderOverview` with worktrees; in
`internal/workspace/daemon/overview_test.go`:
`TestOverviewHandlerAdmitsAgainstTheRegistry` and
`TestOverviewHandlerRefusesTooManyRoots`; the confinement suite in
`confine_test.go` passing with `files.Overview` in `rootMethods` (a forged
worktree and a root outside the registry refused, no canary in the answer);
in `desktop/sidebar_remote_test.go` (with `folderServer`):
`TestSnapshotThroughAServer` (the server's `HostState` ok, its folder's root
and worktree roots qualified) and `TestSnapshotOfADroppedServerIsOffline`
(after the server drops, its `HostState` is `remote.offline`, the local
folders still answered). `go test -race ./internal/workspace/...`, `make
lint` and the desktop's Go tests pass.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Daemon handler, client qualification and confinement table on established patterns; standard tier.
- **Dependencies**: F12.1.T2
- **Files**:
  - `internal/workspace/daemon/handlers_overview.go`
  - `internal/workspace/daemon/overview_test.go`
  - `internal/workspace/daemon/confine_test.go`
  - `internal/workspace/remote/overview.go`
  - `internal/workspace/remote/overview_test.go`
  - `internal/workspace/remote/qualify.go`
  - `internal/workspace/remote/qualify_test.go`
  - `desktop/sidebar_remote_test.go`

## F12.6 — Package: rail polish

### F12.6.T1 — Rail polish: spacing, real tooltips and an obvious panel toggle

Maintainer feedback 2026-12-18 on the rail as it is on develop: the icons
sit too close together, there are no real tooltips, and it is not obvious
what the first icon does (it toggles the panel). Implements C7's rail of
docs/arch/005-orca-style-sidebar.md further; FR-1, FR-2, NFR-4, NFR-5,
NFR-7, plus that feedback. Start from F12.2.T1's work (PR #904, commit
`324e4925`: `git show 324e4925:desktop/frontend/src/shell/Rail.tsx` and
`desktop/frontend/src/i18n/parts/rail.ts`), which already gives each button
36 px (`size-9`) with `gap-1`, hover and focus styles, `aria-current`, a
native `title` with the shortcut ("Projects (⌘B)") and the `PanelLeft`
icon on Projects. Do not change `RailProps`; do not touch
`AttentionButton.tsx` beyond keeping it rendered in the Agents wrapper.

1. **Spacing.** The views group uses `gap-2` (8 px) between buttons; every
   button stays a 36 px hit target (`size-9`); a 1 px divider
   (`role="separator"`, `aria-orientation="horizontal"`, `border-line`)
   separates the views group from the bottom group (Settings), with 8 px
   of space on each side.
2. **Real tooltips.** The desktop frontend has no tooltip primitive
   (`usePopover` in `src/shell/usePopover.ts` is a click popover that closes
   on outside clicks, not a hover tooltip), so write a small one in
   `desktop/frontend/src/shell/RailTooltip.tsx` and use it for every rail
   button in place of the native `title` (remove `title`). It is drawn to the
   right of the rail, vertically centred on its button, in a portal or a
   fixed-position layer so the panel never clips it; it appears 300 ms after
   the pointer enters a button and at once when the button receives
   keyboard focus (`:focus-visible`, i.e. not after a mouse click); it hides
   on pointer leave, blur, Escape and click. Its content is the view's name
   followed by its shortcut in the existing `Kbd` component
   (`src/shell/bits.tsx`) when the view has one (Projects ⌘B, Tasks ⇧⌘T,
   Settings ⌘,). It has `role="tooltip"` and an id, and its button points at
   it with `aria-describedby` while it is shown. No new dependency.
3. **An obvious first button.** The Projects toggle shows its state: while
   the panel is shown it has the `CURRENT` highlight and `aria-pressed="true"`;
   hidden, no highlight and `aria-pressed="false"`. Its accessible name and
   its tooltip say what a click will do: "Hide projects panel" with ⌘B while
   the panel is shown, "Show projects panel" with ⌘B while it is hidden.
   New keys `rail.projects.hide` and `rail.projects.show` in
   `desktop/frontend/src/i18n/parts/rail.ts`, en, es and pt (es "Ocultar
   panel de proyectos" / "Mostrar panel de proyectos", pt "Ocultar painel de
   projetos" / "Mostrar painel de projetos"); the `rail.*.tip` keys that
   carried "(⌘B)"-style shortcuts in the text go, since the shortcut is now
   a `Kbd`, and every view keeps one name key. Check the result by eye with
   the panel shown and hidden and say in the PR how (`scripts/ui-dom.py`
   per `docs/UI-CHECKS.md` when it can serve the desktop page, otherwise a
   screenshot of `wails3 dev`).

Done when: these tests are written first, seen failing, then pass in
`desktop/frontend/src/shell/Rail.test.tsx` (fake timers) — "hovering Tasks
shows no tooltip at 299 ms and a role=tooltip reading Tasks with a ⇧⌘T kbd
at 300 ms"; "focusing Settings with the keyboard shows its tooltip at once,
with a ⌘, kbd, and the button's aria-describedby points at it"; "the
tooltip hides on pointer leave, on blur and on Escape"; "no rail button
has a title attribute"; "with panelShown true, Projects has
aria-pressed=true, the accessible name Hide projects panel and the
highlight; with panelShown false, aria-pressed=false and Show projects
panel; a click calls onTogglePanel"; "the views group's computed row gap is
8px and every rail button is 36 by 36 px (the size-9 class)"; "a separator
sits between Skills and Settings"; and in `src/i18n/i18n.test.ts` (or the
part's own test if the suite has one per part) "rail.projects.hide and
rail.projects.show exist in en, es and pt". F12.2.T1's cases still pass,
updated only where they read `title` (they now read the tooltip). `pnpm
typecheck` passes with the new keys in es and pt. Rail is in the main
entry: the CI budget step `cd desktop/frontend && pnpm build && node
scripts/chunk-budget.mjs` passes, and the PR states the main entry's delta.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Accessible UI polish with a small timed tooltip; standard tier.
- **Dependencies**: F12.2.T1
- **Files**:
  - `desktop/frontend/src/shell/Rail.tsx`
  - `desktop/frontend/src/shell/RailTooltip.tsx`
  - `desktop/frontend/src/shell/Rail.test.tsx`
  - `desktop/frontend/src/i18n/parts/rail.ts`
  - `desktop/frontend/src/i18n/i18n.test.ts`
