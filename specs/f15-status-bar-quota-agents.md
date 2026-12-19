---
type: spec
project_id: orch
phase: 15
version: 0.1
depends_on:
  - docs/prd/006-status-bar.md
  - docs/arch/006-status-bar.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-18
title: Desktop status bar — quota and agents
---

# F15 — Desktop status bar: quota and agents

Milestone M1 of `docs/prd/006-status-bar.md` (FR-1..FR-9, FR-16; NFR-1,
NFR-2, NFR-3, NFR-4, NFR-5, NFR-6, NFR-7), built as
`docs/arch/006-status-bar.md` lays it out (C1, C2, C3, C4, C5, C8; decisions
D1, D2, D5, D6; *Work breakdown* F15). A glance at the footer says how much of
each provider's 5-hour and weekly quota is used and which agent CLIs the
active folder's host has; one click opens the Usage panel on that provider or
Settings › Agents; a refresh button re-reads at once; a narrow window keeps
the footer on one line.

Rules every task here follows (the arch's *Interfaces*):

- **One read for the window (D1, NFR-1).** Quota and spend come only from
  `usageStore` (`src/usageStore.ts`). No component calls
  `Projects.CLIUsage`, `Projects.UsageSpend` or `/api/quota` itself, except
  Settings › Usage, which keeps its own call on open.
- **Items are presentational.** Every item in `src/shell/statusbar/` takes its
  data and `FooterActions` as props and calls no hook that reads. The single
  reader is `useFooterData` (`src/shell/statusbar/data.ts`), called once by
  `StatusBar`; the measuring row renders items again without reading again.
- **Same thresholds as the panel.** Warning levels come from `level()` in
  `src/statusBar.ts` (amber from 70 %, red from 90 %, as `ringColor`); a level
  is always in the accessible name too ("near limit", "at limit"), never told
  by colour alone (FR-5, NFR-4).
- **No new network call (NFR-2).** Claude's live read stays behind
  `Prefs.ClaudeLiveUsage` and the Go-side once-a-minute limit
  (`desktop/usage_claude.go`); nothing here changes Go.
- **No new dependency (D6, NFR-3).** Reuse `usePopover`, `AgentLogo`,
  `buildCards`, `mergeQuotas`, `mergeSpend`, `ranked`, `until`, `fmt`. The
  footer stays in the main entry; `scripts/chunk-budget.mjs`'s figure goes in
  each PR's description.
- **Words** in en, es and pt in `src/i18n/parts/statusbar.ts`, all added by
  F15.1.T2; later tasks only use them. Numbers and durations through `fmt`.
- **Tests.** Test-first (review checklist rule 24): each task's tests are
  written and seen failing before the code. vitest with jsdom for components,
  mocked bindings as `src/shell/StatusBar.remote.test.tsx` does, fake timers
  (`vi.useFakeTimers`) for every 60 s cadence, never real waits. Every item
  test asserts its accessible name (NFR-4).

Checks. Frontend: `cd desktop/frontend && pnpm typecheck && pnpm test &&
pnpm lint`. Desktop Go is untouched in this phase.

No browser E2E package (a Wails window, as in F1–F11).

Order: F15.1.T1, then F15.1.T2; then F15.2, F15.3 and F15.4 in parallel.

## F15.1 — Package: skeleton

### F15.1.T1 — The shared usage store and the Usage panel on it

Create `src/usageStore.ts` exactly as the arch's *Interfaces › Usage store*
fixes it (C1, D1): `createUsageStore(loaders, { every, now })`, the window's
`usageStore` built on `Projects.CLIUsage`, `Projects.UsageSpend` and each
project's `/api/quota` (the fetch `shell/Usage.tsx:136-141` does today, `[]`
on any failure), and `useUsage(enabled, store)` on `useSyncExternalStore`.
The store polls every 60 s only while it has a subscriber, reads at once
when the first subscriber arrives and the last read is older than 60 s,
coalesces concurrent `refresh()` calls into one in-flight read, re-reads on
`USAGE_PREFS_EVENT`, re-reads when `setProjects` receives a different set,
and catches each loader on its own. It also holds the reveal request:
`reveal(cli)`, `pendingReveal()`, `takeReveal()`.

Move the Usage panel onto it: `Usage` no longer reads; it subscribes with
`useUsage()`, builds its cards from the snapshot with the existing
`buildCards`/`mergeQuotas`/`mergeSpend`, and on mount and on each change
takes a pending reveal: unfold, scroll that CLI's row into view and focus it
(FR-6). The local projects' ids move from `Sidebar.tsx:232` to App, which
calls `usageStore.setProjects` with them (C5). The panel looks and behaves as
before. FR-3, FR-6 groundwork, FR-9 groundwork, NFR-1, NFR-2; D1.

Done when: these tests pass —
in `src/usageStore.test.ts`: with no subscriber no loader is called over
three fake 60 s ticks; the first subscriber triggers one read; a second
subscriber within 60 s triggers none; reads repeat every 60 s while
subscribed and stop after the last unsubscribe; two `refresh()` calls in
flight together call each loader once; `cliUsage` rejecting still delivers
`spend` and `quotas`; `setProjects(["a"])` then `setProjects(["a"])` reads
once, `setProjects(["a","b"])` reads again and calls `quota` for both;
dispatching `USAGE_PREFS_EVENT` reads; `reveal("codex")` makes
`pendingReveal()` return `"codex"` and `takeReveal()` returns it once, then
`null`.
In `src/shell/Usage.reveal.test.tsx`: a folded panel on a fake store with a
pending reveal of `codex` unfolds, focuses Codex's row and clears the
request; a panel mounted after the reveal was made does the same.
The existing `src/shell/Usage.test.ts` and `src/shell/Usage.collapsed.test.tsx`
pass unchanged.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: A refactor of a live poll into a ref-counted store with timer semantics; standard tier with clear contracts.
- **Dependencies**:
- **Files**:
  - `desktop/frontend/src/usageStore.ts`
  - `desktop/frontend/src/usageStore.test.ts`
  - `desktop/frontend/src/shell/Usage.tsx`
  - `desktop/frontend/src/shell/Usage.reveal.test.tsx`
  - `desktop/frontend/src/shell/Sidebar.tsx`
  - `desktop/frontend/src/App.tsx`

### F15.1.T2 — Footer skeleton: slots, actions and the first quota segment end to end

Wire the footer's thin path (C2, C3, C5, C8). In `src/statusBar.ts`:
`KNOWN_CLIS`, `StatusBarSwitch`, `Slot`, `ORDER`, `PRIORITY` and
`NEVER_HIDDEN` with **every** slot of the arch's *Interfaces › Footer model*
(the M2 slots included: they render nothing until F16), and `level()`.
`StatusBar` gets the arch's props (`projects`, `root`, `servers`,
`localTerminals`, `off`, `actions: FooterActions`) and keeps today's items
(running with its dot, blocked when above zero, done, `UpdateNotice`, ports or
"on server X", project count) exactly as they render now (FR-1). It holds
`refreshKey` and a `refresh()` that bumps it and awaits
`usageStore.refresh()`. It calls `useFooterData({ root, servers, off,
refreshKey })` once — `src/shell/statusbar/data.ts`, returning the usage
snapshot, the cards (`buildCards` + `mergeSpend`) and `useHostAgents`'s answer
— and lays the items out through `FitRow`.

Create the M1 items as placeholders with their final props, which F15.2–F15.4
fill without touching this file: `QuotaItem({ cards, now, compact, actions })`
renders the first card with windows as `<Name> <pct>% 5h · <pct>% wk` and
calls `actions.revealUsage(cli)` on click; `AgentsItem({ agents, actions })`
renders nothing; `RefreshButton({ onRefresh, busy })` is a plain button;
`FitRow({ items })` renders every item in `ORDER` in one row;
`src/shell/statusbar/agents.ts` exports `useHostAgents(root, enabled,
refreshKey, local)` returning `null`.

In App build `FooterActions` (arch *Interfaces*): `revealUsage` sets the left
sidebar open and calls `usageStore.reveal(cli)`; `openSettings(section)` sets
the section and opens the Settings tab; the M2 actions are no-ops that F16.1.T2
replaces; pass `localTerminals` (terminal tabs without `remote`) and
`off={[]}` (the preference arrives in F17).

Add `src/i18n/parts/statusbar.ts` with every M1 word in en, es and pt —
the `5h`/`wk` abbreviations (es and pt `sem`), "—", "resets in {time}",
"near limit", "at limit", "{count} not found", "{name} not found", "Refresh",
"Refreshing", "More", the quota and agents accessible-name templates — and
register it in `src/i18n/{en,es,pt}.ts`. FR-1, FR-2 (placeholder), FR-6,
NFR-5; D6.

Done when: these tests pass —
in `src/statusBar.test.ts`: `level` is `ok` at 69, `near` at 70 and 89, `at`
at 90; `ORDER` and `PRIORITY` each hold every `Slot` exactly once;
`PRIORITY` starts with `running`, `update`; `NEVER_HIDDEN` is
`["running","update"]`.
In `src/shell/StatusBar.test.tsx`: with a fake store whose Codex card has
`five_hour` 0.40 and `seven_day` 0.12, the footer shows
`Codex 40% 5h · 12% wk`; activating it (click and Enter) calls
`actions.revealUsage("codex")`; running, blocked, done and the project count
render as before for a two-project portfolio; pressing refresh calls the
store's `refresh` once.
In `src/i18n/i18n.test.ts` (the existing key-parity test): es and pt have
every `statusbar.*` key en has.
The existing `src/shell/StatusBar.remote.test.tsx` passes.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Wiring across App, the footer and i18n with fixed contracts; standard tier.
- **Dependencies**: F15.1.T1
- **Files**:
  - `desktop/frontend/src/statusBar.ts`
  - `desktop/frontend/src/statusBar.test.ts`
  - `desktop/frontend/src/shell/StatusBar.tsx`
  - `desktop/frontend/src/shell/StatusBar.test.tsx`
  - `desktop/frontend/src/shell/StatusBar.remote.test.tsx`
  - `desktop/frontend/src/shell/statusbar/data.ts`
  - `desktop/frontend/src/shell/statusbar/agents.ts`
  - `desktop/frontend/src/shell/statusbar/QuotaItem.tsx`
  - `desktop/frontend/src/shell/statusbar/AgentsItem.tsx`
  - `desktop/frontend/src/shell/statusbar/RefreshButton.tsx`
  - `desktop/frontend/src/shell/statusbar/FitRow.tsx`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/i18n/parts/statusbar.ts`
  - `desktop/frontend/src/i18n/en.ts`
  - `desktop/frontend/src/i18n/es.ts`
  - `desktop/frontend/src/i18n/pt.ts`
  - `desktop/frontend/src/i18n/i18n.test.ts`

## F15.2 — Package: quota

### F15.2.T1 — Quota segments and the quota item

Implement `quotaSegments(cards, now)` and `quotaLabel(segment, now)` in
`src/statusBarQuota.ts` (arch *Interfaces › Footer model*) and make
`QuotaItem` render them. One segment per card that has quota or is waiting
for its first reading, ordered as the panel ranks them (`ranked`, fullest
first): `fiveHour` from `five_hour`, `week` from the fullest `seven_day*`
window, a window past its reset read as 0 (as `buildCards` does), `level`
from the fuller of the two. A card with no windows and a `noteCode` other
than `usage.no_limits` is `state: "nodata"` and renders `<Name> —` with the
panel's note as tooltip; a no-limits card and a spend card are left out; a
CLI switched off in Settings › Usage is already absent from the cards
(FR-4). Each segment is a button whose accessible name and `title` give both
percentages, both reset countdowns (`until`, e.g. "resets in 2h 10m",
"resets in 4d 8h"), the level words, the source and the read time; amber or
red text for `near`/`at`. Activating a segment calls
`actions.revealUsage(cli)`. With `compact`, the item shows only the first
segment plus "+N" for the others (FR-16's compaction). No segment: the item
renders nothing. FR-2, FR-3, FR-4, FR-5, FR-6, NFR-4, NFR-5.

Done when: these tests pass —
in `src/statusBarQuota.test.ts`: a Codex card with `five_hour` 0.4 and
`seven_day` 0.12 gives `Codex 40% 5h · 12% wk`; a card with only
`seven_day` gives the week alone; a Claude card with no windows and
`noteCode` `usage.during_run` gives `state: "nodata"`; a Gemini card with
`usage.no_limits` and a spend card give no segment; with `seven_day` 0.3 and
`seven_day_opus` 0.8 the week is 80; a window whose `resets_at` is past reads
0; level is `at` when either window is ≥ 90; two segments come fullest first;
the label of a 91 % 5-hour window contains "at limit" and "resets in 2h 10m"
for a reset 130 minutes ahead; the es label uses `sem`.
In `src/shell/statusbar/QuotaItem.test.tsx`: three cards render three
buttons with their accessible names; `compact` renders the fullest one and
"+2"; Enter on a segment calls `revealUsage` with its CLI; a red segment has
"at limit" in its accessible name; no card renders nothing.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Pure model plus one presentational component; standard tier.
- **Dependencies**: F15.1.T2
- **Files**:
  - `desktop/frontend/src/statusBarQuota.ts`
  - `desktop/frontend/src/statusBarQuota.test.ts`
  - `desktop/frontend/src/shell/statusbar/QuotaItem.tsx`
  - `desktop/frontend/src/shell/statusbar/QuotaItem.test.tsx`

## F15.3 — Package: agents

### F15.3.T1 — Agents item and the refresh button

Implement `agentsFound` and `agentsLabel` in `src/statusBarAgents.ts` over
`KNOWN_CLIS` (all seven, whatever the project's router, FR-7): from a local
`CLIUsage[]` a CLI is found when `detected` (switched off in Settings › Usage
still counts as found); from a remote `AgentInfo[]` when listed with that
`cli` (rows with `cli: ""`, the project's unknown `acp.agents`, are ignored).
Fill `useHostAgents(root, enabled, refreshKey, local)` in
`src/shell/statusbar/agents.ts` (C4, D2, D5): a local folder (or none) derives
the answer from `local` with no call; a remote folder calls
`ChatService.ConnectedAgents(root)` when the folder becomes active, when
`refreshKey` changes and on the window's `focus` event, keeps the last answer
when the call fails and shows no toast (NFR-7); `enabled` false makes no
call.

`AgentsItem` renders an `AgentLogo` per found CLI (the agent's name as its
accessible name) and "N not found" with a tooltip naming each missing one
("OpenCode not found"); the whole item is a button that calls
`actions.openSettings("agents")` (FR-8). `RefreshButton` gets its final
look: a `RefreshCw` icon button named "Refresh", `aria-busy` and disabled
while `busy`, spinning while busy (FR-9). Settings › Agents' own refresh
button also calls `usageStore.refresh()` (arch *Closed points*). FR-7, FR-8,
FR-9, NFR-4, NFR-7; D2, D5.

Done when: these tests pass —
in `src/statusBarAgents.test.ts`: local usage with claude and codex
detected gives found `[claude, codex]` and five missing; a detected CLI with
`off: true` is found; a remote list with only `opencode` (plus a row with
`cli: ""`) gives found `[opencode]` and six missing; `KNOWN_CLIS` equals the
ids of `knownCLIs` read from `desktop/usage.go` (the test reads the file and
extracts the ids).
In `src/shell/statusbar/agents.test.ts`: a local root makes no
`ConnectedAgents` call; a remote root calls it once, again after a
`refreshKey` change and again on a window `focus` event; a rejected call
keeps the previous answer; `enabled: false` makes no call.
In `src/shell/statusbar/AgentsItem.test.tsx`: two found and five missing
render two named logos and "5 not found" with the five names in the
tooltip; activating it calls `openSettings("agents")`.
In `src/shell/statusbar/RefreshButton.test.tsx`: a click calls `onRefresh`;
with `busy` it is disabled with `aria-busy="true"`.
In `src/shell/Settings.agents.test.tsx`: Settings › Agents' refresh calls
`usageStore.refresh` once.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: A hook with event-driven reads plus two small components; standard tier.
- **Dependencies**: F15.1.T2
- **Files**:
  - `desktop/frontend/src/statusBarAgents.ts`
  - `desktop/frontend/src/statusBarAgents.test.ts`
  - `desktop/frontend/src/shell/statusbar/agents.ts`
  - `desktop/frontend/src/shell/statusbar/agents.test.ts`
  - `desktop/frontend/src/shell/statusbar/AgentsItem.tsx`
  - `desktop/frontend/src/shell/statusbar/AgentsItem.test.tsx`
  - `desktop/frontend/src/shell/statusbar/RefreshButton.tsx`
  - `desktop/frontend/src/shell/statusbar/RefreshButton.test.tsx`
  - `desktop/frontend/src/shell/SettingsAgents.tsx`
  - `desktop/frontend/src/shell/Settings.agents.test.tsx`

## F15.4 — Package: narrow window

### F15.4.T1 — Fitting the footer: fitItems, the measuring row and the More menu

Implement `fitItems` in `src/statusBarFit.ts` as the arch's *Interfaces*
states it: given each enabled slot's measured width, the quota item's
compact width, the available width, the "more" button's width and the gap,
drop slots from the end of `PRIORITY` until the rest plus the "more" button
fit, compacting the quota item before dropping it, and never drop
`NEVER_HIDDEN`; the "more" width counts only when something is hidden.

Make `FitRow` real (C3): it renders the visible items in `ORDER`, and a
`Measure` row (`aria-hidden`, `visibility: hidden`, absolutely positioned,
out of the tab order) that renders every item, plus the quota item's compact
form, once more so their natural widths can be read; a `ResizeObserver` on
the footer and on the measuring row feeds `fitItems`. The slots it hides go
to `MoreMenu`, a "More" button at the end of the footer built on
`usePopover`, listing the hidden items, each still activatable; Escape
closes it and returns the focus to the button. The footer stays one line at
24 px: `white-space: nowrap`, no wrapping, nothing cut mid-word (NFR-6).
FR-16, NFR-4, NFR-6.

Done when: these tests pass —
in `src/statusBarFit.test.ts`: widths that fit hide nothing and count no
"more" width; one pixel short hides the last slot of `PRIORITY` (`projects`)
first; quota compacts before any slot above it in `PRIORITY` is hidden and
is hidden only after compaction is not enough; `running` and `update` stay
even when they alone overflow; a fixture of every slot at the widths of a
1024 px window with two servers, three quota providers and a 40-character
branch name gives the expected shown and hidden lists, with nothing
overlapping (sum of shown widths, gaps and "more" ≤ available).
In `src/shell/statusbar/FitRow.test.tsx` (ResizeObserver and widths mocked):
a narrow footer shows the "More" button and its menu lists the hidden items;
activating an item in the menu calls its action; Escape closes the menu and
focuses "More"; the measuring row is `aria-hidden` and has no tabbable
element.

- **Model**: claude/sonnet
- **Estimate**: 5h
- **Reason**: Layout measurement with ResizeObserver and a popover; standard tier with a pure core.
- **Dependencies**: F15.1.T2
- **Files**:
  - `desktop/frontend/src/statusBarFit.ts`
  - `desktop/frontend/src/statusBarFit.test.ts`
  - `desktop/frontend/src/shell/statusbar/FitRow.tsx`
  - `desktop/frontend/src/shell/statusbar/FitRow.test.tsx`
  - `desktop/frontend/src/shell/statusbar/Measure.tsx`
  - `desktop/frontend/src/shell/statusbar/MoreMenu.tsx`
