---
type: spec
project_id: orch
phase: 11
version: 0.1
depends_on:
  - docs/prd/004-generative-ui.md
  - docs/arch/004-generative-ui.md
  - specs/f10-show-estimate-spend.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-17
title: Generative UI — agent-supplied chart and table
---

# F11 — Generative UI: agent-supplied chart and table

Milestone M3 of `docs/prd/004-generative-ui.md` (FR-20, FR-21, FR-22 for
them; NFR-1..NFR-4), built as `docs/arch/004-generative-ui.md` lays it out
(C1, C2, C7, C8; *Work breakdown* F11). The agent can draw its own data as
a chart or a table, always under a visible "Data from the agent" mark so it
is never mistaken for orch's figures.

Rules every task here follows — those of `specs/f9-show-tasks-options.md`
and `specs/f10-show-estimate-spend.md`, plus:

- **Agent data is marked.** A `Shown` with `Source: "agent"` always renders
  the mark above its body; nothing else sets it, and nothing removes it.
- **Caps** (`MaxSeries`, `MaxPoints`, `MaxColumns`, `MaxRows`,
  `MaxCellLen`) are enforced by the schema; the window trusts nothing and
  still renders strings as text only.
- **No new dependency**: the bodies reuse `DataTable` (TanStack) and
  Recharts from F9 and F10.

Checks. Root module: `go test -race ./internal/show/... ./internal/mcp/...`
and `make lint`. Frontend: `cd desktop/frontend && pnpm typecheck && pnpm
test`.

No browser E2E package (a Wails window).

Order: F11.1.T1 and F11.1.T2 in parallel; then F11.2 and F11.3.

## F11.1 — Package: skeleton

### F11.1.T1 — Chart and table branches, passed through as agent data

Add the `chart` and `table` branches to `show.Schema` exactly as the
arch's *Tool inputs* gives them (chart: `kind` `bar` or `line`, optional
`title`, `labels`, 1..8 `series` of `{name, values}` with at most 366
points each and `values` as long as `labels` — checked in the resolve,
since JSON Schema cannot compare lengths; table: optional `title`, 1..12
`columns`, at most 200 `rows` of strings, each at most 500 characters and
as many as the columns), `ChartData` and `TableData` in `catalog.go`, and
`resolveAgent` in `internal/mcp/show_agent.go` that copies the input into
the payload with `Source: "agent"`. `textAgent` in `text_agent.go` restates
the series or the rows, prefixed "Data from the agent:". Register both in
`orch_show` and extend its description (use these only for data orch does
not hold). FR-2, FR-4, FR-20, FR-21 (Go half), NFR-2.

Done when: these tests pass —
in `internal/show/schema_test.go`: a two-series bar chart and a
three-column table are valid; nine series, 367 points, thirteen columns,
201 rows, a 501-character cell and `kind: "pie"` are invalid.
In `internal/mcp/show_agent_test.go`: a series whose `values` length
differs from `labels` returns an error result and nothing reaches the
bridge; a row with fewer cells than columns likewise; valid inputs reach
the bridge with `Source` `agent`; the text starts with "Data from the
agent:" and lists every series name.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Schema branches and a pass-through with checks; standard tier.
- **Dependencies**: F10.2.T1, F10.3.T1
- **Files**:
  - `internal/show/catalog.go`
  - `internal/show/schema.go`
  - `internal/show/schema_test.go`
  - `internal/show/text.go`
  - `internal/show/text_agent.go`
  - `internal/mcp/show.go`
  - `internal/mcp/show_agent.go`
  - `internal/mcp/show_agent_test.go`

### F11.1.T2 — The "Data from the agent" mark and the M3 bodies' slots

In `ShowItem.tsx`, render the mark "Data from the agent" (word plus icon,
never colour alone) above the body of any `Shown` with `source: "agent"`.
Register `chart` and `table` in `bodies.tsx` with stubs `AgentChart.tsx`
and `AgentTable.tsx` (heading only), and add the M3 words to
`src/i18n/parts/show.ts` in en, es and pt (the mark, "Show as table", the
chart's and table's default headings). FR-20, FR-21 (window half), NFR-4.

Done when: these tests pass in `src/shell/show/ShowItem.test.tsx` — a
payload with `source: "agent"` shows the mark; one with `source: "orch"`
does not; an agent chart title of `<img src=x onerror=alert(1)>` renders as
text.

- **Model**: claude/sonnet
- **Estimate**: 1.5h
- **Reason**: Small frame change and stubs; standard tier.
- **Dependencies**: F10.1.T2
- **Files**:
  - `desktop/frontend/src/shell/show/ShowItem.tsx`
  - `desktop/frontend/src/shell/show/ShowItem.test.tsx`
  - `desktop/frontend/src/shell/show/bodies.tsx`
  - `desktop/frontend/src/shell/show/AgentChart.tsx`
  - `desktop/frontend/src/shell/show/AgentTable.tsx`
  - `desktop/frontend/src/i18n/parts/show.ts`

## F11.2 — Package: bodies

### F11.2.T1 — The agent chart

Fill `AgentChart.tsx` with Recharts: bars or lines from `ChartData`, one
series per entry, colours from the app's tokens, a legend in words, each
point's value in its accessible name, and the same focusable "Show as
table" alternative as `SpendChart` (through `DataTable`). FR-20, NFR-1,
NFR-3.

Done when: these tests pass in `src/shell/show/AgentChart.test.tsx` — a
two-series bar chart renders both legend names; `kind: "line"` renders a
line chart; the table toggle is reachable with Tab and shows one row per
label; a series name of `[x](javascript:alert(1))` renders as text and no
link exists.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Chart reusing F10's pattern; standard tier.
- **Dependencies**: F11.1.T2
- **Files**:
  - `desktop/frontend/src/shell/show/AgentChart.tsx`
  - `desktop/frontend/src/shell/show/AgentChart.test.tsx`

### F11.2.T2 — The agent table

Fill `AgentTable.tsx` over `DataTable`: the agent's columns and rows,
sortable by any column with `aria-sort`, cells as text; no row action.
FR-21, NFR-1, NFR-3.

Done when: these tests pass in `src/shell/show/AgentTable.test.tsx` — a
three-column, ten-row table renders every cell; sorting by the second
column orders the rows and sets `aria-sort`; a cell of
`<img src=x onerror=alert(1)>` renders as text; rows have no activate
action.

- **Model**: claude/sonnet
- **Estimate**: 1.5h
- **Reason**: Thin wrapper on the shared table; standard tier.
- **Dependencies**: F11.1.T2
- **Files**:
  - `desktop/frontend/src/shell/show/AgentTable.tsx`
  - `desktop/frontend/src/shell/show/AgentTable.test.tsx`

## F11.3 — Package: docs

### F11.3.T1 — orch_show in docs/MCP.md: Chart and Table

Extend the `orch_show` section of `docs/MCP.md` with the `chart` and
`table` inputs and caps, their text results, the "Data from the agent"
mark, and when an agent should use them (data orch does not hold) rather
than Tasks, Estimate or Spend. FR-22. Nothing to test: docs only.

- **Model**: claude/haiku
- **Estimate**: 1h
- **Reason**: Docs from a written contract; cheap tier.
- **Dependencies**: F10.4.T1, F11.1.T1
- **Files**:
  - `docs/MCP.md`
