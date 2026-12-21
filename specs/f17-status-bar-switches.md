---
type: spec
project_id: orch
phase: 17
version: 0.1
depends_on:
  - docs/prd/006-status-bar.md
  - docs/arch/006-status-bar.md
  - specs/f16-status-bar-spend-server-branch.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-18
title: Desktop status bar — per-item switches
---

# F17 — Desktop status bar: per-item switches

Milestone M3 of `docs/prd/006-status-bar.md` (FR-14, FR-15; NFR-1, NFR-4,
NFR-5), built as `docs/arch/006-status-bar.md` lays it out (C6, C7, C8;
decisions D7, D8, D9; *Closed points*; *Work breakdown* F17). Each footer
item can be switched off in Settings › Status bar, the choice survives a
restart, and a switched-off item reads nothing.

Rules every task here follows — those of
`specs/f15-status-bar-quota-agents.md` and
`specs/f16-status-bar-spend-server-branch.md`, plus:

- **An off-list (D8).** `Prefs.StatusBarOff` names the switches turned off;
  absent means every item is on. Switch ids are the arch's
  `StatusBarSwitch`: `tasks`, `quota`, `agents`, `spend`, `server`,
  `terminals`, `branch`, `ports`, `projects`, `refresh`. The update notice
  has no switch.
- **Unknown ids are dropped, never refused (D7)**, so a `desktop.json`
  written by a newer app never blocks a save.
- **A flat list (arch *Closed points*).** Settings › Status bar is one switch
  per item, in the footer's left-to-right `ORDER`, no groups.
- **Bindings.** Regenerate with `wails3 generate bindings -clean=true -ts -i`
  from `desktop/` and commit `desktop/frontend/bindings/`; never by hand.

Checks. Desktop: `cd desktop && CGO_ENABLED=0 go test -tags purego ./...`
and `make lint` from the root. Frontend: `cd desktop/frontend && pnpm
typecheck && pnpm test && pnpm lint`.

No browser E2E package (a Wails window).

Order: F17.1.T1, then F17.2.T1.

## F17.1 — Package: skeleton

### F17.1.T1 — The statusBarOff preference and Settings › Status bar

Go (C6): add `StatusBarOff []string` with JSON `statusBarOff,omitempty` to
`Prefs` (`desktop/settings.go`), with a doc comment like `UsageOff`'s. In a
new `desktop/statusbar.go`, `statusBarSwitches` and
`cleanStatusBarOff(ids []string) []string` as the arch's *Interfaces*
states: trimmed, blanks and duplicates dropped, unknown ids dropped, sorted,
never an error (D7). `SetPrefs` stores the cleaned list. Regenerate the
bindings.

Window (C7): `Section` in `shell/prefs.ts` gains `statusbar`; Settings' nav
lists "Status bar" after Usage; a new `shell/SettingsStatusBar.tsx` shows
the flat list of switches in `ORDER` (one per `StatusBarSwitch`, each with
its label and a one-line hint), saving through the page's existing
`save({ statusBarOff })` (D9). App passes `prefs.statusBarOff ?? []` as the
footer's `off`, and `StatusBar` hides every slot whose switch is off: `tasks`
hides running, blocked and done; the update notice always shows. A switch
takes effect at once through `usePrefs.reload`. Add the F17 words (the
section's title and hint, every switch's label and hint) to
`src/i18n/parts/statusbar.ts` in en, es and pt. FR-14, NFR-4, NFR-5; D7,
D8, D9.

Done when: these tests pass —
in `desktop/statusbar_test.go`: `cleanStatusBarOff` of
`[" branch", "branch", "", "quota", "later-item"]` is
`["branch", "quota"]`; of `nil` is empty; `SetPrefs` with `statusBarOff`
`["branch"]` saves it and `Prefs()` returns it after a reload of the
settings file; a settings file holding `statusBarOff: ["later-item"]`
accepts a `SetPrefs` of another field and keeps no unknown id.
In `src/shell/Settings.statusbar.test.tsx`: the nav has "Status bar"; the
section lists one switch per `StatusBarSwitch`, in `ORDER`, each a labelled
switch reachable by Tab; turning *Branch* off calls `save` with
`statusBarOff: ["branch"]`, turning it on again removes it.
In `src/shell/StatusBar.switches.test.tsx`: `off: ["branch"]` hides the
branch item; `off: ["tasks"]` hides running, blocked and done; the update
notice renders whatever `off` holds.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: A preference across Go, generated bindings and a Settings page; standard tier.
- **Dependencies**: F16.1.T2
- **Files**:
  - `desktop/settings.go`
  - `desktop/statusbar.go`
  - `desktop/statusbar_test.go`
  - `desktop/frontend/bindings/github.com/Guria-Studio/orch/desktop/models.ts`
  - `desktop/frontend/src/shell/prefs.ts`
  - `desktop/frontend/src/shell/Settings.tsx`
  - `desktop/frontend/src/shell/SettingsStatusBar.tsx`
  - `desktop/frontend/src/shell/Settings.statusbar.test.tsx`
  - `desktop/frontend/src/shell/StatusBar.tsx`
  - `desktop/frontend/src/shell/StatusBar.switches.test.tsx`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/i18n/parts/statusbar.ts`

## F17.2 — Package: no reads when off

### F17.2.T1 — A switched-off item reads nothing

Thread the switches through `useFooterData` (`shell/statusbar/data.ts`) so
each source runs only for the items that need it (FR-15, NFR-1):
`useUsage(enabled)` when `quota`, `spend` or `agents` is on (the local agents
answer comes from the store, D2); `useHostAgents` when `agents` is on;
`useSessionCount` when `terminals` is on; `useCheckout` when `branch` is on.
The Usage panel keeps its own subscription, so the footer's switches never
change what the panel or Settings › Usage show.

Done when: these tests pass —
in `src/shell/statusbar/data.test.tsx` (bindings mocked, fake timers): with
`quota`, `spend` and `agents` off and no Usage panel mounted,
`Projects.CLIUsage`, `Projects.UsageSpend` and `ChatService.ConnectedAgents`
are never called over ten fake 60 s ticks; with only `agents` on and a local
folder, `CLIUsage` is called and `ConnectedAgents` is not; with `branch` off
`Files.Checkout` is never called; with `terminals` off on a connected remote
folder `Servers.Sessions` is never called.
In `src/shell/StatusBar.off.test.tsx`: with every footer switch off and a
Usage panel mounted on the same fake store, the panel still shows every
provider and the store is read only by the panel's subscription.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Gating existing hooks plus call-count tests; standard tier.
- **Dependencies**: F17.1.T1, F15.3.T1, F16.3.T1, F16.4.T1
- **Files**:
  - `desktop/frontend/src/shell/statusbar/data.ts`
  - `desktop/frontend/src/shell/statusbar/data.test.tsx`
  - `desktop/frontend/src/shell/StatusBar.off.test.tsx`
