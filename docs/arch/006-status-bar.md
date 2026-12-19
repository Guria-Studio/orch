---
type: arch
project_id: orch
version: 0.2
depends_on:
  - docs/prd/006-status-bar.md
  - docs/arch/000-discovery.md
  - docs/arch/002-remote-workspace.md
generated_by: orch-arch
generated_at: 2026-12-18
title: Desktop status bar — architecture
---

# Desktop status bar — architecture

**Accepted by the maintainer on 2026-12-18**: D1–D11 and the F15/F16/F17
split as written; the two points left open are closed under *Closed points*.

## Context

The footer is `desktop/frontend/src/shell/StatusBar.tsx`, mounted once at
`App.tsx:874` with the portfolio (`list`, read by `useProjects` every 10 s,
`api.ts:166-176`), the active folder (`activeRoot`, `App.tsx:155-162`) and
the servers reducer fed by the live `server` event (`App.tsx:98-99`). It
renders the task counts, `UpdateNotice`, `PortsButton` or "on server X", and
the project count, in a 24 px row (`--statusbar-h`, `index.css:54`).

Everything the PRD adds is already read somewhere, but each reader is tied to
the place that shows it:

- **Quota and spend** are read by the Usage panel itself
  (`shell/Usage.tsx:121-155`): `Projects.CLIUsage()`, `Projects.UsageSpend()`
  and each local project's `/api/quota`, every 60 s, in a `useEffect` of the
  component. The panel lives in the sidebar (`Sidebar.tsx:232`), and the
  sidebar is unmounted when hidden (`App.tsx:718`), so its poll stops with it.
  Cards are built by pure functions already tested: `buildCards`,
  `mergeQuotas` (`Usage.tsx`), `mergeSpend`, `spendState`, `budgetPct`
  (`usageSpend.ts`), `ranked` (`usageSummary.ts`), `ringColor` (70 % / 90 %,
  `usageRings.ts:16`). Claude's live read is cached Go-side to one request a
  minute whatever the polls (`desktop/usage_claude.go:48`, `claudeLive`).
- **Agents.** `CLIUsage()` already reports, for the seven `knownCLIs`
  (`desktop/usage.go:47-55`), whether each is detected (`detectVia`: PATH,
  install dir or config marker). `ChatService.ConnectedAgents(root)`
  (`desktop/agents.go:23`) answers the same question for a folder on a server
  through its daemon, with the same detection (`internal/workspace/local/agents.go:142-161`).
- **Branch.** `Files.Branch` / `Files.Checkout` (`desktop/gitinfo.go`) serve
  local roots only (`localFiles("")`), while every other `Files` method routes a
  remote root through `router.folder` (`desktop/files.go:64-71`). The daemon
  already answers both (`internal/workspace/daemon/handlers_files.go:83-86`) and
  the remote client already calls them (`internal/workspace/remote/files.go:134-139`).
- **Sessions.** `Servers.Sessions(id)` (`desktop/servers.go:880`) lists a
  server's sessions (`workspace.Session{ID, Kind, Title, Dir, Started}`); the
  list is shown only inside Settings › Servers (`shell/Servers.tsx:218`,
  behind a per-row toggle). Local terminals are tabs (`kind: "terminal"`);
  there is no Go-side list of them and no terminal panel.
- **Preferences** are `Prefs` in `desktop.json` (`desktop/settings.go:17-63`),
  read by `usePrefs` (`shell/prefs.ts`), saved whole by `SetPrefs`.
- **Bundle.** `scripts/chunk-budget.mjs` fails CI when the main entry grows more
  than 10 KB gzipped over its baseline. Settings is lazy; App, Sidebar, Usage
  and StatusBar are in the main entry.

The PRD turns the footer into a summary of all of this. The design's job is
to move the reads out of the components that happen to own them today into
window-wide sources the footer and the existing views share, so the footer
adds items without adding polls.

## Components

### C1 — Usage store (TS, `src/usageStore.ts`, new)

Owns the quota and spend reads the Usage panel does today: `CLIUsage()`,
`UsageSpend()` and each local project's `/api/quota`, merged by the existing
`mergeQuotas`. One store for the window, created like `remoteFolders.ts`
(injected loaders, `useSyncExternalStore`). It polls every 60 s **only while
it has a subscriber**, reads at once when a subscriber arrives and the last
read is older than 60 s, coalesces concurrent `refresh()` calls into one
in-flight read, and re-reads on `USAGE_PREFS_EVENT`. It also holds the
"reveal this CLI" request the footer sends to the panel (FR-6), so a request
made while the sidebar is unmounted is picked up when the panel mounts.
The Usage panel and the footer both subscribe; neither reads by itself.
Serves FR-3, FR-4, FR-6, FR-9, FR-10, FR-15, NFR-1, NFR-2.

### C2 — Footer model (TS, `src/statusBar.ts` and `src/statusBar<Item>.ts`, new, pure)

`statusBar.ts` holds what every item shares (ids, order, priority, level);
each item's logic and labels sit in its own module (`statusBarQuota.ts`,
`statusBarAgents.ts`, `statusBarSpend.ts`, `statusBarServer.ts`,
`statusBarBranch.ts`, `statusBarFit.ts`) so parallel packages never share a
file. Together they turn snapshots into what each item says, with no DOM and no bindings, so it
is tested like `usageSummary.ts`: the item and slot ids, the priority list,
the warning level, the quota segments, the spend summary, the agents found
and missing over `KNOWN_CLIS`, the server item, the terminals count, the
branch label, every accessible label, and `fitItems` (the narrow-window
decision). Reuses `buildCards`, `mergeSpend`, `spendState`, `budgetPct` and
the 70 / 90 thresholds; it does not copy them. Serves FR-2, FR-4, FR-5, FR-7,
FR-10, FR-11, FR-12, FR-13, FR-16, NFR-4.

### C3 — Footer view (TS, `src/shell/StatusBar.tsx` and `src/shell/statusbar/`)

`StatusBar` keeps its place and props and gains the items, each a small
component in `shell/statusbar/` (`QuotaItem`, `AgentsItem`, `SpendItem`,
`ServerItem`, `TerminalsItem`, `BranchItem`, `RefreshButton`, `MoreMenu`).
Items are **presentational**: they take their data and `FooterActions` as
props and call no hook that reads. One `useFooterData` hook
(`shell/statusbar/data.ts`), called once by `StatusBar`, runs every source
(C1's `useUsage`, C4's hooks) with `enabled` from the switches, so the
measuring row below can render the items a second time without a second
read. An item that navigates is a `<button>`, one that does not is text. Every
item has an accessible name from C2 and a `title` tooltip with the same
text. A measuring row (`aria-hidden`, `visibility: hidden`, absolutely
positioned) renders every enabled item once; a `ResizeObserver` on the
footer and on the measuring row feeds widths to `fitItems`, and the items it
drops go to `MoreMenu` (built on `usePopover`). Everything stays in the main
entry (D6). Serves FR-1, FR-2, FR-5, FR-6, FR-7, FR-8, FR-9, FR-10, FR-11,
FR-12, FR-13, FR-16, NFR-4, NFR-6, NFR-7.

### C4 — Footer sources (TS, `src/shell/statusbar/{agents,checkout,sessions}.ts`, new)

The hooks behind the items that are not quota or spend. Each takes `enabled`
and reads nothing when false (FR-15):

- `useHostAgents(root, enabled, refreshKey)`: a local folder (or none) uses
  C1's `CLIUsage` snapshot (`detected`), no extra call; a remote folder calls
  `ChatService.ConnectedAgents(root)` when the folder becomes active, on
  `refreshKey` and on window focus, and keeps the last answer when the server
  is unreachable.
- `useCheckout(root, enabled, refreshKey)`: `Files.Checkout(root)`. Local: on
  folder change, `refreshKey`, window focus and every 60 s. Remote: on folder
  change and `refreshKey` only (FR-13).
- `useSessionCount(serverId, state, enabled, refreshKey)`: `Servers.Sessions(id)`
  when the folder is remote and its server is `connected`: on folder change,
  on each change of that server's state, on `refreshKey`, and every 60 s;
  offline, the last count with its time.
- The local terminal count is not read: C5 passes it, counted from the tabs.

Serves FR-7, FR-9, FR-12, FR-13, FR-15, NFR-1, NFR-7.

### C5 — Window wiring (TS, `App.tsx`, `shell/Sidebar.tsx`, `shell/Usage.tsx`, `shell/RightSidebar.tsx`, `shell/Servers.tsx`)

App gives the footer what it already has and the places to go:

- the local projects' ids for `/api/quota` (moved from `Sidebar.tsx:232` into
  App, set on C1 with `setProjects`);
- the count of local terminal tabs (`everyTab`, kind `terminal`, no
  `remote`);
- `prefs.statusBarOff` and `prefs.spendBudgets`-free C1 data (budgets come
  inside `UsageSpend`);
- the navigation callbacks of the *Interfaces* (`FooterActions`).

The Usage panel stops reading and subscribes to C1; it consumes a pending
reveal on mount and on change (unfold, scroll the row into view, focus it).
RightSidebar gains a `showScm` counter, the twin of `focusSearch`.
Settings › Servers gains a `sessionsRequest` that opens one server's
sessions listing. Serves FR-1, FR-6, FR-8, FR-10, FR-11, FR-12, FR-13.

### C6 — Go: host-routed checkout and the footer preference (`desktop/gitinfo.go`, `desktop/settings.go`, `desktop/statusbar.go`)

`Files.Branch` and `Files.Checkout` route a remote root to its server through
`router.folder`, as `Files.List` does; the local path is unchanged. `Prefs`
gains `StatusBarOff []string`, cleaned by `cleanStatusBarOff` in `SetPrefs`.
No other binding is added (D3, D4). Serves FR-13, FR-14.

### C7 — Settings › Status bar (TS, `shell/SettingsStatusBar.tsx`, new; lazy)

A new Settings section, `statusbar`, after Usage: one switch per switchable
item, saved through the existing `save({ statusBarOff })` path; the window's
`usePrefs.reload` makes it take effect at once. Lives in the lazy Settings
chunk. Serves FR-14.

### C8 — Words (`src/i18n/parts/statusbar.ts`, new)

Every string the footer and C7 add, in `en`, `es`, `pt`, registered in
`i18n/{en,es,pt}.ts`. Numbers, money and durations through the existing
`fmt` helpers. Serves NFR-5.

## Data model

No database change. One preference:

| Field | JSON | Type | Owner | Default |
| --- | --- | --- | --- | --- |
| `Prefs.StatusBarOff` | `statusBarOff` | `[]string` of switch ids | `SetPrefs` | absent = every item on |

Switch ids (`StatusBarSwitch`): `tasks`, `quota`, `agents`, `spend`,
`server`, `terminals`, `branch`, `ports`, `projects`, `refresh`. The update
notice has none. `cleanStatusBarOff` trims, drops blanks and duplicates,
**drops ids it does not know** (D7) and sorts.

Window-only state: C1's snapshot (in memory, never saved); the reveal
request; C4's last answers with their read time.

## Interfaces

### Go bindings (`desktop/`)

```go
// gitinfo.go — changed: a remote root goes to its server (router.folder),
// a local one is served as today. Errors: the router's (unknown or
// unreachable server), then the host's.
func (f *Files) Branch(root string) (string, error)
func (f *Files) Checkout(root string) (Checkout, error) // workspace.Checkout{Branch, Repo, Worktree}

// settings.go — Prefs gains:
StatusBarOff []string `json:"statusBarOff,omitempty"`

// statusbar.go — new.
var statusBarSwitches = []string{"tasks", "quota", "agents", "spend", "server", "terminals", "branch", "ports", "projects", "refresh"}
// cleanStatusBarOff: trimmed, known, unique, sorted; never an error.
func cleanStatusBarOff(ids []string) []string
```

Reused unchanged: `Projects.CLIUsage`, `Projects.UsageSpend`,
`ChatService.ConnectedAgents(root)`, `Servers.Sessions(id)`, the `server`
event. The generated bindings (`desktop/frontend/bindings/`) are regenerated
for `Prefs` in F17.1 only.

### Usage store (`src/usageStore.ts`)

```ts
export type UsageSnapshot = {
  local: CLIUsage[];      // Projects.CLIUsage, as is
  spend: CLISpend[];      // Projects.UsageSpend, as is
  quotas: Quota[];        // mergeQuotas of every project's /api/quota
  readAt: number;         // ms; 0 before the first read
  reading: boolean;       // a read is in flight
};
export type UsageLoaders = {
  cliUsage: () => Promise<CLIUsage[] | null>;
  usageSpend: () => Promise<CLISpend[] | null>;
  quota: (projectId: string) => Promise<Quota[]>; // [] on any failure
};
export type UsageStore = {
  get(): UsageSnapshot;
  subscribe(listener: () => void): () => void; // first subscriber starts the 60 s timer, last one stops it
  setProjects(ids: readonly string[]): void;   // a changed set triggers a read
  refresh(): Promise<void>;                    // coalesced; one in flight at most
  reveal(cli: string): void;                   // FR-6: asks the Usage panel to show this CLI
  pendingReveal(): string | null;
  takeReveal(): string | null;                 // returns and clears
};
export function createUsageStore(load: UsageLoaders, opts?: { every?: number; now?: () => number }): UsageStore;
export const usageStore: UsageStore;
export function useUsage(enabled?: boolean, store?: UsageStore): UsageSnapshot; // enabled=false: no subscription
```

Each loader is caught on its own: one failing keeps the others (as
`Usage.tsx` does today). `USAGE_PREFS_EVENT` calls `refresh()`.

### Footer model (`src/statusBar.ts`, then one module per item)

```ts
// statusBar.ts
export const KNOWN_CLIS = ["claude", "codex", "agy", "opencode", "gemini", "muse", "pi"] as const; // = desktop/usage.go knownCLIs; a test compares
export type StatusBarSwitch = "tasks" | "quota" | "agents" | "spend" | "server" | "terminals" | "branch" | "ports" | "projects" | "refresh";
export type Slot = "running" | "update" | "server" | "quota" | "branch" | "spend" | "ports" | "agents" | "terminals" | "refresh" | "done" | "projects";
export const PRIORITY: readonly Slot[] = ["running", "update", "server", "quota", "branch", "spend", "ports", "agents", "terminals", "refresh", "done", "projects"];
export const ORDER: readonly Slot[];   // left-to-right display order, fixed
export const NEVER_HIDDEN: readonly Slot[] = ["running", "update"];

export type Level = "ok" | "near" | "at";
export const level = (pct: number): Level => (pct >= 90 ? "at" : pct >= 70 ? "near" : "ok");

// statusBarQuota.ts
export type QuotaSegment = {
  cli: string; name: string;
  state: "quota" | "nodata";             // nodata renders "Name —"
  fiveHour: { pct: number; resetsAt: number } | null;
  week: { pct: number; resetsAt: number } | null; // the fullest seven_day* window
  level: Level;                          // of the fuller of the two
  note: string; asOf: string;            // tooltip: the panel's note / read time
};
// From the panel's cards: spend cards and noteCode "usage.no_limits" are left out.
export function quotaSegments(cards: Card[], now: number): QuotaSegment[];

// statusBarSpend.ts
export type SpendSummary = {
  today: number; week: number; currency: string;
  budget: number | null;  // sum of the budgets set; null when none
  level: Level;           // the worst per-CLI budget level
  error: string;          // non-empty when nothing could be read
  revealCli: string;      // the first pay-per-token CLI, for FR-6
};
export function spendSummary(spend: CLISpend[]): SpendSummary | null; // null: no Mode "api" CLI

// statusBarAgents.ts
export function agentsFound(input: { local: CLIUsage[] } | { remote: AgentInfo[] }): { found: string[]; missing: string[] }; // over KNOWN_CLIS

// statusBarServer.ts
export type ServerItem =
  | { kind: "remote"; id: string; name: string; state: "connecting" | "connected" | "reconnecting" | "offline"; reason: string }
  | { kind: "local"; connected: number; total: number };
export function serverItem(activeRoot: string, servers: readonly ServerInfo[]): ServerItem | null; // null: no server configured

export type TerminalsItem = { kind: "local" | "remote"; count: number; asOf: number | null; stale: boolean };
// statusBarBranch.ts
export function branchItem(c: Checkout | null): { branch: string; worktree: boolean } | null; // null: not a repo or unknown

// statusBarFit.ts
export function fitItems(input: {
  widths: Partial<Record<Slot, number>>; // measured, enabled slots only
  quotaCompactWidth: number;             // the fullest segment + "+N"
  available: number; moreWidth: number; gap: number;
}): { shown: Slot[]; hidden: Slot[]; quotaCompact: boolean };

// each item module also exports its label(s): quotaLabel(s, now), spendLabel(s),
// agentsLabel(a), serverLabel(i), terminalsLabel(i), branchLabel(b) — the
// accessible name, also used as the tooltip.
```

`fitItems` drops slots from the end of `PRIORITY` until the rest plus the
"more" button fit, compacting the quota item before dropping it; it never
drops `NEVER_HIDDEN`.

### Footer props and actions (`src/shell/StatusBar.tsx`)

```ts
export type FooterActions = {
  revealUsage(cli: string): void;        // App: setLeftOpen(true); usageStore.reveal(cli)
  openSettings(section: Section): void;  // App: setSection(section); open({ kind: "setup" })
  openServerSessions(serverId: string): void; // App: Settings › Servers with that server's sessions listed
  openTerminal(root: string): void;      // App: lastTerminal.current[root] tab, else a new terminal tab in root
  showSourceControl(root: string): void; // App: setRightOpen(true); bump showScm
  onOpenURL(url: string): void;          // as today (ports)
};
export function StatusBar(props: {
  projects: ProjectTasks[]; root: string; servers?: readonly ServerInfo[];
  localTerminals: number; off: readonly string[]; // prefs.statusBarOff
  actions: FooterActions;
}): JSX.Element;
```

### Wiring props added elsewhere

```ts
// shell/RightSidebar.tsx
showScm?: number;            // each bump switches to the Source Control tab
// shell/Servers.tsx (serversSection)
sessionsRequest?: { server: string; n: number }; // each bump opens that server's sessions listing and scrolls it into view
onSessionsOpened?: () => void;
// shell/prefs.ts
export type Section = /* … */ | "statusbar";
// shell/Usage.tsx
export function Usage(props: { store?: UsageStore }): JSX.Element | null; // projectIds move to App → usageStore.setProjects
```

### Refresh (FR-9)

The footer's `RefreshButton` bumps a `refreshKey` and awaits
`usageStore.refresh()`; C4's hooks re-read on the key. The button is
disabled and shows a spinner while `usageStore.get().reading` or any C4 read
started by that key is in flight. Claude's live read stays limited Go-side.

## Decisions

- **D1 — One usage store shared by the panel and the footer.** Chosen: lift
  the panel's read into a ref-counted window store (C1). Rejected: (a) the
  footer polls `CLIUsage`/`UsageSpend` on its own — doubles every call when
  both are shown (NFR-1) and lets the two drift by up to a minute (FR-3);
  (b) the footer reads the panel's state through a context — the panel is
  unmounted when the sidebar is hidden, which is exactly when the footer
  matters most.
- **D2 — Local agents come from `CLIUsage`, remote ones from
  `ConnectedAgents`.** Chosen: the local answer reuses C1's snapshot (`detected`
  over the seven CLIs, same `detectVia` as the panel); a remote folder asks
  its daemon. Rejected: (a) `InstalledAgents()` for local — an extra read
  with ACP registry lookups for an answer `CLIUsage` already has; (b) a new
  `HostCLIs(root)` binding plus a daemon handler — same answer as
  `ConnectedAgents`, which already runs `detectVia` on the server.
- **D3 — Route the existing `Files.Branch`/`Files.Checkout` to the server.**
  Chosen: the same `router.folder` routing every other `Files` method has;
  the daemon and the remote client already implement both. Rejected: a new
  `Files.FolderCheckout(root)` binding — a second name for the same contract,
  left local-only for no reason. Side effect, accepted: a conversation on a
  server (`Thread.tsx:847`) now shows its branch too.
- **D4 — No session-count binding.** Chosen: count `Servers.Sessions(id)` in
  the window, every kind (terminal and chat), labelled "sessions" with the
  split in the tooltip. Rejected: `Servers.SessionCount(id)` — the list is a
  few short strings per session, and a count binding would be one more
  daemon round trip to maintain for no saving. Local terminals are counted
  from the window's tabs, the only place they exist.
- **D5 — Remote reads are event-driven, local ones ride the 60 s cadence.**
  Chosen: remote branch on folder change and refresh (the maintainer's
  decision), remote agents on folder change, refresh and window focus,
  remote sessions on state change and 60 s while connected. Rejected:
  polling remote agents and branch every 60 s — a server round trip per
  minute per item for values that change by hand.
- **D6 — The footer stays in the main entry.** Chosen: C2, C3, C4 in the
  main bundle, with no new dependency, reusing `usePopover`, `AgentLogo` and
  the usage helpers already there; C7 goes in the lazy Settings chunk.
  Rejected: a lazy chunk for the footer items — the footer is on screen at
  first paint, so a lazy chunk only adds a flash of an empty bar and a
  request, and the code (≈ a few KB gzipped) fits the 10 KB allowance.
  Each phase's PR prints `chunk-budget.mjs`'s figure.
- **D7 — `statusBarOff` drops unknown ids instead of refusing them.**
  Chosen: drop. Rejected: refuse like `cleanUsageOff` — the page saves the
  whole `Prefs`, so a `desktop.json` written by a newer app with one more
  item would make every Settings save fail in an older one.
- **D8 — An off-list, not on-flags.** Chosen: `StatusBarOff []string`, like
  `UsageOff`; a new item is on for everyone without a migration. Rejected: a
  `map[string]bool` of every item — new items would need defaults written
  into old files.
- **D9 — Settings gets a "Status bar" section.** Chosen: its own section
  (`statusbar`), lazy, its own file. Rejected: a group on the General page —
  ten switches would push General's own settings below the fold, and one file
  per section keeps F17's packages off `SettingsGeneral.tsx`.
- **D10 — "Terminal panel" means the folder's last terminal tab.** Chosen:
  show `lastTerminal.current[root]` (already kept by App, `App.tsx:177-180`),
  else open a terminal tab in the folder. Rejected: adding a terminal panel —
  the app has none, and building one is not this PRD (recorded in PRD 0.2,
  FR-12).
- **D11 — Spend's budget is the sum, its colour the worst.** Chosen: the week
  reads against the sum of the budgets set; the level is the worst per-CLI
  level, so one CLI over its own budget is red even under the total.
  Rejected: total against total only — hides the one CLI that is over.

### Assumptions (no alternative worth a decision)

- The narrow-window rule works down to the window's minimum, 900 px
  (`desktop/main.go:103`); FR-16 is accepted at 1024 px.
- The countdown granularity is minutes, so the footer re-renders on C1's
  updates and on C4's answers only: no clock timer (NFR-1).
- The week shown is the fullest `seven_day*` window (Claude's per-model
  weeks included).
- Settings › Usage keeps its own `CLIUsage` call on open; it is not on any
  timer and is out of NFR-1's scope.

## Risks

- **Main-entry budget already spent by other work** (F9's 10 KB allowance is
  shared), *mitigation:* D6's reuse; each F15–F17 package prints the
  `chunk-budget.mjs` figure; if the allowance is gone, the PR moves the
  baseline with its measurement, as the script's header requires.
- **PRD 005 rewrites the sidebar** (`Sidebar.tsx`, branch
  `plan/orca-style-sidebar`), where C5 moves `projectIds` out and the panel
  stays, *mitigation:* F15.1 touches `Sidebar.tsx` only to drop one prop;
  whichever lands second rebases a one-line change.
- **An older orch on a server lacks the Checkout handler**,
  *mitigation:* the remote call errors and `branchItem(null)` hides the item
  (NFR-7); no toast.
- **Measuring widths flickers or loops** (layout → resize → layout),
  *mitigation:* the measuring row is separate from the visible row, widths are
  memoised by content, and `fitItems` is pure and tested on fixed widths.
- **Moving the panel's poll breaks the panel**, *mitigation:* F15.1 moves it
  first with the panel's existing tests kept green (`Usage.test.ts`,
  `Usage.collapsed.test.tsx`) before any footer item reads the store.

## Requirement coverage

| Requirement | Component(s) |
| --- | --- |
| FR-1 | C3, C5 |
| FR-2 | C2, C3 |
| FR-3 | C1, C2 |
| FR-4 | C1, C2 |
| FR-5 | C2, C3 |
| FR-6 | C1, C3, C5 |
| FR-7 | C2, C3, C4 |
| FR-8 | C3, C5 |
| FR-9 | C1, C3, C4 |
| FR-10 | C1, C2, C3, C5 |
| FR-11 | C2, C3, C5 |
| FR-12 | C2, C3, C4, C5 |
| FR-13 | C2, C3, C4, C5, C6 |
| FR-14 | C6, C7 |
| FR-15 | C1, C4, C3 |
| FR-16 | C2, C3 |
| NFR-1 | C1, C4 |
| NFR-2 | C1 (no new endpoint; Claude live stays behind its opt-in) |
| NFR-3 | C3 (D6), C7 lazy |
| NFR-4 | C2, C3 |
| NFR-5 | C8 |
| NFR-6 | C3 |
| NFR-7 | C3, C4 |

## Work breakdown

Phases continue after F14 (F12–F14 are planned on another branch). Each is
one PRD milestone.

### F15 — Quota and agents in the footer (M1: FR-1..FR-9, FR-16)

- **F15.1 — skeleton**: C1 with its tests, the Usage panel moved onto it
  (projectIds set from App, the reveal consumed on mount); C2's types, ids,
  `PRIORITY` and `ORDER` with **every** slot of the PRD (the contract is fixed
  here; F16 fills slots, it does not add them) and `level` (the footer shows
  every item until F15.4); `StatusBar` taking `FooterActions`,
  `localTerminals` and `off`, with `useFooterData` in `shell/statusbar/data.ts`
  and placeholder M1 items (`QuotaItem` rendering the first segment and
  calling `revealUsage`, `AgentsItem`, `RefreshButton`, `FitRow` as a plain
  row) that F15.2–F15.4 fill; `FooterActions` wired in App;
  `i18n/parts/statusbar.ts` with every M1 word, registered. A test crosses the path: a fake store with Codex at 40 % / 12 %
  renders `Codex 40% 5h · 12% wk` in the footer, and activating it unfolds
  the panel on Codex. Files/dirs: `desktop/frontend/src/usageStore.ts`,
  `desktop/frontend/src/usageStore.test.ts`, `desktop/frontend/src/statusBar.ts`,
  `desktop/frontend/src/shell/StatusBar.tsx`, `desktop/frontend/src/shell/Usage.tsx`,
  `desktop/frontend/src/shell/Sidebar.tsx`, `desktop/frontend/src/App.tsx`,
  `desktop/frontend/src/shell/statusbar/{data,agents}.ts` (agents a stub),
  `desktop/frontend/src/shell/statusbar/{QuotaItem,AgentsItem,RefreshButton,FitRow}.tsx`,
  `desktop/frontend/src/i18n/parts/statusbar.ts`, `desktop/frontend/src/i18n/{en,es,pt}.ts`.
- **F15.2 — quota item**: `quotaSegments`, its labels and countdowns, the
  `—` and no-limits cases, the levels, `QuotaItem`. Files/dirs:
  `desktop/frontend/src/statusBarQuota.ts`, `desktop/frontend/src/statusBarQuota.test.ts`,
  `desktop/frontend/src/shell/statusbar/QuotaItem.tsx`. Depends on: F15.1.
- **F15.3 — agents and refresh**: `agentsFound`, `useHostAgents`,
  `AgentsItem` (Settings › Agents), `RefreshButton` and `refreshKey`, and a
  test that reads `desktop/usage.go` and checks `KNOWN_CLIS` matches its
  `knownCLIs`. Files/dirs: `desktop/frontend/src/statusBarAgents.ts`,
  `desktop/frontend/src/statusBarAgents.test.ts`,
  `desktop/frontend/src/shell/statusbar/agents.ts`,
  `desktop/frontend/src/shell/statusbar/{AgentsItem,RefreshButton}.tsx`,
  `desktop/frontend/src/shell/SettingsAgents.tsx` (its refresh also calls
  `usageStore.refresh()`, *Closed points*). Depends on: F15.1.
- **F15.4 — narrow window**: `fitItems`, the measuring row,
  `MoreMenu`, the quota compaction. Files/dirs:
  `desktop/frontend/src/statusBarFit.ts`, `desktop/frontend/src/statusBarFit.test.ts`,
  `desktop/frontend/src/shell/statusbar/{MoreMenu,Measure}.tsx`. Depends on: F15.1.

### F16 — Spend, server, terminals and branch (M2: FR-10..FR-13)

- **F16.1 — skeleton**: C6's routed `Files.Branch`/`Checkout` with a test on
  a remote root through the router's fake host; the `showScm` prop on
  RightSidebar and `sessionsRequest` on Servers; App's `openTerminal`,
  `showSourceControl`, `openServerSessions`; placeholder `SpendItem`,
  `ServerItem` (replacing "on server X"), `TerminalsItem`, `BranchItem` and
  stub `sessions.ts`/`checkout.ts` hooks called from `data.ts`; the M2
  words. (The slots themselves exist since F15.1.)
  Files/dirs: `desktop/gitinfo.go`, `desktop/gitinfo_remote_test.go`,
  `desktop/frontend/src/App.tsx`, `desktop/frontend/src/shell/RightSidebar.tsx`,
  `desktop/frontend/src/shell/Servers.tsx`, `desktop/frontend/src/shell/Settings.tsx`,
  `desktop/frontend/src/statusBar.ts`, `desktop/frontend/src/shell/StatusBar.tsx`.
  Depends on: F15.
- **F16.2 — spend**: `spendSummary`, `SpendItem`. Files/dirs:
  `desktop/frontend/src/statusBarSpend.ts`, `desktop/frontend/src/statusBarSpend.test.ts`,
  `desktop/frontend/src/shell/statusbar/SpendItem.tsx`. Depends on: F16.1.
- **F16.3 — server and terminals**: `serverItem`, `useSessionCount`,
  `ServerItem` (replacing "on server X"), `TerminalsItem`. Files/dirs:
  `desktop/frontend/src/statusBarServer.ts`, `desktop/frontend/src/statusBarServer.test.ts`,
  `desktop/frontend/src/shell/statusbar/{ServerItem,TerminalsItem}.tsx`,
  `desktop/frontend/src/shell/statusbar/sessions.ts`. Depends on: F16.1.
- **F16.4 — branch**: `branchItem`, `useCheckout`, `BranchItem`. Files/dirs:
  `desktop/frontend/src/statusBarBranch.ts`, `desktop/frontend/src/statusBarBranch.test.ts`,
  `desktop/frontend/src/shell/statusbar/BranchItem.tsx`,
  `desktop/frontend/src/shell/statusbar/checkout.ts`. Depends on: F16.1.

### F17 — Per-item switches (M3: FR-14, FR-15)

- **F17.1 — skeleton**: `Prefs.StatusBarOff`, `cleanStatusBarOff` and its
  tests; regenerated bindings; `Section` gains `statusbar`; the nav entry; a
  `SettingsStatusBar` with the whole flat list of switches (cheap enough to
  ship at once) and the footer hiding switched-off items. Files/dirs: `desktop/settings.go`,
  `desktop/statusbar.go`, `desktop/statusbar_test.go`,
  `desktop/frontend/bindings/`, `desktop/frontend/src/shell/prefs.ts`,
  `desktop/frontend/src/shell/Settings.tsx`,
  `desktop/frontend/src/shell/SettingsStatusBar.tsx`. Depends on: F16.
- **F17.2 — no reads when off**: `enabled` threaded from the switches
  through `useFooterData` into `useUsage` and C4's hooks; a test that, with quota,
  spend and agents off and no panel subscribed, no loader is called over
  several fake 60 s ticks. Files/dirs:
  `desktop/frontend/src/shell/statusbar/`, `desktop/frontend/src/shell/StatusBar.tsx`,
  `desktop/frontend/src/shell/StatusBar.off.test.tsx`. Depends on: F17.1.

### Testing strategy (all phases)

Test-first (review checklist rule 24). Pure TS (`statusBar*.ts`,
`usageStore.ts`) with sibling vitest tests and an injected clock; footer
items in jsdom with mocked bindings, as `StatusBar.remote.test.tsx` does;
accessible names asserted in every item test (NFR-4) and in the three
languages for one item (NFR-5). Go: `cleanStatusBarOff` table tests; the
routed checkout through the router's test host. `make lint`, and
`chunk-budget.mjs` in CI (NFR-3). No `time.Sleep`.

## Closed points

Accepted by the maintainer on 2026-12-18 (D1–D11 and the F15/F16/F17 split).
The two points this architecture left open were decided the same day:

- **Settings › Status bar is a flat list** *(maintainer, 2026-12-18)*: one
  switch per item, in the footer's left-to-right order (`ORDER`), no groups
  (F17.1).
- **Settings › Agents' refresh also refreshes the footer** *(maintainer,
  2026-12-18)*: its refresh button calls `usageStore.refresh()` besides its
  own `InstalledAgents()` read, so the footer's local agents (D2), read from
  the shared store, follow at once (F15.3).
