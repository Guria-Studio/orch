---
type: spec
project_id: orch
phase: 13
version: 0.1
depends_on:
  - docs/arch/005-orca-style-sidebar.md
  - docs/prd/005-orca-style-sidebar.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-18
title: Projects by host with checkout rows
---

# F13 — Projects by host with checkout rows

Milestone M2 of `docs/prd/005-orca-style-sidebar.md` (FR-6, FR-7, FR-8,
FR-9, FR-17, FR-18, and FR-12 / FR-13 as far as the checkout row needs them;
NFR-2, NFR-3, NFR-4, NFR-5, NFR-6, NFR-7), built as the architecture
`docs/arch/005-orca-style-sidebar.md` lays it out (components C1 `HeadAt` and
`PRLister`, C2, C10 `groupProjects` / `avatar` / `checkoutRow`, C11
`hostFold.ts` and `lastKnown.ts`, C12; decisions D1, D2, D3, D5, D10, D14;
*PRD tension* "M2 needs M3's indicators"; *Work breakdown* F13). The sidebar's
*Projects* list becomes a tree: host groups ("This Mac" first, then each
server) that fold and remember it, project rows with a stable initials avatar,
an orch marker and a warning badge, and under each project its main checkout
row — branch with a home icon, the busy conversations as agent glyphs, the
open pull requests of that branch, the last activity and an idle state, with
the folder's conversations under its chevron. On the Go side every folder's
overview gains the last movement of its checkout and worktrees (`HeadAt`, two
stats) and the folder's open pull requests, listed at most once a minute per
folder on the host that has it (NFR-3). On launch the tree draws the last
known rows before any read (NFR-2). Worktree rows, folding and the stale-host
view are F14.

Rules every task here follows (the arch's *Interfaces*, `.orch/knowledge/`):

- **Contracts.** The types and signatures of the arch's *Interfaces* are
  fixed in this phase's skeleton (F13.1) and not changed by later packages;
  a package that finds one wrong stops and says so in its PR instead of
  changing it. F12 already fixed `FolderOverview`, `PRSummary`, `OpenPR`,
  `Files.Overview`, `Sidebar.Snapshot` and `Overviews`; no bound signature
  changes in F13, so `desktop/frontend/bindings/` is not regenerated (if a
  task finds it must be, it regenerates with `wails3 generate bindings
  -clean=true -ts -i` from `desktop/` and commits it, never by hand).
- **Join in the page (D1).** Go reports git and forge facts only; tasks and
  conversations are joined in the pure `buildSidebar` steps. No new read of
  task data (NFR-1): nothing here calls `/api/tasks` or the portfolio.
- **Cheap reads (D10, NFR-2).** `HeadAt` is file stats, never a git process.
  A pull request listing never blocks an overview: `PRLister.Summary`
  answers from its cache (NFR-3, D3).
- **Forge CLIs.** `gh` / `glab` run only through `internal/vcs`, with a
  context, `prListTimeout` and the environment the caller passes (the
  daemon's probed login environment, `daemon/hostopts.go`). A missing or
  unauthenticated CLI is a PR state (`no_cli`, `no_auth`), never a failed
  overview. Parsers are tested against real captures; nothing under
  `internal/vcs/testdata/` is hand-written (`testdata/gh/README.md`).
- **View state (D2).** In `localStorage` under `orch.sidebar.*`; every
  reader tolerates a missing, foreign or corrupt value (reads as the
  default) and never throws; every writer swallows a quota error.
- **Accessibility (NFR-4, NFR-5).** Every icon-only control has an
  accessible name and a tooltip; no state is colour alone (the orch marker
  has text, idle has an icon, a warning has a `!` badge, a working agent a
  spinner); every row and header control is a focusable button with a
  visible focus ring. The existing shortcuts ⌘B, ⌘K, ⌘O, ⌘P and ⇧⌘F are not
  touched.
- **Languages (NFR-7).** Every label, tooltip and note in en, es and pt, in
  the part the arch assigns: `parts/projects.ts` (F13.2) and
  `parts/rows.ts` (F13.3). Reused codes (`files.not_added`,
  `remote.offline`, `remote.protocol`, `remote.timeout`, `remote.host.local`)
  are not copied. The typecheck fails on a missing language.
- **No new dependency (NFR-6)**, no list virtualisation (D14).
- **Tests.** Test-first (review checklist rule 24): write the *Done when*
  tests and see each fail against the stub before implementing. Go: no
  `time.Sleep`, an injected clock, git tests on real repositories under
  `t.TempDir()` with an isolated `HOME`. Frontend: pure `src/*.ts` with
  sibling tests; component tests with `// @vitest-environment jsdom`; no
  `setTimeout` waits (fake timers where time matters).

Checks. Root module (F13.1.T1, F13.5): `go test -race ./internal/workspace/...
./internal/vcs/...` and `make lint`. Desktop Go (F13.1.T1): `cd desktop &&
CGO_ENABLED=0 go test -tags purego ./...` and `go vet` for darwin and linux.
Frontend: `cd desktop/frontend && pnpm typecheck && pnpm test`.

No browser E2E package (a Wails window, as in F1–F11): the cross-path tests
of the skeleton (a real `git worktree` through `Sidebar.Snapshot`, a daemon
over a pipe) and the jsdom render tests are the integration tests.

Order: F13.1.T1 (Go, after F12.1.T2 and F12.5.T1, whose files it extends)
and F13.1.T2 (frontend, after the last task of each F12 frontend package)
run in parallel;
then F13.2, F13.3, F13.4 (after F13.1.T2) and F13.5 (after F13.1.T1) run in
parallel, every task of them on files no other F13 task owns.

## F13.1 — Package: skeleton

### F13.1.T1 — Go skeleton: HeadAt and PR summary through the overview, PRLister wired on both hosts

Implements the Go half of the F13.1 skeleton of
docs/arch/005-orca-style-sidebar.md (*Work breakdown* F13.1; *Interfaces* "Go:
seam, wire, local side" — `headActivity`, `PRMinInterval`, `ListPRsFunc`,
`PRListerOptions`, `NewPRLister`, `PRLister.Summary` — and "internal/vcs/prs.go"
— `MaxOpenPRs`, `prListTimeout`, `OpenPR`, `PRList`, `ListOpenPRs`), with the
types F12.1 put in `internal/workspace/types_overview.go` unchanged. Delivers
the wiring of FR-9 / FR-12 / FR-13 data and the place NFR-3 is enforced.

Go, root module. Create `internal/vcs/prs.go` with the declarations exactly
as *Interfaces* spells them; `ListOpenPRs` returns `PRList{}` and nil (F13.5.T2
fills it). Create `internal/workspace/local/headactivity.go` with
`headActivity(gitDir string) time.Time` returning the zero time and a helper
`folderHeadAt(root string) string` that resolves the git dir of a checkout or
a linked worktree and formats `headActivity` as RFC 3339 UTC, `""` for zero
(stub: returns `""`; F13.5.T1 fills both, so overview.go never changes for
it). Fill `internal/workspace/local/prs.go`, which F12.1.T1 created holding
only an empty `type PRLister struct{}` (do not recreate it): give `PRLister`
its fields and add `PRMinInterval`, `ListPRsFunc`, `PRListerOptions`,
`NewPRLister` and `Summary(root, orch)`; the stub keeps one entry per root behind a mutex: the first call for a root
returns `{State: "pending", Open: []}` and then calls `List` synchronously
for that root with `vcs.Config{Provider: "github"}` and `Env`, storing the
result; later calls return that listing as `{State: "ok", Provider:
"github", ReadAt, Open}` (no interval, no goroutine, no provider resolution
— F13.5.T3 replaces the body under the same contract). In
`internal/workspace/local/overview.go` (from F12.1) fill `HeadAt` for the
checkout and each worktree through `folderHeadAt`, and `PRs` through
`Options.PRs.Summary(root, orch)` for a folder that is a git repository;
`{State: "off", Open: []}` when `Options.PRs` is nil or the folder is not a
repository; a refused root keeps only its `ErrorCode`. `Open` is never nil
in JSON (`[]`). In `internal/workspace/local/host.go` pass `Options.PRs`
(declared by F12.1) through to the `Files` it builds. In
`internal/workspace/daemon/hostopts.go` build the daemon's one `PRLister`
with `List: vcs.ListOpenPRs`, `Env` the probed login environment and
`time.Now`, and set it on the host options.

Desktop Go. In `desktop/sidebar.go` (F12.1) give `Sidebar` one `PRLister`
built in its constructor with `vcs.ListOpenPRs`, the app's environment and
`time.Now`, held in an unexported field the tests can replace, and use it
in the `local.Files` the local batch builds. Do not change `Snapshot`'s
signature or `desktop/main.go`.

Done when: these tests pass — `desktop/sidebar_test.go`
`TestSnapshotPRsPendingThenListed`: a real repository folder added locally,
the Sidebar's lister replaced with one whose `List` returns one `OpenPR` on
`main`; the first `Snapshot` reports the folder's `prs.state` `pending` and
the second `ok` with that PR, and the fake was called once;
`TestSnapshotPlainFolderPRsOff`: a folder without git reports `prs.state`
`off`, `headAt` `""` and `open` `[]`;
`internal/workspace/local/overview_test.go`
`TestOverviewPRsOffWithoutLister`: `Options.PRs` nil gives `off` for a git
project; `TestOverviewPRsOnePerFolder`: a project with two task worktrees
calls `Summary` once (a counting `List`);
`internal/workspace/daemon/overview_test.go`
`TestDaemonOverviewHasPRLister`: a loopback daemon on a temp `HOME` answers a
registered git project with `prs.state` `pending` (not `off`), proving the
daemon's lister is wired; the existing overview, sidebar and daemon tests
pass unchanged.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Stubs and wiring along a contract the arch spells out; standard tier, no algorithm yet.
- **Dependencies**: F12.1.T2, F12.5.T1
- **Files**:
  - `internal/vcs/prs.go`
  - `internal/workspace/local/headactivity.go`
  - `internal/workspace/local/prs.go`
  - `internal/workspace/local/overview.go`
  - `internal/workspace/local/overview_test.go`
  - `internal/workspace/local/host.go`
  - `internal/workspace/daemon/hostopts.go`
  - `internal/workspace/daemon/overview_test.go`
  - `desktop/sidebar.go`
  - `desktop/sidebar_test.go`

### F13.1.T2 — Frontend skeleton: the sidebar model, the project tree and its bare components

Implements the frontend half of the F13.1 skeleton of
docs/arch/005-orca-style-sidebar.md (*Work breakdown* F13.1; *Interfaces*
"Frontend contracts" for `src/sidebarModel.ts`, `src/hostFold.ts`,
`src/lastKnown.ts`, `src/useSidebar.ts`, and the component props of
`shell/ProjectTree.tsx` and `shell/SidebarRow.tsx`; C10, C11, C12). Fixes
every type and signature those sections spell; later packages fill bodies
only.

Create `desktop/frontend/src/sidebarModel.ts` with `ACTIVE_WINDOW_MS`,
`Avatar`, `AgentGlyph`, `RowPR`, `SidebarRow`, `ProjectEntry`,
`HostGroupModel`, `SidebarModel`, `Dismissal`, `Dismissals`, `SidebarInput`
exactly as *Interfaces* spells them, and `buildSidebar(input)` composing the
steps: `groupProjects(input)`, then per project `avatar(name)` and
`checkoutRow(w, overview, input)`, with `worktrees: []`, `hidden: []`,
`showHint: false` (F14 fills those), `conversations` the ids of the folder's
conversations newest first, `prState` / `prDetail` from the folder's
overview (`"pending"` when it has none yet). Stubs, each in its own module
with its final signature: `src/sidebarHosts.ts` `groupProjects` — groups
the workspaces with `groupByHost` (`src/hosts.ts:43-54`) using
`input.localLabel`, local first, keeps only projects with an entry in
`input.hits` when it is not null (so F12.4's search keeps working), `warning`
null, `orch` = `w.project !== null`; `src/avatar.ts` `avatar` — the first two
letters upper-cased, hue 0; `src/sidebarRows.ts` `checkoutRow` — key
`checkout:<root>`, branch and `repo` from the overview (`""` / false
without one), no agents, no PRs, `lastAt` `""`, `idle` false. Create
`src/hostFold.ts` and `src/lastKnown.ts` with their final signatures and
keys (`orch.sidebar.foldedHosts`, `orch.sidebar.lastKnown.v1`,
`LAST_KNOWN_MAX`): `readFoldedHosts` returns an empty set, `writeFoldedHosts`
does nothing, `readLastKnown` returns null, `saveLastKnown` does nothing.
Export from `sidebarModel.ts` the warning convention the project row reads:
`warning` holds either a coded message key (`remote.offline`, `files.*`) or
a raw reason text, shown with `codedText(warning, null, warning)`
(`src/coded.ts:17`). Create `src/useSidebar.ts` with `useSidebar(input)`
memoising `buildSidebar` with `now` from a 60 s ticking clock, returning
`{model, fromLastKnown: false}` (F13.4 adds the last-known start and saving).

Components, each a minimal render of its props: `shell/ProjectTree.tsx`
(props of *Interfaces*, plus `foldedHosts: ReadonlySet<string>`,
`foldedProjects: ReadonlySet<string>`, `openCheckouts: ReadonlySet<string>`
and `onToggleCheckout(root)`, the view state the arch leaves to the
skeleton) renders each group with `HostGroup`, each project with
`ProjectRow`, its checkout with `SidebarRow`, and `CheckoutChats` under an
open checkout; `shell/HostGroup.tsx` (`{group, folded, onToggle,
onConnect?}`), `shell/ProjectRow.tsx` (`{project, folded, onToggle,
onNewConversation, onInitOrch}`), `shell/SidebarRow.tsx` (the props of
*Interfaces* plus `prState?` and `prDetail?` for the checkout row's PR
note; each row's root element carries `data-row={row.key}`),
`shell/CheckoutChats.tsx` (`{ids, conversations, chatId, onConversation}`),
`shell/AgentGlyphs.tsx` (`{agents}`), `shell/PRBadge.tsx` (`{prs, state?,
detail?}`). In `shell/Sidebar.tsx` replace `folderRow` and the Projects
list (`Sidebar.tsx:66-149`, `:196-227`) with `ProjectTree` over
`useSidebar(...)`; `Sidebar` holds the folded hosts (initialised from
`readFoldedHosts(localStorage)`, written with `writeFoldedHosts` on each
toggle), the folded projects and the open checkouts (session only), and
passes `expanded` empty and `dismissed` `{}` (F14). Keep the hover actions
"New conversation here" and "Set up orch here" reachable through
`ProjectRow`'s props, the server status dot and Connect through
`HostGroup`'s. In `App.tsx` pass `Sidebar` anything new it needs (the
servers' state, the local label `t("remote.host.local")`). Create
`src/i18n/parts/projects.ts` and `src/i18n/parts/rows.ts` with empty en, es
and pt dictionaries typed as the other parts are, and register both in
`src/i18n/en.ts`, `es.ts`, `pt.ts`.

Done when: these tests pass — `desktop/frontend/src/sidebarModel.test.ts`
`buildSidebar groups a local and a server folder`: one local folder and one
on server `devbox` give two groups, local first, each with its project;
`checkout row carries the overview's branch`: an overview on `develop` gives
the project's checkout row `branch: "develop"`, `repo: true`; `a folder
without an overview` gives branch `""` and prState `pending`; `search hits
filter projects`: hits holding one project root leave only that project;
`desktop/frontend/src/shell/Sidebar.test.tsx` (updated): the tree renders a
"This Mac" group with the project's name and a row reading `develop`;
clicking the checkout row calls `onWorkspace` with the project root;
folding a host hides its projects and calls `writeFoldedHosts`; "New
conversation here" and "Set up orch here" still call their handlers; the
existing Sidebar tests that still apply pass.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Types, stubs and component wiring fixed by the arch's contracts; standard tier.
- **Dependencies**: F12.1.T4, F12.2.T1, F12.3.T1, F12.3.T2, F12.4.T1
- **Files**:
  - `desktop/frontend/src/sidebarModel.ts`
  - `desktop/frontend/src/sidebarModel.test.ts`
  - `desktop/frontend/src/sidebarHosts.ts`
  - `desktop/frontend/src/avatar.ts`
  - `desktop/frontend/src/sidebarRows.ts`
  - `desktop/frontend/src/useSidebar.ts`
  - `desktop/frontend/src/lastKnown.ts`
  - `desktop/frontend/src/hostFold.ts`
  - `desktop/frontend/src/shell/ProjectTree.tsx`
  - `desktop/frontend/src/shell/HostGroup.tsx`
  - `desktop/frontend/src/shell/ProjectRow.tsx`
  - `desktop/frontend/src/shell/SidebarRow.tsx`
  - `desktop/frontend/src/shell/CheckoutChats.tsx`
  - `desktop/frontend/src/shell/AgentGlyphs.tsx`
  - `desktop/frontend/src/shell/PRBadge.tsx`
  - `desktop/frontend/src/shell/Sidebar.tsx`
  - `desktop/frontend/src/shell/Sidebar.test.tsx`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/i18n/parts/projects.ts`
  - `desktop/frontend/src/i18n/parts/rows.ts`
  - `desktop/frontend/src/i18n/en.ts`
  - `desktop/frontend/src/i18n/es.ts`
  - `desktop/frontend/src/i18n/pt.ts`

## F13.2 — Package: host groups and project rows

### F13.2.T1 — groupProjects, avatar and the persisted host fold

Implements `groupProjects` and `avatar` of C10 and `hostFold.ts` of C11 of
docs/arch/005-orca-style-sidebar.md (decisions D2, D5; *Interfaces*
`src/sidebarHosts.ts`, `src/avatar.ts`, `src/hostFold.ts`). Delivers the
model half of FR-6, FR-7 and FR-8.

Replace the stub bodies, keeping the signatures. `groupProjects`: "This
Mac" (`input.localLabel`) first, then servers in the order their first
folder appears in `input.workspaces`; each group's projects in the
workspaces' order, its `label` the server's name from `input.servers`
(`hostLabel`, `src/hosts.ts`), `state` its connection state, and a project
count the header can read (`projects.length`); with `input.hits` not null, a
project appears iff it has an entry, and a group with no project is
dropped. Per project: `orch` = the workspace has a project; `warning`, first
that applies — the host is offline (`remote.offline`), the folder's
overview has an `errorCode` (that code), the workspace has a `reason` not
starting with `no tasks.json` (the reason text verbatim, which names the
invalid file) — else null. `avatar(name)`: initials are the first letters of
the first two words when the name splits into two or more on `-`, `_`, `.`,
space or a lower-to-upper camelCase boundary, else its first two letters,
upper-cased (one letter for a one-letter name); the hue is FNV-1a (32-bit)
of the name modulo the length of a fixed palette of hues each readable with
white text, the palette a constant in `avatar.ts`. `hostFold.ts`:
`readFoldedHosts` parses a JSON array of strings under
`orch.sidebar.foldedHosts`, anything else reads as empty; `writeFoldedHosts`
writes the sorted array; both accept a null storage.

Done when: these tests pass — `desktop/frontend/src/sidebarHosts.test.ts`:
three local folders and two on `devbox` give "This Mac" with 3 projects above
`devbox` with 2 (FR-6's example); two servers keep the order of their first
folder; a server group carries the offline state and each of its projects
the `remote.offline` warning; an invalid `tasks.json` reason is the warning
verbatim; a plain folder's `no tasks.json…` reason gives no warning; an
overview `errorCode` becomes the warning; hits keep only matching projects
and drop an emptied group; `orch` is true for a project and false for a
plain folder; `desktop/frontend/src/avatar.test.ts`: `orch` → `OR`, `my-app`
→ `MA`, `fooBar` → `FB`, `x` → `X`, `some_long.name here` → `SL`; each gives
the same hue on every call and the hue is pinned for `orch` and `my-app` (a
literal in the test, so a change to the hash fails it); every palette hue is
in range; `desktop/frontend/src/hostFold.test.ts`: a written set reads back;
a missing key, `"{"`, `"42"` and `[1,2]` read as empty; a null storage reads
empty and writing to it does not throw; a storage whose `setItem` throws
does not throw.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Small pure functions with many edge cases; standard tier.
- **Dependencies**: F13.1.T2
- **Files**:
  - `desktop/frontend/src/sidebarHosts.ts`
  - `desktop/frontend/src/sidebarHosts.test.ts`
  - `desktop/frontend/src/avatar.ts`
  - `desktop/frontend/src/avatar.test.ts`
  - `desktop/frontend/src/hostFold.ts`
  - `desktop/frontend/src/hostFold.test.ts`

### F13.2.T2 — Host group header and project row

Implements `HostGroup` and `ProjectRow` of C12 of
docs/arch/005-orca-style-sidebar.md (props fixed by F13.1.T2). Delivers the
view of FR-6, FR-7 and FR-8, with NFR-4, NFR-5 and NFR-7.

Fill `shell/HostGroup.tsx`: a header button with a chevron, the group's
label and its project count, `aria-expanded` from `folded`, a tooltip naming
the action (fold / unfold `<host>`); for a server, 002's status dot and
Connect kept as `Sidebar.tsx:250-282` had them (`HostStatus`), the dot with
its state in text for screen readers; the children hidden when folded. Fill
`shell/ProjectRow.tsx`: the avatar (initials on `hsl(<hue> …)`,
`aria-hidden`, the name carries the meaning), the name, for an orch project
a small orch glyph with the accessible text "orch project" and a matching
tooltip (visible without hover, so FR-8's "distinguishable without
hovering" holds), a warning badge (`!` icon, accessible name "Cannot read
this project", tooltip the warning through `codedText`) when `warning` is
set, a chevron that folds the project's rows, and the hover / focus actions
"New conversation here" and, for a plain folder (`canInitOrch`), "Set up
orch here", kept from `Sidebar.tsx:112-140`. Every control is a button with
an accessible name and tooltip and a visible focus ring. Copy (group fold
labels, project count label, orch marker, warning label and the warning
texts that are not reused codes) in en, es and pt in
`src/i18n/parts/projects.ts`.

Done when: these tests pass in
`desktop/frontend/src/shell/HostGroup.test.tsx` (jsdom, hand-built
`HostGroupModel`s): a "This Mac" header reads its label and `3`; clicking
the header calls `onToggle` and `aria-expanded` follows `folded`; a folded
group renders no project; an offline server's header shows the offline dot
with its text and a Connect button that calls `onConnect`; a project row
shows its initials, and an orch project has an element named "orch
project" that a plain folder lacks; a project with a warning has a button
named "Cannot read this project" whose tooltip is the warning text, and a
coded warning (`remote.offline`) shows its translation; "New conversation
here" calls `onNewConversation` and "Set up orch here" shows only for a
folder `canInitOrch` accepts; `pnpm typecheck` passes with every new key in
en, es and pt.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Accessible React components over fixed props; standard tier.
- **Dependencies**: F13.1.T2
- **Files**:
  - `desktop/frontend/src/shell/HostGroup.tsx`
  - `desktop/frontend/src/shell/ProjectRow.tsx`
  - `desktop/frontend/src/shell/HostGroup.test.tsx`
  - `desktop/frontend/src/i18n/parts/projects.ts`

## F13.3 — Package: checkout row

### F13.3.T1 — checkoutRow: branch, conversation agents, PRs by branch, last activity and idle

Implements `checkoutRow` of C10 of docs/arch/005-orca-style-sidebar.md
(decisions D3, D10; *Interfaces* `src/sidebarRows.ts`, types in
`src/sidebarModel.ts`; assumption "A PR matches a row when its head branch
equals the row's branch"). Delivers the model of FR-9, FR-17, FR-18 and of
FR-12 / FR-13 on the checkout row.

Replace the stub body of `checkoutRow(w, o, input)`, keeping its signature.
`branch` and `repo` from `o.checkout` (`""` and false without an overview or
for a folder without git). `agents`: one `AgentGlyph` per busy conversation
whose `root` equals `w.root` — `kind: "chat"`, `brand` from the
conversation's `agentId` (else `agent`) as `brandFor` reads it, `label` its
title, `working: true`, `attention: null`, `conversationId` — in a stable
order (by id). Task agents are not added here (F14.2 adds running tasks with
no worktree). `prs`: the overview's `prs.open` whose `branch` equals the
row's branch, when the branch is not empty, as `RowPR`s with `source:
"forge"`, using `open` whatever `prs.state` says (the lister keeps the last
`ok` listing across a failure); none without an overview. `lastAt`: the
latest of `o.headAt` and the `at` of the last item of each conversation of
the folder (busy or not), as an ISO string, `""` when none is known.
`idle`: no agent and `lastAt` unknown or older than `ACTIVE_WINDOW_MS`
before `input.now`.

Done when: these tests pass in `desktop/frontend/src/sidebarRows.test.ts` —
a plain git folder on `feature/x` gives branch `feature/x`, `repo` true and
no agents (FR-17's example); a folder without git gives branch `""`, `repo`
false, no PRs and no throw; a busy conversation in the folder gives one
working chat glyph and a busy one in another folder gives none (FR-18); a
conversation that is not busy gives no glyph but its last item's `at` sets
`lastAt`; one open PR on the row's branch gives one forge `RowPR` and PRs on
other branches are not counted (a fork's `main` is already dropped in Go,
F13.5.T2, so an overview without it gives `main` no PR); two PRs on the
branch give two; a detached checkout (branch `""`) gets no PR; a listing in
state `error` that kept its `open` still counts them; `headAt` two days old
with no conversation gives idle true (FR-13's "2d" example) and one hour old
gives idle false; a busy conversation keeps the row not idle whatever its
times; no `headAt` and no conversation gives `lastAt` `""` and idle true.

- **Model**: claude/sonnet
- **Estimate**: 2.5h
- **Reason**: A pure join with several sources and edge cases; standard tier.
- **Dependencies**: F13.1.T2
- **Files**:
  - `desktop/frontend/src/sidebarRows.ts`
  - `desktop/frontend/src/sidebarRows.test.ts`

### F13.3.T2 — The row: home icon, agent glyphs, PR badge and note, time, idle, and the conversations list

Implements `SidebarRow`, `AgentGlyphs`, `PRBadge` and `CheckoutChats` of C12
of docs/arch/005-orca-style-sidebar.md for the checkout row (props fixed by
F13.1.T2; decision D3's "shows no count, and … the tooltip says why").
Delivers the view of FR-9, FR-17, FR-18 and of FR-12 / FR-13 on the
checkout row, with NFR-4, NFR-5 and NFR-7.

Fill `shell/SidebarRow.tsx` for a `kind: "checkout"` row: a home icon, the
branch (or a muted "no branch" text for a folder without git or a detached
head, never an error), `AgentGlyphs`, `PRBadge`, the relative time with
`ago(lastAt, now)` (`src/api.ts:180-188`; nothing when `lastAt` is `""`),
and for an idle row an idle icon with an accessible name and the row
dimmed (shape and text, not opacity alone); a chevron button with
`aria-expanded` that calls `onToggle`; the row itself a button that calls
`onOpen`. Keep `data-row`. Fill `shell/AgentGlyphs.tsx`: one glyph per
agent with the agent's logo (`AgentLogo` / `brandFor`,
`shell/AgentPicker.tsx:15`), a spinning ring while `working` (and a
reduced-motion fallback that keeps a static ring), a `!` badge for an
`attention` value, the label as accessible name and tooltip; nothing for no
agents. Fill `shell/PRBadge.tsx`: with PRs, a PR icon and the count as one
button named "N open pull requests"; one PR opens its URL with
`Browser.OpenExternal` (`desktop/browser.go:373`, through the bindings),
several open a menu (`shell/ContextMenu.tsx`) of `#number title` items that
open theirs; with no PRs and a `state` of `off`, `no_cli`, `no_auth`,
`unsupported` or `error`, a small muted "no pull request info" icon whose
tooltip says why (`detail` appended for `no_auth` / `error`); `ok` with no
PR and `pending` show nothing. Fill `shell/CheckoutChats.tsx`: the folder's
conversations as the old folder row's list did (`Sidebar.tsx:116-129`:
title or the untitled fallback, the busy pulse, the active one marked),
choosing one calls `onConversation`. Copy (no branch, idle, the PR count
label, the five PR state reasons, the menu title, agent labels' fallback)
in en, es and pt in `src/i18n/parts/rows.ts`.

Done when: these tests pass in
`desktop/frontend/src/shell/SidebarRow.test.tsx` (jsdom, hand-built rows) —
a checkout row on `develop` shows a home icon and `develop`, and a click
calls `onOpen`; a row with `repo` false shows the "no branch" text; one
working chat glyph renders with its label and the spinning ring, and a
glyph with attention `question` has the `!` badge; a row with no agents
renders no glyph; one PR shows `1` and a click calls
`Browser.OpenExternal` with its URL (mocked binding); two PRs show `2` and
a click lists both titles, choosing one opens it; for each of `off`,
`no_cli`, `no_auth`, `unsupported` and `error` with no PR, the note's
tooltip is that state's text (and `no_auth` includes `detail`), while `ok`
and `pending` render no note; a `lastAt` 30 minutes before `now` reads the
`ago` text; an idle row has the idle icon by name and the dimmed class; the
chevron toggles `aria-expanded` and `CheckoutChats` lists every
conversation of the folder, the choice calling `onConversation`;
`pnpm typecheck` passes with every new key in en, es and pt.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Several small accessible components over fixed props; standard tier.
- **Dependencies**: F13.1.T2
- **Files**:
  - `desktop/frontend/src/shell/SidebarRow.tsx`
  - `desktop/frontend/src/shell/SidebarRow.test.tsx`
  - `desktop/frontend/src/shell/AgentGlyphs.tsx`
  - `desktop/frontend/src/shell/PRBadge.tsx`
  - `desktop/frontend/src/shell/CheckoutChats.tsx`
  - `desktop/frontend/src/i18n/parts/rows.ts`

## F13.4 — Package: last-known rows and scale

### F13.4.T1 — lastKnown, useSidebar from the saved model, and the 10 × 30 scale guard

Implements `lastKnown.ts` of C11 and `useSidebar` of C12 of
docs/arch/005-orca-style-sidebar.md (decisions D2, D14; *Interfaces*
`src/lastKnown.ts`, `src/useSidebar.ts`; *Risks* "Join cost or rendering at
300 rows"). Delivers NFR-2's relaunch and render halves (the click half is
F14.4.T1's).

Replace the stubs in `src/lastKnown.ts`, keeping the signatures and key.
`saveLastKnown` writes `{savedAt, model}` as JSON under
`orch.sidebar.lastKnown.v1`; when the JSON is longer than `LAST_KNOWN_MAX`,
drop `hidden` rows of the projects with the most rows first, then their
`worktrees` rows, until it fits, and if even that does not fit write
nothing; it swallows a quota error. `readLastKnown` returns null for a
missing key, invalid JSON, a value without `savedAt` and `model.groups`
array, or any other shape. In `src/useSidebar.ts`, read the last-known
model synchronously on first render; until a build has loaded projects
(`input.workspaces` non-empty), return that model with `fromLastKnown:
true`; afterwards return the fresh build; save the fresh model with
`saveLastKnown` at most every 10 s (the first fresh build saves at once), not
while still showing the last-known one. `withLastKnown` per host is F14.5;
do not add it.

Then the scale guard: `src/sidebarScale.test.tsx` builds a synthetic input
of 10 projects (local and one server), each with an overview of 30 task
worktrees, 30 in-progress tasks with `last_updated`, and 5 conversations
(2 busy), and asserts that `buildSidebar` over it completes in under 20 ms
(median of 5 runs, after one warm-up) and that the first render of
`ProjectTree` with the built model completes in under 100 ms in jsdom, both
as regression guards that log the measured times. The test also asserts that
the number of rendered `[data-row]` elements equals the number of
`checkout` plus `worktrees` rows in the built model, so it covers 300
worktree rows automatically once F14 fills `worktreeRows` and renders them.
A second case renders a hand-built `SidebarModel` of 10 projects × 30
`worktrees` rows through `ProjectTree` under the same 100 ms bound (time
only: in F13 the tree draws checkout rows; F14.1 makes it draw the 300).
If a bound fails, record the numbers in the PR and stop: D14 says windowing
is then written by hand in `ProjectTree`, which is a contract change to
raise, not to make here. NFR-2's click bound (a row's click handled within
100 ms) is not measured here: F14.4.T1 adds that case to this file once the
300 worktree rows render and open.

Done when: these tests pass — `desktop/frontend/src/lastKnown.test.ts`: a
saved model reads back equal with its `savedAt`; a missing key, `"{"`, `"null"`,
`{"model":{}}` and a wrong version key read as null; an oversized model is
trimmed hidden rows first and the result is under `LAST_KNOWN_MAX`; a model
that cannot fit writes nothing and leaves the previous value; a throwing
`setItem` does not throw; a null storage reads null;
`desktop/frontend/src/useSidebar.test.tsx` (jsdom, fake timers): a relaunch —
a saved model and a fresh hook with workspaces not loaded — returns the saved
rows on the first render with `fromLastKnown` true; once workspaces load it
returns the fresh model; a corrupt saved value starts from an empty model;
two fresh builds 3 s apart save once and a third 10 s later saves again;
`desktop/frontend/src/sidebarScale.test.tsx`: both scale cases within their
bounds, logging the times.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: A guarded storage module, a hook with timing rules and a measured test; standard tier.
- **Dependencies**: F13.1.T2
- **Files**:
  - `desktop/frontend/src/lastKnown.ts`
  - `desktop/frontend/src/lastKnown.test.ts`
  - `desktop/frontend/src/useSidebar.ts`
  - `desktop/frontend/src/useSidebar.test.tsx`
  - `desktop/frontend/src/sidebarScale.test.tsx`

## F13.5 — Package: last movement and pull requests

### F13.5.T1 — headActivity from logs/HEAD, for checkouts and linked worktrees

Implements C1's *Last movement (`HeadAt`)* and decision D10 of
docs/arch/005-orca-style-sidebar.md (*Interfaces* `headActivity`; *Risks*
"`logs/HEAD` missing"). Delivers FR-13's git half (and FR-9's "within the
freshness bound" for a branch switch).

Replace the stub bodies in `internal/workspace/local/headactivity.go`,
keeping the signatures F13.1.T1 declared. `headActivity(gitDir)`: the mtime
of `<gitDir>/logs/HEAD` with `os.Lstat`, else of `<gitDir>/HEAD`, else zero;
no git process, no file read beyond what resolving the git dir needs.
`folderHeadAt(root)`: the git dir is `<root>/.git` when it is a directory;
when `.git` is a file, the path after `gitdir: ` on its first line,
resolved against `root` when relative (a linked worktree's own git dir,
`.git/worktrees/<name>`); no `.git` gives `""`. Format as RFC 3339 in UTC,
`""` for zero.

Done when: these tests pass in
`internal/workspace/local/headactivity_test.go` (real git in `t.TempDir()`
with an isolated `HOME`; times set with `os.Chtimes`, no sleeps) — a commit
makes `headActivity` equal `logs/HEAD`'s mtime; with `logs/HEAD` removed it
falls back to `HEAD`'s mtime; with neither it is zero; a `git checkout -b`
moves it (the branch-switch case); a linked worktree made with `git worktree
add` resolves to `.git/worktrees/<name>` and reports its own time, different
from the main checkout's; a relative `gitdir:` resolves; a folder without
git gives `""`; `Files.Overview` on a project with one task worktree carries
both times as RFC 3339 UTC strings (this checks overview.go's use of
`folderHeadAt` from F13.1.T1).

- **Model**: claude/haiku
- **Estimate**: 1.5h
- **Reason**: Two stats and a gitdir line with clear rules and real-repo tests; cheap tier is enough.
- **Dependencies**: F13.1.T1
- **Files**:
  - `internal/workspace/local/headactivity.go`
  - `internal/workspace/local/headactivity_test.go`

### F13.5.T2 — vcs.ListOpenPRs for GitHub and GitLab, from real captures

Implements C2 of docs/arch/005-orca-style-sidebar.md (*Interfaces*
"internal/vcs/prs.go"; decision D3; *Risks* "`gh` or `glab` not found on a
server"). Delivers the forge half of FR-12 and the single query of NFR-3.

Replace the stub body of `ListOpenPRs(ctx, dir, cfg, env)` in
`internal/vcs/prs.go`, keeping every declaration. GitHub (`cfg.Provider`
`github` or empty): `gh pr list --state open --json
number,url,title,headRefName,isCrossRepository --limit 100` run in `dir`.
GitLab: `glab mr list --output json --per-page 100` run in `dir` with
`GITLAB_HOST=<cfg.Host>` (`gitlab.com` when empty) added to `env`, reading
`iid`, `web_url`, `title`, `source_branch`, `source_project_id`,
`target_project_id`; check the flag spelling with `glab mr list --help` of
the captured version and, if it differs, use what the CLI documents and say
so in the PR. Drop fork rows (`isCrossRepository` true; `source_project_id`
≠ `target_project_id`). `Truncated` when the CLI returned `MaxOpenPRs` rows,
counted before fork rows are dropped. Run with `exec.CommandContext` under
`prListTimeout` (and the caller's `ctx`), with `env` as the process
environment when non-nil (the binary looked up on that environment's
`PATH`, so the daemon's login `PATH` is used), in a helper inside `prs.go`
(do not change `exec.go`'s existing functions). Errors: the binary not found
→ `*CLIError{Reason: "not found in PATH"}`; the listing failed and
`checkAuth` then fails → `*CLIError{Reason: "not authenticated"}` carrying
the last stderr line; any other failure → an error carrying the last stderr
line, truncated to 200 characters. Keep the JSON decoding in two small pure
functions taking the bytes and the limit (`parseGHPRList`,
`parseGLabMRList`) so the tests feed captures.

Captures (real output, nothing hand-written; read
`internal/vcs/testdata/gh/README.md` first and follow it): with the `gh` on
the machine, run `gh pr list -R <a public repository with open pull requests
from forks and from branches, e.g. cli/cli> --state open --json
number,url,title,headRefName,isCrossRepository --limit 8 >
internal/vcs/testdata/gh/<gh version>/pr-list-open.json`, re-running until
the capture holds at least one `isCrossRepository: true` and one `false`
row; add a `## <gh version>/` section (or a row to the existing one) to
`testdata/gh/README.md` with the exact command, the date and why. With
`glab`, run `glab mr list -R <a public GitLab project with open merge
requests from forks, e.g. gitlab-org/cli> --output json --per-page 8 >
internal/vcs/testdata/glab/<glab version>/mr-list-open.json` until it holds
a fork row (`source_project_id` ≠ `target_project_id`) and a same-project
row, and create `internal/vcs/testdata/glab/README.md` in the gh README's
form (what, command, version, date, regeneration). Redact nothing unless a
personal path appears, and say so if you do. In the fake binaries
(`testdata/fakebin/gh`, `testdata/fakebin/glab`) add only new variables:
`FAKE_GH_PRLIST_STDERR` and a `FAKE_GH_PRLIST_FILE` to serve a capture, and
a `mr list` case with `FAKE_GLAB_MRLIST_STDOUT` / `_FILE` / `_EXIT` /
`_STDERR`; existing tests keep passing unchanged.

Done when: these tests pass in `internal/vcs/prs_test.go` —
`parseGHPRList` over the gh capture keeps the same-repository rows with
number, URL, title and head branch, and drops every cross-repository row;
`parseGLabMRList` over the glab capture does the same with `iid`, `web_url`
and `source_branch`, dropping the fork row; with the limit set to the
capture's row count each reports `Truncated` and with 100 it does not; an
empty list (`[]`) gives no PRs; `ListOpenPRs` through `fakebin/gh` serving
the capture returns the parsed list and the fake's log shows exactly one
`gh pr list --state open --json number,url,title,headRefName,isCrossRepository
--limit 100` run in `dir`; through `fakebin/glab` the log shows one `glab mr
list` with `GITLAB_HOST` set to the configured host; with no `gh` on the
given environment's `PATH` it returns a `*CLIError` "not found in PATH"; a
fake `gh` only on the given `env`'s `PATH` (not the test process's) is the
one run; a failed listing with `FAKE_GH_AUTH_EXIT=1` returns a `*CLIError`
"not authenticated", and with auth fine returns a non-`CLIError` error
carrying the stderr's last line; a cancelled context returns promptly with
the context's error.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Two CLI parsers from real captures plus error mapping, following an established package pattern; standard tier.
- **Dependencies**: F13.1.T1
- **Files**:
  - `internal/vcs/prs.go`
  - `internal/vcs/prs_test.go`
  - `internal/vcs/testdata/`

### F13.5.T3 — PRLister: provider resolution, single-flight, 60 s interval, last ok kept

Implements `PRLister` of C1 of docs/arch/005-orca-style-sidebar.md
(*Interfaces* `local/prs.go` and the `Summary` contract below it; decision
D3; *Risks* "Forge latency or rate limits"). Delivers NFR-3 and the cache
half of FR-12.

Replace the stub body of `internal/workspace/local/prs.go`, keeping every
declaration. `Summary(root, orch)` never waits for the forge: the first call
for a root returns `{State: "pending", Open: []}` and starts a refresh; a
refresh starts only when the last one began `PRMinInterval` or more ago
(by `Clock`) and none is in flight for that root (single-flight per root);
it returns the entry as it stands. A refresh, in a goroutine: resolve the
forge — for `orch` true, `config.Load(root)`'s `VCS` (`provider: local` →
`off`; `gitlab` with its host; else GitHub); otherwise origin through
`vcs.DescribeRepo(root)`: `github.com` → GitHub, a host containing `gitlab`
→ GitLab with that host, no origin → `off`, anything else → `unsupported`;
`off` and `unsupported` do not call `List`. Then call `List(ctx, root, cfg,
Env)` and map: success → `ok`, `Provider`, `ReadAt` (RFC 3339 UTC of the
listing's start), `Open` (as `workspace.OpenPR`), `Truncated`; a
`*vcs.CLIError` "not found in PATH" → `no_cli`; "not authenticated" →
`no_auth` with `Detail`; any other error → `error` with `Detail` (≤ 200
characters). A failure keeps the last `ok` listing's `Open`, `ReadAt` and
`Provider`, only `State` and `Detail` change. The cache is memory only,
guarded by a mutex; add an unexported `wait()` the tests call to block until
no refresh is in flight (a `sync.WaitGroup`), so no test sleeps. Run the
package's tests with `-race`.

Done when: these tests pass — `internal/workspace/local/prs_test.go` (a
fake clock, a counting `List`): the first `Summary` is `pending` and, after
`wait()`, the next is `ok` with the fake's PRs; 60 calls one simulated
second apart cause exactly one `List` call, and the call at 60 s starts a
second; while a `List` is blocked in flight, 20 concurrent `Summary` calls
past the interval start no second one; a failure after an `ok` keeps `Open`
and `ReadAt` and sets `error` with the detail; `*vcs.CLIError` not found →
`no_cli`, not authenticated → `no_auth`; an orch project with `vcs.provider:
local` in its `config.yaml` is `off` and `List` is never called; a plain
folder whose origin is `git@github.com:o/r.git` lists as GitHub, one on
`gitlab.example.com` as GitLab with that host, one on `bitbucket.org` is
`unsupported` without a call, one without origin is `off`;
`internal/workspace/local/prs_overview_test.go`
`TestOverviewOneListingPerFolderPerMinute` (NFR-3's acceptance): a real
project with 30 task worktrees made with `git worktree add`, `Files.Overview`
called once per simulated second for 120 s with a counting `List`, causes
exactly 2 listings (at 0 s and 60 s), never more than one in any 60 s
window, whatever the worktree count.

- **Model**: claude/opus
- **Estimate**: 3.5h
- **Reason**: Concurrent cache with single-flight, interval and failure semantics that must hold under -race and enforce NFR-3; premium tier.
- **Dependencies**: F13.1.T1
- **Files**:
  - `internal/workspace/local/prs.go`
  - `internal/workspace/local/prs_test.go`
  - `internal/workspace/local/prs_overview_test.go`
