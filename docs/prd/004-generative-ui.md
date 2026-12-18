---
type: prd
project_id: orch
version: 0.1
generated_by: orch-prd
generated_at: 2026-12-17
title: Generative UI in the desktop chat
---

# Generative UI in the desktop chat

## Problem

The desktop chat (`desktop/`, the conversation panel) is where the operator
asks an agent about the project it is working on, and the agent answers with
orch's MCP tools (`orch_list_tasks`, `orch_run_status`, `orch_budget`…,
`internal/mcp/server.go:122-234`), which the chat hands it on every
conversation (`desktop/chat.go:342-349`). Every answer comes back as text.
"How is the project going?" becomes a paragraph listing task ids and
statuses; "what will the next run cost?" becomes prose around numbers the
agent copied out of a JSON result, which the operator then has to find again
on the Tasks page before acting on them.

That costs the operator twice. Reading a status table written as sentences is
slow, and nothing in it can be clicked: opening the blocked task the agent
just mentioned, or starting the run whose cost it just quoted, means leaving
the chat and finding the same thing by hand. And the numbers are only as good
as the agent's copy: a model that rounds, drops a provider or invents a total
gives the operator a wrong figure in the same confident voice as a right one.

A freelancer who answers to a client feels this most: "what will the next
run cost?" is the question they must answer before spending the client's
money, and today the chat's answer is a paragraph they cannot trust without
checking it on another page.

## Users

- **The operator, solo developer** — runs orch on their own project from the
  desktop app, on this Mac or on a server, and asks the chat agent where the
  work stands and what to do next. Today they read the agent's text and
  then go to the Tasks page or the run panel to act.
- **The operator, freelancer accountable to a client** — the same person,
  who must justify spend and progress to someone else. They need the chat's
  figures to be orch's own figures, and a decision they make in the chat
  (run now, pick option B) to be deliberate and visible.

## Goals

- **G1** — Asking the chat agent "how is the project going?" or "what will
  the next run cost?" shows a visual component in the conversation — a task
  table, an estimate, a spend chart — instead of a wall of text, and the next
  step (open a task, start the run) is one click away from it.
- **G2** — Every number an orch-native component shows comes from orch's
  own state, never from the agent's words: the agent picks *what* to show,
  orch fills in the figures.
- **G3** — When the agent needs a decision, the operator answers it with one
  click on a set of options, and the agent receives the choice in the same
  turn.
- **G4** — The components widen nothing: no code, markup or script supplied
  by an agent ever runs in the app, and agents dispatched by `orch run`, where
  no one is watching, never see the feature.

## Non-goals

- **The web dashboard, the client page (`orch publish`) and agents dispatched
  by `orch run`.** Only the desktop chat renders components; a run's agents
  are not offered the tool at all (FR-1).
- **A light theme.** The app has none today; the components are styled for
  the existing dark one.
- **The DAG graph as a component.** The Tasks page keeps it.
- **Components that change data** — changing a task's status from the table,
  editing a route from the estimate. The components show and navigate; the
  only action with an effect, starting a run, goes through the run panel's
  existing flow (FR-14).
- **A2UI and MCP Apps.** Recorded as future compatibility paths
  (*Assumptions*), not built.
- **Generative UI for third-party MCP servers.** Only orch's own tool
  renders; another server's tools keep their plain rows.
- **A generative-UI framework** (OpenUI, json-render, A2UI). The catalog is a
  fixed set of components written in the app (NFR-6).

## Functional requirements

### The tool and where it exists

- **FR-1** — orch's MCP server offers a tool, `orch_show`, only when it was
  started by the desktop chat. The same `orch mcp` started any other way —
  by a project's `.mcp.json`, by an agent `orch run` dispatched, by another
  MCP client — does not list it. *Acceptance:* in a desktop chat on a local
  project and in one on a server project, the agent's tool list contains
  `orch_show`; `orch mcp` started from a terminal with the project's
  `.mcp.json` configuration lists every other `orch_*` tool and not
  `orch_show`; an agent dispatched by `orch run` in the same project lists
  no `orch_show`.
- **FR-2** — `orch_show` takes `{component, …}` where `component` names one
  entry of the catalog and the other fields are that component's selector or
  data. Its input is declared as a schema and checked before anything else
  happens: an unknown component, a missing required field, a field of the
  wrong type, a value out of its range or an input over the size caps
  (NFR-2) fails the tool call with a message naming the field, and nothing
  is shown in the chat. *Acceptance:* `{component:"gantt"}`,
  `{component:"spend", days:"x"}`, `{component:"spend", days:1000}` and
  `{component:"options"}` with no choices each return an error result naming
  the offending field, and the conversation shows the failed tool row and no
  component.
- **FR-3** — When the agent calls `orch_show` with a valid input, the
  desktop chat shows the component in the conversation where the tool's row
  would have been, instead of that row. *Acceptance:* asking "show me the
  blocked tasks" in a project with two blocked tasks shows one task table in
  the agent's turn, at the point the agent called the tool, and no
  `orch_show` tool row.
- **FR-4** — `orch_show` also returns a plain-text result that carries the
  same information (the rows, the figures, the choice), so the agent can
  talk about it and a client that does not render components still gets a
  useful answer. *Acceptance:* the tool result of a Tasks call lists every
  task id, title and status shown in the table; the result of an Estimate
  call states the cost, the duration and the per-provider split shown.
- **FR-5** — Components work the same in a chat on a project on this Mac and
  in a chat on a project on a server (PRD 002). On a server, the figures are
  the server project's. *Acceptance:* the same Tasks request in a local chat
  and in a chat on `devbox` shows each project's own tasks; disconnecting
  from `devbox` while a component is shown leaves it on screen, and its
  click actions answer with the server's offline message (PRD 002 FR-4)
  until the server is back.
- **FR-6** — A component stays in the conversation as it was shown: a saved
  conversation reopened after the app restarts shows the same component with
  the same figures, labelled with the time they were read; it does not
  re-read them silently. *Acceptance:* show the spend chart, quit, relaunch,
  reopen the conversation: the chart is there with the same bars and an "as
  of <time>" label.
- **FR-7** — A component whose content the window cannot draw (a newer
  component an older app does not know, data it cannot read) shows the
  tool's text result in place of the component, never an empty space or a
  broken conversation. *Acceptance:* a tool call naming a component the
  window lacks shows the text result inside a "cannot show this component"
  frame; the rest of the conversation renders.
- **FR-8** — The tool's description tells the agent what each component is
  for and when to use it (a status question → Tasks; a cost question →
  Estimate; a decision → Options), so a plain question reaches the right
  component without the operator naming it. *Acceptance:* in a fresh chat,
  "how is the project going?" leads the agent to call `orch_show` with the
  Tasks component (checked by reading the tool description: it names this
  question).

### Tasks (M1)

- **FR-9** — The Tasks component takes a selector, never rows: by status,
  phase, ids, "ready to dispatch" and a row limit — the filters
  `orch_list_tasks` already takes — and orch fills it from the project's own
  state with each task's id, title, status, phase and dependencies count.
  *Acceptance:* `{component:"tasks", filter:{status:["blocked"]}}` shows
  exactly the tasks the Tasks page shows as blocked, with the same statuses;
  an input that also carries a `rows` field is refused (FR-2).
- **FR-10** — The table can be sorted by any column and, for a status, shows
  the status in words as well as by colour. Clicking a row (or Enter on it)
  opens that task's page, the same page the Tasks list opens. *Acceptance:*
  sorting by status orders the rows; activating `F2.1.T3`'s row opens
  `F2.1.T3`'s task page in the window.
- **FR-11** — A selector that matches no task shows an explicit empty state
  naming the filter, and the text result says the same. *Acceptance:*
  `{component:"tasks", filter:{status:["blocked"]}}` in a project with no
  blocked task shows "No blocked tasks", and so does the text result.

### Options (M1)

- **FR-12** — The Options component shows a question and two or more
  choices, all written by the agent, and the tool call **waits** for the
  operator: clicking a choice returns that choice to the agent as the tool's
  result, in the same turn. After the click, the component shows which one
  was chosen and accepts no other. *Acceptance:* the agent asks "Which spec
  wins?" with choices "A" and "B"; the turn shows "working" until the
  operator clicks "B"; the agent's next words reflect "B"; the component
  shows "B" as chosen and its buttons are disabled.
- **FR-13** — An Options call that is not answered ends without a choice and
  says why: the operator dismisses it (*None of these*) → `dismissed`; the
  turn is cancelled (Stop) or the conversation closed → `cancelled`; no
  answer within the time limit (*Assumptions*) → `timed_out`. Each returns
  to the agent as the tool's result, and the component shows the outcome.
  *Acceptance:* each of the four endings, reproduced, gives the agent its own
  result word and leaves the component showing that outcome, with no button
  enabled.
- **FR-14** — A waiting Options call in a chat on a server keeps waiting
  while the Mac is away, as a permission request does (PRD 002 FR-46), and is
  shown again, answerable, when the window reattaches. *Acceptance:* the
  agent asks; the operator disconnects from `devbox` and reconnects within the
  time limit; the question is shown, unanswered, and a click returns the
  choice to the agent.

### Estimate (M2)

- **FR-15** — The Estimate component takes a selector — the `--only` glob and
  `--max-tasks` of `orch run`, both optional — and shows what `orch estimate`
  would print for it: how many tasks the next run would dispatch, the cost
  and the wall-clock time, the cost by provider, how many past attempts the
  figures come from and how confident they are, and the backlog tasks a run
  would skip. *Acceptance:* the component's figures equal those of
  `orch estimate --json` run at the same moment with the same flags.
- **FR-16** — The Estimate component has a **Run** button that takes the
  operator to the project's run panel and asks them to confirm the run there,
  with the estimate in view; nothing starts on the first click, and nothing
  starts without the confirmation. When a run is already going, or the
  project's server is offline, Run is disabled and says why. *Acceptance:*
  clicking Run opens the project's tasks view with the run panel and a
  confirmation; cancelling it starts nothing; confirming starts the same run
  the panel's own Start starts; with a run going, Run reads "a run is already
  going".
- **FR-17** — The Estimate component has an **Adjust** button that puts a
  follow-up in the chat's composer ("Adjust the run: ") for the operator to
  complete and send; it sends nothing by itself. *Acceptance:* clicking
  Adjust fills the composer with the follow-up and focuses it; no message is
  sent until the operator presses Send.

### Spend (M2)

- **FR-18** — The Spend component takes a number of days (default 14, from 1
  to 90) and shows, from orch's own record of this project's spend, the cost
  per provider per day over those days as a chart, with each provider's total
  for the period. *Acceptance:* `{component:"spend", days:7}` shows seven days
  whose per-provider sums equal the project's recorded spend for those days
  (the database's `spend` rows, UTC days), and the totals match.
- **FR-19** — A period with no recorded spend shows an explicit empty state,
  not an empty chart. *Acceptance:* a project never run shows "No spend
  recorded in the last 14 days".

### Agent-supplied chart and table (M3)

- **FR-20** — A generic **Chart** component (bars or lines, one or more
  series) draws data the agent supplies, and always shows a visible mark
  "Data from the agent", so it is never mistaken for orch's own figures.
  *Acceptance:* a chart with two series of five points renders both, with the
  mark visible above it; its text result restates the series.
- **FR-21** — A generic **Table** component shows columns and rows the agent
  supplies, sortable by column, with the same "Data from the agent" mark. Its
  cells are text. *Acceptance:* a three-column table with ten rows renders,
  sorts by any column, and shows the mark.

### Documentation

- **FR-22** — `docs/MCP.md` documents `orch_show`: its input per component,
  its text result, the Options outcomes, and that it exists only in the
  desktop chat. *Acceptance:* `docs/MCP.md` has an `orch_show` section that
  covers each component of the catalog shipped so far.

## Non-functional requirements

- **NFR-1 — Security: nothing from the agent runs.** No code, HTML, script,
  style or URL supplied by an agent is executed, injected or loaded. Every
  string an agent supplies (a question, a choice, a chart label, a table
  cell) is drawn as plain text: not Markdown, not HTML, not a link.
  *Check:* a choice of `<img src=x onerror=alert(1)>` and a cell of
  `[x](javascript:alert(1))` are shown literally, and nothing loads or runs.
- **NFR-2 — Size caps.** The tool's whole input is at most 64 KiB. Tasks: at
  most 200 rows shown, with "and N more" beyond. Options: 2 to 8 choices,
  each at most 200 characters; the question at most 500. Spend: 1 to 90
  days. Chart: at most 8 series of at most 366 points. Table: at most 12
  columns and 200 rows, each cell at most 500 characters. Anything over a
  cap is refused by FR-2, not truncated silently.
- **NFR-3 — Accessibility.** Tables are keyboard-navigable and sortable from
  the keyboard, with `aria-sort` on the sorted column; a chart is reachable
  by keyboard and its values are readable without a mouse (a focusable
  summary or an equivalent table); a status is never told by colour alone;
  Options are buttons in tab order with the chosen one announced.
- **NFR-4 — Languages.** Every word a component adds (headings, empty states,
  buttons, the "Data from the agent" mark, the outcomes of FR-13) exists in
  English, Spanish and Portuguese; numbers, money and dates follow the
  window's language. The agent's own strings are shown as written.
- **NFR-5 — Bundle budget.** The chart and table libraries load only when a
  component is first shown, in their own chunk, never in the app's main
  bundle; that chunk is at most **200 KB gzipped** (the spike measured about
  152 KB for the three components), and the main bundle grows by at most
  **10 KB gzipped**.
- **NFR-6 — Constraint: the visual layer.** Charts are drawn with
  **Recharts** and tables with **TanStack Table**, styled with the app's own
  Tailwind tokens. Both are **new third-party dependencies** of
  `desktop/frontend`, stated as such in the PR that adds them (`CLAUDE.md`).
  No generative-UI framework (OpenUI, json-render, A2UI) is used. Decided by
  a spike (PR #848, closed; screenshots there).
- **NFR-7 — Constraint: the protocol.** The tool is an orch MCP tool whose
  input schema is declared and enforced in Go by the MCP go-sdk (with
  jsonschema-go, both already in `go.mod`); invalid input never reaches the
  window (FR-2).
- **NFR-8 — Real numbers.** An orch-native component's schema has no field
  for figures: its rows and numbers can only come from orch's state. A test
  per component proves an input carrying figures is refused.
- **NFR-9 — Responsiveness.** On a local project of 500 tasks and 10,000
  spend rows, a Tasks, Estimate or Spend component appears within 1 second of
  the tool call; on a server project, within 1 second plus the connection's
  round trip (PRD 002's reference link).

## Assumptions

Decisions taken under the maintainer's "decide and go automatic"
(2026-12-17), each open to challenge.

- **Users and outcome**: whoever operates orch from the desktop chat, solo
  developer or freelancer accountable to a client; the outcome is a visual
  component, acted on in one click, instead of a wall of text.
- **Protocol**: one new MCP tool, `orch_show`, input `{component, …}`,
  declared and validated in Go by the go-sdk; the desktop chat recognises its
  calls and renders the component in place of the tool row (today's rows:
  `desktop/frontend/src/shell/ToolRow.tsx`, `ToolRun.tsx`, after PR #846);
  the tool also returns meaningful text so other clients degrade gracefully.
- **Data source is mixed**: Tasks, Estimate and Spend take a selector and orch
  fills real data from its own state; Chart and Table take agent data and
  carry a visible "Data from the agent" mark; Options takes agent-written
  choices.
- **Options waits** for the operator's choice and returns it to the agent,
  like a permission request, with a timeout and cancel; a cancelled turn
  resolves it as cancelled.
- **Options time limit: 10 minutes**, then `timed_out`. Long enough to read
  and think, short enough that a forgotten question does not hold a turn.
- **Options can be dismissed** (*None of these* → `dismissed`), so the
  operator is never forced to pick an option they disagree with; they can
  then say what they want in the composer.
- **First catalog**: Tasks, Estimate, Options, Spend. The generic Chart and
  Table come in a later milestone (M3) rather than the first, because they
  need their own trust mark, caps and tests and the first milestone is
  complete without them.
- **Run never starts silently**: the Estimate's Run goes through the run
  panel's flow with a confirmation (FR-16).
- **Adjust fills the composer** with a follow-up for the operator to finish;
  the agent can then show a new Estimate with a different selector. Editing
  the selector inside the component would make it a form, which this PRD
  keeps out (*Non-goals*, components that change data).
- **Spend's source is the project's own spend records** (the `spend` table
  in orch's database, by provider and UTC day), the same records the budget
  gate and `orch estimate` read — not the Usage panel's reading of each CLI's
  logs, which is per machine and not per project.
- **Default spend period: 14 days**, cap 90.
- **Saved conversations keep components as snapshots** (FR-6), labelled with
  the time read, rather than re-reading on open: a transcript should show
  what the operator saw when they decided.
- **The visual layer** is Recharts + TanStack Table with the app's Tailwind
  tokens, decided by the spike (PR #848, closed). OpenUI was rejected: 159
  dependencies, devtools loaded from a CDN in development, install
  telemetry. No generative-UI framework.
- **Where**: the desktop chat only, local and remote projects. Not the web
  dashboard, the client page, or agents dispatched by `orch run`, which must
  not see the tool (FR-1).
- **Out of scope** as listed under *Non-goals*; A2UI and MCP Apps are kept as
  future compatibility paths: the catalog's input shapes are plain JSON
  that could later be emitted as A2UI messages or served as an MCP App
  resource without changing what the agent sends.
- **Security and NFRs** as decided: nothing agent-supplied runs; text is
  text; size caps; accessibility; en/es/pt; a bundle cap (NFR-5) set above
  the spike's ~152 KB gz measurement to leave room for the app's own
  component code.
- **Target**: before the public launch (2026-11-03 in `CLAUDE.md`'s
  *Current context*, which is already past on this PRD's date; the gate is
  whatever launch date is current).
- **Docs follow commands**: the `orch_show` section in `docs/MCP.md` is part
  of the implementation (FR-22).

## Open questions

1. **Agents' own tool-call timeouts.** An Options call waits up to 10
   minutes, but an agent CLI may give up on an MCP tool call sooner (some
   default to about a minute). If one does, the operator's later click
   reaches no one. Does the architecture keep the call alive (progress
   notifications), shorten the limit per agent, or show the timeout the
   agent imposed? *Owner: the architecture (`orch-arch`), confirmed by the
   maintainer if it changes FR-13's limit.* **Answered in
   `docs/arch/004-generative-ui.md`, decision D5, for the maintainer to
   confirm.**
   **Resolved 2026-12-17:** the maintainer confirmed D5 — while an Options
   waits, `orch_show` sends an MCP progress notification every 15 s; an
   agent that abandons the call anyway leaves the component `cancelled`
   ("the agent stopped waiting"); FR-13's 10-minute limit is kept.
2. **A permission card before every component.** Some agents ask the
   operator's permission before calling any MCP tool not yet allowed. A
   permission card in front of every task table would defeat G1. Does the
   chat pre-allow `orch_show` for the agents it starts, and how, per agent?
   *Owner: the architecture.*
   **Resolved 2026-12-17:** accepted as `docs/arch/004-generative-ui.md`
   states (Assumptions): no pre-allow mechanism is added, because ACP
   offers none a client can set per tool; the permission card's *allow
   always* covers the rest of the session, and `orch claude-permissions`
   already allows `mcp__orch` for a project. `docs/MCP.md` documents this
   as part of the implementation (task F9.5.T1).
3. **What "range" the Estimate shows.** `orch estimate` computes one cost
   and one duration plus a confidence (`internal/estimate/estimate.go:52-69`),
   not a low–high range. Is a confidence label beside the figures enough for
   M2, or does the estimate gain a range? *Owner: the maintainer, on the
   architecture's proposal.* **Proposed in `docs/arch/004-generative-ui.md`,
   decision D8 (confidence label, no range in M2), for the maintainer to
   confirm.**
   **Resolved 2026-12-17:** the maintainer confirmed D8 — the Estimate
   shows `orch estimate`'s point cost and duration with its confidence
   label and past-attempt count; no range in M2.

## Milestones

- **M1 — The tool, Tasks and Options**: FR-1, FR-2, FR-3, FR-4, FR-5, FR-6,
  FR-7, FR-8, FR-9, FR-10, FR-11, FR-12, FR-13, FR-14, FR-22 (Tasks and
  Options sections). Asking "what is blocked?" shows a table whose rows open
  their tasks; a question from the agent is answered with one click. Proves
  the tool, the desktop-only gate, the rendering in place of the row, the
  waiting call and the snapshot in saved conversations, locally and on a
  server.
- **M2 — Estimate and Spend**: FR-15, FR-16, FR-17, FR-18, FR-19, FR-22
  (their sections). "What will the next run cost?" shows the estimate with
  Run and Adjust; "what have we spent?" shows the chart. Brings in the chart
  library and the bundle budget (NFR-5).
- **M3 — Agent-supplied chart and table**: FR-20, FR-21, FR-22 (their
  sections). The agent can draw its own data, always marked as such.
