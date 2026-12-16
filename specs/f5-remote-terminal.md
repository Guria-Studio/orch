---
type: spec
project_id: orch
phase: 5
version: 0.1
depends_on:
  - docs/prd/002-remote-workspace.md
  - docs/arch/002-remote-workspace.md
  - specs/f4-task-diff.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-06
title: Connect to a server and a persistent remote terminal
---

# F5 — Connect to a server and a persistent remote terminal

Milestone M1 of `docs/prd/002-remote-workspace.md` (FR-1..FR-21, FR-43;
NFR-1..NFR-4, NFR-8..NFR-10, NFR-12, NFR-13, NFR-16), built as the
architecture `docs/arch/002-remote-workspace.md` lays it out (components C1,
C2 terminals, C3, C4, C5 ring and batcher, C6, C7, C8, C9, C12; decisions
D1–D12, D14, D19, D21, D22; *Work breakdown* F5). The person adds a server
by its ssh target, the IDE installs its own orch there with the system
`ssh`, and a terminal opened in the server's home keeps running across
disconnects and app restarts and reattaches with the output produced
meanwhile.

Rules every task here follows (`.orch/knowledge/`, the arch's *Interfaces*):

- **Seam.** A bound method that touches files, processes or orch state calls
  `internal/workspace` (`Host`), never `os/exec` or the filesystem from the
  Wails layer. Nothing under `internal/workspace/` imports Wails or uses cgo
  (an arch test enforces it).
- **Confinement.** A folder from the page reaches a process or a read only
  through `Files.open` (an `os.Root` on an added folder or a verified task
  worktree), on whichever side serves it. In this phase a server terminal
  opens only in the SSH user's home: the daemon refuses any other directory
  until F6.1 brings `admit`.
- **ssh.** The system `ssh` only, invoked with an argv, never a shell string
  carrying user data; the remote command is a constant whose only variable is
  the validated install key. Nothing is written under `~/.ssh` (control
  sockets live under the user cache dir) and no key, passphrase, password or
  code is stored, logged or sent to the page.
- **Caps and timeouts.** Every stream, read and wait has a named cap and a
  deadline (the arch's *Named caps*) and reports truncation or a gap.
- **Coded messages.** A message a person sees is a `*workspace.Coded` (or a
  value with `Error` + `ErrorCode` + `Params`) whose text exists in en, es
  and pt under `desktop/frontend/src/i18n/parts/remote.ts` (the code list is
  the arch's *Coded messages*).
- **Tests.** No `time.Sleep`, no `setTimeout` waits, no wall-clock asserts:
  inject clocks, deadlines and contexts and synchronise on channels. Real
  PTYs run `/bin/sh -c` scripts; the daemon runs on a `t.TempDir()` `HOME`.
  A new test is seen failing against the missing behaviour before it is
  trusted (review checklist rule 24): write the *Done when* tests first.
- **Frontend.** Logic in a pure `src/*.ts` with a sibling `*.test.ts`;
  component tests are `*.test.tsx` whose first line is `// @vitest-environment
  jsdom`, mounted with @testing-library/react, `cleanup` in `afterEach`.
- **Bindings.** A bound method added or changed means regenerating from
  `desktop/` with `wails3 generate bindings -clean=true -ts -i` (or `go run
  github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0 generate bindings
  -clean=true -ts -i`) and committing `desktop/frontend/bindings/` in the
  same change; never edit bindings by hand. Only skeleton tasks change bound
  signatures.

Checks. Root module (`internal/workspace/...`, `internal/cli`,
`internal/update`): `go test -race ./internal/workspace/... ./internal/cli/...
./internal/update/...` and `make lint` — the local verify of this project runs
only the desktop's commands, so a task touching the root module runs these
itself before finishing. Desktop Go: `cd desktop && CGO_ENABLED=0 go test
-tags purego ./...` and `CGO_ENABLED=0 GOOS=darwin go vet -tags purego ./...`
and `GOOS=linux`. Frontend: `cd desktop/frontend && pnpm typecheck && pnpm
test`. Nothing may be macOS-only in `internal/workspace` (the daemon also
runs on Linux servers, NFR-13).

No browser E2E package: the IDE is a Wails window with no Playwright harness
in this project's verify, as in F1–F4. The integration tests are the loopback
daemon tests (pipe and exec dialers, the arch's *Testing strategy*) and the
optional real-ssh test of F5.7.T5.

Order: F5.1 is a chain of small skeleton tasks; then F5.2–F5.6 and F5.8 run
in parallel; F5.7 waits for F5.2–F5.6. F5.6.T4 and F5.6.T5 (the build and CI)
are not on the path of F5.7.

## F5.1 — Package: skeleton

### F5.1.T1 — Workspace seam: Host, coded errors, qualified roots

Implements C1 of docs/arch/002-remote-workspace.md (*Interfaces / Go: the
seam*), decisions D1 and D3 for the coded type. Delivers the contract every
later task builds on; NFR-15 (local behaviour unchanged).

Create `internal/workspace/workspace.go` with `Host` and its parts exactly as
*Interfaces* spells them: `Terminals`, `Size`, `TermChunk`, `TermExit`,
`Session`, `Notice` and `HostInfo` (os, arch, home, hostname, version,
`Notices []Notice`) in full; `Files`, `Git`, `Search`, `Orch` and `Agents`
declared as empty interfaces for now (F6.1, F7.1 and F8.1 fill them, each in
its own skeleton). `types_term.go` holds the terminal types. Move `Coded`,
`codedErr` and `codeOf` from `desktop/coded.go:24-61` into
`internal/workspace/coded.go` with exported constructors (`NewCoded`,
`CodeOf`); `desktop/coded.go` keeps `type Coded = workspace.Coded` and thin
unexported wrappers so no desktop call site changes and
`desktop/coded_test.go` passes unchanged. `roots.go`: `ParseRoot(root)
(server, path string, remote bool, err error)` and `QualifyRoot(server,
path string) string` for `remote://<server-id><abs-path>` — the server id is
8 lowercase hex, the path absolute and clean; anything else is
`remote.bad_target {target}`. `arch_test.go` (pattern of
`internal/project/arch_test.go`): fails if any package under
`internal/workspace/` imports `github.com/wailsapp/` or `C`.

Rules: no Wails or cgo in the seam; JSON tags of moved types unchanged; no
bound signature changes (if `wails3 generate bindings` shows a diff anyway,
commit it).

Done when: these tests pass — in `internal/workspace/roots_test.go`:
`remote://ab12cd34/srv/app` parses to server `ab12cd34` and `/srv/app` and
formats back; a local absolute path is not remote; `remote://AB/srv`,
`remote://ab12cd34/srv/../etc`, `remote://ab12cd34relative` and an empty
string are refused with `remote.bad_target`; in
`internal/workspace/coded_test.go`: a coded error keeps its code and params
through `errors.As` and `CodeOf`; in `internal/workspace/arch_test.go`: the
import rule holds for the tree (and a test-only fake import list proves it
fails on `github.com/wailsapp/wails/v3`); `desktop/coded_test.go` passes
unchanged.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Types and a parser fixed by the arch; standard tier.
- **Dependencies**:
- **Files**:
  - `internal/workspace/workspace.go`
  - `internal/workspace/types_term.go`
  - `internal/workspace/coded.go`
  - `internal/workspace/coded_test.go`
  - `internal/workspace/roots.go`
  - `internal/workspace/roots_test.go`
  - `internal/workspace/arch_test.go`
  - `desktop/coded.go`

### F5.1.T2 — Wire skeleton: frames, FIFO writer, calls, streams, frozen HELLO

Implements the skeleton of C3 of docs/arch/002-remote-workspace.md
(*Frames*, *Calls*, *Streams*, *Errors*, *Handshake (frozen)*); decision D6.
F5.2 adds fragmentation, priorities, credits and liveness on top without
changing what this task exposes.

Create `internal/workspace/wire/`: `frame.go` — `uint32 length | uint8 type |
uint8 flags | uint32 id | payload`, types `HELLO`, `RPC`, `DATA`, `CREDIT`,
`PING`, `PONG`, `GOAWAY`, a reader that refuses a payload over 16 KiB or an
unknown type with `remote.protocol`; `hello.go` — the frozen v1 `HELLO`
documents of both directions (unknown fields ignored; `proto`, `orch`,
`build`, `pid`, `started`, `boot`, `os`, `arch`, `home`, `client`);
`conn.go` — `Conn` over an `io.ReadWriteCloser`: `Call(ctx, method, params,
result)`, `Notify`, a handler table for incoming requests, `OpenStream` /
`AcceptStream` returning a channel number whose `DATA` frames carry `uint64
offset` + bytes in both directions, one FIFO writer goroutine (F5.2.T2
replaces it with queues), and `Close` failing every pending call with
`remote.offline`; `errors.go` — a `*workspace.Coded` returned by a handler
travels as JSON-RPC error `{code: -32001, message, data: {code, params}}`
and is rebuilt as `*workspace.Coded` by the caller; `methods.go` — the method
name constants of the arch's *Wire methods* table used in this phase
(`host.info`, `term.*`, `sessions.*`, `daemon.shutdown`).

Rules: stdlib only (D6: no gRPC/HTTP2); no `time.Sleep` in tests — use
`net.Pipe` and channels.

Done when: these tests pass — in `internal/workspace/wire/frame_test.go`:
each frame type round-trips; a 16 KiB + 1 payload and an unknown type are
refused with `remote.protocol`; a truncated frame gives `io.ErrUnexpectedEOF`;
in `internal/workspace/wire/hello_test.go`: a v1 HELLO with extra fields
parses and the frozen fields survive; in
`internal/workspace/wire/conn_test.go`: a call over `net.Pipe` returns its
result; a handler's `Coded` error reaches the caller with the same code and
params; two streams' `DATA` arrive in order with their offsets; closing the
conn fails a pending call with `remote.offline`.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: The transport's framing and concurrency; premium tier.
- **Dependencies**: F5.1.T1
- **Files**:
  - `internal/workspace/wire/frame.go`
  - `internal/workspace/wire/frame_test.go`
  - `internal/workspace/wire/hello.go`
  - `internal/workspace/wire/hello_test.go`
  - `internal/workspace/wire/conn.go`
  - `internal/workspace/wire/conn_test.go`
  - `internal/workspace/wire/errors.go`
  - `internal/workspace/wire/methods.go`

### F5.1.T3 — Local host and terminals moved out of the desktop

Implements C2 of docs/arch/002-remote-workspace.md for terminals (the
`terminal.go` row of the move table) and decision D19. Delivers NFR-15 for
local terminals; FR-15's local side.

Add `github.com/creack/pty` v1.1.24 to the root `go.mod` (D19: the
user-approved new dependency; cite D19 in the PR description). Create
`internal/workspace/local/host.go` with `local.Options` exactly as
*Interfaces* spells it and `local.New(opts) workspace.Host` (unfilled parts
return nil for now). Move the PTY code of `desktop/terminal.go:86-199`
(start, write, resize, hang-up, the pump) into
`internal/workspace/local/terminals.go` implementing `workspace.Terminals`:
`Open(ctx, dir, argv, size)` — `dir ""` means `Options.Home`, `argv nil`
means the login shell — `Write`, `Resize`, `Close` (hang-up), and `Attach`
delivering live chunks to a sink (no ring yet: F5.4.T2 adds it). Local
`Open` takes `dir` as given: in this phase the callers admit it (the
desktop's `allowedDir` through `Files.open`, unchanged; the daemon allows
only home). `desktop/terminal.go` keeps every bound signature and its
`allowedDir` check and delegates to the local host built in
`desktop/main.go`; its events and `ServiceShutdown` behave as today.

Rules: local terminals still end with the app (NFR-15); no bound signature
changes; tests synchronise on the sink, never sleep.

Done when: these tests pass — in
`internal/workspace/local/terminals_test.go`: `Open` with `dir ""` runs in
the temp `HOME` (`pwd` prints it); `echo hi` reaches the sink; `Resize`
changes `stty size`; `Close` ends a `sleep 600` (its process is gone); an
unknown id gives an error; `desktop/terminal_test.go` passes unchanged.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: A behaviour-preserving move of PTY code; standard tier.
- **Dependencies**: F5.1.T1
- **Files**:
  - `go.mod`
  - `go.sum`
  - `internal/workspace/local/host.go`
  - `internal/workspace/local/terminals.go`
  - `internal/workspace/local/terminals_test.go`
  - `desktop/terminal.go`
  - `desktop/terminal_test.go`
  - `desktop/main.go`

### F5.1.T4 — Daemon skeleton: socket, handler table, session registry, terminal handlers

Implements the skeleton of C4 of docs/arch/002-remote-workspace.md (serve,
attach bridging, sessions, handlers) and the terminal methods of *Wire
methods*. F5.3 adds the lock, peer-uid check, detached start, idle exit and
GC; F5.4 adds the ring.

Create `internal/workspace/daemon/`: `serve.go` — `Serve(ctx, Options)`
listening on `Options.Socket` (a path it is given; the directory created
0700, the socket 0600), each connection a `wire.Conn` that first exchanges
`HELLO`, and `ServeConn(ctx, net.Conn)` for in-process tests; `hostopts.go`
— one function that builds the daemon's `local.Options` (home, `Env` nil for
now; F5.4.T3 and F6 fill it, nothing else edits it); `handlers.go` — the
method table and `host.info`; `sessions.go` — the registry interface
(`Register`, `Get`, `List`, `End`) with an in-memory implementation and
random 12-hex ids; `handlers_term.go` — `term.open` (only `dir ""`, the
home; any other directory is refused with `files.not_added` until F6.1),
`term.attach` (live `DATA` on a channel), upstream `DATA` as input,
`term.resize`, `term.close`, `term.exit` notification; `attach.go` — copies
bytes between stdio and an existing socket until either side closes.

Rules: confinement — the server admits nothing but home in this phase; no
TCP listener (NFR-2); tests on a temp `HOME`, no sleeps.

Done when: these tests pass in `internal/workspace/daemon/daemon_test.go` —
a daemon serving a temp socket answers `host.info` with the temp `HOME`;
`term.open` + `term.attach` + input `echo hi\n` delivers `hi`;
`term.open` with `/etc` is refused with `files.not_added`; `term.close` ends
the shell and sends `term.exit`; the socket file is mode 0600 and its
directory 0700; `attach` bridges a `net.Pipe` to the socket and exits when
the pipe closes.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: The server process and its session ownership; premium tier.
- **Dependencies**: F5.1.T2, F5.1.T3
- **Files**:
  - `internal/workspace/daemon/serve.go`
  - `internal/workspace/daemon/hostopts.go`
  - `internal/workspace/daemon/handlers.go`
  - `internal/workspace/daemon/sessions.go`
  - `internal/workspace/daemon/handlers_term.go`
  - `internal/workspace/daemon/attach.go`
  - `internal/workspace/daemon/daemon_test.go`

### F5.1.T5 — Remote client terminals and the pipe dialer

Implements the skeleton of C6 (`remote.Client` implementing `Host`) and of
C7's `sshx.Dialer` of docs/arch/002-remote-workspace.md, with the `pipe`
dialer of the *Testing strategy*.

Create `internal/workspace/sshx/dial.go`: `Dialer` (`Dial(ctx, target)
(io.ReadWriteCloser, error)`) and `PipeDialer`, which runs an in-process
daemon (`daemon.ServeConn`) on a temp `HOME` over `net.Pipe`. Create
`internal/workspace/remote/client.go`: `remote.New(conn *wire.Conn, server
string) *Client` implementing `workspace.Host` — `Info` from `host.info`
and the `HELLO`; `Terminals()` in `remote/term.go` over `term.*` (`Attach`
maps `DATA` to `TermChunk`s, `term.exit` to the last chunk); the other parts
return implementations whose methods answer `remote.protocol` until their
phase fills them. The connection state machine is F5.7's; here a client is
built on an already-connected conn.

Rules: argv-only ssh is F5.5's; this task runs no process. Each client owns
its goroutines (NFR-14); tests use channels, never sleeps.

Done when: these tests pass — in `internal/workspace/remote/client_test.go`:
over the pipe dialer, `Info` reports the daemon's temp home; `Terminals().
Open` (home) + `Attach` + `Write("echo hi\n")` delivers `hi`; `Close` ends
it with an exit chunk; a call after the pipe is closed fails with
`remote.offline`; in `internal/workspace/sshx/dial_test.go`: two pipe dials
reach two independent daemons.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Concurrent stream plumbing over the transport; premium tier.
- **Dependencies**: F5.1.T4
- **Files**:
  - `internal/workspace/remote/client.go`
  - `internal/workspace/remote/term.go`
  - `internal/workspace/remote/client_test.go`
  - `internal/workspace/sshx/dial.go`
  - `internal/workspace/sshx/dial_test.go`

### F5.1.T6 — Hidden orch workspace serve and attach

Implements the CLI half of C4 of docs/arch/002-remote-workspace.md
(`orch workspace serve`, `orch workspace attach --stdio`, both hidden).

Create `internal/cli/workspace.go` registering a hidden `workspace` command
in `internal/cli/root.go` with two hidden subcommands: `serve` (runs
`daemon.Serve` on `$HOME/.orch/run/ws.sock`) and `attach --stdio` (bridges
stdio to that socket with `daemon.Attach`; with no socket it exits non-zero
with an English one-line message naming the socket — the detached start is
F5.3.T2). Add their row to `docs/CLI.md` marked internal (what the IDE runs
over ssh, not for people).

Rules: docs follow commands (`docs/CLI.md` in the same change); no TCP;
`--stdio` is the only attach mode.

Done when: these tests pass in
`internal/cli/testdata/script/workspace.txtar` (testscript) — `orch --help`
does not list `workspace`; `orch workspace attach --stdio` with `HOME=$WORK`
and no daemon fails naming `.orch/run/ws.sock`; `orch workspace serve &`
with `HOME=$WORK` creates `$WORK/.orch/run` (mode 0700) and the socket, and
is stopped with `kill`.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Cobra wiring and a testscript; standard tier.
- **Dependencies**: F5.1.T4
- **Files**:
  - `internal/cli/workspace.go`
  - `internal/cli/root.go`
  - `internal/cli/testdata/script/workspace.txtar`
  - `docs/CLI.md`

### F5.1.T7 — Servers service, router, settings and the askpass hook

Implements the skeleton of C9 of docs/arch/002-remote-workspace.md (*Router*,
*Servers*, *Askpass mode*) and the Mac side of the *Data model*; decision D2.
Fixes every bound signature of `desktop/servers.go` for the whole plan.

Create `desktop/servers.go` with `ServerInfo`, `UpgradeAsk`, `RemoteTab` and
every `Servers` method of *Interfaces / Bound methods*, `Tabs()` included,
and the `server` event registered. Real now: `List`, `Add` (syntax only: an
alias, a host, `user@host`, optional `:port` 1-65535; never starting with
`-`, no whitespace, control characters, quotes, backslash, `;`, `$` or a
backtick; else `remote.bad_target
{target}`; no network), `Remove`, `Connect` (dials through an injected
`sshx.Dialer` and builds a `remote.Client`; returns at once and emits
`server` events), `Disconnect`. The rest return a coded `remote.protocol`
stub until F5.7.T4 / F6.1.T5. Create `desktop/router.go`: `parseRoot` → the
local host or the server's client and the plain path, and the `<server>:<id>`
form of terminal and chat ids. Add `clientId` (16 hex, generated once),
`servers`, `remoteFolders`, `remoteTabs` to `desktop.json`
(`desktop/projects.go:53-59`, absent = empty, an old file loads unchanged)
with accessors in `desktop/settings.go`. Create `desktop/askpass.go` with
`runAskpassIfRequested()` called first thing in `main` (it checks
`ORCH_ASKPASS=1`; the body is a stub that exits 1 until F5.5.T3). Register
`Servers` in `desktop/main.go`; regenerate and commit the bindings.

Rules: `~/.ssh` is never read or written by the app (ssh reads it); nothing
secret in `desktop.json`; only this skeleton changes these bound signatures.

Done when: these tests pass — in `desktop/servers_test.go`: `Add("devbox",
"")` and `Add("me@100.64.0.7:2222", "Box")` are listed by display name and
survive a reload of `desktop.json`; `-oProxyCommand=x`, `a b`, `a;b`,
`host:0` and `host:70000` give `remote.bad_target`; `Remove` drops it;
`Connect` over a pipe dialer emits `server` events ending in `connected`;
in `desktop/router_test.go`: a plain path routes to local, a qualified root
to that server's client, an unknown server id is refused; an old
`desktop.json` without the new fields loads and saves its projects
unchanged (in `desktop/settings_test.go`).

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Bound service wiring over fixed contracts; standard tier.
- **Dependencies**: F5.1.T5
- **Files**:
  - `desktop/servers.go`
  - `desktop/servers_test.go`
  - `desktop/router.go`
  - `desktop/router_test.go`
  - `desktop/settings.go`
  - `desktop/settings_test.go`
  - `desktop/projects.go`
  - `desktop/askpass.go`
  - `desktop/main.go`
  - `desktop/frontend/bindings/`

### F5.1.T8 — A home terminal on a server, end to end

Implements C9's terminal routing and the new `Terminals` bound methods of
docs/arch/002-remote-workspace.md (*Bound methods*: `OpenHome`, `Attach`,
`Detach`, the extended `TerminalEvent`). Delivers FR-15's first path and the
skeleton's cross-everything test.

In `desktop/terminal.go` add `OpenHome(server, cols, rows)` (the server's
client, `dir ""`), `Attach(id, from)` (backlog then live as `terminal`
events) and `Detach(id)`, and extend `TerminalEvent` with `offset`, `gap`,
`code`, `reason` (existing fields kept). `Write`, `Resize`, `Close` route an
id of the form `<server>:<id>` to that server's client; plain ids stay local.
Regenerate and commit the bindings.

Rules: local terminals unchanged (NFR-15: the existing tests pass); offline
input handling is F5.7.T2's; no sleeps — wait on emitted events. This task
closes the Go skeleton: the later F5 packages depend on it (and, through
it, on the CLI commands of F5.1.T6).

Done when: these tests pass in `desktop/remote_test.go` —
`Servers.Connect` over the pipe dialer to an in-process daemon on a temp
`HOME`, then `Terminals.OpenHome`, `Attach(id, 0)` and `Write(id, "echo
hi\n")`: a `terminal` event with `hi` arrives for that id; `pwd` prints the
temp home; `Close` gives an exit event; `desktop/terminal_test.go` passes
unchanged.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Routing and one integration test; standard tier.
- **Dependencies**: F5.1.T6, F5.1.T7
- **Files**:
  - `desktop/terminal.go`
  - `desktop/terminal_test.go`
  - `desktop/remote_test.go`
  - `desktop/frontend/bindings/`

### F5.1.T9 — Coded messages of the connection and terminals in en, es and pt

Implements the copy half of C12 of docs/arch/002-remote-workspace.md for
this phase (*Coded messages*); NFR-16.

Create `desktop/frontend/src/i18n/parts/remote.ts` (the shape of
`parts/taskdiff.ts`: English beside es and pt) with `code.<code>` texts for
`ssh.auth_refused {host}`, `ssh.host_key_unknown {host}` (naming `ssh
<host>` to run once in a terminal), `ssh.host_key_changed {host}`,
`ssh.dns {host}`, `ssh.unreachable {host}`, `ssh.timeout {host}`,
`ssh.failed {detail}`, `remote.unsupported_platform {os, arch}` (naming the
supported pairs), `remote.install_failed {detail}`, `remote.no_space`,
`remote.home_not_writable`, `remote.noexec`, `remote.checksum`,
`remote.no_server_binary`, `remote.offline {server, state, since}`,
`remote.timeout`, `remote.busy`, `remote.protocol`, `remote.version_mismatch
{from, to, sessions}`, `remote.session_ended {reason}`, `remote.bad_target
{target}`, `remote.linger_needed {user}` (naming `loginctl enable-linger`).
Each says what to do next (FR-6). Register the part in `src/i18n/en.ts`,
`es.ts`, `pt.ts`.

Rules: coded messages in en/es/pt; every placeholder in all three.

Done when: `pnpm typecheck` passes with every key in en, es and pt, and
`desktop/frontend/src/i18n/i18n.test.ts` passes (placeholders match across
languages). No other test: copy only.

- **Model**: claude/sonnet
- **Estimate**: 1.5h
- **Reason**: Translation copy in an existing pattern; standard tier.
- **Dependencies**: F5.1.T1
- **Files**:
  - `desktop/frontend/src/i18n/parts/remote.ts`
  - `desktop/frontend/src/i18n/en.ts`
  - `desktop/frontend/src/i18n/es.ts`
  - `desktop/frontend/src/i18n/pt.ts`

### F5.1.T10 — hosts.ts and the servers reducer skeleton

Implements C12's `hosts.ts` and the skeleton of `servers.ts` of
docs/arch/002-remote-workspace.md (*Frontend contracts*); decision D2.

Create `desktop/frontend/src/hosts.ts` with `parseRoot`, `qualify`,
`hostOf`, `hostLabel` ("This Mac" for local, the server's display name
otherwise) and `modelUri(root, path)` (`file://` for local exactly as
`FileEditor.tsx:103` builds it today; `orch-remote://<sid>/<path>` for a
remote root). Create `desktop/frontend/src/servers.ts` with `ConnState`,
`ServersState`, `serversReducer` (applies a `server` event by id) and
`stateOf(root)`; `canAct` is F5.8.T2's.

Rules: pure modules with sibling tests; types from the regenerated bindings.

Done when: these tests pass — in `desktop/frontend/src/hosts.test.ts`:
`remote://ab12cd34/srv/app` parses to host `ab12cd34` and `/srv/app` and
`qualify` gives it back; a local path is host `local`; `hostLabel` reads
"This Mac" and a server's name; `modelUri` keeps today's `file://` form for
local and differs for the same path on two servers; in
`desktop/frontend/src/servers.test.ts`: a `server` event adds or updates
one entry; `stateOf` a remote root returns its server's state, a local root
none.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Small pure modules; standard tier.
- **Dependencies**: F5.1.T7
- **Files**:
  - `desktop/frontend/src/hosts.ts`
  - `desktop/frontend/src/hosts.test.ts`
  - `desktop/frontend/src/servers.ts`
  - `desktop/frontend/src/servers.test.ts`

### F5.1.T11 — Bare Servers section and a home terminal tab

Implements the skeleton of C12's shell of docs/arch/002-remote-workspace.md:
a *Servers* section that adds a server, connects and opens a home terminal.
F5.8 completes it.

Create `desktop/frontend/src/shell/Servers.tsx` (listed in
`shell/Sidebar.tsx`): the saved servers with their state, an *Add* field
(target and optional name, calling `Servers.Add`), *Connect* /
*Disconnect*, and *Open terminal* once connected, which opens a terminal tab
through `Terminals.OpenHome` and `Terminals.Attach`. `src/App.tsx`
subscribes to `server` events through `serversReducer`.
`shell/Terminal.tsx` accepts a remote terminal id and calls `Attach` on
mount and `Detach` on unmount (not `Close`). Coded errors through
`src/coded.ts`; copy from `parts/remote.ts` (add a label there only if a
key is missing — F5.8.T1 owns the UI copy).

Rules: thin components over `servers.ts`/`hosts.ts`; jsdom per file; no
setTimeout waits (`findBy*`).

Done when: these tests pass in `desktop/frontend/src/shell/Servers.test.tsx`
(`// @vitest-environment jsdom`, bound calls mocked) — adding `devbox` lists
it; a `connected` event shows *Open terminal*; a refused add shows the coded
`remote.bad_target` text; `pnpm typecheck` passes.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Thin React wiring over fixed contracts; standard tier.
- **Dependencies**: F5.1.T8, F5.1.T9, F5.1.T10
- **Files**:
  - `desktop/frontend/src/shell/Servers.tsx`
  - `desktop/frontend/src/shell/Servers.test.tsx`
  - `desktop/frontend/src/shell/Sidebar.tsx`
  - `desktop/frontend/src/shell/Terminal.tsx`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/i18n/parts/remote.ts`

## F5.2 — Package: wire flow control

### F5.2.T1 — Fragments, reassembly, deflate and message caps

Implements *Calls* of C3 of docs/arch/002-remote-workspace.md: RPC messages
split into frames of at most 16 KiB (flag `MORE` on all but the last,
reassembled by message number), messages of 8 KiB or more deflated with
`compress/flate` (flag `Z`), a reassembled message capped at 32 MiB, at most
64 calls in flight per connection (the 65th answers `remote.busy` without
being sent). NFR-7, NFR-10.

Rules: caps are named constants of the arch's *Named caps*; a message over
the cap is refused with `remote.protocol` and its fragments discarded, never
buffered past the cap; tests drive everything over `net.Pipe`, no sleeps.

Done when: these tests pass in `internal/workspace/wire/fragment_test.go` —
a 20 MiB result arrives intact through fragments; a 9 KiB message travels
deflated and a 2 KiB one does not; a 33 MiB message is refused with
`remote.protocol`; the 65th concurrent call gets `remote.busy` while 64 are
blocked in a handler; fragments of two messages interleaved reassemble both.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: Framing correctness under interleaving; premium tier.
- **Dependencies**: F5.1.T8
- **Files**:
  - `internal/workspace/wire/fragment.go`
  - `internal/workspace/wire/fragment_test.go`
  - `internal/workspace/wire/conn.go`

### F5.2.T2 — Three priority queues with round-robin channels

Implements *Fairness* of C3 of docs/arch/002-remote-workspace.md: the
writer has a control queue (`PING`, `PONG`, `CREDIT`, `GOAWAY`, `$/cancel`),
an interactive queue (terminal `DATA`, RPC messages under 4 KiB) and a bulk
queue (fragments of larger messages, agent and run `DATA`, search batches);
it always serves the highest non-empty queue and round-robins channels
inside one. Replaces F5.1.T2's FIFO writer. NFR-7, NFR-10.

Rules: assert scheduling by order, never by time; no goroutine per frame.

Done when: these tests pass in `internal/workspace/wire/writer_test.go` —
with a 16 MiB message queued as bulk, an interactive frame enqueued after
it is written after at most one bulk frame; a control frame overtakes queued
interactive frames; two terminal channels with data alternate frame by
frame; an empty writer blocks without spinning (a counted wake-up test).

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Scheduler concurrency; premium tier.
- **Dependencies**: F5.2.T1
- **Files**:
  - `internal/workspace/wire/writer.go`
  - `internal/workspace/wire/writer_test.go`
  - `internal/workspace/wire/conn.go`

### F5.2.T3 — Per-channel credit windows

Implements *Streams* of C3 of docs/arch/002-remote-workspace.md: each stream
channel has a 256 KiB window; the sender stops at zero credit; the receiver
grants `CREDIT` after the consumer has handed the bytes on (an explicit
`Consumed(n)` the sink calls). NFR-10; decision D14 (the producer side of a
terminal never blocks: that is the ring's job, F5.4).

Rules: a lost credit must not stall other channels; caps named; tests by
channels and order.

Done when: these tests pass in `internal/workspace/wire/credit_test.go` —
a sender stops after 256 KiB unconsumed and resumes after `Consumed`; a
zero-credit channel beside a live one never delays the live one (deadlock
test); credit beyond the window is refused with `remote.protocol`; closing a
channel releases its waiters.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Flow control and deadlock freedom; premium tier.
- **Dependencies**: F5.2.T2
- **Files**:
  - `internal/workspace/wire/credit.go`
  - `internal/workspace/wire/credit_test.go`
  - `internal/workspace/wire/conn.go`

### F5.2.T4 — Liveness, cancellation and GOAWAY

Implements *Liveness* and the `$/cancel` and `GOAWAY` parts of C3 of
docs/arch/002-remote-workspace.md: the client pings every 5 s; no frame for
15 s marks the link dead (`remote.timeout`, every pending call failed); a
cancelled call context sends `$/cancel {id}` and cancels the handler's
context on the far side; `GOAWAY` with a reason closes the connection
cleanly. NFR-8.

Rules: the clock is injected (`Options.Clock` / a ticker interface): tests
advance it, never sleep or assert elapsed time.

Done when: these tests pass in `internal/workspace/wire/liveness_test.go` —
with the fake clock advanced 15 s and no frame, the conn reports dead and a
pending call fails with `remote.timeout`; a `PONG` resets the deadline; a
cancelled caller's handler sees `ctx.Done()`; `GOAWAY` fails pending calls
with the coded reason and closes both ends.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Timers and cancellation across a connection; premium tier.
- **Dependencies**: F5.2.T3
- **Files**:
  - `internal/workspace/wire/liveness.go`
  - `internal/workspace/wire/liveness_test.go`
  - `internal/workspace/wire/conn.go`

### F5.2.T5 — Property and fuzz tests of the wire

Implements the *Risks / Framing bugs* mitigation of
docs/arch/002-remote-workspace.md: property tests over random interleavings
and fragment sizes, a fuzz target for the frame reader, and fixes for what
they find in the wire package.

Rules: seeds fixed and logged so a failure replays; no sleeps; the fuzz
corpus under `testdata/fuzz/`.

Done when: these tests pass — in `internal/workspace/wire/property_test.go`:
1,000 seeded runs of random calls, streams and fragment sizes deliver every
message and stream byte exactly once and in order; in
`internal/workspace/wire/fuzz_test.go`: `FuzzReadFrame` never panics and
never allocates past the 16 KiB payload cap on its seed corpus (run as a
normal test in CI).

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Finding and fixing protocol bugs; premium tier.
- **Dependencies**: F5.2.T4
- **Files**:
  - `internal/workspace/wire/property_test.go`
  - `internal/workspace/wire/fuzz_test.go`
  - `internal/workspace/wire/testdata/fuzz/`
  - `internal/workspace/wire/frame.go`
  - `internal/workspace/wire/fragment.go`
  - `internal/workspace/wire/writer.go`
  - `internal/workspace/wire/credit.go`
  - `internal/workspace/wire/conn.go`

## F5.3 — Package: daemon lifecycle

### F5.3.T1 — Lock, socket directory, path fallback and peer uid

Implements C4's `orch workspace serve` rules of
docs/arch/002-remote-workspace.md: an exclusive `flock` on
`~/.orch/run/ws.lock` (a second daemon exits 0); `~/.orch/run/` 0700; the
socket 0600; when the socket path exceeds 100 bytes, `/tmp/orch-<uid>/ws.sock`
with the directory created 0700 and checked with `Lstat` to be a real
directory owned by the uid; every accepted connection checked by peer uid
(`SO_PEERCRED` on Linux, `LOCAL_PEERCRED` on macOS, via
`golang.org/x/sys/unix`, now a direct dependency) and closed when it is
another uid. FR-3, NFR-2, NFR-12.

Rules: no TCP listener; the peer-uid lookup is a seam (`peerUID func(net.Conn)
(int, error)`) so a test can present a foreign uid without root; never
follow a symlink at the fallback directory.

Done when: these tests pass — in `internal/workspace/daemon/lock_test.go`:
a second `Serve` on the same `HOME` returns nil without listening; in
`internal/workspace/daemon/socket_test.go`: a `HOME` path long enough to
exceed 100 bytes uses the `/tmp/orch-<uid>/` fallback; a planted symlink or
a directory with mode 0755 there is refused; a connection whose (faked)
peer uid differs is closed before any `HELLO`; the socket is 0600.

Later addition (C4 *Clients*): besides the peer uid, every socket
connection presents the daemon's token (`~/.orch/run/ws.token`, 0600,
fresh per daemon start) in an `AUTH` exchange before the `HELLO`; attach
reads and presents it. Tests in `internal/workspace/daemon/auth_test.go`: a
client without the token gets no `HELLO` and no method; the sandbox policy
never covers the token.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: The daemon's lock and local access control; premium tier.
- **Dependencies**: F5.1.T8
- **Files**:
  - `go.mod`
  - `go.sum`
  - `internal/workspace/daemon/lock.go`
  - `internal/workspace/daemon/lock_test.go`
  - `internal/workspace/daemon/socket.go`
  - `internal/workspace/daemon/socket_test.go`
  - `internal/workspace/daemon/peercred_linux.go`
  - `internal/workspace/daemon/peercred_darwin.go`
  - `internal/workspace/daemon/serve.go`
  - `internal/cli/workspace.go`

### F5.3.T2 — attach starts the daemon detached, with a rotated log

Implements C4's `orch workspace attach --stdio` of
docs/arch/002-remote-workspace.md: with no socket it starts `serve`
detached — `SysProcAttr{Setsid: true}`, stdin `/dev/null`, stdout and stderr
to `~/.orch/log/workspace.log` (rotated at 1 MiB, two kept) — and retries
connecting for up to 5 s; then copies bytes both ways and exits when either
side closes, holding no state. FR-3, FR-16 (the daemon outlives ssh).

Rules: the 5 s wait is a context deadline the test controls, the retry
driven by an injected clock; the started process is the running binary
(`os.Executable`) with fixed args, never a shell.

Done when: these tests pass — in `internal/workspace/daemon/attach_test.go`:
attach with no daemon starts one (the test binary re-exec pattern) and
bridges a `HELLO`; killing the attach leaves the daemon serving; a daemon
that never comes up fails at the injected deadline with `remote.timeout`;
in `internal/workspace/daemon/logfile_test.go`: writing past 1 MiB rotates
and keeps two files; in `internal/cli/testdata/script/workspace.txtar`:
`orch workspace attach --stdio` with `HOME=$WORK` and stdin closed starts
the daemon and `$WORK/.orch/log/workspace.log` exists.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Detached process start and its races; premium tier.
- **Dependencies**: F5.3.T1
- **Files**:
  - `internal/workspace/daemon/attach.go`
  - `internal/workspace/daemon/attach_test.go`
  - `internal/workspace/daemon/start.go`
  - `internal/workspace/daemon/logfile.go`
  - `internal/workspace/daemon/logfile_test.go`
  - `internal/cli/workspace.go`
  - `internal/cli/testdata/script/workspace.txtar`

### F5.3.T3 — Session registry, sessions.list and sessions.end, idle exit

Implements C4's *Sessions* and *Lifetime* of docs/arch/002-remote-workspace.md:
the registry (id, kind, title, directory, start time, its end function),
`sessions.list` (frozen v1: its result shape never changes) and
`sessions.end {id}`; the daemon exits after 15 min with no attached client
and no live session (runs do not count), running no ticker but that timer
when idle. FR-18, NFR-12 (idle CPU).

Rules: the idle timer takes an injected clock; ids are 12 random hex, never
reused; tests never sleep.

Done when: these tests pass — in `internal/workspace/daemon/sessions_test.go`:
an open terminal is listed with kind `terminal` and its title; `sessions.end`
ends its shell (the process is gone) and unlists it; ids of two daemons
started in a row never collide in 1,000 draws (a seeded check); in
`internal/workspace/daemon/idle_test.go`: with no client and no session the
fake clock advanced 15 min stops the daemon; a live session or an attached
client keeps it running.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Session lifetime and the daemon's exit; premium tier.
- **Dependencies**: F5.3.T2
- **Files**:
  - `internal/workspace/daemon/sessions.go`
  - `internal/workspace/daemon/sessions_test.go`
  - `internal/workspace/daemon/idle.go`
  - `internal/workspace/daemon/idle_test.go`
  - `internal/workspace/daemon/handlers.go`
  - `internal/workspace/daemon/serve.go`

### F5.3.T4 — Boot id, daemon.shutdown and the version-mismatch mode

Implements C4's *Lifetime* boot id, *Crash*, *Upgrade* and C3's frozen
control set of docs/arch/002-remote-workspace.md: the daemon reads the boot
id (`/proc/sys/kernel/random/boot_id` on Linux, `sysctl kern.boottime` on
macOS) into its `HELLO`; `daemon.shutdown {endSessions: true}` hangs up
every PTY, closes every session, releases the lock and exits; when a
client's `HELLO` carries another `build`, the connection accepts only
`sessions.list` and `daemon.shutdown` and refuses the rest with
`remote.version_mismatch {from, to, sessions}`. FR-14 (server side), FR-20.

Rules: the boot-id read is a seam with captured outputs; detached runs are
never touched by shutdown (D9, D15); no sleeps.

Done when: these tests pass — in `internal/workspace/daemon/bootid_test.go`:
the Linux file and a captured `sysctl` output parse to stable ids; in
`internal/workspace/daemon/control_test.go`: a mismatched client gets
`sessions.list` and is refused `term.open` with `remote.version_mismatch`;
`daemon.shutdown` ends two open terminals, frees the lock (a new `Serve`
can take it) and exits; a process started with `Setsid` outside the
registry survives the shutdown.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Upgrade safety and the frozen protocol; premium tier.
- **Dependencies**: F5.3.T3
- **Files**:
  - `internal/workspace/daemon/bootid.go`
  - `internal/workspace/daemon/bootid_test.go`
  - `internal/workspace/daemon/control.go`
  - `internal/workspace/daemon/control_test.go`
  - `internal/workspace/daemon/handlers.go`
  - `internal/workspace/daemon/serve.go`

### F5.3.T5 — Version GC of ~/.orch/bin

Implements C4's *Version GC* of docs/arch/002-remote-workspace.md and
decisions D9 and D11: at start, after the `HELLO` of a matching client, keep
the daemon's own version and the previous one, and delete any other
`~/.orch/bin/<key>/` that no process of this uid runs from (`/proc/<pid>/exe`
on Linux, `ps -axo pid=,comm=` on macOS), plus stray `.install.*`
directories. FR-13, NFR-12 (two versions plus any in use).

Rules: the process lookup is a seam tested on fixtures; never delete
`current`'s target or anything outside `~/.orch/bin`; never follow a
symlink while deleting.

Done when: these tests pass in `internal/workspace/daemon/gc_test.go` —
with keys A, B, C, D (D current, C previous) and no process, A and B go; with
a (faked) process running from A, A is kept; `.install.x1` is removed; a
symlink named like a key pointing outside `~/.orch/bin` is removed as a link
without touching its target; a mismatched client triggers no GC.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Deleting installed binaries safely; premium tier.
- **Dependencies**: F5.3.T4
- **Files**:
  - `internal/workspace/daemon/gc.go`
  - `internal/workspace/daemon/gc_test.go`
  - `internal/workspace/daemon/procexe_linux.go`
  - `internal/workspace/daemon/procexe_darwin.go`
  - `internal/workspace/daemon/serve.go`

### F5.3.T6 — logind lingering check reported in host.info

Implements the *Risks / logind* mitigation of
docs/arch/002-remote-workspace.md: on Linux the daemon checks `loginctl
show-user $USER -p Linger` and `KillUserProcesses` in `logind.conf`; when
lingering is off and processes are killed at logout, `host.info` carries the
notice `remote.linger_needed {user}` in `HostInfo.Notices`. FR-3, FR-16.

Rules: the command runner and file reader are seams tested on captured
outputs under `testdata/loginctl/`; the daemon never changes the server's
configuration; a missing `loginctl` (macOS, Alpine) means no notice.

Done when: these tests pass in `internal/workspace/daemon/linger_test.go` —
`Linger=no` with `KillUserProcesses=yes` gives the notice with the user;
`Linger=yes` gives none; `KillUserProcesses=no` gives none; no `loginctl`
gives none; `host.info` includes the notice.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Output parsing behind a seam; standard tier.
- **Dependencies**: F5.3.T4
- **Files**:
  - `internal/workspace/daemon/linger.go`
  - `internal/workspace/daemon/linger_test.go`
  - `internal/workspace/daemon/testdata/loginctl/`
  - `internal/workspace/daemon/handlers.go`

## F5.4 — Package: terminals on the server

### F5.4.T1 — stream.Ring and stream.Batcher

Implements `Ring` and `Batcher` of C5 of docs/arch/002-remote-workspace.md
and decision D14: a byte ring with absolute offsets whose `Write` never
blocks (oldest bytes overwritten) and whose `ReadFrom(off)` returns
`(start, gap, bytes)`; a batcher that coalesces writes for at most 16 ms or
32 KiB (terminals) / 50 ms or 64 KiB (agents) with an injectable clock.
NFR-10.

Rules: caps named; the clock injected — tests advance it, never sleep; no
goroutine leaks (a test checks the batcher stops on close).

Done when: these tests pass — in `internal/workspace/stream/ring_test.go`:
writing 3 MiB into a 1 MiB ring and reading from 0 gives `gap = 2 MiB` and
the last 1 MiB; reading from the current end gives nothing; offsets stay
absolute across wraps; in `internal/workspace/stream/batcher_test.go`: 100
small writes inside 16 ms flush once; 40 KiB flushes at 32 KiB without
waiting; a lone write flushes when the fake clock passes 16 ms.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Lock-free-ish bounded buffers that sessions depend on; premium tier.
- **Dependencies**: F5.1.T8
- **Files**:
  - `internal/workspace/stream/ring.go`
  - `internal/workspace/stream/ring_test.go`
  - `internal/workspace/stream/batcher.go`
  - `internal/workspace/stream/batcher_test.go`

### F5.4.T2 — Terminals drain into the ring; attach from an offset; exit reasons

Implements C2's terminal streams and C5's use of the ring of
docs/arch/002-remote-workspace.md: every PTY is always drained into a 1 MiB
ring, attached or not; `Terminals.Attach(id, from)` replays from `from` (a
first chunk with `Gap` when it fell out) then goes live; `term.attach` maps
it to `DATA` with offsets through the batcher; the last chunk carries
`TermExit{Code, Reason}` (`exited`, `signal`, `closed`); `remote/term.go`
keeps the last offset it delivered. FR-16, FR-17, FR-19, FR-20, NFR-10.

Rules: a program never stalls because nobody reads (D14); session
persistence — a detach never ends a terminal; real PTYs with `/bin/sh -c`;
no sleeps (wait on the sink and on `term.exit`).

Done when: these tests pass in `internal/workspace/daemon/term_test.go`
(loopback daemon) — a loop printing 1..60 with the client detached midway
and reattached from its last offset shows each number once in order;
`seq 1 5000000` run detached ends, on attach from 0, with a gap chunk and
`5000000` as the last line; `exit 3` gives `Code 3, Reason "exited"`;
`term.close` gives `Reason "closed"` and the shell is gone; in
`internal/workspace/local/terminals_test.go`: attach from an offset inside
the ring has no gap.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: Session persistence and resumable streams; premium tier.
- **Dependencies**: F5.4.T1
- **Files**:
  - `internal/workspace/local/terminals.go`
  - `internal/workspace/local/terminals_test.go`
  - `internal/workspace/daemon/handlers_term.go`
  - `internal/workspace/daemon/term_test.go`
  - `internal/workspace/remote/term.go`

### F5.4.T3 — Login environment on the server, with current first on PATH

Implements decision D22 and FR-43 of docs/arch/002-remote-workspace.md:
move the login-shell probe of `desktop/watch.go:141-191` into
`internal/workspace/local/envprobe.go` (the desktop keeps calling it at
boot); the daemon probes `$SHELL -l -c` once at start, prepends
`~/.orch/bin/current` to `PATH`, adds `ORCH_BIN` (the *Risks* mitigation),
and passes the result as `Options.Env` from `daemon/hostopts.go`;
terminals get `TERM=xterm-256color` and `COLORTERM=truecolor` and start the
user's login shell. FR-15, FR-43.

Rules: no write to any shell startup file (NFR-12); the probe has a timeout
and falls back to the inherited environment; the shell is run with argv,
never a string with user data.

Done when: these tests pass — in `internal/workspace/local/envprobe_test.go`:
a fake login shell that sets `PATH=/x:/y` yields `PATH` starting with
`<home>/.orch/bin/current` then `/x:/y`; a probe that hangs past the
injected deadline falls back; in `internal/workspace/daemon/term_test.go`
(added case): `echo $PATH` in a server terminal starts with
`~/.orch/bin/current`; the desktop's existing watch tests pass unchanged.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A move plus environment assembly; standard tier.
- **Dependencies**: F5.4.T2
- **Files**:
  - `internal/workspace/local/envprobe.go`
  - `internal/workspace/local/envprobe_test.go`
  - `internal/workspace/local/terminals.go`
  - `internal/workspace/daemon/hostopts.go`
  - `internal/workspace/daemon/term_test.go`
  - `desktop/watch.go`

### F5.4.T4 — Terminal events batched in the desktop

Implements the desktop half of C5's `Batcher` of
docs/arch/002-remote-workspace.md: `desktop/terminal.go` emits `terminal`
events through a `stream.Batcher` (16 ms / 32 KiB) for local and remote
terminals, instead of one event per 32 KiB read
(`desktop/terminal.go:123-133`), and acknowledges remote bytes (wire
`Consumed`) after the event is emitted. NFR-10.

Rules: local behaviour otherwise unchanged (NFR-15); the clock injected in
tests; no sleeps.

Done when: these tests pass in `desktop/terminal_test.go` — 100 small PTY
writes produce far fewer events with the same bytes in order (fake clock);
an exit still arrives after the last data; the existing terminal tests pass.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Applying an existing batcher; standard tier.
- **Dependencies**: F5.4.T1
- **Files**:
  - `desktop/terminal.go`
  - `desktop/terminal_test.go`

## F5.5 — Package: ssh transport

### F5.5.T1 — ssh argv and destination validation

Implements C7's *Argv* of docs/arch/002-remote-workspace.md and decisions
D7 and D12: the fixed option list (`-T -x -a`, `StrictHostKeyChecking=yes`,
`UpdateHostKeys=no`, `ForwardAgent=no`, `ClearAllForwardings=yes`,
`PermitLocalCommand=no`, `ServerAliveInterval=5`, `ServerAliveCountMax=3`,
`ConnectTimeout=10`, `ControlMaster=auto`, `ControlPersist=60`,
`ControlPath=<user cache>/orch/ssh/%C` with the `/tmp/orch-<uid>/` fallback
past 100 bytes, `LogLevel=ERROR`), `user@host:port` split into `user@host`
and `-p port`, the destination after `--`, and a remote command built only
from fixed text and the install key (`[A-Za-z0-9._+-]{1,80}`). FR-7, FR-9,
NFR-1, NFR-3, NFR-4.

Rules: argv only, never a shell string with user data; never a path under
`~/.ssh`; a refused target is `remote.bad_target {target}`.

Done when: these tests pass in `internal/workspace/sshx/argv_test.go` —
argv goldens under `testdata/argv/` for `devbox`, `me@100.64.0.7:2222` and a
long cache dir; the injection table refuses `-oProxyCommand=x`, `a b`,
`a;b`, `a$(id)`, a backtick substitution, `a'b`, a newline and a NUL; an install key with
`/` or longer than 80 is refused; no argument contains `.ssh`.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Security-sensitive ssh invocation; premium tier.
- **Dependencies**: F5.1.T8
- **Files**:
  - `internal/workspace/sshx/argv.go`
  - `internal/workspace/sshx/argv_test.go`
  - `internal/workspace/sshx/testdata/argv/`

### F5.5.T2 — Classifying ssh failures from real stderr

Implements C7's *Classifier* of docs/arch/002-remote-workspace.md: exit
status 255 plus stderr (run with `LC_ALL=C`) map to `ssh.auth_refused`,
`ssh.host_key_unknown`, `ssh.host_key_changed`, `ssh.dns`,
`ssh.unreachable`, `ssh.timeout`, else `ssh.failed {detail}`; a Tailscale
SSH check-mode line (`To authenticate, visit: https://…`) yields the
approval URL. FR-6, FR-8, FR-9, NFR-4.

Rules: fixtures are real OpenSSH captures under `testdata/stderr/` (the
pattern of `internal/providers/testdata`), one per message, with the OpenSSH
version in the file name; a detail never carries more than the last stderr
line, and never a prompt's answer.

Done when: these tests pass in `internal/workspace/sshx/classify_test.go` —
each fixture maps to its own code and no other; an unknown stderr gives
`ssh.failed` with its last line; the Tailscale fixture yields its URL and no
error; an exit status other than 255 is not an ssh failure.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Host-key and auth failure handling; premium tier.
- **Dependencies**: F5.1.T8
- **Files**:
  - `internal/workspace/sshx/classify.go`
  - `internal/workspace/sshx/classify_test.go`
  - `internal/workspace/sshx/testdata/stderr/`

### F5.5.T3 — Askpass environment and the app's askpass mode

Implements C7's *Prompts* of docs/arch/002-remote-workspace.md and decision
D8: `sshx.AskpassEnv(exe)` gives `SSH_ASKPASS=<the app's executable>`,
`SSH_ASKPASS_REQUIRE=force`, `ORCH_ASKPASS=1`; the desktop's askpass mode
(`desktop/askpass.go`, already called first in `main` by F5.1.T7) runs
`osascript` with the prompt passed as an argument (`on run argv … display
dialog (item 1 of argv) default answer "" with hidden answer`), prints the
answer to stdout and exits 0, or exits 1 on cancel. FR-8, NFR-3.

Rules: the answer never enters a log, a file, the page or the app process
beyond the askpass child's stdout; `osascript` gets argv, never a script
string with the prompt inside; the `osascript` runner is a seam for tests.

Done when: these tests pass — in `internal/workspace/sshx/askpass_test.go`:
the environment has exactly those three variables set; in
`desktop/askpass_test.go`: with a fake `osascript` the prompt
`Enter passphrase for key '/x'` arrives as an argument and not inside the
script text; the answer is printed once to stdout and nothing is written
elsewhere (the temp `HOME` is unchanged); a cancel exits 1; without
`ORCH_ASKPASS` the hook returns and the app starts.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Secret handling at the login prompt; premium tier.
- **Dependencies**: F5.1.T8
- **Files**:
  - `internal/workspace/sshx/askpass.go`
  - `internal/workspace/sshx/askpass_test.go`
  - `desktop/askpass.go`
  - `desktop/askpass_test.go`

### F5.5.T4 — The ssh and exec dialers

Implements the `ssh` and `exec` dialers of C7 and the arch's *Testing
strategy* (docs/arch/002-remote-workspace.md): `SSHDialer` runs the
F5.5.T1 argv with `LC_ALL=C` and the askpass environment, connects its
stdin/stdout as the stream, captures stderr (capped), and on exit classifies
it with F5.5.T2, surfacing an approval URL as a step; `ExecDialer` runs
`orch workspace attach --stdio` as a local process (for testscript and the
desktop's integration tests). FR-6, FR-7, FR-8, NFR-1.

Rules: argv only; `/usr/bin/ssh` unless `PATH` puts another first (D7); the
process is killed when the context ends; stderr capped at 64 KiB.

Done when: these tests pass — in `internal/workspace/sshx/ssh_test.go`: with
a fake `ssh` first on `PATH` that records its argv and environment, the dial
passes the golden argv and `LC_ALL=C`; a fake that prints the host-key
fixture and exits 255 gives `ssh.host_key_unknown`; a cancelled context
kills the fake; in `internal/workspace/sshx/exec_test.go`: the exec dialer
reaches a daemon on a temp `HOME` and exchanges `HELLO`.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Process-level transport; premium tier.
- **Dependencies**: F5.5.T1, F5.5.T2, F5.5.T3
- **Files**:
  - `internal/workspace/sshx/ssh.go`
  - `internal/workspace/sshx/ssh_test.go`
  - `internal/workspace/sshx/exec.go`
  - `internal/workspace/sshx/exec_test.go`
  - `internal/workspace/sshx/dial.go`

## F5.6 — Package: bootstrap and server binaries

### F5.6.T1 — Probe-and-attach command and the platform check

Implements C7's *Probe + attach* of docs/arch/002-remote-workspace.md: the
remote command, a constant, `exec`s `~/.orch/bin/<key>/orch workspace attach
--stdio` when present, else prints `ORCH-PROBE <uname -s> <uname -m> <gz?>
<sha tool>` and exits 3; the desktop side parses the probe and refuses
anything outside `Linux|Darwin` × `x86_64|amd64|aarch64|arm64` with
`remote.unsupported_platform {os, arch}` before writing anything. FR-11,
FR-12.

Rules: the command contains no user data but the validated key; run it in
tests with the local `sh` against a temp `HOME`, with a fake `uname` first
on `PATH` for other platforms.

Done when: these tests pass in `internal/workspace/sshx/bootstrap_test.go` —
with a key installed (a stub script) the command execs it; without one it
prints the probe line and exits 3; `Linux x86_64` and `Darwin arm64` are
accepted; `FreeBSD amd64` and `Linux armv7l` are refused with
`remote.unsupported_platform` and the temp `HOME` is unchanged; a missing
`gunzip` probes without `gz`.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Shell executed on someone's server; premium tier.
- **Dependencies**: F5.1.T8
- **Files**:
  - `internal/workspace/sshx/bootstrap.go`
  - `internal/workspace/sshx/bootstrap_test.go`
  - `internal/workspace/sshx/testdata/fakebin/`

### F5.6.T2 — Install script: temp dir, checksum, version check, atomic flip

Implements C7's *Install* of docs/arch/002-remote-workspace.md and decision
D11: a fixed command reads the binary from stdin until EOF into `$(mktemp -d
~/.orch/bin/.install.XXXXXX)` (`umask 077`), gunzips when probed, checks
sha256 with `sha256sum` or `shasum -a 256` when present, `chmod 0755`, runs
`orch --version` and compares it with the expected version, `mv`s the
temporary directory to `~/.orch/bin/<key>` (one rename; an existing key is
kept), flips `~/.orch/bin/current` by renaming a temp symlink over it; a
trap removes the temp dir on failure; stderr maps to `remote.no_space`,
`remote.home_not_writable`, `remote.noexec`, `remote.checksum`, else
`remote.install_failed {detail}`. Progress counts bytes written to ssh's
stdin every 500 ms (injected clock). FR-10, FR-13, NFR-9, NFR-12.

Rules: never a half-written binary under a key; nothing outside `~/.orch`;
no user data in the script.

Done when: these tests pass in `internal/workspace/sshx/install_test.go`
(local `sh`, temp `HOME`) — a good upload installs the key and points
`current` at it; stdin cut at half leaves no key directory and `current`
unchanged; a read-only `~/.orch/bin` gives `remote.home_not_writable`; a
non-executable temp dir (noexec simulated) gives `remote.noexec`; a wrong
checksum gives `remote.checksum`; a `No space left on device` fixture gives
`remote.no_space`; progress reports the byte count at each fake-clock tick.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: Atomic install on remote hosts; premium tier.
- **Dependencies**: F5.6.T1
- **Files**:
  - `internal/workspace/sshx/install.go`
  - `internal/workspace/sshx/install_test.go`
  - `internal/workspace/sshx/testdata/install/`

### F5.6.T3 — Server binaries in the app and the install key

Implements C8's `serverbin.go` and install key of
docs/arch/002-remote-workspace.md (decision D10): `desktop/serverbin.go`
finds `orch_<os>_<arch>.gz` and `SHA256SUMS` in
`orch.app/Contents/Resources/server/` next to the executable, or in
`desktop/bin/server/` under `wails3 dev`, else `remote.no_server_binary`;
the install key is `<version>-<first 12 hex of the uncompressed binary's
sha256>`. NFR-13.

Rules: the key matches F5.5.T1's pattern; the checksum comes from
`SHA256SUMS`, not recomputed per connect; coded refusals.

Done when: these tests pass in `desktop/serverbin_test.go` — a temp bundle
with the four files gives each platform's reader and key; a missing file
gives `remote.no_server_binary`; a `SHA256SUMS` line that does not match the
name list is refused; a version `dev` still yields a distinct key per
binary.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: File lookup and a key format; standard tier.
- **Dependencies**: F5.1.T8
- **Files**:
  - `desktop/serverbin.go`
  - `desktop/serverbin_test.go`

### F5.6.T4 — Build: stamp the version and build four gzipped server binaries

Implements C8's build of docs/arch/002-remote-workspace.md: the desktop
Taskfiles stamp one version from `git describe --tags` into the app (`-X
main.version`) and into four `orch` builds (`CGO_ENABLED=0`, `linux|darwin`
× `amd64|arm64`, the `.goreleaser.yaml` flags), gzipped into
`Contents/Resources/server/orch_<os>_<arch>.gz` with a `SHA256SUMS` of the
uncompressed binaries; a dev task builds them into `desktop/bin/server/`.
NFR-13, *PRD tension* 5.

Rules: static builds only (no cgo); the notarization check of the darwin
binaries is manual on the first signed build (arch *Risks*); this task does
not touch `desktop/scripts/sign-macos.sh` or CI (F5.6.T5).

Done when: nothing to unit-test; `task -d desktop build:server` (or the
name chosen) produces the four `.gz` files and `SHA256SUMS`, and
`desktop/serverbin_test.go` still passes. Say in the PR how it was checked.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Build configuration; standard tier.
- **Dependencies**: F5.6.T3
- **Files**:
  - `desktop/Taskfile.yml`
  - `desktop/build/darwin/Taskfile.yml`

### F5.6.T5 — CI: server binaries and the workspace tests on macOS

Implements the CI half of F5.6 of docs/arch/002-remote-workspace.md: the
desktop workflow builds the server binaries before packaging, runs `go test
./internal/workspace/...` on the macOS runner (the darwin server side) and
`CGO_ENABLED=0 GOOS=linux go vet -tags purego ./...` for the desktop.
NFR-13.

`.github/workflows/desktop.yml` is in `guard.protected_paths`: the guard
blocks this task's push on purpose. The operator reviews the committed
change on `orch/F5.6.T5` and pushes it by hand. Keep the change to this one
file.

Done when: nothing to unit-test; the workflow parses (`actionlint` if
installed) and its new steps call only commands that exist after F5.6.T4.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: A workflow edit; standard tier.
- **Dependencies**: F5.6.T4
- **Files**:
  - `.github/workflows/desktop.yml`

### F5.6.T6 — orch upgrade refuses an IDE-installed binary

Implements the last sentence of decision D9 of
docs/arch/002-remote-workspace.md: `orch upgrade` refuses to replace a
binary under `~/.orch/bin/` (it would break the install key), as it refuses
Homebrew's (`internal/update/install.go:152`), with a message saying the
desktop app installs and upgrades that copy. FR-14, NFR-13.

Rules: the check resolves symlinks (`current`) before deciding; the
refusal message is English CLI text (the CLI is not localised); docs follow
commands (no new flag, so `docs/CLI.md` is unchanged).

Done when: these tests pass — in `internal/update/install_test.go`: a binary
path under `<home>/.orch/bin/<key>/orch`, and one reached through
`<home>/.orch/bin/current`, are refused; `~/.local/bin/orch` is not; in
`internal/cli/upgrade_test.go`: `orch upgrade` from such a path exits
non-zero naming the desktop app.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: A guard beside an existing one; standard tier.
- **Dependencies**: F5.1.T8
- **Files**:
  - `internal/update/install.go`
  - `internal/update/install_test.go`
  - `internal/cli/upgrade.go`
  - `internal/cli/upgrade_test.go`

## F5.7 — Package: connection lifecycle

### F5.7.T1 — Connect sequence and its states

Implements C6's *States* of docs/arch/002-remote-workspace.md and the
connect path of C7: `connecting{dialing | authenticating | approving |
probing | installing{done,total} | starting | attaching}` → `connected`;
one probe+attach session when installed (FR-12), else probe → install →
probe+attach with `ControlMaster` sharing one authentication (D12); the
30 s connect deadline (prompts excepted); every state carries the last
contact time and is published to a subscriber. FR-4, FR-6, FR-10..FR-12,
NFR-8, NFR-9.

Rules: the dialer and the binary source are injected; the clock is
injected; coded failures from the classifier and the installer pass through
unchanged; no sleeps.

Done when: these tests pass in `internal/workspace/remote/connect_test.go`
(pipe/exec dialers with a fake probe) — an installed server goes dialing →
probing → attaching → connected with no upload; a fresh one goes through
installing with increasing progress, then connected; an unsupported
platform ends offline with `remote.unsupported_platform` and nothing
uploaded; a dial that never answers ends at the injected 30 s deadline with
`remote.timeout`; an approval URL surfaces as the `approving` step; in
`internal/workspace/remote/state_test.go`: the state type serialises the
step, progress, URL and last contact.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: The connection state machine across processes; premium tier.
- **Dependencies**: F5.2.T5, F5.3.T5, F5.3.T6, F5.4.T3, F5.4.T4, F5.5.T4, F5.6.T2, F5.6.T3, F5.6.T6
- **Files**:
  - `internal/workspace/remote/state.go`
  - `internal/workspace/remote/state_test.go`
  - `internal/workspace/remote/connect.go`
  - `internal/workspace/remote/connect_test.go`

### F5.7.T2 — Reconnect with backoff, reattach, offline input dropped

Implements C6's *Reconnect* and *Offline input* of
docs/arch/002-remote-workspace.md: on a dead link, `reconnecting{attempt,
next}` with backoff 1 s × 2 up to 30 s ±20 % jitter, without limit until
*Stop*; *Retry now* dials at once; after the `HELLO` every stream it had is
re-attached from its last offset; `Terminals.Write` while not connected
returns `remote.offline` and drops the bytes. FR-3, FR-5, FR-16, FR-21,
NFR-8.

Rules: session persistence — nothing is queued while offline; the clock and
the jitter source are injected; a link the test cuts and restores drives it;
no sleeps.

Done when: these tests pass in `internal/workspace/remote/reconnect_test.go`
— a cut link goes reconnecting and, restored, connected with the terminal
reattached and a 1..60 loop shown once each in order; delays grow 1, 2, 4…
capped at 30 s within ±20 %; *Retry now* dials before the next delay;
*Stop* goes offline and makes no more attempts; a write while reconnecting
returns `remote.offline` and the shell never receives it.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: Reconnect concurrency and reattach correctness; premium tier.
- **Dependencies**: F5.7.T1
- **Files**:
  - `internal/workspace/remote/reconnect.go`
  - `internal/workspace/remote/reconnect_test.go`
  - `internal/workspace/remote/client.go`
  - `internal/workspace/remote/term.go`

### F5.7.T3 — Upgrade question and restart detection

Implements FR-14's client side and FR-20 of docs/arch/002-remote-workspace.md
(C3 frozen control set, C4 *Crash*/*Upgrade*, C6): when the daemon's `build`
differs, the client lists its sessions with `sessions.list` and stops in a
state carrying `UpgradeAsk{From, Sessions}`; answering yes sends
`daemon.shutdown{endSessions:true}`, installs and connects; no leaves the
server offline with `remote.version_mismatch`; a new daemon `pid`/`started`
after a reconnect ends each attached terminal with `Reason
"daemon_restarted"`, a new boot id with `"server_restarted"`. FR-14, FR-20.

Rules: never end a session without the person's answer; detached runs are
not sessions and are never ended (D9); no sleeps.

Done when: these tests pass in `internal/workspace/remote/upgrade_test.go`
— a mismatched daemon with two terminals yields an ask listing both;
declining leaves both running and the state offline with
`remote.version_mismatch`; accepting ends them and connects to the new
build; a restarted daemon gives `daemon_restarted` exits; a changed boot id
gives `server_restarted`.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Upgrade safety across versions; premium tier.
- **Dependencies**: F5.7.T2
- **Files**:
  - `internal/workspace/remote/upgrade.go`
  - `internal/workspace/remote/upgrade_test.go`
  - `internal/workspace/remote/client.go`

### F5.7.T4 — Servers service complete, with saved remote tabs

Implements C9's *Servers* of docs/arch/002-remote-workspace.md over the
F5.7 client, and decision D21: `Connect` with the production ssh dialer and
`serverbin`, `Disconnect`, `RetryNow`, `StopRetrying`, `AnswerUpgrade`,
`Sessions`, `EndSession`, `Rename`, `Remove` (closes its connection; calls
nothing on the server, FR-2), `ServerInfo` from the client's state with
`Notices` from `host.info`, and `remoteTabs`: the Go side records a remote
terminal when it opens or is attached and forgets it on `Close`/`EndSession`
(not on `Detach`); `Tabs()` returns them. FR-1..FR-5, FR-14, FR-18, FR-21.

Rules: no bound signature changes (they were fixed in F5.1.T7); nothing
written under `~/.ssh`; coded errors; no sleeps — wait on `server` events.

Done when: these tests pass in `desktop/servers_test.go` (pipe and exec
dialers) — connect, cut and restore emit connecting → connected →
reconnecting → connected; `StopRetrying` leaves offline; `Sessions` lists a
terminal opened before a relaunch and `EndSession` ends it; `Rename`
persists; `Remove` drops its tabs and folders and the daemon's terminal is
still running; a terminal opened then detached is in `Tabs()` after a
reload of `desktop.json`, and gone after `Close`; a `linger_needed` notice
from `host.info` appears in `ServerInfo.Notices`.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Service wiring over a tested client; standard tier.
- **Dependencies**: F5.7.T3
- **Files**:
  - `desktop/servers.go`
  - `desktop/servers_test.go`
  - `desktop/terminal.go`
  - `desktop/settings.go`

### F5.7.T5 — Optional end-to-end test over a real ssh

Implements the *Optional e2e* of the arch's *Testing strategy*
(docs/arch/002-remote-workspace.md): with `ORCH_E2E_SSH=<host>` (e.g.
`localhost` with sshd and a key in the agent) the real ssh dialer connects,
installs an `orch` the test builds (`go build ./cmd/orch` into a temp dir,
gzipped, with its key), opens a home terminal, cuts the link (kills the ssh
process) and reconnects with the output intact; skipped when unset. FR-3,
FR-10, FR-16.

Rules: argv-only ssh through `sshx`; the test writes nothing under `~/.ssh`
and removes the key directory it installed; no sleeps — wait on states.

Done when: `internal/workspace/remote/ssh_e2e_test.go` skips cleanly without
`ORCH_E2E_SSH`; with it set against a local sshd, it passes (state the run
in the PR).

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: An integration test over finished parts; standard tier.
- **Dependencies**: F5.7.T3
- **Files**:
  - `internal/workspace/remote/ssh_e2e_test.go`

## F5.8 — Package: servers in the shell

### F5.8.T1 — Copy for the servers UI

Implements the copy of C12's *Servers* section of
docs/arch/002-remote-workspace.md (NFR-16): labels for the section, the add
dialog (target, display name, examples `devbox`, `me@100.64.0.7:2222`), the
four states and seven steps, install progress, last contact, *Retry now*,
*Stop*, the approval prompt, remove confirmation (what it closes, that
nothing changes on the server), the session list (*Attach*, *End*), the
upgrade dialog, the terminal's gap marker, exit reasons (`exited` with code,
`signal`, `closed`, `daemon_restarted`, `server_restarted`), the offline
notice, and the notices list, in en, es and pt in
`desktop/frontend/src/i18n/parts/remote.ts`.

Rules: every key in en, es and pt with the same placeholders; this is the
only F5.8 task that edits `parts/remote.ts`.

Done when: `pnpm typecheck` and `desktop/frontend/src/i18n/i18n.test.ts`
pass. Copy only: no other test.

- **Model**: claude/sonnet
- **Estimate**: 1.5h
- **Reason**: Translation copy; standard tier.
- **Dependencies**: F5.1.T11
- **Files**:
  - `desktop/frontend/src/i18n/parts/remote.ts`

### F5.8.T2 — Servers state, canAct and restored tabs

Implements C12's `servers.ts` and `remoteTabs.ts` of
docs/arch/002-remote-workspace.md (*Frontend contracts*) and decision D21:
`serversReducer` complete (state, step, progress, URL, last contact, upgrade
ask, notices), `canAct(root, s)` → `{ok: true}` or `{ok: false, code:
"remote.offline", params: {server, state, since}}`, and `remoteTabs.ts`:
from `Servers.Tabs()` and the servers state, which tabs to reopen on launch
and that each attaches from offset 0 into a fresh view. FR-4, FR-16, FR-21.

Rules: pure modules with sibling tests; no timers.

Done when: these tests pass — in `desktop/frontend/src/servers.test.ts`:
`canAct` is ok for local roots and connected servers, and refuses a
reconnecting or offline server's root with its params; an installing event
keeps its progress; an upgrade ask is kept until answered; in
`desktop/frontend/src/remoteTabs.test.ts`: two saved terminals of a server
restore two tabs attaching from 0; a tab of a removed server is dropped.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Pure state logic; standard tier.
- **Dependencies**: F5.1.T11
- **Files**:
  - `desktop/frontend/src/servers.ts`
  - `desktop/frontend/src/servers.test.ts`
  - `desktop/frontend/src/remoteTabs.ts`
  - `desktop/frontend/src/remoteTabs.test.ts`

### F5.8.T3 — Servers section complete, with the host badge

Implements C12's *Servers* section and `HostBadge` of
docs/arch/002-remote-workspace.md: add with a display name
(`ServerDialog`), rename, remove after a confirmation naming what closes,
connect/disconnect, a badge with the state, step, install progress and last
contact, the approval URL opened in the system browser, *Retry now* and
*Stop*; `HostBadge` shows "This Mac" or the server name with its state.
FR-1..FR-5, FR-8, NFR-16.

Rules: thin components over `servers.ts`; coded errors through
`src/coded.ts`; copy from `parts/remote.ts` (F5.8.T1); jsdom per file,
`findBy*`/`waitFor`, no setTimeout waits.

Done when: these tests pass in `desktop/frontend/src/shell/Servers.test.tsx`
— adding with a name lists it by that name; remove asks first and *Cancel*
keeps it; an `installing` event shows progress; a `reconnecting` event shows
*Retry now* and *Stop* and the last contact; an `approving` event shows the
approve action; `HostBadge` reads "This Mac" for a local root.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: UI over fixed contracts; standard tier.
- **Dependencies**: F5.8.T1, F5.8.T2
- **Files**:
  - `desktop/frontend/src/shell/Servers.tsx`
  - `desktop/frontend/src/shell/Servers.test.tsx`
  - `desktop/frontend/src/shell/ServerDialog.tsx`
  - `desktop/frontend/src/shell/HostBadge.tsx`

### F5.8.T4 — Session list, upgrade confirmation and server notices

Implements C12's session list, upgrade confirmation and notices of
docs/arch/002-remote-workspace.md: `RemoteSessions` lists a server's live
terminals and chats without a tab (`Servers.Sessions`) with *Attach* and
*End*; `UpgradeConfirm` lists the sessions an upgrade would end and answers
`Servers.AnswerUpgrade`; the server's entry shows each `ServerInfo.Notices`
item through its code (the `loginctl enable-linger` notice among them).
FR-14, FR-18, NFR-16.

Rules: thin components; *End* asks for confirmation; jsdom per file, no
setTimeout waits.

Done when: these tests pass in
`desktop/frontend/src/shell/RemoteSessions.test.tsx` — two sessions without
tabs are listed and *Attach* opens one; *End* confirms then calls
`EndSession`; an upgrade ask lists both sessions and *Cancel* calls
`AnswerUpgrade(id, false)`; a `remote.linger_needed` notice shows its text
on the entry.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: UI over fixed contracts; standard tier.
- **Dependencies**: F5.8.T3
- **Files**:
  - `desktop/frontend/src/shell/RemoteSessions.tsx`
  - `desktop/frontend/src/shell/RemoteSessions.test.tsx`
  - `desktop/frontend/src/shell/UpgradeConfirm.tsx`
  - `desktop/frontend/src/shell/Servers.tsx`

### F5.8.T5 — Remote terminal tabs: label, gap, exit, offline, restore

Implements C12's terminal tab behaviour of docs/arch/002-remote-workspace.md
and decision D21: the tab label names the server; a chunk with `gap` shows
a skipped-output marker; an exit shows its reason (code for `exited`); while
the server is not connected the tab shows the offline notice and does not
send keystrokes; on launch `App.tsx` reopens the saved remote tabs from
`remoteTabs.ts` once their server connects. Pure logic in `terminalView.ts`.
Add a *Remote servers* section to `desktop/README.md` (adding a server, what
is installed under `~/.orch`, lingering, the `PATH` caveat of the arch's
*Risks*). FR-15..FR-17, FR-20, FR-21.

Rules: frontend logic in a pure module with a sibling test; copy from
`parts/remote.ts`; no setTimeout waits.

Done when: these tests pass in `desktop/frontend/src/terminalView.test.ts` —
a gap chunk yields the marker before its data; `exited` with code 3 reads
the code; `server_restarted` reads its own text; input is refused while
offline with `remote.offline`; a remote tab's label is the server name;
`pnpm typecheck` passes.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: UI and a pure helper over fixed events; standard tier.
- **Dependencies**: F5.8.T1, F5.8.T2
- **Files**:
  - `desktop/frontend/src/terminalView.ts`
  - `desktop/frontend/src/terminalView.test.ts`
  - `desktop/frontend/src/shell/Terminal.tsx`
  - `desktop/frontend/src/App.tsx`
  - `desktop/README.md`
