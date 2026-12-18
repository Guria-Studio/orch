---
type: spec
project_id: orch
phase: 8
version: 0.1
depends_on:
  - docs/prd/002-remote-workspace.md
  - docs/arch/002-remote-workspace.md
  - specs/f7-orch-on-server.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-06
title: Agents and chat on the server
---

# F8 — Agents and chat on the server

Milestone M4 of `docs/prd/002-remote-workspace.md` (FR-44..FR-51; NFR-5 for
agents, NFR-10 for agent updates), built as the architecture
`docs/arch/002-remote-workspace.md` lays it out (components C2 chat and
agents, C4 sessions, C5 `Log`, C11, C12; decisions D17, D20, D21; *Work
breakdown* F8). An agent chat in a remote folder runs on the server with
that server's CLIs and logins, keeps working and keeps its questions while
the Mac is away, reattaches with everything that happened, and can use
orch's tools on the server's project.

Rules every task here follows (`.orch/knowledge/`, the arch's *Interfaces*):

- **No folder without Files.open, agents included (D20).** `Agents.Open`,
  `IDs` and `List` call `admit(dir)` on whichever side serves them, locally
  too; @-mentions resolve through `admit` on the server.
- **Credentials.** Agents use the server's own logins; nothing is copied or
  forwarded from the Mac; no secret is stored, logged or sent to the page.
- **Processes.** Agent CLIs are started by argv with the login environment
  and `~/.orch/bin/current` first on `PATH`; `orch mcp` is
  `~/.orch/bin/current/orch` with `ORCH_PROJECT_ROOT`.
- **Streams.** Agent events go into a bounded, acked log (10 MiB, a `gap`
  event past it), batched 50 ms / 64 KiB, flowing as bulk `DATA` under
  credit; a reattach replays from the last acked sequence.
- **Coded messages** in en, es and pt (`parts/remote.ts`).
- **Tests.** Test-first (review checklist rule 24). No `time.Sleep`, no
  `setTimeout` waits, no wall-clock asserts. ACP agents are the `fakeAgent`
  re-exec stub of `internal/chat/chat_test.go:29` and
  `internal/acp`'s tests; the daemon runs on a `t.TempDir()` `HOME`.
- **Frontend.** Pure `src/*.ts` with sibling tests; jsdom per file.
- **Bindings.** Regenerate with `wails3 generate bindings -clean=true -ts -i`
  from `desktop/` and commit `desktop/frontend/bindings/` with any bound
  change; never by hand.

Checks. Root module: `go test -race ./internal/workspace/...
./internal/acp/... ./internal/chat/...` and `make lint` (the local verify
runs only the desktop commands; a root-module task runs these itself).
Desktop: `cd desktop && CGO_ENABLED=0 go test -tags purego ./...`, `go vet`
for darwin and linux. Frontend: `cd desktop/frontend && pnpm typecheck &&
pnpm test`.

No browser E2E package (a Wails window, as in F1–F7).

Order: F8.1 is a chain; then F8.2 and F8.5 run in parallel; F8.3 and F8.4
in parallel after F8.2.

## F8.1 — Package: skeleton

### F8.1.T1 — The Agents seam and chat sessions in the daemon

Implements the skeleton of C11 of docs/arch/002-remote-workspace.md: the
`Agents` part of `Host`, `ChatChunk` and `types_chat.go` (`AgentInfo`,
`Opened`, `PromptBlock` moved from the desktop with aliases left behind,
JSON tags unchanged) exactly as *Interfaces* spells them; a minimal
`local/chat.go` implementing `Agents` over `internal/chat` (`Open` with
`admit(dir)`, `Send`, `Close`, `Attach` of live events; the rest answer
`remote.protocol` until F8.2 moves the desktop's body in); daemon
`handlers_chat.go` with `agents.open`, `chat.send`, `chat.close` and
`chat.attach` (live events only, no log yet) over a session of kind `chat`
in the registry; `remote/chat.go` wired in `remote/client.go`. FR-44,
FR-46 groundwork, NFR-5.

Rules: an agent's directory admitted through `admit` on the server; the
login environment; no sleeps.

Done when: these tests pass in `internal/workspace/daemon/chat_test.go`
(loopback daemon, fakeAgent) — `agents.open` in a synced folder starts the
stub and `chat.send` gets its reply through `chat.attach`; the session is
listed by `sessions.list` with kind `chat`; `chat.close` ends the stub;
`agents.open` with a directory outside the folders is refused with
`files.not_added` and starts nothing.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: Agent sessions owned by the daemon, confined; premium tier.
- **Dependencies**: F7.2.T4, F7.2.T5, F7.2.T6, F7.3.T3, F7.3.T4, F7.4.T4, F7.5.T2
- **Files**:
  - `internal/workspace/workspace.go`
  - `internal/workspace/types_chat.go`
  - `internal/workspace/local/host.go`
  - `internal/workspace/local/chat.go`
  - `internal/workspace/daemon/handlers.go`
  - `internal/workspace/daemon/handlers_chat.go`
  - `internal/workspace/daemon/chat_test.go`
  - `internal/workspace/remote/chat.go`
  - `internal/workspace/remote/client.go`
  - `internal/workspace/wire/methods.go`

### F8.1.T2 — ChatService routes by folder, with admission on both sides

Implements C9's routing for `ChatService` and decision D20 of
docs/arch/002-remote-workspace.md: `ChatService.Open`, `Agents`,
`ConnectedAgents` route a qualified folder to the server's client and a
local one to the local host, with `admit(dir)` on both sides (a local chat
on a folder that is not added is now refused, *PRD tension* 3); chat ids of
remote sessions take the `<server>:<id>` form; `ChatService.Attach(id,
from)` and `Detach(id)` declared; saved conversations
(`chat_store.go`) gain optional `server` and `session` fields (an old file
loads unchanged); remote chats are recorded in `remoteTabs` like terminals.
Regenerate and commit the bindings. FR-44, FR-50 groundwork, NFR-5.

Rules: only this skeleton changes these bound signatures; coded refusals;
credentials stay on the server.

Done when: these tests pass — in `desktop/chat_test.go`: a fakeAgent on the
in-process daemon answers a prompt sent through `ChatService` with a
qualified folder; a `projectDir` outside the folders is refused locally and
remotely; in `desktop/chat_store_test.go`: a conversation saved with server
and session round-trips, and an old conversation file without them loads.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Routing and persistence over a fixed seam; standard tier.
- **Dependencies**: F8.1.T1
- **Files**:
  - `desktop/chat.go`
  - `desktop/chat_test.go`
  - `desktop/chat_store.go`
  - `desktop/chat_store_test.go`
  - `desktop/frontend/bindings/`

### F8.1.T3 — Coded messages of remote agents in en, es and pt

Implements the copy of the codes F8 introduces
(docs/arch/002-remote-workspace.md *Coded messages*; NFR-16):
`agent.not_logged_in {agent, command}` (installed on the server but not
logged in there; run the command in a terminal on that server) and
`agent.not_installed {agent}`, in
`desktop/frontend/src/i18n/parts/remote.ts`.

Rules: en, es and pt with the same placeholders.

Done when: `pnpm typecheck` and `desktop/frontend/src/i18n/i18n.test.ts`
pass. Copy only: no other test.

- **Model**: claude/sonnet
- **Estimate**: 1h
- **Reason**: Translation copy; standard tier.
- **Dependencies**: F8.1.T1
- **Files**:
  - `desktop/frontend/src/i18n/parts/remote.ts`

### F8.1.T4 — Chat tabs know their host

Implements the F8 frontend skeleton of docs/arch/002-remote-workspace.md
(C12): chat state and the conversation store carry the folder's qualified
root, the server and the session id; a chat tab shows its `HostBadge`;
`App.tsx` passes the qualified folder when it opens a chat. FR-31, FR-44.

Rules: pure logic in `chat.ts` / `chatStore.ts` with their tests; thin
components.

Done when: these tests pass — in `desktop/frontend/src/chatStore.test.ts`:
a remote conversation keeps its server and session and its folder's host;
in `desktop/frontend/src/chat.test.ts`: a chat opened on a remote root
reports that server as its host; `pnpm typecheck` passes.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: State plumbing over fixed contracts; standard tier.
- **Dependencies**: F8.1.T2
- **Files**:
  - `desktop/frontend/src/chat.ts`
  - `desktop/frontend/src/chat.test.ts`
  - `desktop/frontend/src/chatStore.ts`
  - `desktop/frontend/src/chatStore.test.ts`
  - `desktop/frontend/src/App.tsx`

## F8.2 — Package: agent sessions that outlive the connection

### F8.2.T1 — stream.Log with acks, a cap and gap events

Implements C5's `Log` of docs/arch/002-remote-workspace.md: an append-only
list of JSON events with sequence numbers, kept until a client acks them,
capped at 10 MiB; past the cap the oldest go and a `gap` event records how
many; `ReadFrom(seq)` returns a gap event first when `seq` fell out.
NFR-10.

Rules: caps named; the memory bound holds whatever the event sizes (a test
with large events); no sleeps.

Done when: these tests pass in `internal/workspace/stream/log_test.go` —
acked events are freed; 12 MiB of unacked events keep at most 10 MiB and
`ReadFrom(0)` starts with a gap counting the dropped events; sequences are
contiguous across drops; an ack beyond the last sequence is refused.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: The bounded log sessions persist into; premium tier.
- **Dependencies**: F8.1.T2
- **Files**:
  - `internal/workspace/stream/log.go`
  - `internal/workspace/stream/log_test.go`

### F8.2.T2 — Chat and prompt move to the local side

Implements the `chat.go`, `agents.go`, `prompt.go` rows of C2's move table
of docs/arch/002-remote-workspace.md: the bodies of `ChatService` (`Open`
with resume, `Send`, `SendBlocks`, `Answer`, `SetOption`, `SetMode`,
`Cancel`, `Close`, `State`, `Commands`, `Capabilities`) move into
`internal/workspace/local/chat.go` and `prompt.go` implementing `Agents`,
with `orchServer` moved unchanged into `local/mcp.go` and
`configuredAgents` into `local/agents.go` (F8.4 and F8.3 change their
bodies); the desktop delegates; transcripts stay on the Mac
(`chat_store.go`). NFR-15.

Rules: behaviour unchanged for local chats; moved tests verbatim; the
desktop's chat and prompt tests pass unchanged.

Done when: the moved `internal/workspace/local/chat_test.go` and
`internal/workspace/local/prompt_test.go` pass; `desktop/chat_test.go` and
`desktop/prompt_test.go` pass unchanged.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Behaviour-preserving move; standard tier.
- **Dependencies**: F8.1.T2
- **Files**:
  - `internal/workspace/local/chat.go`
  - `internal/workspace/local/chat_test.go`
  - `internal/workspace/local/prompt.go`
  - `internal/workspace/local/prompt_test.go`
  - `internal/workspace/local/mcp.go`
  - `internal/workspace/local/agents.go`
  - `desktop/chat.go`
  - `desktop/prompt.go`
  - `desktop/prompt_test.go`

### F8.2.T3 — Agent sessions outlive the connection and reattach

Implements C11's session persistence of docs/arch/002-remote-workspace.md
and decision D17: each daemon chat session's `Emit` appends to a
`stream.Log`; `chat.attach {id, from}` replays the log from `from` (or a gap
event), then a `state` event and the pending permissions, then live events,
as bulk `DATA` batched 50 ms / 64 KiB; `chat.ack {id, upTo}` frees the log;
a permission request blocks in `Session.ask`
(`internal/chat/chat.go:526-541`) until answered, whoever is attached;
`remote/chat.go` acks after the `chat` Wails event is emitted and reattaches
from its last ack after a reconnect. FR-46, FR-47, NFR-10.

Rules: session persistence — a detach or a dropped link never ends a chat;
nothing is answered on the person's behalf; the batcher's clock injected;
no sleeps.

Done when: these tests pass in `internal/workspace/daemon/chat_attach_test.go`
(loopback daemon, fakeAgent) — a stub streaming 100 messages while the
client is detached shows all 100 in order after reattach from the last ack;
a permission asked while detached is still pending at reattach, is shown in
the replay, and the stub proceeds only after `chat.answer`; acked events are
not replayed; a client that never acks sees a gap event once 10 MiB is
exceeded.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: Session persistence and replay correctness; premium tier.
- **Dependencies**: F8.2.T1, F8.2.T2
- **Files**:
  - `internal/workspace/daemon/handlers_chat.go`
  - `internal/workspace/daemon/chat_attach_test.go`
  - `internal/workspace/remote/chat.go`

### F8.2.T4 — Agent confinement on the server

Implements NFR-5's agent half and the *Risks / Confinement gaps*
mitigation of docs/arch/002-remote-workspace.md: extend the raw-RPC suite to
agents — `agents.open`, `agents.ids` and `agents.list` with a directory
outside the folders, through a symlink out, in a worktree of a project not
in the registry, and an @-mention block resolving outside the folder — each
refused, no process started, nothing read. Fix any gap it finds in
`local/admit.go`.

Rules: confinement via `Files.open` semantics on the serving side; raw
`wire` calls bypassing the client; no sleeps.

Done when: `internal/workspace/daemon/confine_agents_test.go` passes with
one subtest per case, each asserting the coded refusal and that the
fakeAgent's marker file was never created.

- **Model**: claude/opus
- **Estimate**: 2h
- **Reason**: Security suite for agent confinement; premium tier.
- **Dependencies**: F8.2.T3
- **Files**:
  - `internal/workspace/daemon/confine_agents_test.go`
  - `internal/workspace/local/admit.go`

## F8.3 — Package: agents found and logged in on the server

### F8.3.T1 — The ACP authentication error is exposed

Implements the `internal/acp` change of F8.3 of
docs/arch/002-remote-workspace.md: a `session/new` that fails with ACP's
"authentication required" JSON-RPC error (`-32000`) is returned as a typed
error (`acp.ErrAuthRequired`, or the JSON-RPC code exposed on the error)
so callers can tell it apart from other failures. FR-45.

Rules: no behaviour change for other errors; the fake agent of the acp
tests drives it.

Done when: these tests pass in `internal/acp/client_test.go` — a fake agent
answering `-32000` to `session/new` yields an error `errors.Is` matches as
authentication required; another error code does not.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: A small typed-error change; standard tier.
- **Dependencies**: F8.2.T4
- **Files**:
  - `internal/acp/client.go`
  - `internal/acp/client_test.go`

### F8.3.T2 — Agents found and logged in, per host

Implements C11's agent discovery and login messages of
docs/arch/002-remote-workspace.md: `agents.go` moves to
`internal/workspace/local/agents.go` with its tests, so `ConnectedAgents`
and `Agents` run on the host that serves the folder (the server's CLIs and
logins for a remote folder); a `session/new` authentication failure becomes
`agent.not_logged_in {agent, command}` from a per-CLI login command table
beside `acpCLIs` (`claude login`, `codex login`, …); a CLI not found becomes
`agent.not_installed {agent}`. FR-44, FR-45.

Rules: nothing copied from the Mac; agent lookup with the login environment
and `current` first on `PATH`; coded errors; moved tests verbatim.

Done when: these tests pass — in `internal/workspace/local/agents_test.go`:
with a fake CLI on `PATH` that refuses with `-32000`, `Open` answers
`agent.not_logged_in` naming its login command; with none on `PATH`,
`agent.not_installed`; `List` lists the fake CLIs of that host's `PATH`;
`desktop/agents_test.go` passes unchanged.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: A move plus error mapping; standard tier.
- **Dependencies**: F8.3.T1
- **Files**:
  - `internal/workspace/local/agents.go`
  - `internal/workspace/local/agents_test.go`
  - `desktop/agents.go`
  - `desktop/agents_test.go`

### F8.3.T3 — An agent CLI in a remote terminal

Implements FR-49 in C2/C9 of docs/arch/002-remote-workspace.md:
`Terminals.OpenAgent(dir, agent, cols, rows)` on a remote root opens a
server terminal running that agent's CLI, resolved on the server (the CLI
name from the agent table, looked up on the server's login `PATH`, never a
Mac path), admitted through `admit`; it behaves as FR-15..FR-21 (it
survives a drop and reattaches). FR-49.

Rules: argv only, never a shell string; confinement through `admit` on the
server; no sleeps.

Done when: these tests pass in `desktop/terminal_test.go` (pipe dialer, a
fake CLI on the daemon's `PATH`) — `OpenAgent` on a remote folder starts the
fake on the server in that folder; an unknown agent is refused; a folder
outside the server's registry is refused; local `OpenAgent` is unchanged.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Routing over finished parts; standard tier.
- **Dependencies**: F8.3.T2
- **Files**:
  - `desktop/terminal.go`
  - `desktop/terminal_test.go`
  - `internal/workspace/local/terminals.go`

## F8.4 — Package: mentions and orch tools on the server

### F8.4.T1 — Mentions resolve on the server, confined to the folder

Implements C11's mentions of docs/arch/002-remote-workspace.md: @-mentions
in a remote chat resolve through `admit(root)` on the server
(`desktop/prompt.go:86-100` moved in F8.2.T2), so their `file://` URIs are
server paths, and a mention resolving outside the chat's folder is refused.
FR-48.

Rules: confinement via `admit`; mention walks capped; no new production
code unless the tests expose a gap (fix it in `local/prompt.go`).

Done when: these tests pass in
`internal/workspace/local/mentions_remote_test.go` (loopback daemon) — a
block mentioning `src/main.go` in a synced folder carries the server's
`file://` path; `../outside.txt` and a symlink out are refused.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Tests over a moved resolver; standard tier.
- **Dependencies**: F8.2.T4
- **Files**:
  - `internal/workspace/local/mentions_remote_test.go`
  - `internal/workspace/local/prompt.go`

### F8.4.T2 — orch tools for a remote agent

Implements C11's `orch mcp` of docs/arch/002-remote-workspace.md: the agent
session's MCP server entry is `~/.orch/bin/current/orch mcp` with
`ORCH_PROJECT_ROOT` set to the project's server path (as
`desktop/chat.go:325-332` does locally with the Mac's `orch`), built from
`Options.OrchBin` / `current` in `local/mcp.go`. FR-51.

Rules: argv only; the MCP server reads the project's database on the
server (NFR-6); no secrets in its environment beyond what the session
already has.

Done when: these tests pass in `internal/workspace/local/mcp_test.go` — on
a daemon host the MCP entry's command is `<home>/.orch/bin/current/orch`
with args `mcp` and `ORCH_PROJECT_ROOT` the folder's path; on the Mac host
it is the Mac's `orch` as today; with a built orch and
`testdata/parity-project`, the MCP server's task list names the project's
tasks.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: A small command builder with one integration check; standard tier.
- **Dependencies**: F8.2.T4
- **Files**:
  - `internal/workspace/local/mcp.go`
  - `internal/workspace/local/mcp_test.go`

## F8.5 — Package: remote chats in the shell

### F8.5.T1 — Copy for remote chats

Implements the copy of C12's remote chat UI of
docs/arch/002-remote-workspace.md (NFR-16): reattaching, the replayed
pending permission, the composer's offline notice, the resume-offline
message, *Open a terminal on {server}*, and the picker's "agents on
{server}" heading, in en, es and pt in
`desktop/frontend/src/i18n/parts/remote.ts`.

Rules: en, es and pt with the same placeholders; the only F8.5 task that
edits `parts/remote.ts`.

Done when: `pnpm typecheck` and `desktop/frontend/src/i18n/i18n.test.ts`
pass. Copy only: no other test.

- **Model**: claude/sonnet
- **Estimate**: 1h
- **Reason**: Translation copy; standard tier.
- **Dependencies**: F8.1.T3, F8.1.T4
- **Files**:
  - `desktop/frontend/src/i18n/parts/remote.ts`

### F8.5.T2 — Reattach and offline in the chat state

Implements C12's chat state for remote sessions of
docs/arch/002-remote-workspace.md and decision D21: on reconnect and on
launch (restored chat tabs from `Servers.Tabs()`) a remote chat calls
`ChatService.Attach` from its last sequence; replayed events, including a
pending permission, are applied once; the composer is blocked while the
server is offline (`canAct`); resuming a saved remote conversation reattaches
when the session lives, else opens a new one on the same server, else says
the server is offline. FR-46, FR-47, FR-50.

Rules: pure logic in `chat.ts` / `chatStore.ts` with their tests; no
timers.

Done when: these tests pass — in `desktop/frontend/src/chat.test.ts`: a
replay after reconnect applies each event once and shows the pending
permission; sending while offline is refused with `remote.offline`; in
`desktop/frontend/src/chatStore.test.ts`: resuming a remote conversation
picks attach when its session is listed, open-on-the-same-server when not,
and the offline message when the server is offline.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Pure state logic; standard tier.
- **Dependencies**: F8.1.T4
- **Files**:
  - `desktop/frontend/src/chat.ts`
  - `desktop/frontend/src/chat.test.ts`
  - `desktop/frontend/src/chatStore.ts`
  - `desktop/frontend/src/chatStore.test.ts`

### F8.5.T3 — Remote chat UI: picker, login offer, offline composer

Implements C12's remote chat surfaces of docs/arch/002-remote-workspace.md:
the agent picker for a remote folder lists that server's agents; an
`agent.not_logged_in` refusal shows its text naming the login command and
offers *Open a terminal on {server}* (`Terminals.OpenHome` or `Open` in the
folder); the composer shows the offline notice and does not send while the
server is offline; the thread shows the replayed pending permission. Add a
*Remote agents* paragraph to `desktop/README.md` (agents use the server's
own logins; how to log in there). FR-44, FR-45, FR-46, FR-50.

Rules: thin components over `chat.ts`; copy from `parts/remote.ts`; jsdom
per file, `findBy*`, no setTimeout waits.

Done when: these tests pass in
`desktop/frontend/src/shell/AgentPicker.test.tsx` (jsdom, bound calls
mocked) — a remote folder's picker lists the server's agents, not the
Mac's; a `not_logged_in` refusal shows `claude login` and the open-terminal
action calls the terminal binding with that server; an offline server
disables the composer's send with the offline text; `pnpm typecheck`
passes.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: UI over tested state; standard tier.
- **Dependencies**: F8.5.T1, F8.5.T2
- **Files**:
  - `desktop/frontend/src/shell/AgentPicker.tsx`
  - `desktop/frontend/src/shell/AgentPicker.test.tsx`
  - `desktop/frontend/src/shell/Thread.tsx`
  - `desktop/frontend/src/shell/composerUI.tsx`
  - `desktop/README.md`
