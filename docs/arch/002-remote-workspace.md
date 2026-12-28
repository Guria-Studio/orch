---
type: arch
project_id: orch
version: 0.2
depends_on:
  - docs/prd/002-remote-workspace.md
  - docs/arch/000-discovery.md
  - docs/arch/001-ide-navigation-and-task-review.md
generated_by: orch-arch
generated_at: 2026-12-05
title: Remote workspace over SSH — architecture
---

# Remote workspace over SSH — architecture

Scope: `desktop/` (Go module and `desktop/frontend/`), new packages under
`internal/workspace/` in the root module, one hidden command in
`internal/cli/`, and the desktop's build. `web/` does not change. Line
numbers are the tree at `52bf485` (branch `docs/remote-workspace-plan`; the
code is `34f36d2`, as in discovery). Facts already established in
`docs/arch/000-discovery.md` are cited by section (§3.7.x) instead of
repeated. Decisions marked **(gate)** went to the user at the design gate;
those marked **(gate: decided 2026-12-05)** record the answer (D1, D2, D3,
D5, D7, D9, D10, D19 accepted; D18 changed by the user). The rest follow from
the PRD, the operator rules or the code.

## Context

Every one of the desktop's 97 bound methods runs in the app's own process on
the Mac (§3.7.1): files through `Files.open`'s `os.Root`
(`desktop/files.go:502-516`), git through `runGit` (§3.4), PTYs owned by
`Terminals` and ended with the app (`desktop/terminal.go:86-109`,
`:186-199`), ACP agents spawned by `ChatService.open` with `cmd.Dir =
projectDir` and no admission check (`desktop/chat.go:119-159`, §8.13), and
orch's state reached through an in-process `cli.PortfolioHandler`
(`desktop/projects.go:112-121`, `internal/cli/portfolio.go:277-298`) that
opens and migrates every project's SQLite (§3.7.5). All of it lives in
`package main` next to Wails (§3.7.9), in a Go module separate from orch's
(`desktop/go.mod:1`, `:45`). There is no SSH, no reattach, no server process
(§3.7.8), and the desktop's version is `"dev"` in packaged builds
(`desktop/main.go:28`; `desktop/build/darwin/Taskfile.yml:50` passes no
`-X main.version`).

The PRD (`docs/prd/002-remote-workspace.md`, v0.2 after the scope gate) moves
the work to a server reached with the user's own `ssh`: a terminal that
outlives the connection (M1), remote folders with files, git, search and
Source Control (M2), orch's tasks and `orch run` on the server (M3), and agent
chats there (M4), with local folders unchanged (NFR-15).

The shape of the answer: the services move out of `package main` into
`internal/workspace` in the orch module, behind one `Host` interface with two
implementations — `local` (in-process, what the Mac uses for its own folders
and what the server runs) and `remote` (an RPC client). On the server the
same `orch` binary runs a per-user daemon, `orch workspace serve`, that owns
PTYs and agent sessions and serves the `local` implementation over a unix
socket; `ssh <host> orch workspace attach --stdio` bridges the SSH session to
that socket. The desktop routes each call by the folder's root, which for a
remote folder is qualified with the server (`remote://<server-id>/srv/app`),
so the page's calls and the bound signatures stay as they are.

```
 Mac (orch.app)                                    Server (one per OS user)
 ┌──────────────────────────────────────┐          ┌─────────────────────────────────────┐
 │ page ──$Call──▶ bound services       │          │ ~/.orch/bin/<key>/orch              │
 │                 │ Router(root)       │          │                                     │
 │      local ◀────┤                    │  system  │  workspace attach --stdio (per ssh) │
 │  (internal/     └──▶ remote.Client ──┼── ssh ───┼──▶ stdio ⇄ ~/.orch/run/ws.sock      │
 │   workspace/local)    wire frames    │  stdio   │          │                          │
 │ /r/<sid>/… ──▶ bridge ──orch.http────┼──────────┼──▶ workspace serve (daemon)         │
 └──────────────────────────────────────┘          │     local Host: files, git, search, │
                                                   │     PTYs+rings, agents+logs,        │
                                                   │     PortfolioHandler (orch.db here) │
                                                   │  orch run (detached, own session)   │
                                                   └─────────────────────────────────────┘
```

## Components

### C1 — The workspace seam (Go, `internal/workspace/`, new)

**Responsibility.** The interface every bound method that touches a folder,
a process or orch's state calls (rule *workspace seam*), and the types that
cross it.

- `workspace.go`: `Host` and its parts `Files`, `Git`, `Search`,
  `Terminals`, `Orch`, `Agents` (*Interfaces*). Paths are the host's own
  absolute paths; qualification is C9's business.
- `types_*.go`: the result types the bound methods return today (`Entry`,
  `FileContent`, `WriteResult`, `GitStatus`, `GitDiff`, `TaskSource`,
  `PathList`, `SearchEvent`, `AgentInfo`, `Opened`…), **moved** from
  `desktop/*.go` with their JSON tags unchanged; `package main` keeps
  `type Entry = workspace.Entry` aliases (D3).
- `coded.go`: `Coded`, `codedErr`, `codeOf` moved from `desktop/coded.go:24-61`
  (desktop aliases it). The wire carries `{code, params}` (C3), so a refusal
  made on the server reaches the page with the same code as a local one.
- `roots.go`: `remote://<server-id><abs-path>` parsing and formatting, shared
  by the desktop router (C9) and the remote client (C6), which qualifies every
  absolute path a server returns (`TaskWorktree.Root`, `TaskSource.Root`, the
  portfolio's `root`s, `Saved.Folder`).

It imports nothing from Wails; an arch test (beside
`internal/project/arch_test.go`) fails if anything under
`internal/workspace/` imports `github.com/wailsapp/…` or cgo, so the CLI stays
free of both (`desktop/main.go:5`).

### C2 — The local side (Go, `internal/workspace/local/`, moved)

**Responsibility.** The one implementation of `Host` that touches a machine:
the Mac's, in-process in the desktop, and the server's, inside the daemon
(C4). The bodies are today's, moved file by file from `desktop/` with their
tests, behaviour unchanged (NFR-15):

| From `desktop/` | To `internal/workspace/local/` | Phase |
| --- | --- | --- |
| `terminal.go` (PTY start/write/resize/close) | `terminals.go`, plus rings and exits (C5) | F5 |
| `watch.go:141-191` (login-shell PATH probe) | `envprobe.go` (the desktop keeps calling it at boot) | F5 |
| `files.go:499-558` admission, `worktrees.go` | `admit.go`, `worktrees.go` | F6.1 |
| `files.go`, `files_ops.go`, `gitinfo.go`, `prompt.go:171-209` (`FindMentions`) | `files.go`, `files_ops.go`, `gitinfo.go`, `mentions.go` | F6 |
| `git.go`, `taskdiff.go`, `taskdiff_list.go`, `taskdiff_file.go` | same names | F6 |
| `search.go`, `paths.go`, `grep.go`, `grepwalk.go`, `snippet.go` | same names | F6 |
| `init.go` | `orch.go` (`Init`) | F7 |
| `chat.go`, `agents.go`, `prompt.go` (blocks) | `chat.go`, `agents.go`, `prompt.go` | F8 |

What changes in the move is only what was implicit in `package main`:

- **Admission is injected.** `Files.open` asked the desktop's portfolio for
  its folders (`desktop/files.go:526-558`). `local.Options.Roots func(ctx)
  (projects, others []string, err error)` replaces it: on the Mac it is
  `Projects.portfolioRoots` (unchanged), in the daemon it is the folder
  registry (C4). Every entry point — files, git, search, a terminal's
  directory, an agent's directory — goes through the same `admit(root)`
  (`os.Root` on an admitted folder, or a verified task worktree,
  `desktop/worktrees.go:114-204`). The agent's directory is new (rule *no
  folder without Files.open, agents included*; it closes discovery §8.13).
- **Machine facts are injected.** `local.Options{Home, TrashDir,
  PerVolumeTrash, Env, OrchBin, Hostname}`: the Mac passes `~/.Trash` and
  today's environment; the daemon passes `~/.orch/trash` with
  `PerVolumeTrash` on (D18), the login-shell environment (`envprobe.go`) and
  its own binary.
- **Streams get rings** (C5) for terminals and agents. Locally a terminal
  still ends with the app (`ServiceShutdown`); only the daemon keeps them.

Stays desktop-only, in `package main`: Wails and its events, the window,
tray and notifications (`main.go`, `watch.go` minus the probe), `Projects`
settings and `ChooseFolder`, `Skills`, `Usage*`, `Tunnels`,
`Browser` (and its `/_file/` route), the Keychain read, `Reveal` and
`OpenWith` (macOS `open`), the chat transcripts on disk (`chat_store.go`),
the `Servers` service (C9), the HTTP bridge (C10) and the askpass mode (C7).

### C3 — The wire protocol (Go, `internal/workspace/wire/`, new)

**Responsibility.** Framing, multiplexing, flow control and errors over one
byte stream (the ssh session's stdio, or a socket). Both ends are the same
code, in the same release.

- **Frames.** `uint32 length | uint8 type | uint8 flags | uint32 id |
  payload`, payload ≤ 16 KiB. Types: `HELLO` (frozen, below), `RPC` (a
  JSON-RPC 2.0 message; `id` is a message number for reassembly, flag `MORE`
  on every fragment but the last, flag `Z` when the reassembled message is
  deflated), `DATA` (stream bytes for channel `id`: `uint64 offset` + bytes),
  `CREDIT` (`uint32` bytes granted on channel `id`), `PING`/`PONG`
  (`uint64` nonce), `GOAWAY` (reason code), `AUTH` (the socket's token
  exchange, before any `HELLO`, C4 *Clients*; never inside a connection).
- **Calls.** JSON-RPC 2.0 requests, responses and notifications; `$/cancel
  {id}` cancels a call's context on the far side. A message is at most 32 MiB
  reassembled (the quick-open list's 16 MiB cap, `paths.go`, fits);
  messages ≥ 8 KiB are deflated with `compress/flate` (stdlib). At most 64
  calls in flight per connection; past it, `remote.busy`.
- **Streams.** A call such as `term.attach` returns a channel number; output
  flows as `DATA` frames that carry their offset in the stream, so the client
  always knows where it is. Each channel has a 256 KiB window: the sender
  stops at zero credit; the receiver grants credit after it has handed the
  bytes on (after the Wails event is emitted). Input to a terminal travels
  as `DATA` on the same channel, upstream.
- **Fairness.** The writer has three queues — control (`PING`, `PONG`,
  `CREDIT`, `GOAWAY`, `$/cancel`), interactive (terminal `DATA`, RPC
  messages under 4 KiB), bulk (fragments of larger messages, agent and run
  `DATA`, search batches) — always serves a higher one first, and
  round-robins channels inside a queue. Since no frame exceeds 16 KiB, a
  keystroke's echo waits at most one bulk frame (13 ms at 10 Mbit/s) behind
  a `yes` in another terminal or a 16 MiB path list (NFR-7, NFR-10).
- **Liveness.** The client pings every 5 s; no frame for 15 s is a dead
  link (on top of `ServerAliveInterval`, C7), so a hung daemon is detected
  like a dropped network (NFR-8).
- **Errors.** A refusal is a JSON-RPC error `{code: -32001, message: <English
  sentence>, data: {code: "files.not_added", params: {…}}}`, rebuilt as
  `*workspace.Coded` by the client. Transport failures are client-side codes
  (`remote.offline`, `remote.timeout`, `remote.protocol`).
- **Handshake (frozen).** `HELLO` is the one part that must parse across
  versions, because the desktop must talk to a daemon of another version to
  replace it (FR-14). Daemon → client: `{"proto":1, "orch":"v0.31.0",
  "build":"<install key>", "pid":…, "started":…, "boot":"<boot id>",
  "os":"linux", "arch":"arm64", "home":"/home/me"}`; client → daemon:
  `{"proto":1, "orch":…, "build":…, "client":"<client id>"}`. Unknown fields
  are ignored. When `build` differs the daemon accepts only the frozen v1
  control set — `sessions.list`, `daemon.shutdown{endSessions:true,
  expect?}` and, since 0.43.0, `telemetry.consent` and `telemetry.answer` —
  and refuses the rest with `remote.version_mismatch`. On the daemon's
  socket the `HELLO` comes only after the client presented the daemon's
  token (C4 *Clients*); the attach does that exchange and passes the `HELLO`
  on, so what the desktop reads and writes is unchanged.

### C4 — The daemon (Go, `internal/workspace/daemon/` + `internal/cli/workspace.go`, new)

**Responsibility.** One per OS user on a server: holds what must outlive a
connection, serves the `local` Host (C2) to attached clients, enforces the
confinement there (NFR-5).

- **`orch workspace serve`** (hidden). Takes an exclusive `flock` on
  `~/.orch/run/ws.lock` (a second one exits 0: one daemon per OS user),
  creates `~/.orch/run/` 0700, listens on `~/.orch/run/ws.sock` (0600; when
  the path exceeds 100 bytes — `sun_path` is 104 on macOS — on
  `/tmp/orch-<uid>/ws.sock`, the directory created 0700 and checked with
  `Lstat` to be a real directory owned by the uid). Each accepted connection
  is checked with the peer's uid (`SO_PEERCRED` on Linux, `LOCAL_PEERCRED` on
  macOS, through `golang.org/x/sys/unix`, already an indirect dependency): a
  connection from another uid is closed (NFR-2). No TCP listener exists.
- **Clients.** The peer-uid check admits every process of the user, and a
  task agent under `dispatch.sandbox` is one of them; the daemon runs
  unconfined. So each connection on the socket must also present a token
  before anything else: the daemon makes a random 32-byte token each time it
  starts serving and writes it (hex) to `~/.orch/run/ws.token`, `0600` in the
  `0700` directory, under its lock and before its first accept — under the
  home even when the socket falls back to `/tmp/orch-<uid>/`, which a
  sandboxed agent can read. The daemon's first frame is `AUTH
  {"scheme":"token"}`; the client answers `AUTH {"token":"<hex>"}`, read
  from the file only once asked; the daemon compares it in constant time and
  then sends its `HELLO`, or `GOAWAY remote.unauthorized` and closes. Nothing
  about the daemon (build, version, pid) is said before that.
  `sandbox.For` never opens `~/.orch/run`, anything in it or above it, so no
  confined agent can read the token. Version skew: `attach` always runs the
  desktop's own install key, so a new attach that meets a daemon from before
  the token (its first frame is `HELLO`) passes that `HELLO` on and the
  desktop replaces the daemon as usual (FR-14); an older desktop meeting a
  newer daemon reads `AUTH` where it wants `HELLO` and fails at once with
  `remote.protocol` (update the app). A refused token ends the attach with
  an error naming the socket and the token file, which the desktop shows.
  The in-process `ServeConn` (tests, the pipe dialer) has no socket and no
  token.
- **`orch workspace attach --stdio`** (hidden). What the ssh command runs.
  Connects to the socket; when there is none, starts `serve` detached —
  `SysProcAttr{Setsid: true}`, stdin `/dev/null`, stdout and stderr to
  `~/.orch/log/workspace.log` (rotated at 1 MiB, two kept) — and retries for
  up to 5 s. Then presents the token (*Clients*), copies bytes both ways and
  exits when either side closes.
  It holds no state: killing it (the ssh session dropping) ends nothing.
- **Sessions.** A registry of terminals and agent sessions with random
  12-hex ids (never reused across daemon restarts), kind, title, directory,
  start time, and their stream (C5). `sessions.list` / `sessions.end` serve
  FR-18; a session ends only by its process exiting, `sessions.end`, a tab's
  close, or the daemon exiting (PRD: no automatic expiry).
- **Folder registry** (D13). `~/.orch/workspace/folders.json`:
  `{clients: {<client id>: [<abs path>…]}}`. `folders.sync` replaces the
  calling Mac's list (validated: absolute, clean, an existing directory);
  the admitted set is the union. It is `local.Options.Roots`: what the server
  side admits for files, git, search, terminals and agents. Removing a server
  on the Mac does not call it (FR-2: nothing changes on the server).
  *(2026-12-17, #815: a folder too broad to confine anything is refused by
  `folders.sync` with `remote.folder_too_broad {path}`, alone in its batch:
  `/`, the SSH user's home, any ancestor of home, a system root (exactly; the
  list is `daemon/broad.go`'s `systemRoots`) or anything under `/proc`,
  `/sys`, `/dev`, judged on the path as sent and again after
  `filepath.EvalSymlinks` (case-insensitively on macOS). The registry drops
  such folders when it loads, and `roots()` re-checks every folder at each
  admission, so one replaced by a link to `/` after its sync is no longer
  admitted. `term.open` with `dir ""` starts in home only with
  `home: true`, which `remote` sets from `workspace.WithHomeTerminal` and
  the desktop sets in `Terminals.OpenHome` alone; without it the daemon
  answers `files.not_added`, and `home: true` with any other folder is
  invalid params.)*
- **Portfolio.** `cli.PortfolioHandler(ctx, folders, warn)` (operator
  actions on, `internal/cli/portfolio.go:277-298`), reopened when the
  registry changes, as `Projects.Add` does (`desktop/projects.go:170-189`).
  The cli package injects it (`daemon.Options.Portfolio`), so `daemon` does
  not import `cli` and there is no cycle. orch.db is opened here, on the
  project's machine only (NFR-6).
- **Lifetime.** Exits after 15 min with no attached client and no live
  session (runs are not its children and do not count, C10). Idle, it runs no
  ticker but that timer (NFR-12: < 1 % CPU). It records the kernel's boot id
  (`/proc/sys/kernel/random/boot_id`; `sysctl kern.boottime` on macOS) in
  its `HELLO`, so a client tells "the server restarted" from "the daemon
  restarted" (FR-20).
- **Crash.** PTY children and agents die with it (their master side closes);
  the next attach starts a fresh daemon, whose `HELLO` (new `pid`/`started`)
  tells the client its sessions are gone; each tab says so (FR-20).
- **Upgrade** (FR-14). `daemon.shutdown{endSessions:true}` hangs up every
  PTY, closes every agent, releases the lock and exits. Detached runs are
  untouched (C10, D9). `expect` (additive, #819) is the ids of the sessions
  the client listed and the person agreed to end: when a live session is
  not in it (opened from another Mac between the list and the shutdown) the
  daemon ends nothing, keeps serving and refuses with
  `remote.sessions_changed {sessions}`, and the client asks again with the
  sessions listed anew. The check is live ⊆ `expect` (a session that ended
  meanwhile does not block), made under the lock `term.open` and
  `agents.open` register under. Neither holds that lock while it admits the
  folder and starts the process (a stalled mount must not freeze every
  session lookup, exit and chat call): each takes it only to check
  `closing`, register and index the session, and an open that finds the
  daemon closing there ends what it started and is refused, as one that
  came after the shutdown. A missing or `null` `expect` checks nothing,
  as an older client expects; `[]` means "end none". A daemon from before
  `expect` ignores it, so the first upgrade away from one keeps that
  one-round-trip window.
- **Version GC** (D11). At start, after the `HELLO` of a matching client:
  keep its own version and the previous one; delete any other
  `~/.orch/bin/<key>/` that no process of this uid runs from
  (`/proc/<pid>/exe` on Linux; on macOS the pids of `ps -axo pid=,comm=`,
  each one's executable path read from the kernel with the
  `kern.procargs2` sysctl, since `comm` is argv[0] and a run started by
  `run.start` sets that to `orch` (#819); an absolute `comm` still counts),
  plus stray `.install.*` directories: those nothing was written to, neither
  the directory nor a file in it, for 15 minutes. A younger one may be
  another Mac's install in progress and is left for a later GC (#819).

### C5 — Session streams (Go, `internal/workspace/stream/`, new)

**Responsibility.** Bounded, resumable output (rule *streamed output is
batched, capped and resumable*).

- `Ring`: a byte ring with absolute offsets. `Write` never blocks (the
  oldest bytes are overwritten); `ReadFrom(off)` returns `(start, gap,
  bytes)` with `gap = start - off` when `off` fell out. A terminal's PTY is
  always drained into a 1 MiB ring, attached or not (D14): a program never
  stalls because the Mac is away, memory is bounded on both sides, and a
  client too slow for a flood gets a gap, never an unbounded queue (NFR-10).
- `Log`: an append-only list of JSON events with sequence numbers, kept
  until a client acks them, capped at 10 MiB; past the cap the oldest go and
  a `gap` event records how many (PRD *Assumptions*: agent updates).
- `Batcher`: coalesces writes for at most 16 ms or 32 KiB (terminals) / 50 ms
  or 64 KiB (agents) before a `DATA` frame, with an injectable clock so tests
  never sleep (rule *tests never sleep*). The desktop applies the same batcher
  before emitting `terminal` events, for local terminals too (today one event
  per 32 KiB read, `desktop/terminal.go:123-133`).
- `FileTail`: offsets into an append-only file, for `orch run`'s output log
  (C10): the view starts at most 1 MiB before the end, with a gap marker.

### C6 — The remote client (Go, `internal/workspace/remote/`, new)

**Responsibility.** `remote.Client` implements `workspace.Host` over a
`wire.Conn`, and owns one server's connection state.

- **States** (FR-4): `connecting{step: dialing | authenticating | approving
  | probing | installing{done,total} | starting | attaching}`, `connected`,
  `reconnecting{attempt, next}`, `offline{since, reason}`, each with the
  last contact time. Emitted as `ServerEvent`s (C9).
- **Reconnect** (FR-5): on a dead link, `reconnecting` with backoff 1 s × 2
  up to 30 s, ±20 % jitter, without limit until *Stop*; *Retry now* dials at
  once. After the `HELLO`, it re-attaches every stream it had, from its last
  offset (terminals) or last acked sequence (agents), then calls
  `folders.sync` (NFR-8: backlog within 5 s of the SSH session).
- **Offline input** (FR-21): `Terminals.Write` while not `connected` returns
  `remote.offline` and drops the bytes; nothing is queued.
- **Per-call deadlines**: the git limits for git calls (10 s read, 30 s
  write, 2 min commit, `desktop/git.go:64-76`), 10 s for file reads/writes,
  30 s for HTTP; a deadline sends `$/cancel`. Each server has its own
  connection and goroutines, so a stalled one delays only its own calls
  (NFR-14, FR-32).
- **Qualification**: absolute server paths in results are rewritten with
  C1's `roots.go` before they reach the desktop.

### C7 — SSH transport and bootstrap (Go, `internal/workspace/sshx/`, new)

**Responsibility.** Run the system `ssh` (D7) safely, tell its failures
apart, and install orch on a server.

- **Argv** (never a shell string with user data, rule *no ssh secrets*):

  ```
  ssh -T -x -a
      -o StrictHostKeyChecking=yes -o UpdateHostKeys=no
      -o ForwardAgent=no -o ClearAllForwardings=yes -o PermitLocalCommand=no
      -o ServerAliveInterval=5 -o ServerAliveCountMax=3 -o ConnectTimeout=10
      -o ControlMaster=auto -o ControlPersist=60 -o ControlPath=<cache>/orch/ssh/%C
      -o LogLevel=ERROR
      [-p <port>] -- <destination> <fixed remote command>
  ```

  Command-line options win over `~/.ssh/config` for the same keyword, so
  forwarding stays off and `known_hosts` is never written whatever the config
  says (NFR-3, NFR-4, user decision 7); everything else — `HostName`,
  `User`, `IdentityFile`, `ProxyJump`, `Include`, `Match` — is the user's
  (FR-7). The destination is what the person typed: `user@host:port` is
  split into `user@host` and `-p port` (port 1-65535); it must not start with
  `-`, contain whitespace, control characters, or `'"\;$\``, and it comes
  after `--`. The remote command contains no user data: only fixed text and
  the install key (`[A-Za-z0-9._+-]{1,80}`, built by the desktop). ssh runs
  with no locale variable (`sshx.SSHEnv` drops `LANG`, `LANGUAGE` and every
  `LC_*`), and with the askpass environment below. Stock configurations
  forward the locale (macOS `SendEnv LANG LC_*`, Debian `AcceptEnv LANG
  LC_*`), so a locale set for ssh would reach the daemon and every terminal
  and agent on the server (#817), and the Mac's own would break NFR-3's
  "nothing of the Mac". The messages stay classifiable without it: OpenSSH's
  are fixed English text, it sets only `LC_CTYPE` itself, and a process with
  no locale variable runs in the C locale. `ControlPath` is under the user cache dir, never
  `~/.ssh` (falls back to `/tmp/orch-<uid>/` when longer than 100 bytes).
- **Classifier** (FR-6, FR-9): ssh's exit status 255 plus its stderr map to
  `ssh.auth_refused` ("Permission denied"), `ssh.host_key_unknown` ("No … host
  key is known for … strict checking"), `ssh.host_key_changed` ("REMOTE HOST
  IDENTIFICATION HAS CHANGED"), `ssh.dns` ("Could not resolve hostname"),
  `ssh.unreachable` ("Connection refused", "No route to host", "Network is
  unreachable"), `ssh.timeout` ("Connection timed out", "Operation timed
  out"), else `ssh.failed {detail}`. Fixtures are real OpenSSH captures under
  `sshx/testdata/stderr/` (the pattern of `internal/providers/testdata`). A
  Tailscale SSH check-mode line (`To authenticate, visit: https://…`) moves
  the state to `connecting{step: approving, url}` and the page offers to open
  it in the system browser; the URL is not a secret.
- **Prompts** (FR-8, D8): ssh runs with `SSH_ASKPASS=<the app's executable>`,
  `SSH_ASKPASS_REQUIRE=force` (OpenSSH ≥ 8.4; macOS 12 ships 8.6) and
  `ORCH_ASKPASS=1`. The desktop's `main` checks that variable before Wails
  starts and runs `osascript` with the prompt passed as an argument (`on run
  argv … display dialog (item 1 of argv) default answer "" with hidden
  answer`), prints the answer to ssh and exits. The answer goes from the
  dialog to ssh's pipe; it never enters the app process, the page or a log.
  Cancel exits 1, which ssh reports as an authentication failure.
- **Probe + attach** (one connection when installed, FR-12): the remote
  command is

  ```sh
  b="$HOME/.orch/bin/<key>/orch"; if [ -x "$b" ]; then exec "$b" workspace attach --stdio; fi
  printf 'ORCH-PROBE %s %s %s %s\n' "$(uname -s)" "$(uname -m)" "$(command -v gunzip >/dev/null && echo gz)" "$(command -v sha256sum || command -v shasum)"; exit 3
  ```

  When the key is installed but `~/.orch/bin/current` points elsewhere (an
  install by another app version came after it, or this app went back a
  version), the script first flips `current` to the key the same way the
  install does (a temporary link renamed over it), best effort and silent on
  stdout, so the `orch` a server terminal, agent or run finds first is the
  app's version. (Added 2026-12-18; before, only an install moved `current`.)

  Exit 3 with a probe line means "not installed": the desktop checks the
  platform against `Linux|Darwin` × `x86_64|amd64|aarch64|arm64` and refuses
  anything else with `remote.unsupported_platform {os, arch}` before writing
  anything (FR-11).
- **Install** (FR-10, FR-13): a second session whose fixed command reads the
  binary from stdin until EOF (`cat`, so nothing is over-read), into
  `$(mktemp -d ~/.orch/bin/.install.XXXXXX)` (`umask 077`), gunzips it when
  `gz` was probed, checks its sha256 with `sha256sum` or `shasum -a 256` when
  present (with neither, the bytes received must be as many as were sent,
  checked before the gunzip and refused as `remote.checksum`: a binary cut
  short can still answer `--version`, #819), `chmod 0755`, runs
  `orch --version` and compares it with the expected version (this also catches a `noexec` home), then `mv` of the
  temporary **directory** to `~/.orch/bin/<key>` (one `rename(2)`; a key
  already there is kept) and an atomic flip of `~/.orch/bin/current` (a
  temporary symlink renamed over it). Any failure leaves either the old
  version or none, never a half-written binary under a key (FR-13); the
  stray temporary directory is removed by the script's trap or by the next
  GC. stderr is classified into `remote.no_space`, `remote.home_not_writable`,
  `remote.noexec`, `remote.checksum`, else `remote.install_failed {detail}`.
  Progress counts bytes written to ssh's stdin, emitted every 500 ms (NFR-9).
  The third session is the probe+attach again. With `ControlMaster`, the
  three share one authentication (D12).

### C8 — Server binaries in the app (build, `desktop/serverbin.go`, new)

**Responsibility.** The four server builds of the desktop's own commit, and
the install key.

- The desktop build stamps one version from `git describe --tags` (as the
  root `Makefile` does) into the app (`-X main.version`) and into four
  `orch` builds (`CGO_ENABLED=0`, `linux|darwin` × `amd64|arm64`, the
  `.goreleaser.yaml` matrix and flags), gzipped into
  `orch.app/Contents/Resources/server/orch_<os>_<arch>.gz` with a
  `SHA256SUMS` of the uncompressed binaries. `make web` already precedes the
  desktop build in CI (`.github/workflows/desktop.yml:39`, `:63`), so the
  dashboard SPA is embedded in them. Static (no cgo) means any libc, Alpine
  included (NFR-13). An orch binary is ~20 MB (`~/.local/bin/orch`, darwin,
  stripped), so ~35 MB compressed for four: the price of installing with no
  internet on the server (D10).
- `serverbin.go` finds them next to the executable; in `wails3 dev` it reads
  `desktop/bin/server/` (a Taskfile task builds them) or fails with
  `remote.no_server_binary`.
- **Install key** = `<version>-<first 12 hex of the binary's sha256>`, so two
  `dev` builds never share a directory and "the same version" means the same
  bytes (NFR-13).

### C9 — `Servers` service and the router (Go, `desktop/servers.go`, `desktop/router.go`, new)

**Responsibility.** The saved servers and their connections, as a bound
service, and the routing of every bound call by root.

- **Router.** `parseRoot(root)` → the local Host (`local.New` with the Mac's
  options) or the `remote.Client` of `<server-id>` with the plain path. A
  terminal or chat id carries its server the same way (`<server-id>:<id>`).
  Every bound method of `Files`, `Git`, `Search`, `Terminals`, `ChatService`
  and `Projects.InitOrch` starts with it; the signatures do not change (D2).
  A remote root must be a folder of that server in the Mac's list (or a task
  worktree under one) before a call is sent; the server checks again
  (NFR-5).
- **Servers** (bound): list, add, rename, remove, connect, disconnect, retry,
  stop, the upgrade answer, the session list, browsing and adding folders
  (*Interfaces*). Saved in `desktop.json` (*Data model*); the Mac's
  `~/.ssh/` is only read, by ssh (FR-1).
- **Askpass mode**: `desktop/askpass.go`, called first thing in `main`.
- **Upload** (FR-28): `Files.Import` on a remote root reads the dropped Mac
  files itself and streams them (`upload.begin` → `DATA` with credit →
  `upload.commit`), refusing a drop over 100 MiB before sending anything;
  the server writes into a hidden temporary name in the target folder and
  renames on commit, the existing never-overwrite naming applied
  (`desktop/files.go:344-351`); cancel or a drop removes the temporary.

### C10 — orch on the server (Go, `local/orch.go`, `local/runs.go`, daemon handlers, `desktop/bridge.go`)

**Responsibility.** A remote project's tasks, runs and operator actions,
with orch.db opened only on the server (NFR-6).

- **HTTP bridge** (D16). The page keeps fetching dashboard URLs; for a remote
  project they are prefixed `/r/<server-id>` (`/r/<sid>/api/portfolio`,
  `/r/<sid>/p/<id>/api/…`). `desktop/bridge.go`, mounted in `assets`
  (`desktop/main.go:145-158`), turns such a request into `orch.http
  {method, path, header, body, ifNoneMatch}` (bodies ≤ 8 MiB); the daemon
  serves it with its in-process portfolio handler, stamping `RemoteAddr =
  127.0.0.1:0`, `Host = localhost:0` (port 0: no page has that origin, so
  only the window's own `wails://localhost` Origin or none passes the
  same-origin check, and `wails://` passes only with that Host), the window's `Origin` as sent and no relay headers, so the
  operator gate (`internal/dashboard/steerroutes.go:51-70`,
  `tunnelroutes.go:125-154`) admits the window's writes exactly as it does
  locally (FR-41) — with no port opened (NFR-2). Responses carry an ETag (a
  hash of the body); the bridge keeps the last body per GET URL (200 entries,
  8 MiB per server) and sends `ifNoneMatch`, so an unchanged 10 s poll costs
  a few hundred bytes (NFR-11). While the server is not connected, a GET
  answers the cached body with `X-Orch-Offline: <since>` and anything else
  answers 503 with `remote.offline` (FR-33).
- **Run state** comes from the dashboard as today (`project.RunLockHeld`,
  `internal/dashboard/nowroutes.go:181`), so a run started in tmux shows as
  running (FR-38).
- **Start** (FR-36): `run.start{root}` on an admitted orch project runs
  `~/.orch/bin/<key>/orch run --project-root <root>` (argv) **detached**:
  `Setsid`, stdin `/dev/null`, stdout and stderr appended to
  `~/.orch/workspace/runs/<project-id>/<started>.log` (three kept per
  project), environment = the login-shell environment with
  `~/.orch/bin/current` first on `PATH`. It is not the daemon's child in any
  way that matters: the daemon exiting, upgrading or crashing leaves it
  running (FR-14, FR-37). A run already holding the lock answers
  `run.already_running {pid, started}` from the lock file
  (`internal/engine/runlock.go:51-63`) without starting anything.
  `run.json` beside the log records `{pid, procStart, key, root}` for the
  GC (C4).
- **Stop** (FR-38): `run.stop{root, now}` reads the pid from the run lock,
  checks that the lock is held (`internal/project/steer.go:276-293`) and that
  the process's start time matches (`internal/project/procstart.go`), then
  sends `SIGTERM`: the run drains (`internal/engine/runner.go:782-790`); a
  second request (`now`) signals again, which kills its children. Runs
  started outside the IDE are stopped the same way.
- **Output** (FR-37): `run.attach{root, from}` tails the newest log of that
  project through C5's `FileTail` (last 1 MiB, gap marker); events are read
  from the database through the bridge, never lost.
- **Init** (FR-42): `orch.init{root}` runs the daemon's own binary `init`
  in an admitted folder (as `desktop/init.go:33-41` does with the Mac's
  `orch`), then reopens the portfolio.
- **Notifications and tray** (PRD *Assumptions*): `desktop/watch.go`'s 15 s
  loop also reads `/r/<sid>/api/portfolio` of each connected server through
  the bridge (304 when nothing changed) and feeds the same `changes` and
  `trayLabel` (`desktop/watch.go:54-92`), with rows keyed by server.

### C11 — Agents on the server (Go, `local/chat.go`, `local/agents.go`, daemon)

**Responsibility.** Agent sessions that run on the server, survive the
connection and reattach (FR-44..FR-51).

- The daemon holds `internal/chat` sessions (`internal/chat/chat.go:133`)
  as registry sessions of kind `chat`; each session's `Emit` appends to a
  C5 `Log`. A permission request blocks in `Session.ask` until answered
  (`internal/chat/chat.go:526-541`), whoever is attached, so it is neither
  answered nor dropped while the Mac is away (FR-47).
- `chat.attach{id, from}` replays the log from `from` (or a gap event), then
  a `state` event and the pending permissions; the client acks as it emits
  `chat` Wails events, which frees the log (FR-46, NFR-10).
- *(2026-12-21, #819: an agent whose process ends on its own (it crashed or
  quit; nobody closed it) ends its session as a terminal whose command
  exited does. `local.Chats` watches the end of the agent's output
  (`chat.Session.Done`; `Close` stays the only wait on the process), lets the
  conversation go, and logs a last event `{kind: "ended", error: "<exit>"}`
  ("exit status 3", "signal: killed") after the running turn's `turn_end`;
  `local.Options.OnChatEnd` tells the daemon, which marks the session
  ended: `sessions.list` leaves it out, the idle exit stops counting it,
  `chat.send` and the other calls answer "no chat session", and each
  attachment closes once it delivered the log up to `ended`. It stays
  attachable (a late `chat.attach` replays up to `ended`) until `chat.close`
  or `sessions.end` lets it go. A conversation closed on purpose has no
  `ended` event; an explicit close racing the exit stops and reaps the
  process once, whichever removes the conversation first. The desktop's
  local chats go through the same `local.Chats`, and the thread shows
  `ended` as an error item.)*
- The agent's environment is the login-shell environment (agents use the
  server's `HOME` and logins, user decision 6); `orch mcp` is
  `~/.orch/bin/current/orch` with `ORCH_PROJECT_ROOT` (FR-51,
  `desktop/chat.go:325-332`); @-mentions are resolved on the server through
  `admit(root)` (`desktop/prompt.go:86-100`), so their `file://` URIs are
  server paths (FR-48).
- `ConnectedAgents` runs on the server (`desktop/agents.go:54-110`), so the
  picker lists that server's CLIs (FR-44). An agent whose `session/new` fails
  with ACP's "authentication required" error (JSON-RPC `-32000`) becomes
  `agent.not_logged_in {agent, command}`; one not found, `agent.not_installed
  {agent}`, with a per-CLI login command table beside `acpCLIs` (FR-45). The
  page offers to open a terminal on that server.
- Transcripts stay on the Mac (`chat_store.go`), now with the qualified
  folder and the daemon's session id; resuming reattaches when the session
  lives, else opens a new one with `session/load` on the same server, else
  says the server is offline (FR-50).

### C12 — Frontend (`desktop/frontend/src/`)

- `hosts.ts`: `parseRoot`, `qualify`, `hostOf`, `hostLabel` ("This Mac" or
  the server's name), `modelUri(root, path)` (`file://` locally as today;
  `orch-remote://<sid>/<path>` remotely, so `FileEditor.tsx:103`'s disposal
  rule keeps working and two hosts never share a model).
- `servers.ts`: the reducer of `server` events, `stateOf(root)`, and
  `canAct(root)` → ok or `{code: "remote.offline", params}`.
- `api.ts`: `projectBase(project)` (`/p/<id>` or `/r/<sid>/p/<id>`) for the
  nine call sites that build `/p/${id}/…` today (`api.ts:83`, `taskApi.ts:7`,
  `testRuns.ts:67`, `shell/TestsView.tsx:45`, `TaskActivity.tsx:27`,
  `Home.tsx:42`, `Delivery.tsx:25`, `Usage.tsx:133`, `ProjectPanels.tsx:178`);
  `loadAll` merges the local portfolio with each connected server's, with
  `Promise.allSettled` and a per-server deadline so one slow server never
  holds the list (NFR-14).
- Shell: a *Servers* section in the sidebar (add, rename, remove after
  confirmation, connect, disconnect, state badge with step, progress and last
  contact, *Retry now* / *Stop*, the session list with Attach / End), the
  remote folder picker, a `HostBadge` on every folder, project, file tab,
  terminal tab and chat (FR-31), the upgrade confirmation (FR-14), the
  run panel (FR-36..FR-38), offline notices.
- Everything else is unchanged: the views call the same bound methods with a
  root; the root says where it lives. Remote terminal and chat tabs are
  restored on launch and reattach from offset 0 into a fresh view (D21).
- Copy in `src/i18n/parts/remote.ts` (en, es, pt; NFR-16).

## Data model

**On the Mac**, `desktop.json` (`desktop/projects.go:53-59`) gains fields;
absent means empty, so an old file loads unchanged:

| Field | Shape | Notes |
| --- | --- | --- |
| `clientId` | 16 hex, generated once | names this Mac in the server's folder registry |
| `servers` | `[{id, target, name}]` | `id` 8 hex; `target` as typed (`devbox`, `me@100.64.0.7:2222`) |
| `remoteFolders` | `[{server, path}]` | per Mac (PRD *What stays per Mac*) |
| `remoteTabs` | `[{server, kind: "terminal"\|"chat", session, title}]` | restored on launch (D21) |

Conversations (`orch/conversations/*.json`) gain `server` and `session`
(optional). Nothing is written under `~/.ssh` (ssh's control sockets live
under the user cache dir). No SSH secret is stored anywhere.

**On the server**, everything under `~/.orch/` (NFR-12):

```
~/.orch/
  bin/<key>/orch               installed versions (key = <version>-<sha12>)
  bin/current -> <key>         the key the last connected app attached with; first on PATH of what the daemon starts
  bin/.install.XXXXXX/         an install in progress (removed on failure, or by GC once 15 min old)
  run/ws.sock, run/ws.lock     the daemon's socket (dir 0700) and its flock
  log/workspace.log            daemon log, 1 MiB × 2
  workspace/folders.json       {clients: {<clientId>: [abs paths]}}
  workspace/runs/<project-id>/<started>.log, run.json   orch run output and pid record
  trash/<name>                 FR-52: items from the home folder's filesystem
  trash/index.jsonl            FR-52: {from, to, volume, dev, at, done} for every volume
```

Outside `~/.orch/`, only for FR-52 (D18): `<volume root>/.orch-trash/`
(`01777`, shared by the volume's users) and its `<uid>/` (`0700`), created
the first time something on that filesystem is deleted from the IDE.

`~/.orch/` already holds the CLI's caches (`internal/update/update.go:254`
`update-check.json`, `cli-versions.json`). The project's own state stays in
the project (`.orchestrator/state/<project>/orch.db`); nothing in it
changes. **No migration** of orch.db is added by this plan.

## Interfaces

Fixed in each phase's skeleton (F*.1); later packages fill bodies without
changing them. Bindings are regenerated and committed in the skeleton (rule
*regenerate bindings*).

### Go: the seam (`internal/workspace/workspace.go`)

```go
type Host interface {
    Info(ctx context.Context) (HostInfo, error) // os, arch, home, hostname, version, notices
    Files() Files
    Git() Git
    Search() Search
    Terminals() Terminals
    Orch() Orch
    Agents() Agents
}

// Files, Git and Search: the bound methods of desktop's Files, Git and Search
// (§3.3, §3.4, files_ops.go, gitinfo.go, worktrees.go, taskdiff*.go,
// search.go) with ctx first and root a host path, same results and errors.
// Additions: Trash keeps its signature (TrashDir and PerVolumeTrash are
// options, D18); Trashed(ctx) ([]TrashItem, error) reads index.jsonl
// (TrashItem{From, To, Volume, At}) for listing across volumes;
// Upload(ctx, root, rel string, size int64) (Upload, error) for FR-28;
// Browse(ctx, path string) (DirList, error) — directories only, outside the
// confinement, for the folder picker (FR-22).
// Search.Start(ctx, id, root, query string, matchCase bool, emit func(SearchEvent)) error

type Size struct{ Cols, Rows int }
type Terminals interface {
    Open(ctx context.Context, dir string, argv []string, size Size) (string, error) // dir "" = home; argv nil = login shell
    Write(ctx context.Context, id string, data []byte) error
    Resize(ctx context.Context, id string, size Size) error
    Close(ctx context.Context, id string) error // hang up: FR-19
    Attach(ctx context.Context, id string, from int64, sink func(TermChunk)) (detach func(), err error)
}
type TermChunk struct {
    Offset int64     // of Data[0] in the session's stream
    Data   []byte
    Gap    int64     // bytes skipped before Offset (FR-17)
    Exit   *TermExit // last chunk
}
type TermExit struct {
    Code   int
    Reason string // "exited" | "signal" | "closed" | "daemon_restarted" | "server_restarted"
}

type Orch interface {
    HTTP(ctx context.Context, r HTTPRequest) (HTTPResponse, error)
    Init(ctx context.Context, root string) (string, error)
    RunStart(ctx context.Context, root string) (RunState, error)
    RunStop(ctx context.Context, root string, now bool) (RunState, error)
    RunAttach(ctx context.Context, root string, from int64, sink func(OutChunk)) (func(), error)
}
type HTTPRequest struct {
    Method, Path string; Header map[string]string; Body []byte; IfNoneMatch string
}
type HTTPResponse struct {
    Status int; Header map[string]string; Body []byte; ETag string; NotModified bool
}
type RunState struct {
    Running bool; PID int; Started string; Log string; Error, ErrorCode string; Params map[string]string
}

type Agents interface {
    IDs(ctx context.Context, dir string) ([]string, error)       // ChatService.Agents
    List(ctx context.Context, dir string) ([]AgentInfo, error)   // ConnectedAgents
    Open(ctx context.Context, dir, spec, resume string) (Opened, error)
    Attach(ctx context.Context, id string, from int64, sink func(ChatChunk)) (func(), error)
    Ack(ctx context.Context, id string, upTo int64) error
    Send(ctx context.Context, id, text string) error
    SendBlocks(ctx context.Context, id string, blocks []PromptBlock) error
    Answer(ctx context.Context, id, permission, option string) error
    SetOption(ctx context.Context, id, category, value string) error
    SetMode(ctx context.Context, id, mode string) error
    Cancel(ctx context.Context, id string) error
    Close(ctx context.Context, id string) error
    State(ctx context.Context, id string) (chat.State, error)
}
type ChatChunk struct { Seq int64; Event chat.Event; Gap int64 }

type Session struct { // sessions.list, Servers.Sessions
    ID, Kind, Title, Dir, Started string // Kind "terminal" | "chat"
}
type Notice struct { // HostInfo.Notices, ServerInfo.Notices: remote.linger_needed (F5.3), remote.foreign_orch (F7.2)
    Code string; Params map[string]string
}

// local.New(opts Options) Host; remote.New(conn *wire.Conn, server string) *Client (implements Host)
type Options struct {
    Roots    func(ctx context.Context) (projects, others []string, err error)
    Home, TrashDir, OrchBin, Hostname string
    PerVolumeTrash bool     // daemon only: <volume root>/.orch-trash/<uid> off the home filesystem
    Env      []string // nil inherits
    Clock    func() time.Time
}
```

### Wire methods (`internal/workspace/wire/methods.go`)

| Method | Params → result | Notes |
| --- | --- | --- |
| `host.info` | → `HostInfo` | |
| `folders.sync` | `{client, folders[]}` → `{admitted[], refused[{path, code}]}` | C4 registry; a too-broad folder is refused alone with `remote.folder_too_broad` (#815) |
| `fs.browse` | `{path}` → `DirList` | directories only |
| `repo.clone` / `repo.create` | `{parent, name, url}` / `{parent, name}` → `{path}` | "Add project" menu (`workspace.Repos`, `local/repos.go`): outside the registry; the Mac registers `path` with `folders.sync` next |
| `files.<Method>`, `git.<Method>` | the bound method's params by name → its result | 1:1 with C1 |
| `search.paths` | `{root}` → `PathList` | bulk, deflated |
| `search.start` / `search.cancel` | `{id, root, query, matchCase}` / `{id}` | batches arrive as `search.batch` notifications (`SearchEvent`); one search per connection: a start replaces only that connection's running search, and a cancel or a closed connection stops only its own (#819) |
| `upload.begin` / `upload.commit` / `upload.cancel` | `{root, rel, size}` → `{channel, upload}` / `{upload, sha256}` → `{rel}` | bytes as upstream `DATA` |
| `term.open` | `{dir, argv?, cols, rows, home?}` → `{id}` | `dir` admitted like any root; `dir ""` (home) only with `home: true` (#815) |
| `term.attach` | `{id, from}` → `{channel, start, gap}` | `DATA` both ways; `term.exit{id, code, reason}` notification |
| `term.detach` / `term.resize` / `term.close` | `{id}` / `{id, cols, rows}` / `{id}` | |
| `sessions.list` / `sessions.end` | → `Session[]` / `{id}` | **frozen v1** (list) |
| `daemon.shutdown` | `{endSessions: true, expect?: [id]}` | **frozen v1**; `expect` additive (#819): a live session not in it refuses with `remote.sessions_changed` and ends nothing; missing or `null` checks nothing, `[]` ends none |
| `telemetry.consent` / `telemetry.answer` | `{answer: yes\|no\|unknown, noticeVersion}` / → `{on, off}` | **frozen v1** since 0.43.0; from another build only a `no` is taken ([TELEMETRY.md](../TELEMETRY.md#servers)) |
| `orch.http` | `HTTPRequest` → `HTTPResponse` | |
| `orch.init` | `{root}` → `{output}` | |
| `run.start` / `run.stop` / `run.attach` | `{root}` / `{root, now}` / `{root, from}` | |
| `agents.ids` / `agents.list` / `agents.open` | `{dir}` / `{dir}` / `{dir, spec, resume, trusted}` | `trusted` (additive): the folder's own `acp.agents` command the person allowed on the Mac; without that exact command the daemon starts none and answers `agent.untrusted_command {agent, folder, argv, files}` (`local.RequireTrusted`) |
| `chat.attach` / `chat.ack` | `{id, from}` → `{channel}` / `{id, upTo}` | events as `DATA` (JSON lines) |
| `chat.send`, `chat.sendBlocks`, `chat.answer`, `chat.setOption`, `chat.setMode`, `chat.cancel`, `chat.close`, `chat.state` | as `Agents` | |
| `$/cancel` | `{id}` | notification |

### Bound methods (desktop, new or changed signatures)

```go
// desktop/servers.go
type ServerInfo struct {
    ID, Target, Name string
    State    string  `json:"state"` // connecting | connected | reconnecting | offline
    Step     string  `json:"step"`  // dialing | authenticating | approving | probing | installing | starting | attaching
    Progress float64 `json:"progress"`        // installing, 0..1
    URL      string  `json:"url,omitempty"`   // approving (Tailscale check mode)
    LastContact string `json:"lastContact"`
    OS, Arch, Home string
    Error, ErrorCode string; Params map[string]string
    Upgrade *UpgradeAsk `json:"upgrade,omitempty"` // FR-14
    Notices []workspace.Notice `json:"notices,omitempty"` // from host.info; shown on the server's entry
}
type UpgradeAsk struct { From string; Sessions []workspace.Session }
func (s *Servers) List() []ServerInfo
func (s *Servers) Add(target, name string) (ServerInfo, error) // syntax only, no network
func (s *Servers) Rename(id, name string) error
func (s *Servers) Remove(id string) error                       // the page confirms first
func (s *Servers) Connect(id string) error                      // returns at once; "server" events follow
func (s *Servers) Disconnect(id string) error
func (s *Servers) RetryNow(id string) error
func (s *Servers) StopRetrying(id string) error
func (s *Servers) AnswerUpgrade(id string, endSessions bool) error
func (s *Servers) Sessions(id string) ([]workspace.Session, error)
func (s *Servers) EndSession(id, session string) error
func (s *Servers) Browse(id, path string) (workspace.DirList, error)
func (s *Servers) AddFolder(id, path string) (string, error)    // returns the qualified root
func (s *Servers) RemoveFolder(root string) error
// desktop/newproject.go ("Add project" menu; target "" is this Mac, else a server id;
// ctx is the page's promise, so cancelling it kills git). Both admit the new
// folder as Projects.Add / Servers.AddFolder do and return its root.
func (p *Projects) Clone(ctx context.Context, target, parent, name, url string) (string, error)
func (p *Projects) CreateNew(ctx context.Context, target, parent, name string) (string, error)
func (s *Servers) Tabs() []RemoteTab // remoteTabs (D21), read by the page on launch; kept by the
                                    // Go side as remote terminals and chats open, attach and close
type RemoteTab struct { Server, Kind, Session, Title string }
// event "server": ServerInfo

// desktop/terminal.go (Open, OpenAgent, Write, Resize, Close keep theirs)
func (t *Terminals) OpenHome(server string, cols, rows int) (string, error) // FR-15 before folders exist
func (t *Terminals) Attach(id string, from int64) error // backlog then live, as "terminal" events
func (t *Terminals) Detach(id string) error             // a tab unmounting without closing
type TerminalEvent struct { // existing fields kept
    ID string; Data string; Exit bool
    Offset int64 `json:"offset,omitempty"`
    Gap    int64 `json:"gap,omitempty"`
    Code   *int  `json:"code,omitempty"`
    Reason string `json:"reason,omitempty"`
}

// desktop/runs.go (on Projects)
func (p *Projects) StartRun(root string) (workspace.RunState, error)
func (p *Projects) StopRun(root string, now bool) (workspace.RunState, error)
func (p *Projects) AttachRunOutput(root string, from int64) error // "run-output" events
// ChatService gains Attach(id string, from int64) error and Detach(id string) error.

// desktop/files.go (FR-28): Import keeps its signature; on a remote root it
// emits "upload" events {root, rel, done, total} while it streams, and
func (f *Files) CancelImport(root string) error // cancels that root's upload in flight
```

### Frontend contracts

```ts
// src/hosts.ts
export type HostId = "local" | string;
export function parseRoot(root: string): { host: HostId; path: string };
export function qualify(host: HostId, path: string): string; // "remote://<id>/abs" | path
export function hostLabel(host: HostId, servers: ServerInfo[]): string;
export function modelUri(root: string, path: string): string;
// src/servers.ts
export type ConnState = "connecting" | "connected" | "reconnecting" | "offline";
export function serversReducer(s: ServersState, e: ServerInfo): ServersState;
export function canAct(root: string, s: ServersState): { ok: true } | { ok: false; code: string; params: Record<string, string> };
// src/api.ts
export function projectBase(p: { project_id: string; server?: string }): string;
// events
Events.On("server", …); Events.On("terminal", …) /* + offset, gap, code, reason */; Events.On("run-output", …)
```

### Named caps

Frame payload 16 KiB; message 32 MiB; deflate from 8 KiB; 64 calls in
flight; stream window 256 KiB; terminal ring 1 MiB; agent log 10 MiB until
acked; run output view 1 MiB, logs 3 per project; batches 16 ms / 32 KiB
(terminal), 50 ms / 64 KiB (agent); ping 5 s, dead at 15 s; backoff 1 s → 30
s ±20 %; connect deadline 30 s, prompts excepted; drop 100 MiB; HTTP body 8
MiB, bridge cache 200 entries / 8 MiB per server; daemon idle exit 15 min;
daemon start wait 5 s; versions kept 2 (plus any a process runs from).

### Coded messages (new; en/es/pt in `src/i18n/parts/remote.ts`)

`ssh.auth_refused {host}`, `ssh.host_key_unknown {host}` (names `ssh
<host>`), `ssh.host_key_changed {host}`, `ssh.dns {host}`, `ssh.unreachable
{host}`, `ssh.timeout {host}`, `ssh.failed {detail}`,
`remote.unsupported_platform {os, arch}`, `remote.install_failed {detail}`,
`remote.no_space`, `remote.home_not_writable`, `remote.noexec`,
`remote.checksum`, `remote.no_server_binary`, `remote.offline {server,
state, since}`, `remote.timeout`, `remote.busy`, `remote.protocol`,
`remote.version_mismatch {from, to, sessions}`, `remote.session_ended
{reason}`, `remote.bad_target {target}`, `remote.not_a_folder {path}`,
`remote.too_large {cap}`, `remote.foreign_orch {path, version}`,
`remote.linger_needed {user}`,
`run.already_running {pid, started}`, `run.not_running`,
`agent.not_logged_in {agent, command}`, `agent.not_installed {agent}`,
`trash.volume_not_writable {volume}`, `trash.volume_other_owner {volume}`,
`trash.is_trash {path}`.
The existing `files.*` and `git.*` codes travel unchanged (C3).

## Decisions

- **D1 — The shared code lives in the orch module, `internal/workspace/…`,
  imported by the desktop (gate: decided 2026-12-05 — accepted as proposed).** Chosen: move the services there (C1, C2)
  so the server binary is the `orch` the user already has and the desktop
  imports it as it imports `internal/cli` today (legal, `desktop/go.mod:1`,
  §3.1). Its tests then run in the root `make test` with `-race` on Linux
  (today desktop tests run only in the desktop workflow, §6). Rejected: (a) a
  headless build of the desktop module as the server — it drags Wails and
  `package main`, and is a second binary to ship; (b) a third Go module for
  the workspace — a second `replace` and version to keep in step for no
  isolation gained; (c) a separate `orch-server` binary from the root module
  — a second artifact for every platform, when `orch` must be on the server
  anyway (FR-42, FR-43, FR-51). Tradeoff: the CLI binary grows by the PTY
  and workspace code (small; no Wails, no cgo — enforced by an arch test),
  and moved code must build with the root module's `go 1.25.0` (`go.mod:3`)
  rather than the desktop's `1.26.0`: checked — the `os.Root` methods the
  desktop uses (`ReadFile`, `Rename`, `Chmod`, `Readlink`;
  `desktop/files.go:103`, `:171-175`, `git.go:935`) exist since 1.25; a moved
  file needing a 1.26 feature means raising the root directive, a decision.
- **D2 — Routing by qualified root strings (gate: decided 2026-12-05 —
  accepted as proposed).** Chosen: a remote
  folder's root is `remote://<server-id>/srv/app`; the desktop's router (C9)
  picks the Host from it; the page passes it where it passes a path today.
  Bound signatures stay (rule *regenerate bindings*: only skeletons change
  them), tab keys already make the same path on two hosts two tabs
  (`src/tabs.ts:21-44`, FR-31), and nothing in the page assumes `/Users/`
  (§3.7.6). Rejected: (a) a `host` parameter on every bound method — ~60
  signatures and their call sites change, local ones included (NFR-15); (b)
  the page talking to servers directly (an RPC client in TypeScript) — the
  page would hold the SSH session's state and the confinement would have two
  clients. Tradeoff: every place the page turns a root into something else
  must use `hosts.ts` — found: Monaco's `Uri.file` (`FileEditor.tsx:103`),
  the dashboard URLs (C12's nine call sites), the worktree path check
  (`src/worktrees.ts:13-15`, which keeps working on the suffix).
- **D3 — Types move with the code; desktop aliases them; bindings
  regenerate (gate: decided 2026-12-05 — accepted as proposed).** Chosen: `type Entry = workspace.Entry` in
  `package main`. Wails generates a moved type under its real package — the
  committed bindings already do it for `internal/chat` and `internal/acp`
  (`frontend/bindings/github.com/Guria-Studio/orch/internal/{chat,acp}/models.ts`)
  — so the models move from `desktop/models.ts` to `internal/workspace/models.ts`.
  The F6.1 skeleton adds `src/models.ts`, which re-exports both, and rewrites
  the 37 imports of `…/desktop/models` once. Rejected: duplicate DTOs in the
  desktop with conversion code — ~30 types (nested ones are not
  convertible by a Go type conversion), two definitions to keep equal by hand.
  Tradeoff: one mechanical frontend change, in a skeleton.
- **D4 — The Mac's own folders stay in-process.** Chosen: the local Host runs
  inside the app, as today. Rejected: a daemon on the Mac too (local is "just
  another server", as some editors do) — local terminals and agents would
  start outliving the app, a behaviour change NFR-15 forbids, and local calls
  would pay a socket hop. Tradeoff: the remote path has code the local path
  never exercises (wire, daemon); covered by the loopback daemon tests.
- **D5 — A per-user daemon on demand, reached through a stateless `attach`
  (gate: decided 2026-12-05 — accepted as proposed).** Chosen: C4. Rejected: (a) tmux/dtach on the server — a
  prerequisite NFR-13 does not allow, and no structured streams; (b) a
  systemd user service — writes under `~/.config/systemd` (NFR-12), needs
  lingering, Linux only; (c) the attach process owning the sessions — it dies
  with the SSH session, which is the whole problem; (d) `ssh -R`/`-L`
  forwarding of a socket — a forwarded listener, against NFR-2's spirit and
  the forwarding we turn off. Tradeoff: a crash of the daemon ends every
  remote terminal and chat (FR-20 reports it); hosts whose logind kills user
  processes at logout need lingering (*Risks*).
- **D6 — Typed binary frames carrying JSON-RPC, credits per stream, three
  priority queues.** Chosen: C3. Rejected: (a) NDJSON JSON-RPC alone — PTY
  bytes as base64 (+33 %), no flow control, and one long line (a 16 MiB path
  list) blocks every keystroke behind it; (b) gRPC/HTTP2 — new dependencies
  (`CLAUDE.md` *Stack*) for what 600 lines of stdlib do; (c) one ssh session
  per terminal — a new authentication per tab, no reattach, no shared
  fairness. Tradeoff: our own framing to test (F5.2), with fuzzing of the
  frame reader.
- **D7 — The system `ssh`, not `golang.org/x/crypto/ssh` (gate: decided
  2026-12-05 — accepted as proposed; no SSH library is added).** Chosen: C7. `~/.ssh/config` with
  `Include`, `Match`, `ProxyJump`, canonicalisation, FIDO/`sk-` keys, the
  ssh-agent, `known_hosts` with hashed names, keyboard-interactive 2FA and
  Tailscale SSH behave exactly as in the person's terminal (FR-7), and FR-7's
  "refused by `ssh <host>` is refused by the IDE" holds by construction.
  Rejected: `x/crypto/ssh` (+ `ssh/knownhosts`, `ssh/agent`, and a
  third-party config parser such as `kevinburke/ssh_config`) — two new
  dependencies, a re-implementation of config semantics that drifts (no
  `Match exec`, partial `ProxyJump`), and our own host-key and prompt UI.
  Its advantages — typed errors, no subprocess, in-process channels — are
  bought back by the classifier and our own multiplexing. Tradeoff: errors
  are classified from English stderr (no locale, fixtures per message), and
  an exotic `ssh` on the Mac (a Homebrew build first on `PATH`) is used as
  is; we run `/usr/bin/ssh` unless the person's `PATH` puts another first.
- **D8 — Login prompts through `SSH_ASKPASS` = the app itself showing an
  `osascript` dialog.** Chosen: C7 *Prompts*; matches the PRD's assumption
  (a system dialog, never the page). Rejected: (a) prompts in the page —
  secrets would cross the webview (rule *no ssh secrets*); (b) `BatchMode=yes`
  (keys in the agent only) — breaks FR-8's passphrase and 2FA cases; (c) a
  Swift/AppKit helper — cgo or a second signed binary. Tradeoff: an
  AppleScript dialog's look; `osascript` is always present on macOS.
- **D9 — Versions, migrations and upgrades (gate: decided 2026-12-05 —
  accepted as proposed; answers PRD open question 4).** *The question:* can a newer orch open a project's database
  while an older `orch run` holds it? *The code says yes, in that
  direction.* `state.Open` always migrates up to the binary's last migration
  (`internal/state/open.go:68`), each file in its own `BEGIN IMMEDIATE`
  transaction that re-reads `user_version` inside it
  (`internal/state/migrate.go:164-196`, the #530 fix), with `busy_timeout`
  5 s and WAL (`open.go:84-96`), so it waits for the running engine's write
  and commits under it; the run lock is a separate flock that only `orch run`
  takes (`internal/engine/runlock.go:21-36`) and does not stop a dashboard or
  daemon from opening the database. Every migration since the Python line
  froze (006–017) only creates tables, adds columns with `NOT NULL DEFAULT`
  or normalises values (e.g. `008:16-17`, `014:17`, `016:17-21`,
  `015:28-62`), and nothing in `internal/state` selects `*`, so the older
  engine's statements keep working on the migrated schema. *The other
  direction is refused:* an orch whose newest migration is older than the
  database's `user_version` will not open it ("newer than this orch knows",
  `migrate.go:120-123`). The older engine is not affected (it opened the
  database before and never reopens it: `state.Open` is called only by
  `project.Open`, `doctor`, `demo` and `orch migrate`, never by the engine),
  but every orch process it starts
  afterwards would be — `orch mcp`, `orch acp run`, `orch task-status` are
  found on `PATH` by name (`internal/providers/codex.go:80`,
  `opencode.go:96`, `acp.go:28`, `internal/engine/spawn.go:289-297`).
  **Chosen rule:** an upgrade never stops a run, and never waits for one.
  (1) The run keeps its own binary: the daemon starts it by its versioned
  path, and the GC keeps a version directory while any process runs from it
  (`os.Executable` is used again per dispatch by the sandbox launcher,
  `internal/engine/spawn.go:148-153`, so the file must stay). (2) Everything
  the IDE starts on the server — terminals, agents, runs — has
  `~/.orch/bin/current` first on `PATH`, so a run's children resolve the
  newest installed orch, which reads the older run's database fine. (3)
  Migrations must stay forward-compatible: a new test in `internal/state`
  fails on a migration from 018 on that drops or renames a table or column,
  or adds a `NOT NULL` column without a default, and a `.orch/knowledge`
  rule says why. FR-14 is unchanged; NFR-12's "at most two versions" gains
  "plus any version a running process still uses" (*PRD tension*).
  Rejected: (a) refuse the upgrade (and the connection) while any run lives —
  runs last hours, and FR-37 wants to see them after reconnecting; (b) keep
  an old daemon to serve projects with old runs — two daemons, two protocol
  versions live at once; (c) open such projects read-only without migrating
  — the newer code's queries expect the newer schema. Tradeoff: a run
  started outside the IDE with an older, separately installed orch (say
  `~/.local/bin/orch`) finds its children refused once the IDE has opened the
  project; the IDE detects an `orch` on the login `PATH` that is not
  `~/.orch/bin/current` with a different version and warns
  (`remote.foreign_orch`). A user's own `orch upgrade` would replace an
  IDE-installed binary in place and break the install key, so `orch upgrade`
  refuses a binary under `~/.orch/bin/` as it refuses Homebrew's
  (`internal/update/install.go:152`).
- **D10 — The app carries the four server binaries (gate: decided
  2026-12-05 — accepted: the app bundles the four gzipped server binaries).**
  Chosen: C8, as the PRD assumes (install with no internet on the server).
  Rejected: (a) the server downloads the GitHub release and checks
  `checksums.txt` (`internal/update/install.go:34-99` already can) — fails
  air-gapped (NFR-13) and for any build that is not a release (every `dev`
  and PR build); (b) the Mac downloads the release and uploads it — needs the
  Mac online and a published release for the exact commit. Tradeoff: about
  +35 MB in the app download; the darwin server binaries inside the bundle
  are gzipped data, not Mach-O, for notarization (*Risks*).
- **D11 — Install key, `current` link and GC.** Chosen: C7/C8/C4: key =
  version + sha256 prefix; install into a temp dir and `rename` it; `current`
  flipped by renaming a temp symlink; GC keeps the running version, the
  previous one and any in use. Rejected: replacing one `~/.orch/bin/orch` in
  place (`update.Replace`, `install.go:126`) — a run's sandbox launcher would
  exec a binary of another version mid-run, and a failed upload could leave a
  half-written file under the name that runs (FR-13).
- **D12 — `ControlMaster` with our own `ControlPath`.** Chosen: C7. A first
  install takes three ssh invocations (probe, install, attach); with a
  master they authenticate once (one 2FA code, FR-8). The path is under the
  user cache dir, so nothing is written under `~/.ssh` even when the user's
  config sets `ControlPath ~/.ssh/cm-%r@%h` (command line wins). Rejected:
  (a) `ControlMaster=no` — three prompts on a first install; (b) the user's
  own `ControlPath` — ssh would create sockets under `~/.ssh` on our behalf
  (NFR-3); (c) one session that installs and then attaches on the same stdin
  — `head -c` and friends over-read a pipe, `dd bs=1` is slow, and the rest
  is not POSIX. Tradeoff: a master process lingers 60 s after the last
  session.
- **D13 — The server keeps the admitted folders, per client id.** Chosen:
  C4's registry. The daemon needs the list after the connection is gone (an
  agent's folder, a run's project, the portfolio), and NFR-5 wants the
  check made there. Rejected: (a) a set declared per connection — gone with
  the connection while its sessions live on; (b) no list on the server
  (trust the Mac) — NFR-5 fails by definition. Tradeoff: one small file under
  `~/.orch/workspace/`; a removed server's stale entry stays (FR-2 forbids
  touching the server then), harmless.
- **D14 — Terminals always drain into the ring; slow readers get gaps.**
  Chosen: C5. Rejected: (a) stop reading the PTY when the client has no
  credit — true backpressure on the program, but a `yes` (or any chatty
  build) blocks forever while the Mac sleeps, against FR-16; (b) an
  unbounded queue — NFR-10. Tradeoff: a flood the link cannot carry shows as
  skipped output, with FR-17's marker, as `scrollback` limits do.
- **D15 — `orch run` is started detached and stopped by signal, not owned
  by the daemon.** Chosen: C10. Rejected: a run as a daemon child with piped
  output — it would die with a daemon upgrade or crash (FR-14: never).
  Tradeoff: its output is a log file read by offset rather than a pipe.
- **D16 — Live data by polling through the bridge, with ETags.** Chosen:
  C10; the page's 10 s polling (`src/api.ts:90-98`) and the tray's 15 s loop
  stay as they are for local and remote (FR-35 "as a local project").
  Rejected: the dashboard's SSE (`internal/dashboard/stream.go:39`) through
  the bridge — long-lived streaming responses in a request/response bridge,
  and a page change local projects do not need (the discovery's
  *ponytail* `api.ts:90` can do both later). Tradeoff: up to 10 s of delay,
  as locally.
- **D17 — Agent sessions live in the daemon with an acked event log.**
  Chosen: C11. Rejected: agents surviving a daemon restart through a
  separate supervisor per agent — a second resident process kind for a case
  (daemon crash) that should not happen. Tradeoff: a daemon crash or upgrade
  ends agent sessions; their transcripts on the Mac resume with
  `session/load` (FR-50).
- **D18 — The server trash is per filesystem, always a rename (gate:
  decided 2026-12-05 — changed by the user from the proposal).** Chosen: on
  the server, `Files.Trash` (`desktop/files_ops.go:402-458`, moved to
  `local/trash.go`) keeps its signature, gesture, confirmation and refusals
  (the folder itself, `cleanRel`), with a per-volume destination
  (`local.Options.PerVolumeTrash`, set only by the daemon; the Mac keeps
  `~/.Trash` and today's behaviour, NFR-15):
  - **Which trash.** `Lstat` the item and `Stat` `~/.orch/trash` (created
    0700). Same `st_dev`: the item is renamed into `~/.orch/trash/`.
    Otherwise into `<volume root>/.orch-trash/<uid>/`, after the XDG
    trash's per-volume `.Trash-$uid` (`<uid>` is the numeric uid).
  - **Finding the volume root** (`st_dev` walk-up): from the item's parent
    directory, step to `..` while the parent's `st_dev` equals the item's;
    the last directory with that `st_dev` is the mount point (`/` ends the
    walk). No `/proc/mounts` parsing, the same on Linux and macOS.
  - **Creating it safely.** `<root>/.orch-trash` is shared by every user of
    the volume, so it is created `01777` (sticky, like `/tmp`) when missing;
    `<uid>/` inside it is created `0700`. Before use, `Lstat` checks that
    `.orch-trash` is a real directory (not a symlink), owned by root or by
    the uid, and sticky when its group or others may write to it, and that
    `<uid>/` is a real directory owned by the uid with mode `0700`; anything
    else is refused. *Tightened 2026-12-22 (#818):* before, any sticky
    world-writable `.orch-trash` was accepted, but a directory's owner can
    rename and remove what is in it whatever the sticky bit says. So on a
    volume several people delete from, the first one's `.orch-trash` refuses
    the others until root owns it
    (`sudo chown -h root <volume root>/.orch-trash`); that refusal has its own
    code, `trash.volume_other_owner {volume}`, whose text says so.
  - **Out of git.** The volume root can be a repository itself (a container's
    `/workspace`, a data disk), so `<uid>/` gets a `.gitignore` with `*` when
    it has none (`O_EXCL`, never through a link): a discarded `secret.env`
    does not come back as an untracked file or into `git add -A`. It is there
    before a name is chosen, so a user's `.gitignore` is numbered, and it has
    no index line, so `Trashed` never lists it.
  - **Always a rename.** `rename(2)` within one filesystem, never a copy, so
    the item is either still in place or whole in the trash. Names taken in
    the destination get " (1)", " (2)"… as today. An item that is itself a
    mount point is refused, and so is the trash itself, anything in it and
    any folder that holds it (`~/.orch` can be an added folder).
  - **Never over anything.** One lock per process covers the volume checks,
    the free name and the rename. Against other processes the rename does not
    replace (`RENAME_NOREPLACE` on Linux, `RENAME_EXCL` on macOS): a name
    taken meanwhile stays and the next one is tried. A filesystem without the
    flag gets a plain rename into a directory just made for that item,
    `item-<random>/<name>`, where there is nothing to replace. The Mac's
    `~/.Trash` moves the same way.
  - **Refusal.** When the volume root is not writable by the user (or the
    checks above fail, or `rename` still answers `EXDEV`, as across two bind
    mounts of one device), nothing moves and the coded
    `trash.volume_not_writable {volume}` says to delete the item from a
    terminal on the server.
  - **Index.** Every move appends `{from, to, volume, dev, at}` (absolute
    original path, absolute trash location) to `~/.orch/trash/index.jsonl`,
    written before the rename and marked done after it, so listing and
    restoring find items on every volume from one file; a done mark that
    cannot be written is logged by the daemon, not returned, since the item
    did move; a restore is a
    rename back from `to` to `from` (by hand with `mv` in this release; an
    IDE restore is a later candidate). A line whose `to` no longer exists is
    skipped when listing. The index exists before a name is chosen, so an
    item called `index.jsonl` is numbered like any taken name.
  - **On the wire** (#818). `files.Trash {root, rel}` and `files.Trashed`,
    from the daemon's local host; *Discard* of an untracked file in Source
    Control goes the same way. No capability is negotiated: a daemon of
    another build answers only the frozen control set (C3), so a connected
    server always serves its trash.
  Rejected: (a) copy-then-delete across filesystems — a big folder copied for
  minutes before anything is removed, a half-copied trash if it fails; (b)
  refusing every other filesystem (the proposal) — projects on a separate
  `/srv` disk, common on servers, could not delete from the tree. Tradeoff:
  orch writes one directory outside `~/.orch` per volume it deletes on,
  `<volume root>/.orch-trash/` — NFR-12 now names it.
- **D19 — `github.com/creack/pty` joins the root module (gate: decided
  2026-12-05 — accepted; this is the user-approved new dependency
  `CLAUDE.md` *Stack* requires, to be cited in the F5.1 PR).** Chosen: the
  version the desktop already uses (`desktop/go.mod:7`, v1.1.24; no cgo), now
  required by `internal/workspace/local`. Rejected: our own `openpty` over
  `golang.org/x/sys/unix` — per-OS ioctl code to maintain for four targets.
  Tradeoff: one more direct dependency in `go.mod`. `golang.org/x/sys`
  becomes direct (peer credentials); it is already in the module graph.
- **D20 — The agent's directory goes through admission on both sides.**
  Chosen: `Agents.Open/IDs/List(dir)` call `admit(dir)` locally too (rule
  *agents included*). Rejected: checking only on the server — two rules for
  one service. Tradeoff: a local chat on a folder that is not added is now
  refused; the page only offers added folders, so nothing visible changes
  (*PRD tension*).
- **D21 — Remote terminal and chat tabs are saved and restored.** Chosen:
  `remoteTabs` in `desktop.json`; on launch they reopen and attach from
  offset 0 into a new view. Needed by FR-16's "app quit for 30 s and
  relaunched" (1 to 60 exactly once). Rejected: relying on FR-18's list —
  the person would reattach by hand. Local tabs are still not restored
  (NFR-15).
- **D22 — `PATH` on the server comes from the login shell, with `current`
  first.** Chosen: the daemon probes `$SHELL -l -c` once at start (the
  desktop's own boot probe, `desktop/watch.go:141-191`, moved to
  `local/envprobe.go`) because a non-interactive ssh command gets a minimal
  `PATH` (agents, `node`, `git` would not be found), and prepends
  `~/.orch/bin/current`. Rejected: writing to `~/.profile` or `~/.bashrc` —
  NFR-12 and FR-43 forbid it. Tradeoff: a login profile that assigns `PATH`
  outright (rather than appending) drops our entry inside terminals (*Risks*).
  The locale (`LANG`, `LANGUAGE`, `LC_*`) comes from the same probe (#817):
  the shell runs without the inherited `LC_ALL`, which no system sets for a
  login, and the terminals get the locale its environment then holds; the
  rest of the inherited locale reaches it, since PAM's `/etc/default/locale`
  arrives that way. A probe that fails leaves the inherited locale without
  `LC_ALL`.
- **D23 — Offline: views read-only, editor buffers kept and locked.**
  Chosen: while a server is not connected its editor tabs keep their text
  and turn read-only, every action is refused with `remote.offline`, the
  file tree and project lists show the last data with a badge (FR-33,
  FR-34). Rejected: editing offline and saving later — the PRD's NFR-7 says
  typing never waits, not that it continues offline, and a buffer edited
  against a file that changed meanwhile is what FR-23's conflict check is
  for; keeping it simple keeps one state machine.

### Assumptions (no alternative worth a decision)

- Server minimums are Go 1.25's: Linux kernel 3.2 or later, macOS 12 or
  later. The Mac needs OpenSSH ≥ 8.4 for `SSH_ASKPASS_REQUIRE`; macOS 12,
  the app's own minimum (`-mmacosx-version-min=12.0`,
  `desktop/build/darwin/Taskfile.yml:57`), ships 8.6.
- The server needs a POSIX `sh`, `uname`, `mkdir`, `cat`, `mv`, `chmod`,
  `ln`, `wc`; `gunzip`, `mktemp`, `sha256sum`/`shasum` are used when present
  (NFR-13).
- One Mac at a time (PRD): two Macs on different app versions each ask to
  end the other's sessions on connect; not designed for.
- The critical-release gate of `orch run` (`internal/cli/upgrade.go:57-98`)
  applies to runs the daemon starts; its refusal reaches the page as the
  run's error, telling the person to update the app.

## Risks

- **logind kills the daemon at logout** (`KillUserProcesses=yes` on some
  distributions), so FR-3/FR-16 fail there. *Mitigation:* `Setsid` survives
  sshd's hang-up but not logind; the daemon reports
  `loginctl show-user $USER -p Linger`/`KillUserProcesses` in `host.info`
  and the page tells the person to run `loginctl enable-linger` once
  (`remote.linger_needed`, PRD *Assumptions*; detection in F5.3, the notice
  in F5.8). macOS
  servers are checked in the NFR-13 platform matrix.
- **Notarization of a bundle that contains Mach-O server binaries.**
  *Mitigation:* they ship gzipped (data, not executables); if the notary
  inspects them anyway, `desktop/scripts/sign-macos.sh` signs the darwin ones
  before compression (a F5.6 check on the first signed build).
- **A login profile resets `PATH`** and `orch` is not found in a remote
  terminal (FR-43). *Mitigation:* the terminal also gets `ORCH_BIN`; the
  connect check warns when `command -v orch` in a login shell is not
  `~/.orch/bin/current`; documented in `desktop/README.md`.
- **Framing bugs** (a lost credit stalls a terminal; a fragment
  mis-assembled). *Mitigation:* the wire package has property tests (random
  interleavings, random fragment sizes), a fuzz test of the frame reader,
  and a deadlock test with zero-credit channels next to a live one.
- **The big move breaks local behaviour** (NFR-15). *Mitigation:* each
  move package moves tests with the code verbatim, keeps the desktop's own
  tests passing unchanged, and the arch 001 acceptance checks are re-run per
  phase; moves are per service, so a regression is bisectable to one
  package.
- **ssh output differs across OpenSSH versions or locales.** *Mitigation:*
  ssh runs with no locale variable (C locale, nothing for `SendEnv` to
  forward); fixtures from the versions on the Mac matrix; an unclassified
  failure shows its stderr (`ssh.failed {detail}`) rather than a wrong reason.
- **Confinement gaps on the server.** *Mitigation:* NFR-5's raw-RPC suite
  (F6.6) bypasses the desktop entirely, replaying every PRD 001 FR-4 case,
  a symlink out, `fs.browse` returning no files, and a terminal and an agent
  started outside the folders; run on Linux in root CI and on macOS in the
  desktop job. Since #815 (2026-12-17) it first syncs `/`, home, an
  ancestor of home, system roots and links to `/` and home
  (`daemon/confine_broad_test.go`), so the suite no longer passes only
  because no client asked for a broad folder.
- **Command injection through the destination.** *Mitigation:* C7's
  validation and argv; table tests with `-oProxyCommand=…`, spaces, `;`,
  newlines, `$(…)`; the remote command is a constant whose only variable is
  the validated install key.
- **Bindings drift** (discovery §8.2). *Mitigation:* only skeletons change
  bound signatures or move bound types, and they commit the regenerated
  bindings and `src/models.ts`.

### PRD tension

1. **NFR-12 "at most two installed versions"** vs D9: a version a running
   `orch run` still uses is kept, so three can exist until it ends.
   *Resolved at the design gate (2026-12-05):* NFR-12 now reads "at most two
   installed versions, plus any version a running process still uses".
2. **FR-52 across filesystems** (D18). *Resolved at the design gate
   (2026-12-05):* the user chose a per-volume trash (`<volume
   root>/.orch-trash/<uid>/`, rename only) over the proposed refusal; FR-52
   and NFR-12 (which now names that directory as the one footprint outside
   `~/.orch/`) were updated to match.
3. **NFR-15 vs the rule *agents included*** (D20): a local chat's folder is
   now checked; invisible in the page, but local behaviour does change in
   code.
4. **NFR-13 "needs nothing installed beforehand"** holds for the install;
   agents launched as `npx -y <pkg>` (`internal/acp/agents.go:50-90`) need
   Node and internet on the server — FR-45 reports it, as the PRD's
   non-goals allow.
5. **"The desktop app's version"** is `dev` in packaged builds today; C8
   makes the build stamp it, and the install key compares bytes, not the
   string.

Nothing in the PRD was found unbuildable.

## Requirement coverage

| Requirement | Component(s) |
| --- | --- |
| FR-1 | C9 `Servers.Add`, `desktop.json` `servers`; ssh reads `~/.ssh` (C7) |
| FR-2 | C9 `Servers.Remove`, C12 confirmation; no server call (C4 registry untouched) |
| FR-3 | C9 `Disconnect`, C4 daemon + sessions independent of `attach`; logind/linger detection in `host.info` (*Risks*) |
| FR-4 | C6 states, C9 `server` events, C12 `HostBadge` everywhere |
| FR-5 | C6 reconnect/backoff, `RetryNow`/`StopRetrying` |
| FR-6 | C7 classifier + install errors, coded messages |
| FR-7 | C7 system ssh, user config (D7) |
| FR-8 | C7 askpass (D8), C12 approving step for Tailscale check mode |
| FR-9 | C7 `StrictHostKeyChecking=yes`, `UpdateHostKeys=no`, classifier |
| FR-10 | C7 install, C8 binaries, progress events |
| FR-11 | C7 probe and platform check |
| FR-12 | C7 probe+attach finds the key, C8 install key |
| FR-13 | C7 temp dir + `rename`, C4 GC |
| FR-14 | C3 frozen `HELLO`/`daemon.shutdown`, C9 `AnswerUpgrade`, C12 dialog; runs untouched (C10, D9) |
| FR-15 | C2 terminals (login shell, home), C9 `OpenHome`, C12 tab label |
| FR-16 | C5 ring + offsets, C6 reattach, D21 restored tabs |
| FR-17 | C5 gap, C12 marker |
| FR-18 | C4 `sessions.list/end`, C9 `Sessions`/`EndSession`, C12 list |
| FR-19 | `Terminals.Close` → hang-up on the server |
| FR-20 | `TermExit` reasons, C4 boot id / daemon restart detection |
| FR-21 | C6 offline write refused and dropped, C12 notice |
| FR-22 | `fs.browse`, C9 `Browse`/`AddFolder`, C4 `folders.sync`, C12 picker |
| FR-23 | C2 `Files.Write` conflict check on the server |
| FR-24 | page polling unchanged through the router (§3.7.4) |
| FR-25 | C2 `Search` on the server, `search.batch` streaming, C12 scope label |
| FR-26 | C2 `Git` on the server (allow-list unchanged, server's git identity) |
| FR-27 | C12 file menu: Reveal/Open With not offered for remote roots |
| FR-28 | C9 upload, `upload.*`, 100 MiB cap |
| FR-29 | C2 `admit` on the server, C4 registry (NFR-5 suite) |
| FR-30 | `files.worktree_gone`/`remote.not_a_folder` from the server; editor keeps text (`src/editor.ts` docReducer) |
| FR-31 | D2 qualified roots, C12 `hostLabel`/`modelUri`, tab keys |
| FR-32 | C6 per-server connection and deadlines, C12 `allSettled` |
| FR-33 | C10 bridge offline cache, C12 `canAct`, D23 |
| FR-34 | D23 buffers kept; save after reconnect through FR-23's check |
| FR-35 | C10 bridge + daemon portfolio, C12 `projectBase`, labels |
| FR-36 | C10 `run.start`, lock refusal |
| FR-37 | C10 detached run, `run.attach` file tail, events via bridge |
| FR-38 | C10 `run.stop` via run-lock pid; dashboard run state |
| FR-39 | C2 worktrees/`admit` on the server, terminals in a worktree (C5) |
| FR-40 | C2 task diff on the server |
| FR-41 | C10 bridge with loopback stamping into the operator gate |
| FR-42 | C10 `orch.init` |
| FR-43 | D22 `~/.orch/bin/current` on PATH of terminals, agents, runs |
| FR-44 | C11 agents on the server, `ConnectedAgents` there |
| FR-45 | C11 `agent.not_logged_in`/`not_installed`, open-terminal offer |
| FR-46 | C11 session in the daemon, C5 log, reattach |
| FR-47 | C11 `Session.ask` waits; pending re-sent on attach |
| FR-48 | C11 mentions resolved through `admit` on the server |
| FR-49 | `Terminals.OpenAgent` on a remote root (C2 terminals) |
| FR-50 | C11 transcript with server and session; resume or offline message |
| FR-51 | C11 `orch mcp` from `current` with `ORCH_PROJECT_ROOT` |
| FR-52 | D18 per-volume server trash (`~/.orch/trash`, `<volume root>/.orch-trash/<uid>`, `index.jsonl`), C12 same gesture |
| NFR-1 | C7: every byte through the ssh session; no other transport |
| NFR-2 | C4 unix socket 0600 in a 0700 dir, peer-uid check, client token (*Clients*), no TCP; bridge (C10) |
| NFR-3 | C7 `-a -x ForwardAgent=no`, askpass outside the app, ControlPath outside `~/.ssh`, nothing stored |
| NFR-4 | C7 strict checking, classifier tests for both cases |
| NFR-5 | C2 `admit` in the daemon, C4 registry, raw-RPC suite (F6.6, F8.2) |
| NFR-6 | C4/C10: orch.db opened only by the daemon's portfolio and `orch run` |
| NFR-7 | C3 priorities and 16 KiB frames, deflate, C2 caps unchanged, C12 editor local |
| NFR-8 | C3 ping 5 s/15 s, C7 ServerAlive, C6 reattach after `HELLO` |
| NFR-9 | C8 gzip (~8 MB per platform), C7 progress every 500 ms |
| NFR-10 | C3 credits, C5 ring/log/batcher with caps |
| NFR-11 | C10 ETag/304, C3 ping only |
| NFR-12 | Data model (everything under `~/.orch` but the per-volume trash of D18), C4 idle exit, GC keeping in-use versions (D9, D11), no rc edits (D22) |
| NFR-13 | C8 static builds of the release matrix, no internet needed; platform matrix in CI (F5.6) |
| NFR-14 | C6 per-server connections and deadlines, C12 `allSettled` |
| NFR-15 | D4, moves with tests, local paths unchanged |
| NFR-16 | coded messages + `src/i18n/parts/remote.ts`; the existing typecheck |

## Work breakdown

Phases start at F5: `specs/` holds F1–F4 (`specs/f1-task-worktrees.md` …
`specs/f4-task-diff.md`). Root packages run `make test` and `make lint`;
desktop packages `cd desktop && CGO_ENABLED=0 go test -tags purego ./...`
and `cd desktop/frontend && pnpm typecheck && pnpm test`
(`.github/workflows/desktop.yml:40-44`). Shared files of a phase belong to
its skeleton: `go.mod`/`go.sum`, `internal/workspace/workspace.go`, the
`types_*.go` it introduces, `wire/methods.go`, `daemon/handlers.go`,
`desktop/main.go`, bound signatures and `desktop/frontend/bindings/`,
`desktop/settings.go`, `src/App.tsx`, `src/tabs.ts`, `src/models.ts`,
`src/i18n/{en,es,pt}.ts`. Each skeleton declares as stubs the per-service
files its later packages fill (`daemon/handlers_<svc>.go`,
`remote/<svc>.go`), as F3.1 and F4.1 did, and wires them in
`local/host.go` and `remote/client.go`. Each skeleton also writes the en/es/pt
copy of every coded message its phase introduces (*Interfaces*), so the later
packages return those codes without editing the i18n part for them. Each
skeleton depends on the previous phase's last packages.

### F5 — Connect and a remote terminal (M1: FR-1..FR-21, FR-43; NFR-1..NFR-4, NFR-8..NFR-10, NFR-12, NFR-13, NFR-16)

- **F5.1 — skeleton**: `go.mod` gains `creack/pty` (D19); `workspace.go`
  with `Host`, `Terminals` and the other parts declared; `coded.go` moved
  (desktop aliases), `roots.go`, `types_term.go`; `wire` with frames, a FIFO
  writer, calls, streams and the frozen `HELLO`; `daemon` serving a socket
  path it is given, with the handler table, the session registry's interface
  (`Register`, `Get`, `List`, `End`, in-memory) and `handlers_term.go` (open,
  write, close on a PTY); `attach` bridging to an existing socket;
  `local/host.go` (`New(Options)`) and `local/terminals.go` moved from
  `desktop/terminal.go` (the desktop's local terminals now go through it);
  `remote` client with `Terminals`;
  `sshx.Dialer` with an in-process pipe dialer for tests; hidden `orch
  workspace serve|attach` and its row in `docs/CLI.md`; `Servers` with every
  bound method declared (List, Add, Remove, Connect, Disconnect real; the rest
  stubs), `Terminals.OpenHome/Attach/Detach` declared; router; settings
  fields; askpass hook in `main` calling a stub; bindings regenerated;
  `hosts.ts`, `servers.ts` (reducer skeleton), a bare *Servers* section that
  adds a server, connects and opens a home terminal; i18n part `remote.ts`.
  One test crosses everything: `Servers.Connect` over the pipe dialer to an
  in-process daemon on a temp `HOME`, `Terminals.OpenHome`, `echo hi`, the
  `terminal` event arrives. Files/dirs: `go.mod`, `go.sum`,
  `internal/workspace/workspace.go`, `internal/workspace/coded.go`,
  `internal/workspace/coded_test.go`, `internal/workspace/roots.go`,
  `internal/workspace/roots_test.go`, `internal/workspace/types_term.go`,
  `internal/workspace/arch_test.go`, `internal/workspace/wire/`,
  `internal/workspace/daemon/serve.go`, `internal/workspace/daemon/attach.go`,
  `internal/workspace/daemon/handlers.go`,
  `internal/workspace/daemon/handlers_term.go`,
  `internal/workspace/daemon/daemon_test.go`,
  `internal/workspace/local/host.go`, `internal/workspace/local/terminals.go`,
  `internal/workspace/local/terminals_test.go`,
  `internal/workspace/remote/client.go`, `internal/workspace/remote/term.go`,
  `internal/workspace/sshx/dial.go`, `internal/cli/workspace.go`,
  `internal/cli/root.go`, `internal/cli/testdata/script/workspace.txtar`,
  `docs/CLI.md`, `desktop/coded.go`, `desktop/terminal.go`,
  `desktop/terminal_test.go`, `desktop/router.go`, `desktop/router_test.go`,
  `desktop/servers.go`, `desktop/servers_test.go`, `desktop/askpass.go`,
  `desktop/settings.go`, `desktop/projects.go`, `desktop/main.go`,
  `desktop/frontend/bindings/`, `desktop/frontend/src/hosts.ts`,
  `desktop/frontend/src/hosts.test.ts`, `desktop/frontend/src/servers.ts`,
  `desktop/frontend/src/servers.test.ts`,
  `desktop/frontend/src/shell/Servers.tsx`,
  `desktop/frontend/src/shell/Sidebar.tsx`,
  `desktop/frontend/src/shell/Terminal.tsx`, `desktop/frontend/src/App.tsx`,
  `desktop/frontend/src/i18n/parts/remote.ts`,
  `desktop/frontend/src/i18n/en.ts`, `desktop/frontend/src/i18n/es.ts`,
  `desktop/frontend/src/i18n/pt.ts`. Depends on: — (F4 is done).
- **F5.2 — wire: fairness, flow control, fragments** (NFR-7, NFR-8,
  NFR-10): the three queues, 16 KiB fragments and reassembly, deflate, the
  32 MiB and 64-call caps, credit enforcement, ping/pong and the 15 s dead
  link, `$/cancel`, `GOAWAY`; property and fuzz tests, a scheduling test
  that an interactive frame follows at most one bulk frame, a zero-credit
  channel beside a live one. Files/dirs: `internal/workspace/wire/`.
  Depends on: F5.1.
- **F5.3 — daemon lifecycle** (FR-3, FR-14 server side, FR-18, FR-20,
  NFR-2, NFR-12): flock, socket dir and perms, the 100-byte fallback, peer
  uid, detached start from `attach` with the 5 s wait, log rotation, idle
  exit with an injected clock, the session registry (`sessions.list/end`),
  boot id and restart detection, `daemon.shutdown`, the version-mismatch
  mode, version GC, the logind check (Linux: `loginctl show-user` for
  `Linger=no` with `KillUserProcesses=yes` in `logind.conf`, reported in
  `host.info` so the page shows `remote.linger_needed` with `loginctl
  enable-linger`; the parsing behind a seam, tested on captured outputs);
  testscript for `serve`/`attach` on a temp `HOME`.
  Files/dirs: `internal/workspace/daemon/serve.go`,
  `internal/workspace/daemon/attach.go`, `internal/workspace/daemon/lock.go`,
  `internal/workspace/daemon/sessions.go`, `internal/workspace/daemon/gc.go`,
  `internal/workspace/daemon/lifecycle_test.go`, `internal/cli/workspace.go`,
  `internal/cli/testdata/script/workspace.txtar`. Depends on: F5.1.
- **F5.4 — terminals on the server** (FR-15..FR-17, FR-19, FR-20, FR-43,
  NFR-10): `stream` ring, batcher with an injected clock; terminals drain
  into the ring, `term.attach` from an offset with gap, `term.exit` with code
  and reason, login shell, `TERM`, the env probe moved from `watch.go` and
  `~/.orch/bin/current` first on `PATH`; the desktop's local terminal events
  batched. Tests: reattach after a dropped connection shows each line once;
  `seq 1 5000000` detached ends in a gap and the last line; `exit 3`.
  Files/dirs: `internal/workspace/stream/`,
  `internal/workspace/local/terminals.go`,
  `internal/workspace/local/terminals_test.go`,
  `internal/workspace/local/envprobe.go`,
  `internal/workspace/local/envprobe_test.go`,
  `internal/workspace/daemon/handlers_term.go`, `desktop/watch.go`.
  Depends on: F5.1.
- **F5.5 — ssh transport** (FR-6..FR-9, NFR-1, NFR-3, NFR-4): argv builder
  and destination validation, `ControlPath` choice, classifier with real
  stderr fixtures, Tailscale check-mode URL, askpass environment and the
  desktop's askpass mode (`osascript` argv, never a script string), the
  injection table test; the `ssh` dialer (runs the argv with that
  environment and classifies its exit) and the `exec` dialer of the
  *Testing strategy*. Files/dirs: `internal/workspace/sshx/ssh.go`,
  `internal/workspace/sshx/ssh_test.go`, `internal/workspace/sshx/exec.go`,
  `internal/workspace/sshx/argv.go`,
  `internal/workspace/sshx/argv_test.go`,
  `internal/workspace/sshx/classify.go`,
  `internal/workspace/sshx/classify_test.go`,
  `internal/workspace/sshx/testdata/`, `internal/workspace/sshx/askpass.go`,
  `desktop/askpass.go`, `desktop/askpass_test.go`. Depends on: F5.1.
- **F5.6 — bootstrap, install and the server binaries** (FR-10..FR-13,
  NFR-9, NFR-12, NFR-13): probe and install scripts as constants, run in
  tests with the local `sh` against a temp `HOME` (interrupted stdin, full
  disk simulated by a read-only dir, `noexec` by a non-executable file,
  unsupported `uname`); install key; `current` flip; `serverbin.go`; the
  Taskfile tasks that stamp the version and build the four gzipped binaries
  into the bundle; CI builds them and runs `go test ./internal/workspace/...`
  on the macOS runner (darwin server side) and `GOOS=linux go vet` for the
  desktop; `orch upgrade` refuses `~/.orch/bin/`. Files/dirs:
  `internal/workspace/sshx/bootstrap.go`,
  `internal/workspace/sshx/bootstrap_test.go`, `desktop/serverbin.go`,
  `desktop/serverbin_test.go`, `desktop/Taskfile.yml`,
  `desktop/build/darwin/Taskfile.yml`, `desktop/scripts/sign-macos.sh`,
  `.github/workflows/desktop.yml`, `internal/update/install.go`,
  `internal/update/install_test.go`, `internal/cli/upgrade.go`,
  `internal/cli/upgrade_test.go`. Depends on: F5.1.
- **F5.7 — connection lifecycle** (FR-2..FR-5, FR-14, FR-18, FR-21,
  NFR-8): the state machine (dial → probe → install → attach), progress,
  backoff with an injected clock, retry/stop, reattach of every stream after
  `HELLO`, offline input dropped, the upgrade question and answer, session
  list and end, remove/rename, `remoteTabs`; tests over the pipe dialer
  with a link that the test cuts and restores. Files/dirs:
  `internal/workspace/remote/state.go`,
  `internal/workspace/remote/state_test.go`,
  `internal/workspace/remote/client.go`, `desktop/servers.go`,
  `desktop/servers_test.go`, `internal/workspace/remote/ssh_e2e_test.go`
  (the optional `ORCH_E2E_SSH` test of the *Testing strategy*). Depends on:
  F5.2, F5.3, F5.4, F5.5, F5.6.
- **F5.8 — servers in the shell** (FR-1..FR-5, FR-14, FR-17, FR-18, FR-20,
  FR-21, NFR-16): the *Servers* section complete (add with display name,
  rename, remove with confirmation, connect/disconnect, badge with step,
  progress and last contact, approve URL, *Retry now*/*Stop*), the upgrade
  dialog listing sessions, the session list with Attach/End, terminal tab
  label, gap marker, exit reason, offline notice, restored tabs, the
  `loginctl enable-linger` notice on the server's entry, copy in
  en/es/pt, `desktop/README.md` section. Files/dirs:
  `desktop/frontend/src/servers.ts`, `desktop/frontend/src/servers.test.ts`,
  `desktop/frontend/src/remoteTabs.ts`,
  `desktop/frontend/src/remoteTabs.test.ts`,
  `desktop/frontend/src/shell/Servers.tsx`,
  `desktop/frontend/src/shell/Servers.test.tsx`,
  `desktop/frontend/src/shell/ServerDialog.tsx`,
  `desktop/frontend/src/shell/HostBadge.tsx`,
  `desktop/frontend/src/shell/RemoteSessions.tsx`,
  `desktop/frontend/src/shell/UpgradeConfirm.tsx`,
  `desktop/frontend/src/shell/Terminal.tsx`,
  `desktop/frontend/src/i18n/parts/remote.ts`, `desktop/README.md`.
  Depends on: F5.1.

In F5, F5.2–F5.6 and F5.8 run in parallel after F5.1; F5.7 waits for
F5.2–F5.6.

### F6 — Remote folders (M2: FR-22..FR-34, FR-52; NFR-5, NFR-7, NFR-14, NFR-15)

- **F6.1 — skeleton**: `Files`, `Git`, `Search` parts of the seam;
  `types_files.go`, `types_git.go`, `types_search.go` moved from the
  desktop with aliases left behind (D3); the admission core moved
  (`local/admit.go`, `local/worktrees.go` from `files.go:499-558` and
  `worktrees.go`) with `Options.Roots`; the daemon's folder registry and
  `folders.sync`, `fs.browse`; stubs `handlers_files.go`,
  `handlers_git.go`, `handlers_search.go`, `handlers_upload.go` and
  `remote/files.go`, `remote/git.go`, `remote/search.go`,
  `remote/upload.go`, with `files.List`/`files.Read` real end to end; the
  router for folders; `Servers.Browse/AddFolder/RemoveFolder` real;
  `remoteFolders` in settings; bindings regenerated; `src/models.ts` and the
  37 import rewrites; remote folders listed in the window with their host
  label. Test: add `/srv/app` (a temp dir) on the in-process daemon, list and
  read a file through `Files.List`/`Files.Read` with its qualified root; a
  path outside it refused with `files.not_added`. Files/dirs:
  `internal/workspace/workspace.go`, `internal/workspace/types_files.go`,
  `internal/workspace/types_git.go`, `internal/workspace/types_search.go`,
  `internal/workspace/local/host.go`, `internal/workspace/remote/client.go`,
  `internal/workspace/local/admit.go`, `internal/workspace/local/worktrees.go`,
  `internal/workspace/local/worktrees_test.go`,
  `internal/workspace/local/terminals.go`, `desktop/terminal.go` and
  `internal/workspace/daemon/handlers_term.go` (a terminal's directory
  through the same `admit`),
  `internal/workspace/daemon/folders.go`,
  `internal/workspace/daemon/folders_test.go`,
  `internal/workspace/daemon/handlers.go`,
  `internal/workspace/daemon/handlers_files.go`,
  `internal/workspace/daemon/handlers_git.go`,
  `internal/workspace/daemon/handlers_search.go`,
  `internal/workspace/daemon/handlers_upload.go`,
  `internal/workspace/remote/files.go`, `internal/workspace/remote/git.go`,
  `internal/workspace/remote/search.go`, `internal/workspace/remote/upload.go`,
  `internal/workspace/wire/methods.go`, `desktop/files.go`,
  `desktop/worktrees.go`, `desktop/worktrees_test.go`, `desktop/git.go`,
  `desktop/search.go`, `desktop/taskdiff.go`, `desktop/router.go`,
  `desktop/servers.go`, `desktop/settings.go`, `desktop/frontend/bindings/`,
  `desktop/frontend/src/models.ts`, every `desktop/frontend/src/**` file that
  imports `…/desktop/models` (the import line only),
  `desktop/frontend/src/hosts.ts`, `desktop/frontend/src/App.tsx`,
  `desktop/frontend/src/shell/Sidebar.tsx`. Depends on: F5.7, F5.8.
- **F6.2 — files on the server** (FR-23, FR-24, FR-29, FR-30, NFR-15):
  `files.go`, `files_ops.go`, `gitinfo.go`, `FindMentions` moved to `local`
  with their tests; `TrashDir`; all Files methods through the daemon and the
  remote client; `remote.not_a_folder` when a folder vanished. Files/dirs:
  `internal/workspace/local/files.go`, `internal/workspace/local/files_ops.go`,
  `internal/workspace/local/gitinfo.go`, `internal/workspace/local/mentions.go`,
  `internal/workspace/local/files_test.go`,
  `internal/workspace/local/gitinfo_test.go`,
  `internal/workspace/daemon/handlers_files.go`,
  `internal/workspace/remote/files.go`, `desktop/files.go`,
  `desktop/files_ops.go`, `desktop/gitinfo.go`, `desktop/prompt.go`,
  `desktop/files_test.go`, `desktop/gitinfo_test.go`. Depends on: F6.1.
- **F6.3 — upload and the server trash** (FR-28, FR-52): `upload.*` with
  credit, temp name, rename on commit, cancel cleanup, the 100 MiB refusal
  before sending, progress events; `Files.Import` remote branch; the
  per-volume server trash of D18 — `~/.orch/trash` on the home filesystem,
  `<volume root>/.orch-trash/<uid>/` elsewhere, the `st_dev` walk-up, the
  `01777`/`0700` creation and ownership checks, rename only, the
  index written before and marked after the rename, `Trashed` listing,
  `trash.volume_not_writable`, `trash.volume_other_owner`. The device lookup is a seam (`statDev func(path
  string) (uint64, error)`), so tests build a second "volume" inside a temp
  dir without mounting anything. Tests: same filesystem → `~/.orch/trash`;
  other device → `<root>/.orch-trash/<uid>/` created with the right modes,
  the walk-up stopping at the device boundary and at `/`; an existing
  `.orch-trash` that is a symlink, or owned by neither root nor the uid →
  refused; a read-only volume root → `trash.volume_not_writable` and the
  item untouched; `EXDEV` from rename → the same refusal; name collisions;
  the index lists items on both volumes with their original paths and a
  `mv` back restores one; the project folder itself refused; on Linux CI an
  optional real second filesystem (`/dev/shm` when its device differs from
  the temp dir's), skipped otherwise. The Mac's trash unchanged (the moved
  local tests pass as they were). Files/dirs:
  `internal/workspace/local/upload.go`, `internal/workspace/local/upload_test.go`,
  `internal/workspace/local/trash.go`, `internal/workspace/local/trash_test.go`,
  `internal/workspace/local/trashvol.go`,
  `internal/workspace/local/trashvol_test.go`,
  `internal/workspace/daemon/handlers_upload.go`,
  `internal/workspace/remote/upload.go`, `desktop/upload.go`,
  `desktop/upload_test.go`. Depends on: F6.2.
- **F6.4 — git on the server** (FR-26, NFR-15): `git.go` and `taskdiff*.go`
  moved with their tests; Git through the daemon; the git tests' isolated
  `HOME` pattern (`desktop/git_test.go:259-270`) reused. Files/dirs:
  `internal/workspace/local/git.go`, `internal/workspace/local/git_test.go`,
  `internal/workspace/local/taskdiff.go`,
  `internal/workspace/local/taskdiff_list.go`,
  `internal/workspace/local/taskdiff_file.go`,
  `internal/workspace/local/taskdiff*_test.go`,
  `internal/workspace/daemon/handlers_git.go`,
  `internal/workspace/remote/git.go`, `desktop/git.go`, `desktop/git_test.go`,
  `desktop/taskdiff.go`, `desktop/taskdiff_list.go`,
  `desktop/taskdiff_file.go`, `desktop/taskdiff*_test.go`. Depends on: F6.1.
- **F6.5 — search on the server** (FR-25, NFR-7): `search.go`, `paths.go`,
  `grep*.go`, `snippet.go` moved; `search.paths` deflated in bulk;
  `search.start` streaming `search.batch` notifications re-emitted as
  `search` events; single-flight across hosts. Files/dirs:
  `internal/workspace/local/search.go`, `internal/workspace/local/paths.go`,
  `internal/workspace/local/grep.go`, `internal/workspace/local/grepwalk.go`,
  `internal/workspace/local/snippet.go`, their `_test.go` files,
  `internal/workspace/daemon/handlers_search.go`,
  `internal/workspace/remote/search.go`, `desktop/search.go`,
  `desktop/paths.go`, `desktop/grep.go`, `desktop/grepwalk.go`,
  `desktop/snippet.go`, their `_test.go` files. Depends on: F6.4.
- **F6.6 — confinement on the server** (FR-29, NFR-5): the raw-RPC suite
  against a loopback daemon, bypassing the desktop: every PRD 001 FR-4 case,
  a symlink out of a remote folder, a worktree of a project not in the
  registry, `fs.browse` returning no files, a terminal opened outside the
  folders. Files/dirs: `internal/workspace/daemon/confine_test.go`. Depends
  on: F6.2, F6.4, F6.5.
- **F6.7 — remote folders in the shell** (FR-22, FR-25 label, FR-27, FR-31,
  FR-52 gesture): the folder picker over `Servers.Browse` with a typed path,
  host labels on folders and file tabs, `modelUri` in the editor, the file
  menu without Reveal/Open With on remote roots and with the server trash,
  the quick open and search scope labels `devbox: /srv/app`, copy.
  Files/dirs: `desktop/frontend/src/shell/RemoteFolderPicker.tsx`,
  `desktop/frontend/src/shell/Files.tsx`,
  `desktop/frontend/src/shell/fileMenu.ts`,
  `desktop/frontend/src/shell/fileMenu.test.ts`,
  `desktop/frontend/src/shell/FileEditor.tsx`,
  `desktop/frontend/src/shell/QuickOpen.tsx`,
  `desktop/frontend/src/shell/SearchPanel.tsx`,
  `desktop/frontend/src/shell/TabBar.tsx`,
  `desktop/frontend/src/i18n/parts/remote.ts`. Depends on: F6.1.
- **F6.8 — offline and isolation** (FR-32..FR-34, NFR-14): `remoteGuard`
  (`canAct`) at every action site, editor read-only while offline with the
  buffer kept, last file tree and git status kept with the badge, a stalled
  server's calls bounded (a remote-client test with a link that stops
  answering while a second server and local calls proceed). Files/dirs:
  `desktop/frontend/src/servers.ts`, `desktop/frontend/src/servers.test.ts`,
  `desktop/frontend/src/editor.ts`, `desktop/frontend/src/editor.test.ts`,
  `desktop/frontend/src/gitStatus.ts`,
  `desktop/frontend/src/shell/SourceControl.tsx`,
  `desktop/frontend/src/shell/GitDiff.tsx`,
  `desktop/frontend/src/shell/Files.tsx`,
  `desktop/frontend/src/shell/QuickOpen.tsx`,
  `desktop/frontend/src/shell/SearchPanel.tsx`,
  `internal/workspace/remote/isolation_test.go`. Depends on: F6.7.

In F6, F6.2, F6.4 and F6.7 run in parallel after F6.1; F6.3 waits for F6.2,
F6.5 for F6.4, F6.6 for F6.2/F6.4/F6.5, F6.8 for F6.7.

### F7 — orch on the server (M3: FR-35..FR-42; NFR-6, NFR-11)

- **F7.1 — skeleton**: the `Orch` part and `types_orch.go`; `local/orch.go`
  with `HTTP` over the injected portfolio handler (the daemon reopens it on
  `folders.sync`); `handlers_orch.go` with `orch.http` real and
  `run.*` stubs in `handlers_runs.go` and the `orch.init` stub in
  `handlers_orch.go` (so F7.2 and F7.3 share no file); `remote/orch.go`;
  `desktop/bridge.go` (`/r/<sid>/…`, loopback stamping on the server side,
  ETag cache, offline GET) mounted in `assets`; `Projects.StartRun/StopRun/
  AttachRunOutput` declared; bindings; `api.ts` `projectBase` and `loadAll`
  merging servers with `allSettled`; the nine call sites switched. Test: a
  daemon on a temp `HOME` with `testdata/parity-project` copied in serves
  `/r/<sid>/api/portfolio` and `/r/<sid>/p/<id>/api/tasks` through the
  bridge; a second identical GET is a 304; with the link cut, the cached body
  with `X-Orch-Offline`; a POST answers 503 `remote.offline`. Files/dirs:
  `internal/workspace/workspace.go`, `internal/workspace/types_orch.go`,
  `internal/workspace/local/host.go`, `internal/workspace/remote/client.go`,
  `internal/workspace/local/orch.go`, `internal/workspace/local/orch_test.go`,
  `internal/workspace/daemon/handlers.go`,
  `internal/workspace/daemon/handlers_orch.go`,
  `internal/workspace/daemon/handlers_runs.go`,
  `internal/workspace/remote/orch.go`, `internal/workspace/wire/methods.go`,
  `internal/cli/workspace.go`, `desktop/bridge.go`, `desktop/bridge_test.go`,
  `desktop/runs.go`, `desktop/main.go`, `desktop/frontend/bindings/`,
  `desktop/frontend/src/api.ts`, `desktop/frontend/src/api.test.ts`,
  `desktop/frontend/src/taskApi.ts`, `desktop/frontend/src/testRuns.ts`,
  `desktop/frontend/src/shell/TestsView.tsx`,
  `desktop/frontend/src/shell/TaskActivity.tsx`,
  `desktop/frontend/src/shell/Home.tsx`,
  `desktop/frontend/src/shell/Delivery.tsx`,
  `desktop/frontend/src/shell/Usage.tsx`,
  `desktop/frontend/src/shell/ProjectPanels.tsx`. Depends on: F6.3, F6.6,
  F6.8.
- **F7.2 — runs on the server** (FR-36..FR-38, D9, D15): detached start
  with the login environment and `current` first on `PATH`, `run.json`, log
  rotation; refusal from the lock with pid and start; stop through the lock's
  pid with the start-time check and a second signal; `run.attach` by
  `FileTail`; the forward-compatible migrations test and its knowledge rule;
  the `remote.foreign_orch` notice of D9 (an `orch` on the login `PATH` that
  is not `~/.orch/bin/current` and reports another version), in
  `host.info`'s notices.
  Tests with the engine's fake provider (`internal/engine/fake.go`) so no
  agent runs. Files/dirs: `internal/workspace/local/runs.go`,
  `internal/workspace/local/runs_test.go`,
  `internal/workspace/daemon/handlers_runs.go`,
  `internal/workspace/remote/runs.go`, `desktop/runs.go`,
  `desktop/runs_test.go`, `internal/state/migrate_compat_test.go`,
  `.orch/knowledge/` (one new rule file), `internal/workspace/local/foreignorch.go`,
  `internal/workspace/local/foreignorch_test.go`,
  `internal/workspace/daemon/handlers.go` (`host.info`). Depends on: F7.1.
- **F7.3 — worktrees, task diff and init on the server** (FR-39, FR-40,
  FR-42): `orch.init` with the daemon's binary; returned roots qualified;
  real-git tests through the loopback daemon: a task worktree of a remote
  project opened, listed, read, its Source Control status, a terminal in it
  reattached; the task diff's list and sides; `Initialise orch` makes the
  folder a project. Files/dirs: `internal/workspace/local/init.go`,
  `internal/workspace/local/init_test.go`,
  `internal/workspace/remote/qualify.go`,
  `internal/workspace/remote/qualify_test.go`,
  `internal/workspace/daemon/remote_project_test.go`,
  `internal/workspace/daemon/handlers_orch.go` (`orch.init`), `desktop/init.go`,
  `desktop/init_test.go`, `desktop/frontend/src/worktrees.ts`,
  `desktop/frontend/src/worktrees.test.ts`,
  `desktop/frontend/src/shell/Worktrees.tsx`. Depends on: F7.1.
- **F7.4 — orch pages and runs in the shell** (FR-35..FR-38, FR-41, FR-33
  for projects): host labels on projects in the sidebar and home, the run
  panel (Start run, Stop run, Stop now, output with gap marker, running state
  for runs started elsewhere), offline marking of task lists and pages,
  operator actions refused offline, copy. Files/dirs:
  `desktop/frontend/src/runs.ts`, `desktop/frontend/src/runs.test.ts`,
  `desktop/frontend/src/shell/RunPanel.tsx`,
  `desktop/frontend/src/shell/Tasks.tsx`,
  `desktop/frontend/src/shell/TaskPage.tsx`,
  `desktop/frontend/src/i18n/parts/remote.ts`. Depends on: F7.1.
- **F7.5 — notifications, tray and idle traffic** (PRD *Assumptions*,
  NFR-11): `watch.go` reads each connected server's portfolio through the
  bridge, rows keyed by server; a deterministic idle test that counts the
  bytes on the wire for N poll cycles of a 100-task fixture project (a proxy
  for 5 KB/s over 5 minutes, no clock). Files/dirs: `desktop/watch.go`,
  `desktop/watch_test.go`, `desktop/idle_test.go`. Depends on: F7.1.

In F7, F7.2–F7.5 run in parallel after F7.1.

### F8 — Agents and chat on the server (M4: FR-44..FR-51; NFR-5 for agents, NFR-10 for agent updates)

- **F8.1 — skeleton**: the `Agents` part and `types_chat.go`; daemon
  `handlers_chat.go` with `agents.open`, `chat.send`, `chat.close` and
  `chat.attach` (no log yet: live events only) over an `internal/chat`
  session in the daemon registry; `remote/chat.go`; `ChatService` routes by
  the qualified folder, with `admit(dir)` on both sides (D20);
  `ChatService.Attach/Detach` declared; conversations saved with `server`
  and `session`; bindings; chat tabs get their host badge. Test: an ACP
  agent stub (the `fakeAgent` re-exec pattern of
  `internal/chat/chat_test.go:29`) on the in-process daemon answers a
  prompt; a `projectDir` outside the folders is refused locally and
  remotely. Files/dirs: `internal/workspace/workspace.go`,
  `internal/workspace/types_chat.go`,
  `internal/workspace/local/host.go`, `internal/workspace/remote/client.go`,
  `internal/workspace/local/chat.go` (a minimal local `Agents` the daemon
  serves; F8.2 moves the desktop's body into it),
  `internal/workspace/daemon/handlers.go`,
  `internal/workspace/daemon/handlers_chat.go`,
  `internal/workspace/remote/chat.go`, `internal/workspace/wire/methods.go`,
  `desktop/chat.go`, `desktop/chat_test.go`, `desktop/chat_store.go`,
  `desktop/frontend/bindings/`, `desktop/frontend/src/chat.ts`,
  `desktop/frontend/src/chatStore.ts`, `desktop/frontend/src/App.tsx`.
  Depends on: F7.2, F7.3, F7.4, F7.5.
- **F8.2 — agent sessions that outlive the connection** (FR-46, FR-47,
  NFR-5, NFR-10): `chat.go` and `prompt.go` moved to `local`, with
  `orchServer` moved unchanged into `local/mcp.go` and `configuredAgents`
  into `local/agents.go` (F8.4 and F8.3 change their bodies); the C5 `Log`
  with acks, the 10 MiB cap and gap events; attach replays the log, then
  state and pending permissions; a permission asked while detached is
  answered after reattach; the confinement suite extended to agents.
  Files/dirs: `internal/workspace/local/chat.go`,
  `internal/workspace/local/chat_test.go`, `internal/workspace/local/prompt.go`,
  `internal/workspace/local/mcp.go`, `internal/workspace/local/agents.go`,
  `internal/workspace/local/prompt_test.go`,
  `internal/workspace/stream/log.go`, `internal/workspace/stream/log_test.go`,
  `internal/workspace/daemon/handlers_chat.go`,
  `internal/workspace/daemon/confine_agents_test.go`,
  `internal/workspace/remote/chat.go`, `desktop/chat.go`, `desktop/prompt.go`,
  `desktop/prompt_test.go`. Depends on: F8.1.
- **F8.3 — agents found and logged in on the server** (FR-44, FR-45,
  FR-49): `agents.go` moved; `ConnectedAgents` and `Agents` per host; ACP
  `-32000` → `agent.not_logged_in` with the per-CLI command table;
  `agent.not_installed`; `Terminals.OpenAgent` on a remote root. Files/dirs:
  `internal/workspace/local/agents.go`,
  `internal/workspace/local/agents_test.go`, `internal/acp/client.go` (the
  auth error's code exposed), `internal/acp/client_test.go`,
  `desktop/agents.go`, `desktop/agents_test.go`, `desktop/terminal.go`,
  `desktop/terminal_test.go` (`OpenAgent` on a remote root). Depends on: F8.2.
- **F8.4 — mentions and orch tools on the server** (FR-48, FR-51):
  @-mentions resolved through `admit` on the server, `file://` URIs of server
  paths, `orch mcp` from `~/.orch/bin/current` with `ORCH_PROJECT_ROOT`;
  tests that a mention outside the folder is refused and that the MCP server
  lists the server project's tasks. Files/dirs:
  `internal/workspace/local/mcp.go`, `internal/workspace/local/mcp_test.go`,
  `internal/workspace/local/mentions_remote_test.go`. Depends on: F8.2.
- **F8.5 — remote chats in the shell** (FR-45, FR-46, FR-50): reattach on
  reconnect and on launch (restored chat tabs), pending permissions shown
  again, composer blocked offline, the resume-offline message, the
  not-logged-in message with *Open a terminal on <server>*, picker lists the
  server's agents, copy, `desktop/README.md`. Files/dirs:
  `desktop/frontend/src/chat.ts`, `desktop/frontend/src/chat.test.ts`,
  `desktop/frontend/src/chatStore.ts`,
  `desktop/frontend/src/chatStore.test.ts`,
  `desktop/frontend/src/shell/Thread.tsx`,
  `desktop/frontend/src/shell/AgentPicker.tsx`,
  `desktop/frontend/src/shell/composerUI.tsx`,
  `desktop/frontend/src/i18n/parts/remote.ts`, `desktop/README.md`.
  Depends on: F8.1.

In F8, F8.2 and F8.5 run in parallel after F8.1; F8.3 and F8.4 run in
parallel after F8.2.

### Testing strategy (all phases)

- **No real server in CI.** `sshx.Dialer` has three implementations: `ssh`
  (production), `exec` (runs `orch workspace attach --stdio` as a local
  process, for testscript and desktop integration tests) and `pipe`
  (in-process daemon over `net.Pipe`, for unit tests). The daemon runs on a
  `t.TempDir()` `HOME` with its socket inside it.
- **Wire**: property tests over random interleavings and fragment sizes, a
  fuzz target for the frame reader, scheduling asserted by order (never by
  time); a link the test cuts and restores to drive reconnects.
- **Terminals and agents**: real PTYs running `/bin/sh -c` scripts; the
  `fakeAgent` re-exec pattern of the `internal/acp` and `internal/chat`
  tests; batching and idle exit with injected
  clocks (rule *tests never sleep*).
- **Bootstrap**: the probe and install scripts executed with the local `sh`
  against a temp `HOME`, stdin cut at half, read-only and `noexec`
  directories, a fake `uname` first on `PATH` for unsupported platforms.
- **ssh**: argv goldens, the injection table, classifier fixtures captured
  from real OpenSSH.
- **CLI**: testscript `.txtar` for `orch workspace serve|attach`.
- **Frontend**: pure modules with Vitest (`hosts`, `servers`, `remoteTabs`,
  `runs`, `fileMenu`, `editor`) and jsdom component tests where the
  behaviour lives in a component (`Servers.test.tsx`).
- **Platforms**: root CI runs `internal/workspace/...` on Linux; the desktop
  macOS job runs it on darwin (F5.6). The NFR-13 four-platform check before
  a release is manual (install, terminal, edit, commit).
- **Optional e2e**: `ORCH_E2E_SSH=<host>` (e.g. `localhost` with sshd and a
  key in the agent) runs the real `ssh` dialer through connect, install, a
  terminal, a drop and reconnect; skipped when unset.
