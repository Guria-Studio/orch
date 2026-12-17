---
type: spec
project_id: orch
phase: 9
version: 0.1
depends_on:
  - docs/prd/004-generative-ui.md
  - docs/arch/004-generative-ui.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-17
title: Generative UI — the tool, Tasks and Options
---

# F9 — Generative UI: the tool, Tasks and Options

Milestone M1 of `docs/prd/004-generative-ui.md` (FR-1..FR-14, FR-22 for
Tasks and Options; NFR-1..NFR-4, NFR-7..NFR-9), built as
`docs/arch/004-generative-ui.md` lays it out (components C1..C8, decisions
D1..D7, *Work breakdown* F9). In the desktop chat, asking "what is blocked?"
shows a task table whose rows open their tasks, and a question from the
agent is answered with one click — locally and on a server.

Rules every task here follows (the arch's *Interfaces*, `.orch/knowledge/`):

- **The tool exists only with the bridge (D2).** `orch_show` is registered
  only when `ORCH_SHOW_SOCKET` and `ORCH_SHOW_TOKEN` are set and the socket
  answers. Nothing outside `chat.Open` sets them, and only on the MCP
  server entry named `orch`.
- **Figures come from orch (NFR-8).** The `tasks` branch of the schema has
  no field for rows or figures; `additionalProperties: false` everywhere.
- **Agent text is text (NFR-1).** No `dangerouslySetInnerHTML`, no
  Markdown, no `href` built from agent strings; every body's test feeds
  `<img src=x onerror=alert(1)>` and `[x](javascript:alert(1))` and checks
  they render literally.
- **Caps** are the constants of `internal/show/catalog.go` (arch
  *Interfaces*), never literals elsewhere.
- **New dependency.** `@tanstack/react-table` is new to
  `desktop/frontend` (D7, PRD NFR-6): the PR that adds it says so in its
  description. Nothing from it may be reachable from `main.tsx` statically.
- **Words** in en, es and pt in `src/i18n/parts/show.ts`; numbers and
  dates through the app's `fmt`.
- **Tests.** Test-first (review checklist rule 24). No `time.Sleep`, no
  `setTimeout` waits, no wall-clock asserts: the Options timer takes an
  injectable clock. ACP agents are the `fakeAgent` re-exec stub of
  `internal/chat/chat_test.go`; MCP tools are exercised through
  `mcpsdk.NewInMemoryTransports` as `internal/mcp/server_test.go:77` does;
  the daemon runs on a loopback connection with a `t.TempDir()` `HOME`.
- **Bindings.** Regenerate with `wails3 generate bindings -clean=true -ts -i`
  from `desktop/` and commit `desktop/frontend/bindings/` with any change
  to a bound type (`chat.Event` included); never by hand.

Checks. Root module: `go test -race ./internal/show/... ./internal/chat/...
./internal/mcp/... ./internal/workspace/... ./internal/engine/...` and
`make lint`. Desktop: `cd desktop && CGO_ENABLED=0 go test -tags purego
./...`. Frontend: `cd desktop/frontend && pnpm typecheck && pnpm test`.

No browser E2E package (a Wails window, as in F1–F8).

Order: F9.1.T1 then F9.1.T2; then F9.2, F9.3 and F9.4 in parallel; F9.5
last.

## F9.1 — Package: skeleton

### F9.1.T1 — The catalog, the bridge and the gated orch_show

Implements the Go half of the skeleton of `docs/arch/004-generative-ui.md`
(C1, C2's gate, C4, C5's one field, C6), exactly as its *Interfaces*
section spells the environment, the bridge protocol, the Go types and the
chat events.

- `internal/show/`: `catalog.go` with the component names, every cap
  constant, `Shown`, `TasksData`, `TaskFilter`, `TaskRow`, `OptionsData`,
  `Choice`; `schema.go` with `Schema(components ...string)` returning the
  `oneOf` of the `tasks` and `options` branches (discriminated by a `const`
  on `component`, `additionalProperties: false`, the caps as
  `maxItems`/`maxLength`/`minimum`/`maximum`); `text.go` with `Text(Shown)`
  dispatching to `textTasks` in `text_tasks.go` and `textOptions` in
  `text_options.go` (both a one-line stub here; F9.2 and F9.3 fill them);
  `bridge.go` with the listener (`Listen(dir) (*Bridge, error)`, a `0700`
  directory under `os.TempDir()` with a short prefix and the socket named
  `s`, falling back to `/tmp` when the path would exceed 100 bytes; a
  random 32-byte hex token; a `Requests() <-chan *Request` the chat reads;
  `Request.Reply(outcome, choice)`; `Close` removes the directory) and the
  dialer (`Dial(socket, token) (*Client, error)`, `Client.Show(ctx, Shown)
  (Result, error)` that blocks for a waiting `Shown` and closes the
  connection when `ctx` ends). Newline-delimited JSON, 128 KiB per line, a
  wrong token or an oversize line answered `{"error": …}`.
- `internal/chat/`: `Options.Show`; `chat.Open` with `Show` starts the
  bridge, adds both variables to the `Env` of the `Options.MCP` entry whose
  `Name` is `orch` (no other entry), and turns requests into
  `Event{Kind: KindShow}` with a session-assigned id; a waiting one becomes
  a pending entry in the table `ask` uses (`internal/chat/chat.go:524-566`)
  with the choices plus `dismiss`, released by `Answer`, `Cancel`, `Close`
  (→ `cancelled`), its 10-minute timer (→ `timed_out`) or the MCP side
  closing the connection (→ `cancelled`); every release emits
  `Event{Kind: KindShowDone, Show, Choice, Outcome}` and replies on the
  bridge. The bridge closes with the session. The new code goes in
  `show.go`; `chat.go` only gains the fields and kinds.
- `internal/mcp/`: `Options.Show` (a `*show.Client`); `NewServer` registers
  `orch_show` with `Tool.InputSchema = show.Schema(show.Tasks,
  show.Options)` and a `ReadOnlyHint` annotation only when it is non-nil;
  the handler in `show.go` dispatches on `component` to `resolveTasks` in
  `show_tasks.go` and `resolveOptions` in `show_options.go` (stubs here
  that return an empty payload), sends the `Shown` (stamped with
  `state.FormatTS` and `Source: "orch"`, or `"agent"` for options), and
  returns `show.Text`. The description says what each component is for
  (PRD FR-8: "how is the project going?" → tasks; a decision → options) and
  that numbers come from orch.
- `internal/cli/mcp.go` reads the two variables and dials; a dial error
  leaves `Show` nil (logged to stderr, never stdout).
- `internal/workspace/local/chat.go` passes `Show: true` to `chat.Open`.
- `internal/engine/spawn.go`'s `childEnv` drops every `ORCH_SHOW_*`.
- Regenerate the desktop bindings for the changed `chat.Event`.

FR-1, FR-2, FR-3 (Go half), FR-4 groundwork, FR-13 mechanics, NFR-2, NFR-7,
NFR-8.

Done when: these tests pass —
in `internal/show/bridge_test.go`: a request dialled with the right token
reaches `Requests()` and its reply reaches the client; a wrong token is
answered with an error and never reaches `Requests()`; a line over 128 KiB
is refused; a waiting request whose client context is cancelled is seen
closed by the listener; the socket path fits in 104 bytes with a long
`TMPDIR`; `Close` removes the directory.
In `internal/show/schema_test.go`: `{component:"tasks"}` and a two-choice
options input are valid; `{component:"gantt"}`, `{component:"tasks",
rows:[]}`, options with one choice, with nine choices, with a 201-character
choice and an input over 64 KiB are each invalid.
In `internal/chat/show_test.go` (fakeAgent that dials the bridge from the
variables it was given): a plain show emits one `show` event; the variables
are on the `orch` entry and not on another MCP entry; a waiting show
answered through `Answer` emits `show_done` with outcome `chosen` and the
fakeAgent receives the choice; `dismiss` gives `dismissed`; `Cancel`,
`Close`, the timer (fake clock) and the fakeAgent closing its connection
each give their outcome; `Answer` with a choice not offered is refused.
In `internal/mcp/show_test.go`: without `Show` the tool list has no
`orch_show` and every other tool is still listed; with a fake bridge it is
listed; an invalid input returns an error result and nothing reaches the
bridge; a valid tasks input reaches the bridge with `Source` `orch` and an
`At` timestamp.
In `internal/engine/scheduler_test.go` (beside the existing `childEnv`
tests): `ORCH_SHOW_SOCKET` and `ORCH_SHOW_TOKEN` in the parent environment
are absent from a child's.

- **Model**: claude/opus
- **Estimate**: 7h
- **Reason**: New IPC seam across chat, MCP and engine with a security gate; premium tier.
- **Dependencies**:
- **Files**:
  - `internal/show/catalog.go`
  - `internal/show/schema.go`
  - `internal/show/schema_test.go`
  - `internal/show/text.go`
  - `internal/show/text_tasks.go`
  - `internal/show/text_options.go`
  - `internal/show/bridge.go`
  - `internal/show/bridge_test.go`
  - `internal/chat/chat.go`
  - `internal/chat/show.go`
  - `internal/chat/show_test.go`
  - `internal/mcp/server.go`
  - `internal/mcp/show.go`
  - `internal/mcp/show_tasks.go`
  - `internal/mcp/show_options.go`
  - `internal/mcp/show_test.go`
  - `internal/cli/mcp.go`
  - `internal/workspace/local/chat.go`
  - `internal/engine/spawn.go`
  - `internal/engine/scheduler_test.go`
  - `go.mod`
  - `desktop/frontend/bindings/github.com/Guria-Studio/orch/internal/chat/models.ts`

### F9.1.T2 — The show item, its frame and the lazy bodies in the window

Implements the window half of the skeleton (C7 of
`docs/arch/004-generative-ui.md`, *Frontend contracts*): a `show` event
becomes an item drawn where it arrives, the matching tool row is hidden
(D6), and the bodies load lazily.

- `src/show.ts`: the `Shown` type, `readShown(raw)` (null for an unknown
  component, a `v` above 1 or a payload that is not an object),
  `hidesTool(title)` with the regex of D6, `asOf(at)` through `fmt`.
- `src/chat.ts`: the `show` item from a `show` event (pushed where it
  arrives) and its `done` from `show_done`; the tool item of the current
  turn whose title `hidesTool` matches gets `hidden: true` and is not drawn.
- `src/chatStore.ts`: `show` joins `KINDS`; a waiting show read from disk
  is marked ended (`cancelled`), as an unanswered permission is
  (`chatStore.ts:98`).
- `src/chatView.ts`: `groupRuns` keeps a `show` item as its own segment.
- `src/shell/show/ShowItem.tsx` (main bundle): the frame (heading, "as of"
  stamp), an `ErrorBoundary` and the fallback that shows the component's
  text — a plain `<pre>` of the payload's summary — inside "Cannot show
  this component" (PRD FR-7), and a `React.lazy` import of
  `./bodies.tsx`.
- `src/shell/show/bodies.tsx` (the lazy chunk's entry): a map from
  component to body, with `TasksTable.tsx` and `OptionsCard.tsx` created
  here as stubs that render their heading only (F9.2 and F9.3 fill them).
- `src/shell/show/actions.ts`: a React context carrying `openTask(project,
  task)`, `runRequest(root)` and `draft(text)`; `Thread.tsx` provides it
  from new props, `App.tsx` passes `open({kind: "task", …})` and the
  composer's draft setter (`runRequest` is a no-op until F10).
- `src/i18n/parts/show.ts` with every M1 word of the arch's *Coded
  messages and words* in en, es and pt (headings, "as of", empty states,
  "None of these", the four outcomes, "Cannot show this component"),
  registered in `en.ts`, `es.ts`, `pt.ts`.
- `scripts/chunk-budget.mjs`: after `pnpm build`, fails when the gzipped
  main entry grows more than 10 KB over the baseline measured on this
  task's base commit (record the number in the script with the commit) or
  when the chunk holding `bodies` exceeds 200 KB gzipped; a step in
  `.github/workflows/desktop.yml`'s `desktop-test` job runs `pnpm build &&
  node scripts/chunk-budget.mjs`.

FR-3 (window half), FR-6, FR-7, NFR-4, NFR-5.

Done when: these tests pass —
in `src/show.test.ts`: `readShown` accepts a v1 tasks payload and returns
null for an unknown component, `v: 2` and a string payload; `hidesTool`
matches `mcp__orch__orch_show`, `orch.orch_show` and `orch_show` and not
`orch_shows` or `Read show.go`.
In `src/chat.test.ts`: a `show` event after a `tool_call` titled
`mcp__orch__orch_show` yields a show item and hides that tool item; a show
with no matching tool leaves every tool visible; `show_done` sets the
outcome and choice.
In `src/chatStore.test.ts`: a saved conversation keeps its show item with
its payload and `at`; a waiting show read from disk comes back ended.
In `src/chatView.test.ts`: a show between two tool calls splits them and is
its own segment.
In `src/shell/show/ShowItem.test.tsx`: a known component renders its
heading and "as of"; an unknown one renders the fallback frame; a body
that throws renders the fallback and the rest of the thread renders.

- **Model**: claude/sonnet
- **Estimate**: 5h
- **Reason**: Frontend wiring over a fixed contract; standard tier.
- **Dependencies**: F9.1.T1
- **Files**:
  - `desktop/frontend/src/show.ts`
  - `desktop/frontend/src/show.test.ts`
  - `desktop/frontend/src/chat.ts`
  - `desktop/frontend/src/chat.test.ts`
  - `desktop/frontend/src/chatStore.ts`
  - `desktop/frontend/src/chatStore.test.ts`
  - `desktop/frontend/src/chatView.ts`
  - `desktop/frontend/src/chatView.test.ts`
  - `desktop/frontend/src/shell/show/ShowItem.tsx`
  - `desktop/frontend/src/shell/show/ShowItem.test.tsx`
  - `desktop/frontend/src/shell/show/bodies.tsx`
  - `desktop/frontend/src/shell/show/TasksTable.tsx`
  - `desktop/frontend/src/shell/show/OptionsCard.tsx`
  - `desktop/frontend/src/shell/show/actions.ts`
  - `desktop/frontend/src/shell/Thread.tsx`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/i18n/parts/show.ts`
  - `desktop/frontend/src/i18n/en.ts`
  - `desktop/frontend/src/i18n/es.ts`
  - `desktop/frontend/src/i18n/pt.ts`
  - `desktop/frontend/scripts/chunk-budget.mjs`
  - `.github/workflows/desktop.yml`

## F9.2 — Package: tasks

### F9.2.T1 — Resolve the Tasks selector from the project

Fill `resolveTasks` (C2) and `textTasks` (C1). Factor the filtering of
`orch_list_tasks` (`internal/mcp/tasks.go:57-107`: status, ids, milestone,
ready, limit) into one function both tools call, so `orch_list_tasks`
answers byte-for-byte as before. The resolve fills `TasksData` with the
filter echoed, `Total` (matches before the cap) and at most
`show.MaxTaskRows` rows (`limit` lower when given) carrying id, title,
hydrated status, phase and the number of dependencies. `textTasks` lists
every row as `<id> — <title> (<status>)`, then "and N more" when `Total`
exceeds the rows, and for no match says "No tasks match <filter>" naming
the statuses (PRD FR-11). FR-4, FR-9, FR-11, NFR-8, NFR-9.

Done when: these tests pass in `internal/mcp/show_tasks_test.go` — the
blocked filter returns exactly the blocked tasks of a fixture project with
their hydrated statuses; `ready` returns what `orch_list_tasks` returns for
`ready`; 250 matches give 200 rows and `Total` 250 and a text ending "and 50
more"; no match gives empty rows and the "No tasks match" text; a
`BenchmarkResolveTasks500` over a 500-task fixture exists for NFR-9 (run on
demand; no test asserts on time); and in
`internal/mcp/server_test.go` the existing `orch_list_tasks` tests still
pass unchanged.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Refactor plus a resolve over existing reads; standard tier.
- **Dependencies**: F9.1.T1
- **Files**:
  - `internal/mcp/tasks.go`
  - `internal/mcp/show_tasks.go`
  - `internal/mcp/show_tasks_test.go`
  - `internal/show/text_tasks.go`
  - `internal/show/text_test.go`

### F9.2.T2 — The Tasks table on TanStack Table

Add `@tanstack/react-table` to `desktop/frontend` (a **new third-party
dependency**: say so in the PR description, D7) and build
`shell/show/DataTable.tsx`, a generic sortable table styled with the app's
Tailwind tokens: header buttons sort by a column, `aria-sort` on the sorted
header, rows focusable in order, Enter activates a row. `TasksTable.tsx`
renders `TasksData` through it: id, title, status (word plus the app's
status dot, never colour alone), phase, dependencies; "and N more" under
it; the empty state "No <status> tasks"; activating a row calls
`actions.openTask(projectBase, id)` (`tabs.ts:9`) — disabled with the
server's offline reason when the conversation's server is offline
(`servers.ts`'s `canAct`). Add `@tanstack/react-table` to the forbidden
static imports of `bundle.test.ts`. FR-5 (actions), FR-10, FR-11, NFR-1,
NFR-3, NFR-6.

Done when: these tests pass —
in `src/shell/show/DataTable.test.tsx`: clicking a header sorts ascending
then descending and sets `aria-sort`; Enter on a focused row calls its
activate handler; a cell of `<img src=x onerror=alert(1)>` renders as text.
In `src/shell/show/TasksTable.test.tsx`: each row shows its status as a
word; activating `F2.1.T3` calls `openTask` with its project and id; an
empty payload with `status: ["blocked"]` shows "No blocked tasks"; with the
server offline the row's action is disabled and names why.
In `src/bundle.test.ts`: `main.tsx` statically reaches no
`@tanstack/react-table`.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: A component on a known library with a11y rules; standard tier.
- **Dependencies**: F9.1.T2
- **Files**:
  - `desktop/frontend/package.json`
  - `desktop/frontend/pnpm-lock.yaml`
  - `desktop/frontend/src/shell/show/DataTable.tsx`
  - `desktop/frontend/src/shell/show/DataTable.test.tsx`
  - `desktop/frontend/src/shell/show/TasksTable.tsx`
  - `desktop/frontend/src/shell/show/TasksTable.test.tsx`
  - `desktop/frontend/src/bundle.test.ts`

## F9.3 — Package: options

### F9.3.T1 — Options that wait for the operator

Fill `resolveOptions` (C2) and `textOptions` (C1): the choices get ids
`"1"`..`"n"` in order, labels kept as written; the `Shown` is sent with
`Wait: true` and the handler blocks on `Client.Show` until the outcome.
While it waits, when the request carries a progress token, it sends an MCP
progress notification every 15 s (an injectable ticker). When the
handler's context ends first (the agent abandoned the call, D5) the
connection closes and the tool returns an error result "the operator was
not asked: the call was abandoned". The tool result is `chosen: <label>`,
`dismissed`, `cancelled` or `timed_out`, with a sentence the agent can act
on (for `dismissed`: ask the operator in words). FR-4, FR-12, FR-13.

Done when: these tests pass in `internal/mcp/show_options_test.go` (a fake
bridge client) — a choice of `"2"` returns `chosen: B`; each of
`dismissed`, `cancelled` and `timed_out` returns its word; with a progress
token, three ticks send three progress notifications; without one, none;
cancelling the call's context closes the bridge connection and returns the
abandoned error; labels with markup are returned unchanged.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Blocking handler with cancellation over a fixed seam; standard tier.
- **Dependencies**: F9.1.T1
- **Files**:
  - `internal/mcp/show_options.go`
  - `internal/mcp/show_options_test.go`
  - `internal/show/text_options.go`
  - `internal/show/text_options_test.go`

### F9.3.T2 — The Options card

Fill `OptionsCard.tsx`: the question and one button per choice, all agent
text rendered as plain text, plus *None of these*; a click calls
`ChatService.Answer(conversation.id, show.id, choiceId)` (or `"dismiss"`),
as the permission card does (`shell/Thread.tsx:351`), with the error as a
toast. While waiting the buttons are in tab order; once `done` is set they
are disabled, the chosen one is marked (word and icon, not colour alone)
and announced through an `aria-live` region; the outcomes `dismissed`,
`cancelled`, `timed_out` show their words. A show read from disk as ended
shows "cancelled". FR-12, FR-13, NFR-1, NFR-3, NFR-4.

Done when: these tests pass in `src/shell/show/OptionsCard.test.tsx` —
clicking "B" calls `Answer` with the show id and `"2"`; *None of these*
calls it with `"dismiss"`; after `done: {outcome: "chosen", choice: "2"}`
every button is disabled and "B" is marked chosen; each other outcome
shows its word; a choice of `<img src=x onerror=alert(1)>` renders as
text; a failing `Answer` raises a toast and leaves the buttons enabled.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Small component over the existing Answer path; standard tier.
- **Dependencies**: F9.1.T2
- **Files**:
  - `desktop/frontend/src/shell/show/OptionsCard.tsx`
  - `desktop/frontend/src/shell/show/OptionsCard.test.tsx`

## F9.4 — Package: server

### F9.4.T1 — A waiting Options survives a reattach on a server

Extend the daemon's `chatLog` (`internal/workspace/daemon/handlers_chat.go:411-465`)
so it tracks waiting shows as it tracks permission requests: a `show` event
with `Wait` adds it, its `show_done` removes it; `snapshot` returns both
kinds; `deliverChat` replays the waiting shows after the pending
permissions, before live events. The answer already travels `chat.answer`
→ `Agents.Answer` (D4); check that path accepts a show's id end to end.
FR-5, FR-14.

Done when: these tests pass in
`internal/workspace/daemon/chat_show_test.go` (loopback daemon, fakeAgent
that dials the bridge) — a waiting show appears on `chat.attach`; after a
detach and a new attach from sequence 0 and from the last acked sequence it
is delivered again, unanswered; `chat.answer` with its id and `"1"`
reaches the fakeAgent as `chosen`; once answered, a new attach does not
replay it; a plain (non-waiting) show is never in the snapshot.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Replay semantics in the daemon's acked log; premium tier.
- **Dependencies**: F9.1.T1
- **Files**:
  - `internal/workspace/daemon/handlers_chat.go`
  - `internal/workspace/daemon/chat_show_test.go`

## F9.5 — Package: docs

### F9.5.T1 — orch_show in docs/MCP.md: Tasks and Options

Add an `### orch_show` section to `docs/MCP.md`, beside the other tools:
that it is listed only in the desktop chat (and why: `.mcp.json` and `orch
run` agents never get it); its input for `tasks` and `options` with the
caps; the text result; the four Options outcomes and the 10-minute limit;
that numbers in orch-native components always come from orch; and the
permission note (an agent may ask before calling it; *allow always* or
`orch claude-permissions`). Update the tool count or list in the page's
introduction if it has one. FR-22. Nothing to test: docs only; check the
links resolve.

- **Model**: claude/haiku
- **Estimate**: 1h
- **Reason**: Docs from a written contract; cheap tier.
- **Dependencies**: F9.2.T1, F9.3.T1
- **Files**:
  - `docs/MCP.md`
