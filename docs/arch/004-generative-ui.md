---
type: arch
project_id: orch
version: 0.1
depends_on:
  - docs/prd/004-generative-ui.md
  - docs/arch/000-discovery.md
  - docs/arch/002-remote-workspace.md
generated_by: orch-arch
generated_at: 2026-12-17
title: Generative UI in the desktop chat — architecture
---

# Generative UI in the desktop chat — architecture

## Context

The desktop chat drives an ACP agent through `internal/chat` (one
`chat.Session` per conversation, `internal/chat/chat.go:74-106`), started by
`internal/workspace/local.Chats` on this Mac and, for a project on a server,
by the same type inside the server's daemon (arch 002, C11;
`internal/workspace/local/chat.go:22-26`). Every conversation is handed
orch's MCP server as `orch mcp` with `ORCH_PROJECT_ROOT` set
(`desktop/chat.go:342-349` on the Mac, `internal/workspace/local/mcp.go:22-31`
on a server); the agent launches that process itself, so `orch mcp` is the
agent's child, not the app's. `orch mcp` registers twelve tools
(`internal/mcp/server.go:122-234`) and knows nothing of who started it
(`internal/cli/mcp.go:28-89`).

The window sees the agent only through ACP events. A tool call becomes an
`Item` of kind `tool` built from the update's `title`, `status`, `kind` and
`content` (`desktop/frontend/src/chat.ts:108-118`); `rawInput` and
`rawOutput` are dropped, and the row is drawn by `ToolRow`
(`desktop/frontend/src/shell/ToolRow.tsx:36-74`), folded into runs by
`groupRuns` (`desktop/frontend/src/chatView.ts:104-122`). The one place
where the agent waits on the person is the permission request: the session
holds a pending entry, emits `permission`, and blocks until `Answer`,
`Cancel` or `Close` releases it (`internal/chat/chat.go:469-566`); on a
server the daemon's `chatLog` keeps the pending requests so a reattach shows
them again (`internal/workspace/daemon/handlers_chat.go:411-465`), and
`ChatService.Answer` routes the click to either side
(`desktop/chat.go:217-229`).

The PRD adds a tool, `orch_show`, whose calls the desktop chat renders as
components. Two facts shape the design. First, an orch-native component's
figures must come from orch's state, and the agent's tool call is the only
thing that knows *which* figures it asked for — so the data has to be
resolved inside `orch mcp`, where the project is open, not in the window.
Second, the window cannot rely on reading a tool's input or result through
ACP: the client throws `rawInput` away today, and what each agent puts in a
tool call's title and content differs per agent. So `orch mcp` hands the
resolved component to the chat session over a **side channel** the session
opens for it, the session emits it as a chat event like a permission
request, and the existing event path (local emit, the daemon's log, the
remote attach) carries it to the window. The same channel answers the PRD's
"how does the server know it serves the desktop chat": the tool exists only
when that channel was handed to it.

## Components

### C1 — The catalog (Go, `internal/show/`, new)

**Responsibility.** What a component *is*, independent of who resolves or
draws it: the input schema per component (a `*jsonschema.Schema`, a
`oneOf` discriminated by `component`, `additionalProperties: false` on
every branch), the resolved payload types (`Shown` and the per-component
`Data`), the size caps of PRD NFR-2 as named constants, the plain-text
rendering of a payload (`Text`), and the side-channel protocol (`Bridge`
listener for the chat side, `Dial` for the MCP side). Pure apart from the
socket: no project, no database.

**Owns.** `internal/show/catalog.go` (component names, caps, `Shown`, data
types), `schema.go` (the input schema; one branch per component, added per
phase), `text.go`, `bridge.go` (listener + dialer + wire format),
`*_test.go`.

**Calls.** `github.com/google/jsonschema-go/jsonschema` (already in `go.mod`
as an indirect dependency, `go.mod:22`; it becomes a direct one — no new
module).

### C2 — `orch_show` in the MCP server (Go, `internal/mcp/show.go`, `internal/cli/mcp.go`)

**Responsibility.** Register `orch_show` **only** when `Options.Show` is set
(the dialer built from the environment, D2); validate input through the
go-sdk with C1's schema (`mcpsdk.AddTool` with `Tool.InputSchema` set — an
invalid input never reaches the handler: the SDK returns an error result,
`go-sdk@v1.7.0/mcp/server.go:358-365`); resolve the selector against the
project (Tasks: the same filters as `orch_list_tasks`,
`internal/mcp/tasks.go:57-107`, factored into one function both tools call;
Estimate: `project.Estimate`, C3; Spend: `project.SpendByDay`, C3); send the
resolved `Shown` over the bridge; and return `show.Text(shown)` (plus the
choice for Options) as the tool result. For Options it waits on the bridge
and sends MCP progress notifications while it waits (D5).

**Owns.** `internal/mcp/show.go`, `internal/mcp/show_test.go`, the
`Show` field of `mcp.Options` and its registration in `NewServer`
(`internal/mcp/server.go`), the env reading in `internal/cli/mcp.go`.

**Calls.** C1, C3, `project.Project` (already in `mcp.Options`).

### C3 — Project reads for the components (Go, `internal/project/`)

**Responsibility.** Two reads the MCP server needs and that today live in
the CLI or nowhere:

- `(*Project).Estimate(ctx, only, maxTasks)` — the body of
  `internal/cli/estimate.go:62-75` (`projectEstimate`) moved here so
  `orch estimate` and `orch_show` compute the same thing (PRD FR-15's
  acceptance compares them). The dashboard's copy
  (`internal/dashboard/estimateroutes.go:20-50`) is left alone in this
  plan; folding it in is a cleanup, not a requirement.
- `(*Project).SpendByDay(ctx, days, now)` — `Backend.AllSpend(ctx, since)`
  (`internal/state/spend.go:26`) grouped by UTC day and backend, costs
  summed, with per-backend totals. Timestamps parsed with `state.ParseTS`
  (`CLAUDE.md` *Gotchas*).

**Owns.** `internal/project/estimate.go`, `internal/project/spend.go` and
their tests; the call-site change in `internal/cli/estimate.go`.

### C4 — The bridge in the chat session (Go, `internal/chat/`)

**Responsibility.** When `chat.Options.Show` is true, `chat.Open` starts a
C1 `Bridge` listener for the session (a Unix socket in a fresh `0700`
directory, plus a random token), adds `ORCH_SHOW_SOCKET` and
`ORCH_SHOW_TOKEN` to the environment of the MCP server named `orch` in
`Options.MCP` (and to nothing else), and turns each request that arrives
into an event:

- a plain component → `Event{Kind: "show", Show: &shown}` with a session-
  assigned id; the bridge answers `shown` at once;
- an Options component → the same event with `Show.Wait = true`, and a
  **pending entry in the same table permission requests use**, whose
  options are the choices plus `dismiss`. `Answer(id, option)`, `Cancel`,
  `Close` and a 10-minute timer release it; the release emits
  `Event{Kind: "show_done", Show, Choice, Outcome}` and writes the outcome
  back on the bridge (D4). A bridge connection the MCP side closes first
  (the agent gave up, D5) releases it as `cancelled`.

The listener and its directory are removed when the session closes.

**Owns.** `internal/chat/show.go`, `internal/chat/show_test.go`, the new
`Event` fields and kinds in `internal/chat/chat.go`, and the
`Options.Show` field.

**Calls.** C1.

### C5 — Hosts and the remote path (Go, `internal/workspace/local`, `daemon`)

**Responsibility.** Turn the bridge on for every conversation a host starts
(`local.Chats.Open` passes `Show: true` to `chat.Open`,
`internal/workspace/local/chat.go:307-311`), on the Mac and in the
server's daemon alike, and keep a waiting Options request across a
reattach on a server: the daemon's `chatLog` tracks pending shows next to
pending permissions (`handlers_chat.go:439-444`) and its snapshot returns
both, so `chat.attach` replays an unanswered one. The answer travels the
existing `chat.answer` wire method and `Agents.Answer` (D4): no new wire
method, no new bound method.

**Owns.** `internal/workspace/local/chat.go` (one field),
`internal/workspace/daemon/handlers_chat.go` (`chatLog`),
`internal/workspace/daemon/chat_show_test.go` (new).

### C6 — Keeping run agents out (Go, `internal/engine/spawn.go`)

**Responsibility.** Defence in depth for PRD FR-1: `childEnv`
(`internal/engine/spawn.go:289-303`) drops any `ORCH_SHOW_*` variable from
a dispatched child's environment, so even an `orch run` started from a
shell that somehow carries them gives its agents an `orch mcp` with no
`orch_show`. The main guarantee is D2: those variables are only ever set
on the MCP server entry the chat session hands its agent.

**Owns.** `internal/engine/spawn.go` (`childEnv`), its test.

### C7 — The window (TypeScript, `desktop/frontend/src/`)

**Responsibility.**

- **State** (`chat.ts`): a new `Item` kind `show` built from the `show`
  event, updated by `show_done`; the tool row of the same call is hidden
  (D6). `chatStore.ts` keeps `show` items in saved conversations (add to
  `KINDS`, `chatStore.ts:73`) and, like an unanswered permission
  (`chatStore.ts:98`), marks a waiting Options as ended on load.
  `groupRuns` (`chatView.ts:104-122`) treats a `show` item as its own
  segment, never folded into a run.
- **Pure helpers** (`show.ts`): payload shape checks (an unknown component
  or an unreadable payload → the text fallback, PRD FR-7), sorting
  comparators, the "as of" label, the tool-row match of D6.
- **The frame** (`shell/show/ShowItem.tsx`, main bundle): heading, the "as
  of" stamp, the "Data from the agent" mark for agent-sourced components,
  an `ErrorBoundary` with the text fallback, and a `React.lazy` boundary
  that loads the component bodies.
- **The bodies** (`shell/show/*.tsx`, one lazy chunk): `DataTable` (TanStack
  Table, sortable, keyboard, `aria-sort`), `TasksTable`, `OptionsCard`,
  `EstimateCard`, `SpendChart` (Recharts, with a focusable table
  alternative), `AgentChart`, `AgentTable`.
- **Actions**: a task row opens `{kind: "task", project, task}`
  (`tabs.ts:9`); Options calls `ChatService.Answer` as the permission card
  does (`shell/Thread.tsx:351`); Estimate's Run opens
  `{kind: "tasks", root, confirmRun: true}` and `RunPanel` shows a
  confirmation before calling the same `start`
  (`shell/RunPanel.tsx:58`); Adjust puts a draft in the composer.
- **Words** in `src/i18n/parts/show.ts`, en/es/pt.

**Owns.** The files above; `desktop/frontend/package.json` and
`pnpm-lock.yaml` for the two new dependencies (D7); `bundle.test.ts` (the
new libraries join `FORBIDDEN` for the main bundle);
`desktop/frontend/scripts/chunk-budget.mjs` and its step in
`.github/workflows/desktop.yml` (NFR-5).

### C8 — Docs (`docs/MCP.md`)

`orch_show`'s section: input per component, the text result, the Options
outcomes, and that it is listed only in the desktop chat. Grows with each
phase (PRD FR-22).

## Data model

No database change: nothing is written to orch's state. Components are read
from existing tables (`tasks`' runtime via `project.Hydrate`, `spend` via
`AllSpend`).

What is stored is the **conversation transcript** the window already saves
(`chatStore.ts`, `desktop/chat_store.go`): a `show` item carries its
`Shown` — the resolved payload and the time it was read — so a reopened
conversation draws the same component (PRD FR-6). A Tasks payload at its
cap of 200 rows is well under 64 KiB; no transcript-size change is needed.
On a server, `show` events go through the daemon's bounded agent log like
every other chat event (arch 002, C5).

## Interfaces

### Environment (C4 → C2)

| Variable | Set by | Meaning |
| --- | --- | --- |
| `ORCH_SHOW_SOCKET` | `chat.Open`, on the `orch` MCP server entry only | absolute path of the session's Unix socket |
| `ORCH_SHOW_TOKEN` | same | 32 random bytes, hex; the first line of every connection must carry it |

`orch mcp` reads both at start (`internal/cli/mcp.go`). Both set and the
socket reachable → `mcp.Options.Show = show.Dial(socket, token)`; otherwise
`Show` is nil and `orch_show` is **not registered**.

### Bridge protocol (`internal/show/bridge.go`)

One connection per tool call; newline-delimited JSON; at most 128 KiB per
line.

```
MCP → chat   {"token": "<hex>", "show": <Shown without id>}
chat → MCP   {"id": "<id>", "outcome": "shown"}                      // not waiting: done, connection closes
chat → MCP   {"id": "<id>", "outcome": "chosen", "choice": "<choice id>"}   // Options
             {"id": "<id>", "outcome": "dismissed" | "cancelled" | "timed_out"}
chat → MCP   {"error": "<reason>"}                                    // bad token, oversize, unknown component
```

The MCP side closing the connection before an Options outcome means the
call was abandoned: the chat releases it as `cancelled`.

### Go types (`internal/show/catalog.go`)

```go
const (
    Tasks = "tasks"; Options = "options"          // F9
    Estimate = "estimate"; Spend = "spend"        // F10
    Chart = "chart"; Table = "table"              // F11
)

const (
    MaxInputBytes = 64 << 10
    MaxTaskRows   = 200
    MinChoices, MaxChoices = 2, 8
    MaxChoiceLen, MaxQuestionLen = 200, 500
    MinSpendDays, MaxSpendDays, DefaultSpendDays = 1, 90, 14
    MaxSeries, MaxPoints = 8, 366
    MaxColumns, MaxRows, MaxCellLen = 12, 200, 500
    WaitTimeout = 10 * time.Minute
)

type Shown struct {
    ID        string          `json:"id"`        // set by the chat session
    Component string          `json:"component"`
    V         int             `json:"v"`         // payload version, 1
    At        string          `json:"at"`        // UTC, state.FormatTS
    Source    string          `json:"source"`    // "orch" | "agent"
    Wait      bool            `json:"wait,omitempty"`
    Data      json.RawMessage `json:"data"`
}

type TasksData struct {
    Filter TaskFilter `json:"filter"`
    Total  int        `json:"total"`    // matches before the cap
    Rows   []TaskRow  `json:"rows"`
}
type TaskFilter struct {
    Status    []string `json:"status,omitempty"`
    IDs       []string `json:"ids,omitempty"`
    Milestone string   `json:"milestone,omitempty"`
    Ready     bool     `json:"ready,omitempty"`
}
type TaskRow struct {
    ID, Title, Status string; Phase int; Deps int
}   // json: id, title, status, phase, deps

type OptionsData struct {
    Question string   `json:"question"`
    Choices  []Choice `json:"choices"`   // id "1".."n" in order, label as written
}

type EstimateData struct {
    Only     string            `json:"only,omitempty"`
    MaxTasks int               `json:"max_tasks,omitempty"`
    Estimate estimate.Estimate `json:"estimate"`
    Running  bool              `json:"running"`   // a run holds the project now
}

type SpendData struct {
    Days      int                `json:"days"`
    From      string             `json:"from"`      // UTC date, inclusive
    To        string             `json:"to"`        // UTC date, inclusive
    Totals    map[string]float64 `json:"totals"`    // backend → USD
    Daily     []SpendDay         `json:"daily"`     // every day, empty ones included
}
type SpendDay struct { Day string; ByBackend map[string]float64 }  // json: day, by_backend

type ChartData struct {   // F11
    Kind   string   `json:"kind"`     // "bar" | "line"
    Title  string   `json:"title,omitempty"`
    Labels []string `json:"labels"`
    Series []Series `json:"series"`   // name, values []float64 (len == len(Labels))
}
type TableData struct {   // F11
    Title   string     `json:"title,omitempty"`
    Columns []string   `json:"columns"`
    Rows    [][]string `json:"rows"`
}

func Schema(components ...string) *jsonschema.Schema // the oneOf of the named branches
func Text(s Shown) string                             // the tool's text result (English)
```

### Tool inputs (the schema's branches)

```
{component: "tasks",    filter?: {status?: [..], ids?: [..], milestone?: "F2", ready?: bool}, limit?: 1..200}
{component: "options",  question: string(1..500), choices: [string(1..200)] (2..8)}
{component: "estimate", only?: glob, max_tasks?: int ≥ 0}
{component: "spend",    days?: 1..90}
{component: "chart",    kind: "bar"|"line", title?: string, labels: [string], series: [{name, values: [number]}] (1..8)}
{component: "table",    title?: string, columns: [string] (1..12), rows: [[string]] (≤200)}
```

`additionalProperties: false` everywhere: `{component:"tasks", rows:[…]}`
fails (PRD NFR-8).

### Chat events (`internal/chat/chat.go`)

```go
const (
    KindShow     = "show"       // Show: a component to draw; Show.Wait: an Options waiting for Answer
    KindShowDone = "show_done"  // Show (id), Choice, Outcome: an Options ended
)
// Event gains:
    Show    *show.Shown `json:"show,omitempty"`
    Outcome string      `json:"outcome,omitempty"`   // chosen | dismissed | cancelled | timed_out

// Options gains:
    Show bool // open the bridge and hand it to the MCP server named "orch"
```

`Session.Answer(id, option)` accepts a pending show's id with a choice id or
`"dismiss"`. Wails bindings are regenerated for the changed `chat.Event`
(`desktop/frontend/bindings/…/internal/chat/models`).

### Daemon

`chatLog.pending` becomes a list of pending entries of either kind; its
snapshot returns `[]chat.Permission` and `[]show.Shown` (waiting only), and
`deliverChat` replays the shows after the permissions, both before live
events. No wire method is added; `chat.answer` carries the show's id.

### Frontend contracts

```ts
// chat.ts
| { kind: "show"; id: string; shown: Shown; done?: { outcome: string; choice?: string } }

// show.ts
export type Shown = { id: string; component: string; v: number; at: string; source: "orch" | "agent"; wait?: boolean; data: unknown };
export function readShown(raw: unknown): Shown | null;     // null → text fallback
export function hidesTool(title: string): boolean;          // D6
export const ASYNC_COMPONENTS: readonly string[];           // drawn by the lazy chunk

// Thread props gain
onOpenTask(project: string, task: string): void;
onRunRequest(root: string): void;     // App opens {kind:"tasks", root, confirmRun:true}
onDraft(text: string): void;          // the composer's draft, focused, not sent

// tabs.ts: { kind: "tasks"; root: string; confirmRun?: boolean }
// RunPanel props gain confirmRun?: boolean (shows the confirmation once)
```

### Coded messages and words

`src/i18n/parts/show.ts` (en/es/pt): component headings, "as of {time}",
"Data from the agent", empty states ("No {status} tasks", "No spend recorded
in the last {days} days"), Options' "None of these" and the four outcomes,
Run/Adjust and "a run is already going", "Cannot show this component".

## Decisions

- **D1 — Data is resolved in `orch mcp` and pushed to the chat over a side
  channel.** Chosen: the MCP server resolves the selector and sends the
  payload to the chat session through a socket the session created.
  Rejected: (a) the window reads the tool call's `rawInput`/`rawOutput` from
  ACP — the client drops them today (`chat.ts:108-118`), what an agent puts
  there is agent-specific, and a waiting Options could not be answered
  through it; (b) the window resolves the selector itself through bound
  methods — then the agent's text result and the window's component could
  disagree, and the PRD's FR-4 asks they carry the same data; (c) MCP
  elicitation (`elicitation/create`) for Options — the agent CLI, not orch,
  is the MCP client and would draw (or not) its own prompt; ACP does not
  forward it to our window.
- **D2 — The tool exists only when the chat handed the bridge.** Chosen:
  `orch_show` is registered iff `ORCH_SHOW_SOCKET` and `ORCH_SHOW_TOKEN` are
  set and the socket answers. These are put only on the `orch` MCP server
  entry the chat session passes to its agent; `.mcp.json`
  (`internal/scaffold/mcpconfig.go:19-22`) and dispatched agents never carry
  them, and `childEnv` strips them anyway (C6). Rejected: a `--desktop`
  flag on `orch mcp` — it says who the client claims to be, not that a
  window is listening; a flag with nothing behind it would register a tool
  whose calls go nowhere.
- **D3 — One bridge per chat session, in `internal/chat`.** Chosen: the
  session owns the listener, so local and remote conversations get it from
  the same code (the daemon runs `local.Chats` → `chat.Open`). Rejected: a
  listener in the desktop app — it would not exist on a server, and an
  agent on a server cannot reach the Mac's socket.
- **D4 — Options reuse the permission machinery.** Chosen: a waiting show is
  a pending entry in the session's table, released by `Answer`, `Cancel`,
  `Close` or its timer, replayed by the daemon like a permission; the
  window answers through the existing `ChatService.Answer` →
  `Agents.Answer` → `chat.answer`. Rejected: a new `Choose` method across
  the session, the `Agents` seam, the wire and the bound service — four new
  surfaces for the same semantics, and a second replay path to keep right.
- **D5 — Waiting outlives impatient clients honestly.** Chosen: while an
  Options waits, the handler sends an MCP progress notification every 15 s
  when the request carries a progress token; if the agent abandons the call
  anyway (its context is cancelled), the bridge connection closes and the
  component shows `cancelled` ("the agent stopped waiting"). The 10-minute
  limit stays the PRD's. Rejected: a per-agent shorter limit — orch would
  have to track each CLI's timeout setting, which the operator can change.
  *This answers PRD open question 1, for the maintainer to confirm.*
  **Confirmed by the maintainer 2026-12-17.**
- **D6 — The tool row is hidden by title, the component never depends on
  it.** Chosen: a `show` item is drawn where its event arrives; the window
  hides the tool item of the same turn whose title names `orch_show`
  (`/(^|[^a-z])orch_show([^a-z]|$)/i`, matching `mcp__orch__orch_show`,
  `orch.orch_show`, `orch_show`). An agent whose title does not match keeps
  its row beside the component — a cosmetic miss, not a broken view.
  Rejected: correlating by tool-call id — `orch mcp` never sees the ACP
  tool-call id.
- **D7 — Recharts and TanStack Table, lazily loaded.** Chosen: both as new
  dependencies of `desktop/frontend` (decided by the spike, PR #848), in one
  lazy chunk behind `ShowItem`'s `React.lazy`, kept out of the main bundle
  by `bundle.test.ts` (the pattern NFR-5 of PRD 001 set for Monaco) and
  capped by `scripts/chunk-budget.mjs` in CI. TanStack arrives in F9 (the
  Tasks table), Recharts in F10 (Spend). Rejected: OpenUI (159 deps, CDN
  devtools in dev, install telemetry), json-render and A2UI (a generic
  renderer for a fixed catalog of six), hand-drawn SVG charts (accessibility
  and axes done by hand).
- **D8 — Estimate shows the point figures and their confidence, no range in
  M2.** Chosen: `orch estimate`'s cost and duration with its confidence
  label and past-attempt count (`internal/estimate/estimate.go:52-69`),
  which is what FR-15's acceptance compares. Rejected for M2: inventing a
  low–high band — it would be a second estimate model, and the numbers
  would no longer equal `orch estimate`'s. *Answers PRD open question 3, for
  the maintainer to confirm.*
  **Confirmed by the maintainer 2026-12-17.**
- **D9 — Run confirms in the run panel.** Chosen: Estimate's Run opens the
  project's tasks tab with `confirmRun`, and `RunPanel` asks once, then
  calls its own `start`. Rejected: starting the run from the chat
  component — a second start path, and a one-click spend the PRD forbids.

### Assumptions (no alternative worth a decision)

- The text result is English, written for the agent; the window's words are
  translated.
- Agents may ask permission before calling `orch_show` (PRD open question
  2). The card is today's permission card; its *allow always* answer
  covers the rest of the session, and `orch claude-permissions` already
  allows `mcp__orch` for a project. No pre-allow mechanism is added: ACP
  offers none a client can set per tool.
  **Accepted by the maintainer 2026-12-17** (PRD open question 2
  resolved); `docs/MCP.md` documents it in F9.5.T1.
- An older `orch` on a server (or on `PATH` for the Mac) ignores the two
  variables and simply has no `orch_show`; a newer server sending a
  component the Mac does not know is drawn as text (PRD FR-7).

## Risks

- **Unix socket path length.** macOS caps a socket path at 104 bytes and
  `$TMPDIR` is long. *Mitigation:* the directory is created under
  `os.TempDir()` with a short prefix and the socket is named `s`; C1's test
  asserts the path fits, and a path that would not fit falls back to
  `/tmp`.
- **Agents that title MCP calls differently** keep a visible row (D6).
  *Mitigation:* `hidesTool` is table-tested with MCP tool-call titles of the
  agents orch drives (the repo holds one ACP capture today,
  `internal/providers/testdata/acp/opencode-2.4.3-ok.jsonl`; F9.1 adds the
  titles it can observe as fixtures); adding a pattern is one line.
- **A permission card before each component** (assumption above) dilutes
  G1 for agents that ask. *Mitigation:* documented in `docs/MCP.md`; left to
  the maintainer as PRD open question 2.
- **Bundle growth.** *Mitigation:* the chunk cap and the main-bundle check
  fail CI (NFR-5).
- **Agent-supplied text as an injection vector.** *Mitigation:* the bodies
  render strings as React text only — no `dangerouslySetInnerHTML`, no
  Markdown, no `href` — and a test per component feeds the NFR-1 strings.

## Requirement coverage

| Requirement | Component(s) |
| --- | --- |
| FR-1 | C2 (registration gate), C4 (env on the `orch` entry only), C6 |
| FR-2 | C1 (schema, caps), C2 (go-sdk validation) |
| FR-3 | C4 (`show` event), C7 (item, D6) |
| FR-4 | C1 (`Text`), C2 |
| FR-5 | C4, C5 (daemon), C7 (offline actions via `canAct`) |
| FR-6 | C7 (`chatStore.ts`, `at` stamp) |
| FR-7 | C7 (`readShown`, `ErrorBoundary`) |
| FR-8 | C2 (tool description) |
| FR-9 | C1, C2 (shared task filter) |
| FR-10 | C7 (`DataTable`, `TasksTable`, open task) |
| FR-11 | C1 (`Text`), C7 (empty state) |
| FR-12 | C2, C4 (pending), C7 (`OptionsCard`, `Answer`) |
| FR-13 | C4 (release paths, timer), C2 (D5), C7 |
| FR-14 | C5 (daemon replay) |
| FR-15 | C3 (`Project.Estimate`), C2, C7 (`EstimateCard`) |
| FR-16 | C7 (`onRunRequest`, `RunPanel` confirm, D9) |
| FR-17 | C7 (`onDraft`) |
| FR-18 | C3 (`SpendByDay`), C2, C7 (`SpendChart`) |
| FR-19 | C1 (`Text`), C7 |
| FR-20 | C1, C2, C7 (`AgentChart`) |
| FR-21 | C1, C2, C7 (`AgentTable`) |
| FR-22 | C8 |
| NFR-1 | C7 (text-only rendering, tests) |
| NFR-2 | C1 (caps in the schema), C4 (128 KiB line cap) |
| NFR-3 | C7 (`DataTable`, chart alternative, Options buttons) |
| NFR-4 | C7 (`i18n/parts/show.ts`, `fmt`) |
| NFR-5 | C7 (`bundle.test.ts`, `chunk-budget.mjs`, CI step) |
| NFR-6 | C7 (D7) |
| NFR-7 | C1, C2 |
| NFR-8 | C1 (`additionalProperties: false`, tests) |
| NFR-9 | C2, C3 (one read per call; benchmark tests in F9.2 and F10) |

## Work breakdown

Phases continue after `F8` (the last in `specs/` and `tasks.json`).

### F9 — The tool, Tasks and Options (M1: FR-1..FR-14, FR-22 part)

- **F9.1 — skeleton**: C1 with `Shown`, the bridge, the caps and a schema
  of the `tasks` and `options` branches; C4 (`chat.Options.Show`, the
  bridge, `show` events, the pending entry with `Answer`/`Cancel`/`Close`/
  timer); C2's registration gate and a handler that sends a stub payload;
  C5's `Show: true` in `local.Chats`; C6. Then the window's half: the `show`
  item in `chat.ts`, `chatStore.ts`, `groupRuns`, `show.ts`, `ShowItem`
  with the text fallback, `i18n/parts/show.ts`, the Thread callbacks, the
  chunk-budget script and CI step. A test crosses the path: a fake agent
  that dials the bridge as `orch mcp` would makes a `show` event reach
  `chat.Options.Emit`. Files/dirs: `internal/show/`, `internal/chat/`,
  `internal/mcp/show.go`, `internal/mcp/server.go`, `internal/cli/mcp.go`,
  `internal/workspace/local/chat.go`, `internal/engine/spawn.go`,
  `desktop/frontend/src/{chat,chatStore,chatView,show}.ts`,
  `desktop/frontend/src/shell/show/ShowItem.tsx`,
  `desktop/frontend/src/shell/Thread.tsx`, `desktop/frontend/src/App.tsx`,
  `desktop/frontend/src/i18n/parts/show.ts`,
  `desktop/frontend/scripts/chunk-budget.mjs`,
  `.github/workflows/desktop.yml`, `desktop/frontend/bindings/`.
- **F9.2 — Tasks**: the shared task filter, the Tasks resolve and text
  (C2), then `DataTable` on TanStack Table (new dependency), `TasksTable`,
  the open-task action and the empty state (C7). Files/dirs:
  `internal/mcp/tasks.go`, `internal/mcp/show_tasks.go`,
  `internal/show/text.go`, `desktop/frontend/src/shell/show/{DataTable,TasksTable}.tsx`,
  `desktop/frontend/package.json`, `desktop/frontend/pnpm-lock.yaml`,
  `desktop/frontend/src/bundle.test.ts`. Depends on: F9.1.
- **F9.3 — Options**: the Options resolve, the wait with progress
  notifications and abandonment (C2, D5), then `OptionsCard` with
  `Answer`, the outcomes and the saved-conversation rule (C7). Files/dirs:
  `internal/mcp/show_options.go`, `desktop/frontend/src/shell/show/OptionsCard.tsx`.
  Depends on: F9.1.
- **F9.4 — Options on a server**: the daemon's pending shows and their
  replay (C5). Files/dirs: `internal/workspace/daemon/handlers_chat.go`,
  `internal/workspace/daemon/chat_show_test.go`. Depends on: F9.1.
- **F9.5 — docs**: `docs/MCP.md`'s `orch_show` section for Tasks and
  Options. Files/dirs: `docs/MCP.md`. Depends on: F9.2, F9.3.

### F10 — Estimate and Spend (M2: FR-15..FR-19, FR-22 part)

- **F10.1 — skeleton**: the `estimate` and `spend` branches of the schema
  and their data types (C1), `Project.Estimate` moved out of the CLI (C3),
  stub resolves wired in C2, and the lazy chunk importing Recharts (new
  dependency) with an `EstimateCard`/`SpendChart` placeholder; the tasks tab
  `confirmRun` flag and `RunPanel`'s confirmation. Files/dirs:
  `internal/show/{catalog,schema}.go`, `internal/project/estimate.go`,
  `internal/cli/estimate.go`, `internal/mcp/show.go`,
  `desktop/frontend/package.json`, `desktop/frontend/pnpm-lock.yaml`,
  `desktop/frontend/src/tabs.ts`, `desktop/frontend/src/shell/RunPanel.tsx`,
  `desktop/frontend/src/bundle.test.ts`. Depends on: F9.
- **F10.2 — Estimate**: the resolve (with `Running`) and text, then
  `EstimateCard` with Run and Adjust. Files/dirs:
  `internal/mcp/show_estimate.go`, `desktop/frontend/src/shell/show/EstimateCard.tsx`.
  Depends on: F10.1.
- **F10.3 — Spend**: `Project.SpendByDay`, the resolve and text, then
  `SpendChart` with its keyboard-reachable table alternative. Files/dirs:
  `internal/project/spend.go`, `internal/mcp/show_spend.go`,
  `desktop/frontend/src/shell/show/SpendChart.tsx`. Depends on: F10.1.
- **F10.4 — docs**: the Estimate and Spend sections. Files/dirs:
  `docs/MCP.md`. Depends on: F10.2, F10.3.

### F11 — Agent-supplied chart and table (M3: FR-20, FR-21, FR-22 part)

- **F11.1 — skeleton**: the `chart` and `table` branches with their caps,
  text, and pass-through resolve (`Source: "agent"`), plus the "Data from
  the agent" mark in `ShowItem`. Files/dirs: `internal/show/`,
  `internal/mcp/show_agent.go`, `desktop/frontend/src/shell/show/ShowItem.tsx`.
  Depends on: F10.
- **F11.2 — the bodies**: `AgentChart` and `AgentTable` (on `DataTable`).
  Files/dirs: `desktop/frontend/src/shell/show/{AgentChart,AgentTable}.tsx`.
  Depends on: F11.1.
- **F11.3 — docs**: the Chart and Table sections. Files/dirs:
  `docs/MCP.md`. Depends on: F11.1.

### Testing strategy (all phases)

Test-first (review checklist rule 24). Go: the bridge and the session with
the `fakeAgent` re-exec stub (`internal/chat/chat_test.go`), the MCP tool
through an in-memory go-sdk client (`internal/mcp/server_test.go`'s
pattern), the daemon on a loopback connection with a `t.TempDir()` `HOME`.
No `time.Sleep`; the Options timer is an injectable clock. Frontend: pure
`src/*.ts` with sibling tests, components in jsdom; the NFR-1 strings in
every body's test. No browser E2E (a Wails window).
