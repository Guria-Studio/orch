---
type: spec
project_id: orch
phase: 10
version: 0.1
depends_on:
  - docs/prd/004-generative-ui.md
  - docs/arch/004-generative-ui.md
  - specs/f9-show-tasks-options.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-17
title: Generative UI — Estimate and Spend
---

# F10 — Generative UI: Estimate and Spend

Milestone M2 of `docs/prd/004-generative-ui.md` (FR-15..FR-19, FR-22 for
Estimate and Spend; NFR-1, NFR-3..NFR-6, NFR-8, NFR-9), built as
`docs/arch/004-generative-ui.md` lays it out (C1, C2, C3, C7, C8; decisions
D7, D8, D9; *Work breakdown* F10). "What will the next run cost?" shows the
estimate with Run and Adjust; "what have we spent?" shows a spend chart per
provider.

Rules every task here follows — those of `specs/f9-show-tasks-options.md`
(the bridge gate, figures from orch, agent text is text, caps from
`internal/show/catalog.go`, en/es/pt, test-first with no sleeps, bindings
regenerated, never by hand), plus:

- **New dependency.** `recharts` is new to `desktop/frontend` (D7, PRD
  NFR-6): the PR that adds it says so. It lives only in the lazy chunk of
  `shell/show/bodies.tsx`; `bundle.test.ts` forbids it from `main.tsx`'s
  static graph and `scripts/chunk-budget.mjs` caps the chunk at 200 KB gz.
- **Same numbers as the CLI.** The Estimate component's figures are
  `project.Estimate`'s, the function `orch estimate` calls; Spend reads
  `Backend.AllSpend` and parses timestamps with `state.ParseTS`.
- **No run starts from the chat (D9).** Run opens the tasks tab with
  `confirmRun`; only `RunPanel`'s confirmation calls `start`.

Checks. Root module: `go test -race ./internal/show/... ./internal/mcp/...
./internal/project/... ./internal/cli/...` and `make lint`. Frontend: `cd
desktop/frontend && pnpm typecheck && pnpm test`.

No browser E2E package (a Wails window).

Order: F10.1.T1 and F10.1.T2 (the window's skeleton depends on the Go one
for the payload types it mirrors only through the arch, so they may run in
parallel); then F10.2 and F10.3 in parallel; F10.4 last.

## F10.1 — Package: skeleton

### F10.1.T1 — Estimate and Spend branches, and Project.Estimate

Add the `estimate` and `spend` branches to `show.Schema` with the inputs
of the arch's *Tool inputs* (`only` a string, `max_tasks` an integer ≥ 0;
`days` 1..90, default 14), and `EstimateData`, `SpendData`, `SpendDay` to
`catalog.go`. Move `projectEstimate` from `internal/cli/estimate.go:62-75`
to `(*Project).Estimate(ctx, only, maxTasks)` in
`internal/project/estimate.go`, and make `orch estimate` call it (its output
unchanged). Register the new branches in `orch_show` (`Schema(Tasks,
Options, Estimate, Spend)`), extend the description (a cost question →
estimate; a spend question → spend), and add stubs `resolveEstimate` in
`show_estimate.go` and `resolveSpend` in `show_spend.go`, `textEstimate`
in `text_estimate.go` and `textSpend` in `text_spend.go`, which F10.2 and
F10.3 fill. FR-2, FR-15 groundwork, FR-18 groundwork, NFR-8.

Done when: these tests pass —
in `internal/show/schema_test.go`: `{component:"estimate"}`,
`{component:"estimate", only:"F2.*", max_tasks:3}` and
`{component:"spend", days:7}` are valid; `{component:"spend", days:0}`,
`days:91`, `days:"x"`, `{component:"estimate", cost_usd:1}` and
`{component:"spend", daily:[]}` are invalid.
In `internal/project/estimate_test.go`: on a fixture project,
`Project.Estimate` equals what `estimate.Compute` gives for the same
inputs, with and without `only`/`maxTasks`.
In `internal/cli/` (the existing `orch estimate` tests): unchanged output.
In `internal/mcp/show_test.go`: the tool list's `orch_show` schema accepts
the four components.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Schema extension and a function move; standard tier.
- **Dependencies**: F9.2.T1, F9.3.T1, F9.4.T1
- **Files**:
  - `internal/show/catalog.go`
  - `internal/show/schema.go`
  - `internal/show/schema_test.go`
  - `internal/show/text.go`
  - `internal/show/text_estimate.go`
  - `internal/show/text_spend.go`
  - `internal/project/estimate.go`
  - `internal/project/estimate_test.go`
  - `internal/cli/estimate.go`
  - `internal/mcp/show.go`
  - `internal/mcp/show_estimate.go`
  - `internal/mcp/show_spend.go`
  - `internal/mcp/show_test.go`

### F10.1.T2 — Recharts in the lazy chunk, and Run's confirmation path

Add `recharts` to `desktop/frontend` (**new third-party dependency**: say
so in the PR description) and forbid it in `bundle.test.ts`. Register
`estimate` and `spend` in `shell/show/bodies.tsx` with stubs
`EstimateCard.tsx` and `SpendChart.tsx` (heading only; F10.2 and F10.3 fill
them), the latter importing Recharts so the chunk carries it. Add the M2
words to `src/i18n/parts/show.ts` in en, es and pt (Run, Adjust, "a run is
already going", "Confirm the run", the estimate's labels, "No spend
recorded in the last {days} days", the chart's table caption). Add
`confirmRun?: boolean` to the `tasks` tab (`src/tabs.ts:10`) and to
`RunPanel` (`src/shell/RunPanel.tsx`): when set, the panel shows a
confirmation once ("Start the run?" with Start and Cancel) and Start calls
its existing `start` (`RunPanel.tsx:58`); Cancel starts nothing. Wire
`actions.runRequest(root)` in `App.tsx` to `open({kind: "tasks", root,
confirmRun: true})`. FR-16 path, NFR-5, NFR-6.

Done when: these tests pass —
in `src/shell/RunPanel.test.tsx`: with `confirmRun` the confirmation shows
and `Projects.StartRun` is not called; confirming calls it once;
cancelling never calls it; without `confirmRun` nothing changes.
In `src/tabs.test.ts`: a tasks tab with `confirmRun` keeps the key of the
same tab without it (one tasks tab per root).
In `src/bundle.test.ts`: `main.tsx` statically reaches no `recharts`.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Dependency wiring and a confirm step in an existing panel; standard tier.
- **Dependencies**: F9.2.T2, F9.3.T2
- **Files**:
  - `desktop/frontend/package.json`
  - `desktop/frontend/pnpm-lock.yaml`
  - `desktop/frontend/src/bundle.test.ts`
  - `desktop/frontend/src/shell/show/bodies.tsx`
  - `desktop/frontend/src/shell/show/EstimateCard.tsx`
  - `desktop/frontend/src/shell/show/SpendChart.tsx`
  - `desktop/frontend/src/i18n/parts/show.ts`
  - `desktop/frontend/src/tabs.ts`
  - `desktop/frontend/src/tabs.test.ts`
  - `desktop/frontend/src/shell/RunPanel.tsx`
  - `desktop/frontend/src/shell/RunPanel.test.tsx`
  - `desktop/frontend/src/App.tsx`

## F10.2 — Package: estimate

### F10.2.T1 — Resolve the Estimate from the project

Fill `resolveEstimate`: `Project.Estimate(ctx, only, max_tasks)` into
`EstimateData` with the selector echoed and `Running:
project.RunLockHeld(stateDir)` (`internal/project/steer.go:276`, the
`StateDir` already in `mcp.Options`). Fill `textEstimate`: the task count,
cost (USD, two decimals) and wall time (`estimate.Duration`), the cost by
provider, the confidence and past attempts, the backlog tasks a run would
skip, and "a run is already going" when `Running`. No range (D8). FR-4,
FR-15, NFR-9.

Done when: these tests pass in `internal/mcp/show_estimate_test.go` — the
payload's `estimate` equals `Project.Estimate`'s for the same selector on a
fixture with past spend; `Running` is true with a held run lock and false
without; the text names every provider of `cost_by_backend` with its cost
and the confidence; a project with no history says confidence "none".

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Resolve over an existing pure function; standard tier.
- **Dependencies**: F10.1.T1
- **Files**:
  - `internal/mcp/show_estimate.go`
  - `internal/mcp/show_estimate_test.go`
  - `internal/show/text_estimate.go`
  - `internal/show/text_estimate_test.go`

### F10.2.T2 — The Estimate card with Run and Adjust

Fill `EstimateCard.tsx`: the task count, cost and wall time as headline
figures (money and durations through `fmt`), a per-provider breakdown
(text list or a small bar list, values always written), the confidence as
a word with the past-attempt count, and the backlog note. **Run** calls
`actions.runRequest(root)` (the conversation's project root) — disabled
with "a run is already going" when `running`, and with the server's offline
reason when the conversation's server is offline. **Adjust** calls
`actions.draft("Adjust the run: ")` in the window's language; nothing is
sent. FR-15, FR-16, FR-17, NFR-3, NFR-4.

Done when: these tests pass in `src/shell/show/EstimateCard.test.tsx` — a
payload renders its cost, wall time and every provider's cost; Run calls
`runRequest` with the root; with `running: true` Run is disabled and says
why; with the server offline Run is disabled with the offline reason;
Adjust calls `draft` and nothing calls `ChatService.Send`; confidence
renders as a word.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Presentational component with two actions; standard tier.
- **Dependencies**: F10.1.T2
- **Files**:
  - `desktop/frontend/src/shell/show/EstimateCard.tsx`
  - `desktop/frontend/src/shell/show/EstimateCard.test.tsx`

## F10.3 — Package: spend

### F10.3.T1 — Spend by day and provider

Add `(*Project).SpendByDay(ctx, days, now)` in
`internal/project/spend.go`: `Backend.AllSpend(ctx, since)` from the start
of the UTC day `days-1` days before `now`, grouped by UTC day and backend,
costs summed and rounded to cents, every day of the period present (empty
ones included), plus per-backend totals; timestamps through
`state.ParseTS`. Fill `resolveSpend` (default 14 days) and `textSpend`: the
period, each provider's total, and the daily costs; with nothing recorded,
"No spend recorded in the last N days" (PRD FR-19). FR-4, FR-18, FR-19,
NFR-9.

Done when: these tests pass —
in `internal/project/spend_test.go`: rows on three days for two backends
sum per day and backend; a row at 23:59:59Z and one at 00:00:00Z land on
different days; a row with a `+00:00` timestamp is counted (ParseTS); a row
older than the period is left out; seven days give seven entries, empty
ones included; totals equal the sum of the days.
In `internal/mcp/show_spend_test.go`: `{component:"spend"}` resolves 14
days; `days: 7` resolves 7; an empty project gives the "No spend recorded"
text.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Aggregation with time-zone edges; standard tier.
- **Dependencies**: F10.1.T1
- **Files**:
  - `internal/project/spend.go`
  - `internal/project/spend_test.go`
  - `internal/mcp/show_spend.go`
  - `internal/mcp/show_spend_test.go`
  - `internal/show/text_spend.go`
  - `internal/show/text_spend_test.go`

### F10.3.T2 — The spend chart, reachable by keyboard

Fill `SpendChart.tsx` with Recharts: stacked bars per day, one series per
provider, colours from the app's tokens; the per-provider totals as a
legend written in numbers; a focusable "Show as table" toggle that renders
the same data through `DataTable` (keyboard and screen reader path,
NFR-3), and each bar's value in its accessible name; the empty state when
every day is empty. FR-18, FR-19, NFR-3, NFR-4.

Done when: these tests pass in `src/shell/show/SpendChart.test.tsx` — a
two-provider payload renders both legend totals; the table toggle is
reachable with Tab and shows one row per day with each provider's cost; an
all-empty payload shows "No spend recorded in the last 14 days"; provider
names are rendered as text.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Chart with an accessible alternative; standard tier.
- **Dependencies**: F10.1.T2
- **Files**:
  - `desktop/frontend/src/shell/show/SpendChart.tsx`
  - `desktop/frontend/src/shell/show/SpendChart.test.tsx`

## F10.4 — Package: docs

### F10.4.T1 — orch_show in docs/MCP.md: Estimate and Spend

Extend the `orch_show` section of `docs/MCP.md` with the `estimate` and
`spend` inputs, their text results, that the estimate's figures are `orch
estimate`'s (no range; confidence shown), that Run never starts a run
without the run panel's confirmation, and spend's source (the project's
spend records, UTC days, 1–90 days). FR-22. Nothing to test: docs only.

- **Model**: claude/haiku
- **Estimate**: 1h
- **Reason**: Docs from a written contract; cheap tier.
- **Dependencies**: F9.5.T1, F10.2.T1, F10.3.T1
- **Files**:
  - `docs/MCP.md`
