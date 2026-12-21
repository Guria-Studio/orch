---
type: prd
project_id: orch
version: 0.2
generated_by: orch-prd
generated_at: 2026-12-18
title: Desktop status bar
---

# Desktop status bar

## Problem

The desktop window (`desktop/`) already has a bottom strip:
`desktop/frontend/src/shell/StatusBar.tsx`, mounted at `App.tsx:874`, 24 px
high. It says how many tasks are running, blocked and done across the open
projects, shows the new-release notice, the active folder's local ports (or
"on server X" for a folder on a server) and how many projects are open. It
says nothing about the three things an operator checks before starting work:
how much quota their subscriptions have left, whether the agent CLIs they
dispatch to are there, and where the active project stands (which server,
which branch).

All of that exists in the app, in other places. Quota lives in the sidebar's
Usage panel (`shell/Usage.tsx`), which reads `Projects.CLIUsage()`
(`desktop/usage.go:92`), `Projects.UsageSpend()` (`desktop/usage_spend.go:174`)
and each project's `GET /api/quota` every 60 s; folded, it is one ring, and
opened it takes a third of the sidebar. Agents are listed in Settings › Agents
(`ChatService.InstalledAgents()`, `desktop/agents.go:73`). Server state is in
Settings › Servers and in the live `server` event. The branch and whether the
folder is a worktree are read for a conversation's footer
(`Files.Branch`, `Files.Checkout`, `desktop/gitinfo.go`) but shown nowhere
for the project itself. So "can I start a run now?" means opening the Usage
panel, then Settings, then a terminal to type `git branch`.

The cost is a run started at 95 % of Claude's 5-hour window that stalls
half-way, a task dispatched to a CLI that is not installed on the server the
folder lives on, or work committed on the main checkout when the operator
thought they were in a worktree. Orca's footer shows quota and agents in one
glance at the bottom of the window; orch's footer has the room and the data
but not the items.

## Users

- **The operator, solo developer** — runs orch on their own projects from the
  desktop app, on this Mac or on a server, with one or two subscription CLIs
  (Claude, Codex) and sometimes a pay-per-token one. Wants to know, without
  opening anything, whether there is quota left for the next run and which
  agents it can dispatch to.
- **The operator, freelancer accountable to a client** — the same person
  spending a client's money through pay-per-token CLIs. Wants today's and
  this week's spend against the budget they set, always in view.
- **The operator working on servers** — has folders on one or more servers
  (PRD 002). Wants to see at a glance whether the active folder's server is
  connected and how many terminal sessions are open there.

## Goals

- **G1** — With the window open on any page, the operator can read each
  limited provider's 5-hour and weekly quota use, without opening the sidebar's
  Usage panel, and reach that panel in one click.
- **G2** — The footer tells which agent CLIs the active folder's host has and
  which it lacks, the spend against the weekly budget, the active server's
  connection and sessions, and the active project's branch and checkout kind.
- **G3** — Each footer item can be hidden, and the footer stays one line and
  readable in a narrow window.
- **G4** — None of this makes the window slower or makes a network call the
  operator has not already allowed.

## Non-goals

- **New quota sources.** OpenCode, Gemini, Antigravity and Pi expose no limits
  today (`usage.no_limits`, `desktop/usage.go:42-54`); the footer shows what
  the Usage panel can read and nothing more. Finding limits for them is its
  own work.
- **Moving or replacing the Usage panel.** PRD 005 (branch
  `plan/orca-style-sidebar`) decided the panel stays at the bottom of the
  sidebar; the footer is a summary that points to it.
- **A customizable layout.** Items can be switched on and off (FR-14), not
  reordered, dragged, resized or added by the user; a fixed order is what the
  narrow-window rule (FR-16) relies on.
- **A footer in the web dashboard** (`internal/dashboard`'s SPA) or on the
  client page (`orch publish`). The dashboard is per project and read by
  people who do not dispatch from that machine; the quota, agents and spend
  the footer shows are this machine's.
- **Actions with an effect from the footer.** No starting a run, switching a
  branch, reconnecting a server or installing an agent from it; every click
  navigates to the place that already does those things.
- **Per-project quota attribution.** The quota windows are per account, not
  per project; the footer does not split them.

## Functional requirements

### Footer and existing items

- **FR-1** — The footer stays at the bottom of the window on every page, one
  line high, and keeps what it shows today: running (with its dot), blocked
  (when above zero), done, the update notice, the active folder's ports or
  "on server X", and the project count. *Acceptance:* with the feature
  shipped and every item on, the existing items show the same counts and
  labels as before on the Home, Tasks, editor and Settings pages; the footer's
  height is unchanged.

### Quota summary (M1)

- **FR-2** — The footer shows one compact segment per provider that has at
  least one quota window: its name, the used percentage of its 5-hour window
  and of its weekly window, e.g. `Claude 40% 5h · 12% wk`. A provider with
  only one of the two windows shows only that one. The segment's tooltip (and
  its accessible description) adds each window's reset countdown, e.g.
  "5h window resets in 2h 10m · weekly resets in 4d 8h", and where the
  figures come from and when they were read. *Acceptance:* with Codex's
  session log reporting 40 % and 12 %, the footer reads `Codex 40% 5h · 12%
  wk`; hovering or focusing it shows both reset countdowns.
- **FR-3** — The figures are the Usage panel's: the same sources (the local
  CLI reading, the opt-in Claude live reading, each open project's
  `/api/quota`), merged the same way, so the footer and the panel never
  disagree. *Acceptance:* at any moment, each footer percentage equals the
  one the panel's ring for that provider shows, rounded the same way.
- **FR-4** — Missing quota is shown honestly, never as `0%`:
  a provider detected but with no window read yet (Claude with live usage
  off and no run yet, Codex with no session yet) shows its name and `—`,
  with the panel's note as tooltip; a provider that exposes no limits is not
  a quota segment (it still appears among the agents, FR-7); a provider
  switched off in Settings › Usage (`Prefs.UsageOff`) is absent; when no
  segment is left, the quota item is not shown. *Acceptance:* a machine with
  Claude installed, live usage off and no run yet shows `Claude —`; Gemini
  installed shows no Gemini quota segment; switching Codex off in Settings ›
  Usage removes its segment within one refresh.
- **FR-5** — A window at or above 70 % used is shown in amber and at or
  above 90 % in red, the thresholds of the Usage panel's rings
  (`shell/usageRings.ts`); the state is also in the accessible description
  ("near limit", "at limit"), never told by colour alone. *Acceptance:* a
  5-hour window at 91 % shows red and its segment's accessible name contains
  "at limit".
- **FR-6** — Clicking a quota segment (or Enter / Space on it) shows the
  sidebar if it is hidden, unfolds the Usage panel if it is folded, and moves
  the focus to that provider's row. *Acceptance:* with the sidebar hidden and
  the panel folded, activating `Claude 40% 5h` leaves the sidebar visible,
  the panel open and the focus on Claude's row.

### Agents and refresh (M1)

- **FR-7** — The footer shows an icon for each known agent CLI (claude,
  codex, agy, opencode, gemini, muse, pi) found on the active folder's host:
  this Mac for a local folder, the folder's server for a remote one. Agents
  not found are summed up after the icons as "N not found", and the item's
  tooltip names them ("OpenCode not found"). The count is always over the
  seven known CLIs, whatever the project's router or `model_router.yaml`
  uses. Each icon has the agent's name as its accessible name.
  *Acceptance:* on a Mac with claude and codex only, a local folder shows
  the Claude and Codex icons and "5 not found", whose tooltip lists the other
  five, also in a project whose router only uses claude; switching to a
  folder on a server that has only opencode shows the OpenCode icon and
  "6 not found".
- **FR-8** — Clicking the agents item opens Settings › Agents. *Acceptance:*
  activating it shows the Settings page with the Agents section selected.
- **FR-9** — A refresh button in the footer re-reads quota, spend and agents
  at once, shows that it is reading, and cannot be pressed again until the
  read ends. It never makes the opt-in Claude live reading call Anthropic
  more than its existing once a minute. *Acceptance:* after installing
  opencode, pressing refresh shows its icon without waiting for the next
  cycle; pressing refresh twice within a minute with live usage on makes one
  request to the usage endpoint, not two.

### Spend, server and branch (M2)

- **FR-10** — When at least one CLI spends money per token (`Mode: api` in
  `UsageSpend`), the footer shows today's and this week's cost summed across
  those CLIs, e.g. `$3.20 today · $18.40 wk`. When a weekly budget is set
  (`Prefs.SpendBudgets`), the week reads against it, e.g. `$18.40 / $50 wk`,
  with the colours and wording of FR-5 at 70 % and 90 % of the budget. With
  no pay-per-token CLI, the item is not shown. A spend that could not be read
  shows `—` with the reason as tooltip. Clicking it does what FR-6 does for
  the first pay-per-token CLI's spend row. *Acceptance:* with Gemini on an
  API key and a $50 budget, the footer shows the same today and week figures
  as the panel's spend card and `/ $50 wk`; at $46 the item is red.
- **FR-11** — When at least one server is configured, the footer shows the
  active folder's server by name with its state — connecting, connected,
  reconnecting, offline — as dot and word, updated live from the server
  events; for a local folder it shows how many servers are connected out of
  how many ("2/3 servers"). An offline server shows the reason as tooltip.
  This item takes the place of today's "on server X" label. Clicking it
  opens Settings › Servers. *Acceptance:* on a folder on `devbox`, stopping
  `devbox`'s network turns the item to "devbox reconnecting" then "devbox
  offline" without a refresh; with no server configured, the item is not
  shown.
- **FR-12** — The footer shows how many terminal sessions are open on the
  active folder's host: for a local folder, the terminal tabs open in this
  window; for a remote one, the sessions on that server, attached or not.
  It is read when a terminal opens or closes in the window, when the server's
  state changes and at the existing 60 s cadence. Offline, it shows the last
  count dimmed with "as of <time>". Clicking it opens the server's sessions
  list for a remote folder, and the terminal panel for a local one; the
  window has no separate terminal panel (terminals are tabs), so for a local
  folder this shows the folder's terminal tab used last, or opens a new
  terminal tab in it when none is open.
  *Acceptance:* opening two terminals on a local folder shows "2 terminals",
  and activating the item shows the one used last; with none open,
  activating it opens a terminal tab in the folder; on `devbox` with three
  sessions (one detached), it shows "3 sessions", and activating it shows
  `devbox`'s sessions list with all three; after `devbox` goes offline,
  "3 sessions" dims with its time.
- **FR-13** — The footer shows the active project's branch and whether its
  folder is the repository's main checkout or a linked worktree (`main ·
  checkout`, `feat/x · worktree`). A detached HEAD shows its short hash; a
  folder that is not a repository shows no branch item. For a local folder
  the branch follows a checkout made in a terminal or by an agent within the
  existing 60 s cadence; for a folder on a server it is read only when that
  folder becomes the active one and when the footer's refresh (FR-9) is
  pressed, never polled. Clicking it opens the Source Control view of that
  folder. *Acceptance:* in a local worktree on `feat/x`, the footer reads
  `feat/x · worktree`; after `git switch main` in a terminal it reads `main`
  within one cycle; on a folder on `devbox`, a `git switch` there changes the
  item only after refresh or after switching folders away and back, and no
  branch read reaches `devbox` in between; a plain folder shows nothing.

### Settings (M3)

- **FR-14** — Settings has a *Status bar* group with one switch per footer
  item: quota, agents, spend, server, terminals, branch, refresh, and the
  existing task counts, ports and project count. The update notice has no
  switch. Each switch takes effect at once and is kept in the desktop
  preferences across restarts, like `UsageOff`; every item starts on.
  *Acceptance:* switching *Branch* off hides it at once; after quitting and
  relaunching it is still hidden; `desktop.json` holds the choice.
- **FR-15** — A switched-off item makes no reads of its own: with quota and
  spend off in the footer and the Usage panel folded or hidden, the footer
  causes no `CLIUsage` / `UsageSpend` calls; with agents off, no agent lookup.
  The footer switches never change what the Usage panel or Settings › Usage
  show. *Acceptance:* with quota, spend and agents off in the footer, a
  10-minute trace of the window's bound calls shows none caused by the
  footer; the Usage panel still shows every provider.

### Narrow window

- **FR-16** — When the window is too narrow for every item, items are
  hidden from the lowest priority up, and a "more" button at the end of the
  footer lists the hidden ones, each still clickable. Priority, highest
  first: running and blocked, the update notice, server state, quota,
  branch, spend, ports, agents, terminals, refresh, done, project count.
  Within the quota item, providers collapse to the fullest one plus "+N"
  before the item is hidden. *Acceptance:* at a 1024 px wide window, with
  every item on, two servers, three quota providers and a long branch name,
  no item overlaps, wraps or is cut mid-word; the lower-priority items are
  already in the "more" list at that width; running, blocked and the update
  notice are visible; every hidden item is in the "more" list.

## Non-functional requirements

- **NFR-1 — No new high-frequency polling.** The footer reuses the existing
  cadences: quota and spend every 60 s (the Usage panel's), server state from
  its live event, agents and a local branch at launch, on refresh (FR-9), on
  focus of the window and at the 60 s cadence; a remote branch only on folder
  change and refresh (FR-13). When the Usage panel and the footer both
  need quota and spend, one read serves both: turning the footer on does not
  double the calls. Nothing in the footer re-renders more than once a second,
  countdowns included.
- **NFR-2 — No new network calls.** The footer makes no request to any
  network service the app does not already make. The only outside call on
  this path stays the opt-in Claude live usage (`Prefs.ClaudeLiveUsage`),
  under its existing once-a-minute limit (`desktop/usage_claude.go`); with
  the opt-in off, Claude's segment uses the local reading only.
- **NFR-3 — Bundle budget.** The main entry stays within the budget checked by
  `desktop/frontend/scripts/chunk-budget.mjs` (at most 10 KB gzipped over its
  baseline); the footer adds no third-party dependency. If the footer needs
  part of that allowance, the PR says how much.
- **NFR-4 — Accessibility.** Every item is a button (or plain text when it
  does nothing) reachable with Tab in visual order, with an accessible name
  that says what it shows ("Claude quota: 40 % of 5 hours, 12 % of the week,
  resets in 2 h 10 min"). States are never told by colour alone. The footer
  is a landmark (`contentinfo`) so screen-reader users can jump to it.
- **NFR-5 — Languages.** Every word the footer adds (labels, `5h` / `wk`
  abbreviations, countdowns, "not found", states, tooltips, the Settings
  switches) exists in English, Spanish and Portuguese; numbers, money and
  durations follow the window's language.
- **NFR-6 — Fit.** The footer stays one line, at its current height
  (`--statusbar-h`, 24 px), at every window width the app allows (FR-16).
- **NFR-7 — Failure isolation.** A read that fails (a CLI log unreadable, a
  server offline, a non-repository folder) affects only its own item and is
  never shown as an error dialog or toast; the rest of the footer keeps
  updating.

## Assumptions

Decisions taken in this PRD, each open to challenge. Those marked
*(maintainer)* are the user's, of 2026-12-18; the rest are this PRD's.

- **Quota is a compact summary** that opens the Usage panel; the panel stays
  in the sidebar (PRD 005 unchanged). *(maintainer)*
- **The new items** are agents, spend vs budget, server state and terminal
  sessions, and branch with checkout kind. *(maintainer)*
- **Each item has its own on/off switch**, kept in the desktop preferences
  (`desktop.json`) like `UsageOff`. *(maintainer)*
- **Every string in en/es/pt.** *(maintainer)*
- **Thresholds are the Usage panel's**: amber from 70 %, red from 90 %
  (`shell/usageRings.ts`), for quota and for budget, so the two surfaces
  never disagree on what "near the limit" means.
- **Provider names, not merged lines.** Orca's footer merges providers into
  one line (`Claude/GPT`); orch shows one segment per CLI because each has
  its own windows. Two CLIs whose logins share a quota (`SharesQuotaWith`)
  still show separately.
- **The weekly window is labelled `wk`** (Spanish `sem`, Portuguese `sem`);
  the 5-hour window `5h` in all three. A provider with several weekly windows
  (Claude's per-model ones) shows the fullest in the footer.
- **Not-found agents are a count with a tooltip**, not one label each, to keep
  the line short; the list is the known CLIs (`knownCLIs`, `desktop/usage.go:47`).
- **The agents item follows the active folder's host**, using the same lookup
  the conversation's agent picker uses for remote folders
  (`ChatService.ConnectedAgents`), since that is where a dispatch would run.
- **Click targets**: quota and spend → the sidebar's Usage panel; agents →
  Settings › Agents; server → Settings › Servers; branch → Source Control
  view; terminals → as decided below.
- **The server item replaces "on server X"**; ports stay the local folder's.
- **The update notice cannot be switched off**: a release that matters must
  stay visible.
- **Spend sums across pay-per-token CLIs** in the footer; the per-CLI split
  stays in the Usage panel.
- **A desktop binding will be needed** for the terminal count and for a
  remote folder's branch: today no binding returns a count of open
  terminals/sessions, and `Files.Branch` / `Files.Checkout` read local folders
  only, although the workspace seam already declares both for any host
  (`internal/workspace/workspace.go:109-110`). How is the architecture's call.

- **Terminals click** *(maintainer, resolving 0.1's open question 1)*: the
  item opens the server's sessions list (`shell/RemoteSessions.tsx`) for a
  remote folder and the terminal panel for a local one (FR-12), read as the
  folder's last-used terminal tab or a new one, since terminals are tabs.
- **Remote branch freshness** *(maintainer, resolving 0.1's open question
  2)*: a folder on a server has its branch read when it becomes the active
  folder and on the footer's refresh, with no 60 s polling (FR-13, NFR-1).
- **"Not found" agents** *(maintainer, resolving 0.1's open question 3)*:
  counted over all seven known CLIs (claude, codex, agy, opencode, gemini,
  muse, pi), independent of the project's router (FR-7).
- **Narrow-window test width** *(maintainer, resolving 0.1's open question
  4)*: FR-16 is tested at a 1024 px wide window; lower-priority items are
  hidden before that width is reached.

## Open questions

None. The four questions of version 0.1 were decided by the maintainer on
2026-12-18 and are recorded under *Assumptions*.

## Milestones

- **M1 — Quota and agents in the footer**: FR-1, FR-2, FR-3, FR-4, FR-5,
  FR-6, FR-7, FR-8, FR-9, FR-16. A glance at the footer says how much quota
  each provider has left and which agents are there; one click opens the
  Usage panel or Settings › Agents; a refresh re-reads at once; a narrow
  window keeps the line.
- **M2 — Spend, server, terminals and branch**: FR-10, FR-11, FR-12, FR-13.
  The footer adds spend against the weekly budget, the active server's state
  and sessions, and the branch with main checkout vs worktree.
- **M3 — The footer as the operator wants it**: FR-14, FR-15. Each item can
  be switched off in Settings, and a switched-off item costs nothing.
