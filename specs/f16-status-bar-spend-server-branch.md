---
type: spec
project_id: orch
phase: 16
version: 0.1
depends_on:
  - docs/prd/006-status-bar.md
  - docs/arch/006-status-bar.md
  - specs/f15-status-bar-quota-agents.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-18
title: Desktop status bar — spend, server, terminals and branch
---

# F16 — Desktop status bar: spend, server, terminals and branch

Milestone M2 of `docs/prd/006-status-bar.md` (FR-10..FR-13; NFR-1, NFR-4,
NFR-5, NFR-6, NFR-7), built as `docs/arch/006-status-bar.md` lays it out
(C2, C3, C4, C5, C6, C8; decisions D3, D4, D5, D10, D11; *Work breakdown*
F16). The footer adds this week's spend against the budget, the active
folder's server and its state, the open terminals or sessions, and the
active project's branch with main checkout vs worktree; each opens the place
that already handles it.

Rules every task here follows — those of
`specs/f15-status-bar-quota-agents.md` (one usage read for the window,
presentational items fed by `useFooterData`, `level()` thresholds with words
as well as colour, no new network call, no new dependency, en/es/pt in
`src/i18n/parts/statusbar.ts`, test-first with fake timers), plus:

- **Remote reads are event-driven (D5, PRD FR-13).** A folder on a server
  has its branch read only when it becomes the active folder and on the
  footer's refresh; its agents (F15) on those and window focus; its sessions
  on its server's state changes, refresh and the 60 s cadence while
  connected. Nothing remote is read on a 60 s timer except the session count.
- **Failures stay in their item (NFR-7).** A failed read hides its item or
  shows its last value dimmed; no toast, no dialog.
- **Bindings.** The Go change keeps `Files.Branch`/`Files.Checkout`'s
  signatures, so `desktop/frontend/bindings/` does not change.

Checks. Desktop: `cd desktop && CGO_ENABLED=0 go test -tags purego ./...`
and `make lint` from the root. Frontend: `cd desktop/frontend && pnpm
typecheck && pnpm test && pnpm lint`.

No browser E2E package (a Wails window).

Order: F16.1.T1 and F16.1.T2 in parallel; then F16.2, F16.3 and F16.4 in
parallel (F16.4 also needs F16.1.T1).

## F16.1 — Package: skeleton

### F16.1.T1 — Files.Branch and Files.Checkout follow a remote root

Route `Files.Branch` and `Files.Checkout` (`desktop/gitinfo.go`) through
`f.router.folder(root)` as `Files.List` does (`desktop/files.go:64-71`): a
remote root goes to its host's `Files().Branch`/`Checkout`, a local one is
served as today by `localFiles("")` (C6, D3). The daemon and the remote
client already implement both (`internal/workspace/daemon/handlers_files.go:83-86`,
`internal/workspace/remote/files.go:134-139`); nothing changes there. Update
the doc comments. FR-13; D3.

Done when: these tests pass in `desktop/gitinfo_remote_test.go`, on the
in-process daemons' router as `desktop/search_remote_test.go` builds it —
`Checkout` of a remote folder that is a git worktree on branch `feat/x`
returns `{Branch: "feat/x", Repo: true, Worktree: true}`; `Branch` of a
remote folder on `main` returns `main`; a remote root that was not added is
refused with the router's error. The existing `desktop/gitinfo_test.go`
(local roots) passes unchanged.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: A small routing change on an existing seam with a ready test harness; standard tier.
- **Dependencies**:
- **Files**:
  - `desktop/gitinfo.go`
  - `desktop/gitinfo_remote_test.go`

### F16.1.T2 — Footer M2 skeleton: navigation targets, placeholder items and words

Wire the M2 path in the window (C3, C4, C5). Add to App the remaining
`FooterActions` of the arch's *Interfaces*: `openTerminal(root)` shows the
folder's last-used terminal tab (`lastTerminal.current[root]`,
`App.tsx:177-180`) or opens a new terminal tab in `root` (D10);
`showSourceControl(root)` opens the right panel and bumps a new `showScm`
counter on `RightSidebar`, which switches to the Source Control tab as
`focusSearch` does for Search; `openServerSessions(id)` opens Settings ›
Servers with a new `sessionsRequest: { server, n }` that opens that server's
sessions listing (the toggle at `shell/Servers.tsx:190`) and scrolls it into
view. Put the choice of terminal tab in a pure `terminalTarget(tabs,
lastTerminal, root)` in `src/footerActions.ts`.

In the footer: placeholder `SpendItem({ spend, actions })`,
`ServerItem({ item, actions })`, `TerminalsItem({ item, actions })` and
`BranchItem({ branch, root, actions })` with their final props, rendering
nothing yet; `ServerItem` takes the place of today's "on server X" label (the
ports button stays for local folders); stub hooks
`useSessionCount(serverId, state, enabled, refreshKey)` in
`src/shell/statusbar/sessions.ts` and `useCheckout(root, remote, enabled,
refreshKey)` in `src/shell/statusbar/checkout.ts` returning `null`, called
from `useFooterData`. The slots exist since F15.1.T2. Add every M2 word to
`src/i18n/parts/statusbar.ts` in en, es and pt: spend ("{today} today",
"{week} wk", "{week} / {budget} wk"), the four server states, "{connected}/{total}
servers", "{count} terminals", "{count} sessions", "as of {time}",
"worktree", "checkout", and the accessible-name templates. FR-11, FR-12,
FR-13 groundwork, NFR-5; D10.

Done when: these tests pass —
in `src/footerActions.test.ts`: `terminalTarget` returns the last-used tab
of the root when it is still open, a new terminal tab for the root when it
is not, and ignores terminal tabs of other roots and remote ones.
In `src/shell/RightSidebar.scm.test.tsx`: bumping `showScm` switches to the
Source Control tab.
In `src/shell/Settings.servers.test.tsx`: a `sessionsRequest` for a
connected server shows its sessions listing; for an offline one it opens the
server row without the listing.
In `src/shell/StatusBar.remote.test.tsx` (updated): a folder on a server no
longer shows the old "on server X" text and still shows no ports button.
The i18n key-parity test passes for the new keys.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Cross-component wiring with small new props; standard tier.
- **Dependencies**: F15.1.T2
- **Files**:
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/footerActions.ts`
  - `desktop/frontend/src/footerActions.test.ts`
  - `desktop/frontend/src/shell/RightSidebar.tsx`
  - `desktop/frontend/src/shell/RightSidebar.scm.test.tsx`
  - `desktop/frontend/src/shell/Servers.tsx`
  - `desktop/frontend/src/shell/Settings.tsx`
  - `desktop/frontend/src/shell/Settings.servers.test.tsx`
  - `desktop/frontend/src/shell/StatusBar.tsx`
  - `desktop/frontend/src/shell/StatusBar.remote.test.tsx`
  - `desktop/frontend/src/shell/statusbar/data.ts`
  - `desktop/frontend/src/shell/statusbar/sessions.ts`
  - `desktop/frontend/src/shell/statusbar/checkout.ts`
  - `desktop/frontend/src/shell/statusbar/SpendItem.tsx`
  - `desktop/frontend/src/shell/statusbar/ServerItem.tsx`
  - `desktop/frontend/src/shell/statusbar/TerminalsItem.tsx`
  - `desktop/frontend/src/shell/statusbar/BranchItem.tsx`
  - `desktop/frontend/src/i18n/parts/statusbar.ts`

## F16.2 — Package: spend

### F16.2.T1 — Spend against the weekly budget

Implement `spendSummary(spend)` and `spendLabel(summary)` in
`src/statusBarSpend.ts` (arch *Interfaces*, D11): only CLIs with
`mode: "api"` count; `today` and `week` are their summed costs; `budget` is
the sum of the weekly budgets set, `null` when none; `level` is the worst of
each budgeted CLI's own `level(budgetPct)`; `error` is set when no CLI could
be read (`spendState` `error` for all); `revealCli` is the first counted
CLI; no `api` CLI gives `null`. `SpendItem` renders
`$3.20 today · $18.40 wk`, or `$18.40 / $50 wk` with a budget, in the level's
colour with its words in the accessible name; `—` with the reason as tooltip
on error; nothing for `null`. Activating it calls
`actions.revealUsage(revealCli)`. Money through `fmt` (es/pt formats).
FR-10, NFR-4, NFR-5; D11.

Done when: these tests pass —
in `src/statusBarSpend.test.ts`: no `api` CLI gives `null`; a subscription
CLI's cost is not counted; two `api` CLIs sum today and week; budgets of $50
and $20 give `budget` 70; one CLI at 95 % of its own budget while the total
is at 50 % gives level `at`; all CLIs in error give `error` set; `revealCli`
is the first `api` CLI.
In `src/shell/statusbar/SpendItem.test.tsx`: a summary with a budget renders
`$18.40 / $50 wk` with "at limit" in its accessible name at 92 %; activating
it calls `revealUsage` with the CLI; an error summary renders `—` with the
reason as `title`; `null` renders nothing; the es rendering uses the es
money format.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Pure aggregation plus one presentational item; standard tier.
- **Dependencies**: F16.1.T2
- **Files**:
  - `desktop/frontend/src/statusBarSpend.ts`
  - `desktop/frontend/src/statusBarSpend.test.ts`
  - `desktop/frontend/src/shell/statusbar/SpendItem.tsx`
  - `desktop/frontend/src/shell/statusbar/SpendItem.test.tsx`

## F16.3 — Package: server and terminals

### F16.3.T1 — Server state and the terminals or sessions count

Implement `serverItem(activeRoot, servers)`, `serverLabel` and
`terminalsLabel` in `src/statusBarServer.ts` (arch *Interfaces*): `null`
with no server configured; for a folder on a server, that server's name,
state (`connecting`, `connected`, `reconnecting`, `offline`) and the reason
of an offline one; for a local folder, connected servers out of all. Fill
`useSessionCount` in `src/shell/statusbar/sessions.ts` (C4, D4, D5): for a
remote folder whose server is `connected`, call `Servers.Sessions(id)` when
the folder becomes active, on each change of that server's state, on
`refreshKey` and every 60 s; count every session (terminal and chat) and
keep the split for the tooltip; while not connected make no call and return
the last count with its time, marked stale; `enabled` false makes no call.

`ServerItem` renders a state dot and the state word ("devbox reconnecting",
"2/3 servers"), live from the servers reducer, the offline reason as
tooltip, and calls `actions.openSettings("servers")`. `TerminalsItem` renders
"{count} terminals" for a local folder (the `localTerminals` prop) and
calls `actions.openTerminal(root)`; "{count} sessions" for a remote one and
calls `actions.openServerSessions(id)`; a stale count is dimmed with "as of
{time}". FR-11, FR-12, NFR-1, NFR-4, NFR-7; D4, D5, D10.

Done when: these tests pass —
in `src/statusBarServer.test.ts`: no server gives `null`; a root on
`devbox` while reconnecting gives `{kind: "remote", state: "reconnecting"}`;
an offline server carries its reason; a local root with two of three
servers connected gives `{connected: 2, total: 3}`.
In `src/shell/statusbar/sessions.test.ts`: a local root makes no call; a
connected remote server is read on mount, again after its state goes
`reconnecting` → `connected`, again on `refreshKey`, and again after a fake
60 s tick; no call while `offline`, which returns the last count with
`stale: true`; three sessions of which one chat count 3; `enabled: false`
makes no call.
In `src/shell/statusbar/ServerItem.test.tsx`: the state word is in the
accessible name; activating calls `openSettings("servers")`.
In `src/shell/statusbar/TerminalsItem.test.tsx`: local "2 terminals" calls
`openTerminal(root)`; remote "3 sessions" calls `openServerSessions("devbox")`;
a stale count shows "as of" and is dimmed.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: A state-driven hook with a cadence plus two items; standard tier.
- **Dependencies**: F16.1.T2
- **Files**:
  - `desktop/frontend/src/statusBarServer.ts`
  - `desktop/frontend/src/statusBarServer.test.ts`
  - `desktop/frontend/src/shell/statusbar/sessions.ts`
  - `desktop/frontend/src/shell/statusbar/sessions.test.ts`
  - `desktop/frontend/src/shell/statusbar/ServerItem.tsx`
  - `desktop/frontend/src/shell/statusbar/ServerItem.test.tsx`
  - `desktop/frontend/src/shell/statusbar/TerminalsItem.tsx`
  - `desktop/frontend/src/shell/statusbar/TerminalsItem.test.tsx`

## F16.4 — Package: branch

### F16.4.T1 — Branch and checkout kind of the active project

Implement `branchItem(checkout)` and `branchLabel` in
`src/statusBarBranch.ts`: `null` for no answer or `Repo: false`; otherwise
the branch (a detached HEAD's short hash as given) and `worktree`. Fill
`useCheckout(root, remote, enabled, refreshKey)` in
`src/shell/statusbar/checkout.ts` (C4, D5, PRD FR-13): it calls
`Files.Checkout(root)`; a local folder on folder change, `refreshKey`,
window `focus` and every 60 s; a remote folder **only** on folder change and
`refreshKey`; a failed read answers `null` with no toast (NFR-7); `enabled`
false makes no call. `BranchItem` renders `feat/x · worktree` or
`main · checkout`, truncating a long branch name with an ellipsis and the
full name in the tooltip, and calls `actions.showSourceControl(root)`.
FR-13, NFR-1, NFR-4, NFR-7; D3, D5.

Done when: these tests pass —
in `src/statusBarBranch.test.ts`: `null` and `{Repo: false}` give `null`;
`{Branch: "feat/x", Repo: true, Worktree: true}` gives the worktree label;
`{Branch: "main", Repo: true, Worktree: false}` gives the checkout label; a
short hash is kept as the branch.
In `src/shell/statusbar/checkout.test.ts`: a local root is read on mount, on
`refreshKey`, on window `focus` and after a fake 60 s tick; a remote root is
read on mount and on `refreshKey`, and **not** after several fake 60 s ticks
nor on `focus`; switching roots reads the new one; a rejected call gives
`null`; `enabled: false` makes no call.
In `src/shell/statusbar/BranchItem.test.tsx`: the label and accessible name
contain the branch and "worktree"; activating calls
`showSourceControl(root)`; a 60-character branch is truncated with its full
name in `title`.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A hook with two read policies plus one item; standard tier.
- **Dependencies**: F16.1.T1, F16.1.T2
- **Files**:
  - `desktop/frontend/src/statusBarBranch.ts`
  - `desktop/frontend/src/statusBarBranch.test.ts`
  - `desktop/frontend/src/shell/statusbar/checkout.ts`
  - `desktop/frontend/src/shell/statusbar/checkout.test.ts`
  - `desktop/frontend/src/shell/statusbar/BranchItem.tsx`
  - `desktop/frontend/src/shell/statusbar/BranchItem.test.tsx`
