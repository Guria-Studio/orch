---
type: prd
project_id: orch
version: 0.3
generated_by: orch-prd
generated_at: 2026-12-05
title: Remote workspace over SSH
---

# Remote workspace over SSH

## Problem

orch desktop (`desktop/`) is the IDE the operator develops in: agents do the
work in task worktrees, and the operator navigates, reviews and steers them
from the IDE (PRD 001). Today all of it runs on the Mac — files, git,
terminals, the agents, `orch run` and orch's state databases — against the
Mac's disk, `PATH` and `HOME` (`docs/arch/000-discovery.md` §3.7). Nothing in
`desktop/` is remote: there is no SSH client, no reattach, and a terminal or
an agent ends with the app (discovery §3.7.2, §3.7.3, §3.7.8).

That ties the work to the Mac's limits. Parallel agents compete for its CPU;
task worktrees, `node_modules` and build output fill its disk — a run stalled
on low disk on 2026-12-05; and the agents' logins live on the laptop, so a
run stops when the lid closes or the WiFi drops. In the user's words, "a
super important missing process is being able to connect to a server to work
on a server, using Tailscale or SSH."

So the operator either keeps everything on the Mac and lives with those
limits, or works on a server through a plain SSH session and loses the IDE —
quick open, search, Source Control, the task diff, the orch pages — and has
to keep the session alive by hand (tmux) for anything long-running.

## Users

- **The operator** — a single developer who owns one or more servers (a
  cloud VM, a box at home, a Mac mini) reachable by SSH, often over
  Tailscale. They want the agents, the runs and the code to live on the
  server, and the IDE on the Mac to be only the interface: open the laptop,
  see where the work is, steer it, close the laptop, and the work goes on.
  Today they either run everything on the Mac or work on the server in a
  terminal without the IDE.

## Goals

- **G1** — The operator connects the IDE to a server they can already reach
  with `ssh <host>` and gets a working remote workspace with no manual setup
  on the server: no install step, no port to open, no config file to write.
- **G2** — On a remote folder, everything PRD 001 gives a local folder works —
  file tree, editing, quick open, search, Source Control, task worktrees, the
  task diff — running on the server, with the same confinement.
- **G3** — Work on the server outlives the connection: terminals, agent
  sessions and `orch run` keep running when the Mac sleeps, loses its network
  or quits, and the IDE reattaches and shows what happened meanwhile, without
  losing the operator's unsaved edits.
- **G4** — The operator runs and steers orch on the server from the IDE: sees
  a remote project's tasks and runs live, starts and stops `orch run`, opens
  agent chats that run there with the server's own logins.
- **G5** — Going remote widens nothing: SSH is the only way in, no credential
  leaves the Mac or is stored by orch, no host key is accepted silently, and
  the server side enforces the same boundaries as the local side.
  *(Amended 2026-12-17, #815: on a server that boundary is the server's own,
  not only the folder list the Mac sends: the server refuses to register a
  folder too broad to confine anything, and starts a terminal in home only
  when asked for home by name. See FR-29 and NFR-5.)*

## Non-goals

- **Port forwarding and previews of the server's ports.** Forwarding a dev
  server's port to the Mac, the in-app browser framing a remote port, and the
  browser start page listing the server's listeners are a later milestone
  (*Milestones*, "Later"). In this release the in-app browser sees the Mac
  only.
- **Share (public tunnel) for a remote project.** It depends on finding the
  server's listeners, so it comes with the later milestone; when it does, it
  runs on the server (*Assumptions*).
- **A Tailscale-native transport** (tsnet, the Tailscale API). Tailscale works
  through SSH: a Tailscale IP or name, or Tailscale SSH (user decision 2).
- **Carrying the Mac's agent logins to the server.** Each agent CLI is logged
  in on the server once, by the operator, in a terminal (user decision 6).
- **Installing agent CLIs, git or other tools on the server.** The IDE
  installs orch only; it says what is missing (FR-45).
- **Windows, BSD and 32-bit servers**, and a Windows or Linux build of the
  desktop app. Servers are Linux and macOS on x86_64 and arm64 (user decision
  3); the app stays macOS.
- **Several people on one server.** One operator per OS user: each OS user
  has their own `~/.orch` (installed orch, daemon, sessions, trash), and
  nothing is designed to hold against another OS user's processes beyond the
  file permissions NFR-2 asks for. Several people on one server account, and
  sharing a session with someone else, are out of scope too (user decision 9).
- **The Usage panel and the Skills panel for the server.** They
  keep reading the Mac (*Assumptions*).
- **Reveal in Finder and Open With on remote files** (FR-27). Deleting does
  exist for remote folders, through a trash on the server (FR-52).
- **Running the IDE without a Mac** (a browser client, a mobile client).

## Functional requirements

### Servers and connecting

- **FR-1** — The person adds a server by giving an SSH host as they would
  type it after `ssh`: an alias from their `~/.ssh/config`, a host name or IP
  (a Tailscale one included), or `user@host`, optionally with a port, plus an
  optional display name. Several servers can be saved; each one is one
  connection. The list is kept on this Mac across relaunches. *Acceptance:*
  adding `devbox` (an alias in `~/.ssh/config`) and `me@100.64.0.7:2222`
  lists both by their display names; after quitting and relaunching both are
  still listed; `~/.ssh/` on the Mac is byte-for-byte unchanged.
- **FR-2** — The person can rename or remove a saved server. Removing one
  closes its folders, tabs and projects in the window after confirmation, and
  removes nothing from the server. *Acceptance:* removing `devbox` with two of
  its folders open asks first, then no `devbox` folder, tab or project remains
  in the window; on the server, `~/.orch/` and the project folders are
  unchanged and its running terminals are still running.
- **FR-3** — The person can connect to and disconnect from a saved server.
  Disconnecting ends nothing on the server: terminals, agent sessions and
  `orch run` keep running (FR-16, FR-46, FR-37). *Acceptance:* with a
  terminal running `sleep 600` on `devbox`, disconnecting shows the server as
  offline, and `ps` on the server (from another SSH session) still lists the
  `sleep`.
- **FR-4** — Each server's connection state is always visible wherever that
  server appears (its entry in the server list, and every folder, project and
  tab of it): **connecting** (with the step it is on, e.g. installing),
  **connected**, **reconnecting**, or **offline**, with the time of the last
  contact for the last two. *Acceptance:* during connect the entry reads
  connecting; once connected, connected; turning the Mac's WiFi off turns
  every `devbox` folder, project and tab to reconnecting within the time of
  NFR-8; after the person stops retrying, offline with the last-contact time.
- **FR-5** — After an unplanned drop (network loss, the Mac waking from
  sleep, the server's SSH restarting), the IDE reconnects by itself, with
  growing delays between attempts, and returns to connected when the server
  is reachable again. The person can retry now or stop retrying.
  *Acceptance:* WiFi off for 2 minutes, then on: the server becomes connected
  again within the time of NFR-8 with no action from the person; with WiFi
  off, *Retry now* makes an attempt at once; *Stop* leaves the server offline
  and makes no more attempts until the person connects.
- **FR-6** — A connection that fails says why, with a distinct message for
  each of: authentication refused; host key unknown (never seen before);
  host key changed (does not match `known_hosts`); host unreachable or timed
  out; host name does not resolve; server OS or architecture not supported
  (FR-11); orch could not be installed on the server (with the reason, e.g.
  no space left, home folder not writable). Each message says what to do
  next. *Acceptance:* each case, reproduced on a test server, shows its own
  message and none other; the host-key-unknown message names the command to
  run once in a terminal (`ssh <host>`) to review and accept the key.
- **FR-7** — The connection behaves as `ssh <host>` does in the person's
  terminal: it honours `~/.ssh/config` (host aliases, `HostName`, `User`,
  `Port`, `IdentityFile`, `ProxyJump`), keys held by the ssh-agent, and
  `known_hosts`, and works with Tailscale SSH. *Acceptance:* a host reachable
  only through a `ProxyJump` entry connects; a host whose key is only in the
  ssh-agent connects; a Tailscale SSH host with no key installed connects;
  for each, the same host refused by `ssh <host>` in a terminal is refused by
  the IDE too.
- **FR-8** — When the SSH login asks the person something — a password, a key
  passphrase, a second-factor code, or a Tailscale SSH check-mode approval —
  the IDE shows the question and passes the answer on; it never stores,
  logs or reuses the answer. *Acceptance:* a host with keyboard-interactive
  2FA connects after the person types the code; a later connection asks again;
  a search of every file orch writes on the Mac and the server for the code
  typed finds nothing.
- **FR-9** — An unknown or changed host key is never accepted by the IDE: the
  connection stops before anything is sent to the server, with the message of
  FR-6. *Acceptance:* connecting to a server not in `known_hosts` fails with
  host-key-unknown, nothing is written on the server, and `known_hosts` is
  unchanged; after `ssh <host>` in a terminal (accepting the key there),
  connecting from the IDE succeeds; after the server's host key is replaced,
  the IDE refuses with host-key-changed.

### orch on the server: install and upgrade

- **FR-10** — On connect, when the server has no orch installed by the IDE,
  or one of a different version than the desktop app's, the IDE installs its
  own version there with no step by the person, showing progress (what it is
  doing and how much of the upload is done). *Acceptance:* connecting to a
  fresh account shows progress, then connected; on the server, the installed
  orch's `--version` prints the desktop app's version; the person typed
  nothing on the server.
- **FR-11** — Before installing anything, the IDE checks the server's OS and
  architecture and refuses one outside Linux or macOS on x86_64 or arm64,
  with a message naming what it found and what is supported. *Acceptance:* a
  Linux armv7 or a FreeBSD server is refused with that message, and nothing
  is written on it.
- **FR-12** — A server whose installed orch already matches the desktop's
  version is connected without uploading anything. *Acceptance:* the second
  connection to the same server transfers no orch binary and reaches
  connected within the time of NFR-8.
- **FR-13** — An install interrupted at any point (the connection drops, the
  disk fills) never leaves a half-written orch that runs: the server keeps
  the previous working version, or none, and the next connection completes
  the install. *Acceptance:* cutting the network at about half the upload,
  then reconnecting, completes the install and connects; at no point does
  the server run an orch whose `--version` is neither the old nor the new
  version.
- **FR-14** — When the server holds live sessions (terminals, agent sessions)
  under a different orch version than the desktop's, the IDE lists them and
  asks before ending them to upgrade. Declining leaves them running and the
  server not connected, with a message saying why. A running `orch run` is
  never ended by an upgrade. *Acceptance:* after upgrading the desktop app,
  connecting to a server with two terminals open lists both and asks;
  *Cancel* leaves both running and the server offline with the reason;
  confirming ends them, upgrades and connects; an `orch run` running on that
  server before the upgrade is still running afterwards.

### Terminals on the server

- **FR-15** — On a connected server the person can open a terminal whose
  shell runs on the server as the SSH user — in the user's home folder, in a
  remote folder (M2) or in a task worktree of a remote project (FR-39). It
  behaves as a local terminal: colours, resize, full-screen programs.
  The tab names the server. *Acceptance:* `hostname` in it prints the
  server's name; `pwd` prints the folder it was opened in; `vim` and `htop`
  draw and resize with the tab; the tab is labelled with the server's display
  name.
- **FR-16** — A remote terminal keeps running while the connection is down or
  the app is closed, and when the IDE reconnects, its tab reattaches by itself
  and shows the output produced meanwhile, in order, then accepts input
  again. *Acceptance:* running `for i in $(seq 1 60); do echo $i; sleep 1;
  done`, dropping the network for 30 s and restoring it, the tab shows 1 to 60
  each exactly once, in order; the same with the app quit for 30 s and
  relaunched.
- **FR-17** — When more output was produced while detached than the IDE keeps
  (the cap in *Assumptions*), the tab shows the most recent output and a
  visible marker saying earlier output was skipped. *Acceptance:* `seq 1
  5000000` run while disconnected ends, after reconnecting, with `5000000` as
  the last line and a skipped-output marker above the first line shown.
- **FR-18** — On reconnect, the IDE lists the server's live terminals and
  agent sessions that have no tab in the window (opened before a relaunch
  whose tabs were not restored, or from another Mac), and the person can
  reattach to or end each one. *Acceptance:* a remote terminal opened from a
  second Mac (or whose tab was not restored after a relaunch) appears in the
  server's session list on the first Mac; *Attach* opens it in a tab with its output;
  *End* stops it and `ps` on the server no longer lists its shell.
- **FR-19** — Closing a remote terminal's tab ends its shell and the programs
  it started on the server, as closing a local terminal does. *Acceptance:*
  closing a tab running `sleep 600` leaves no such `sleep` in `ps` on the
  server.
- **FR-20** — When a remote terminal ends on the server — the shell exits,
  or the server restarts — its tab says so and why instead of reattaching
  to nothing. *Acceptance:* `exit 3` in a remote terminal shows that the
  shell exited with code 3; after the server reboots, the tab of a terminal
  that was open says the server restarted and the session ended.
- **FR-21** — While a server is offline, typing in one of its terminals is
  not sent later: the tab says the server is offline, and keystrokes made
  meanwhile are dropped, not queued. *Acceptance:* typing `rm -rf build`
  and Enter in an offline terminal shows the offline notice, and after
  reconnecting no such command was run (the shell's history and `build/`
  are unchanged).

### Remote folders

- **FR-22** — On a connected server the person can open a folder by browsing
  the server's folders from the SSH user's home, or by typing a path. It is
  added to the window's folders with the server's name, and kept across
  relaunches. *Acceptance:* choosing `/srv/app` on `devbox` shows its files in
  the Files panel under a label naming `devbox`; after a relaunch and
  reconnect it is still there; typing a path that does not exist shows a
  message and adds nothing.
- **FR-23** — In a remote folder the person can browse, open, edit, save,
  create, rename and duplicate files, and preview images, as in a local
  folder, with the same size limits. Saving a file that changed on the server
  since it was opened (by an agent, a terminal or another tab) warns instead
  of overwriting, as a local save does. *Acceptance:* a file edited and saved
  shows the new content in `cat` on the server; after `echo x >> f` in a
  terminal, saving the older tab of `f` shows the conflict warning and the
  server's `f` still ends with `x`.
- **FR-24** — Changes made on the server by someone else (an agent, a
  terminal, `orch run`) reach the remote folder's file tree and Source
  Control as they reach a local folder's: on window focus, after the IDE's
  own writes, and on the same periodic refresh. *Acceptance:* a file created
  with `touch` in a remote terminal appears in the file tree and in Source
  Control's untracked files within the refresh time a local folder has.
- **FR-25** — Quick open (⌘P) and project search (⇧⌘F) work in a remote
  folder as PRD 001 specifies for a local one (its FR-7 to FR-20), searching
  the server's files. The scope label names the server. *Acceptance:* PRD
  001's acceptance checks for FR-8, FR-11, FR-14, FR-17 and FR-18 pass in a
  remote clone of the orch repository; a file that exists only on the server
  is found; the scope reads `devbox: /srv/app`.
- **FR-26** — Source Control works in a remote folder as in a local one —
  status, diff, stage and unstage per file and hunk, discard, commit, branch
  and checkout — using the server's git and the server's git identity.
  *Acceptance:* staging a hunk and committing from the IDE produces a commit
  in `git log` on the server whose author is the server's `user.name`; the
  server's `git status` matches the panel after each action.
- **FR-27** — Reveal in Finder and Open With are not offered on a remote
  file or folder, and the menu says they are local-only rather than failing.
  Moving to the trash is offered, with the server's trash (FR-52).
  *Acceptance:* the context menu of a remote file shows neither of the two as
  an available action; the same menu on a local file still offers them.
  *(Amended at the scope gate, 2026-12-05: Trash moved to FR-52.)*
- **FR-28** — Dropping files from Finder onto a remote folder uploads them,
  with progress and a way to cancel. A drop larger than the cap in
  *Assumptions* is refused before anything is sent; a name that already
  exists is handled as a local drop handles it. *Acceptance:* dropping a 30 MB
  file shows progress and the file appears on the server with the same
  checksum; cancelling midway leaves no partial file; a 300 MB drop is
  refused with a message naming the cap and nothing is written.
- **FR-29** — A remote folder is confined as a local one is: the IDE reads,
  writes, lists, searches, runs git and starts terminals and agents only in
  the folders the person added on that server and the task worktrees of
  those projects, and the server refuses anything else. *Acceptance:* PRD
  001's FR-4 cases, reproduced on the server, are all refused with a message
  and nothing is read; a symlink inside a remote folder pointing outside it
  is refused.
  *(Amended 2026-12-17, #815: what the server enforces itself. (1)
  `folders.sync` refuses, with `remote.folder_too_broad {path}`, a folder
  that is or resolves (symlinks followed) to `/`, the SSH user's home, an
  ancestor of home (`/home`, `/Users`), a system root (`/etc`, `/usr`,
  `/bin`, `/sbin`, `/var`, `/opt`, `/tmp`, `/srv`, `/root`, `/System`,
  `/Library`, `/private`, … — the root itself only: `/srv/app` or
  `/opt/tool` is a project folder) or anything under `/proc`, `/sys` or
  `/dev`. A refused folder in a batch is refused alone; the others are
  admitted. A registry written before this check drops such folders when it
  is loaded, and a folder later replaced by a link to one of them stops being
  admitted at the next request. (2) A terminal starts outside the added
  folders in one case only: in the SSH user's home, when the request asks
  for home explicitly (`term.open {home: true}`), which the Mac does for a
  server's "Open terminal" alone; a folder's terminal and an agent's never
  ask for it, and `term.open` with no folder and no such request is refused
  with `files.not_added`. *Acceptance:* adding `/`, the home folder or a link
  to `/` on a server is refused with that message and nothing is saved; the
  raw-RPC suite syncs them first and every escape stays refused.)*
- **FR-30** — A remote folder that disappears or becomes unreadable on the
  server (deleted, moved, permissions changed) says so instead of failing
  silently; an open tab with unsaved edits keeps its text. *Acceptance:*
  `mv /srv/app /srv/app2` on the server, then opening a file of the folder,
  shows that the folder no longer exists; an unsaved tab keeps its text and
  reports that it could not be saved.

### Local and remote in one window

- **FR-31** — Local folders and folders of several servers can be open in
  one window at once. Every folder, project, file tab, terminal tab and chat
  names the host it lives on ("This Mac" or the server's display name), and
  the same path on two hosts is two different things. *Acceptance:* opening
  `/srv/app` on `devbox` and on `buildbox` shows two folders, each labelled
  by its server; a file tab of each is a separate tab; saving one leaves the
  other server's file unchanged.
- **FR-32** — A server that is slow, offline or reconnecting affects only its
  own folders, tabs and projects: local folders and other servers keep
  working. *Acceptance:* with `devbox` offline, editing and saving a local
  file and running a search on `buildbox` work, within their usual times
  (NFR-14).

### Offline

- **FR-33** — While a server is reconnecting or offline, its folders, tabs
  and projects stay in the window, marked offline, showing the last data the
  IDE received, read-only. Every action that needs the server (save, git,
  search, quick open, new terminal, sending to an agent, starting or stopping
  a run, operator actions on tasks) is blocked with a message naming the
  server and its state. *Acceptance:* with `devbox` offline, its file tree
  and its project's task list are still shown with an offline marker;
  pressing save, Stage, ⇧⌘F or *Start run* in it shows the offline message
  and changes nothing on the server once it is back.
- **FR-34** — Nothing the person typed is lost while a server is offline:
  unsaved edits in a remote file's tab stay in the tab for as long as the app
  runs, and can be saved after reconnecting, through the conflict check of
  FR-23. *Acceptance:* editing a remote file, dropping the network for 5
  minutes and restoring it, the tab still holds the edits; saving writes them;
  if the file changed on the server meanwhile, the conflict warning shows
  instead.

### orch on the server

- **FR-35** — A remote folder that is an orch project appears in the sidebar
  and the portfolio with its tasks, statuses, runs, events and CI, refreshed
  live as a local project is, labelled with its server. The project's orch
  configuration and state stay on the server. *Acceptance:* `orch task set
  --id T1 --status blocked` run in a terminal on the server shows T1 as
  blocked in the IDE within the refresh time of a local project.
- **FR-36** — From a remote orch project the person can start `orch run` on
  the server, using the project's configuration, and see that it is running
  and its output. Starting a second run on a project that already has one is
  refused with a message, as orch refuses it today. *Acceptance:* *Start run*
  on a project with ready tasks shows the run as running and tasks begin to
  dispatch on the server; a second *Start run* is refused naming the running
  one.
- **FR-37** — An `orch run` on the server keeps running when the Mac
  disconnects, sleeps or quits the app. On reconnect the IDE shows its
  current state and the events and output produced meanwhile (output up to
  the cap in *Assumptions*, with a marker when more was skipped).
  *Acceptance:* start a run, quit the app for 10 minutes, relaunch: the run is
  still running (or shows as finished, with its end), and the events of those
  10 minutes are listed.
- **FR-38** — The person can stop a remote project's `orch run` from the IDE,
  with the same effect as stopping it on the server; a run started outside
  the IDE (in an SSH session, under tmux, by a service) shows as running and
  can be stopped too. *Acceptance:* a run started with `orch run` in tmux on
  the server shows as running in the IDE; *Stop run* ends it and the
  project's run lock is released.
- **FR-39** — PRD 001's task worktree features (its FR-1 to FR-6, FR-29 and
  FR-30) work for a remote project's tasks: list and open a task's worktree
  on the server, edit in it, run Source Control in it behind the same
  confirmation, and open a terminal in it, which survives a disconnect as
  FR-16 says. *Acceptance:* PRD 001's acceptance checks for FR-1, FR-2, FR-4
  and FR-29 pass for a remote project; a terminal opened in worktree `T1`
  reattaches after a 30 s drop with `pwd` printing `<project>.worktrees/T1`.
- **FR-40** — PRD 001's side-by-side task diff (its FR-21 to FR-28) works for
  a remote project's tasks, read from the server. *Acceptance:* PRD 001's
  acceptance checks for FR-22, FR-24 and FR-25 pass for a task of a remote
  project.
- **FR-41** — The dashboard pages the IDE shows for a project (tasks, a
  task's page and Changes, events, CI, config, quota) and the operator
  actions on them (stop a task, add a note, answer, change status, accept,
  edit config) work for a remote project, through the SSH connection, with
  no port exposed and no public tunnel. *Acceptance:* answering a task's
  question from the IDE is recorded on the server (`orch events T1` there
  lists the answer); *Stop and hold* on a running remote task ends its attempt and
  holds it, as on a local project.
- **FR-42** — The person can initialise orch in a remote folder that is not
  an orch project yet, from the IDE, with the orch installed on the server.
  *Acceptance:* *Initialise orch* on a remote folder creates the project's
  orch files on the server and the folder then appears as an orch project
  (FR-35).
- **FR-43** — Processes the IDE starts on the server (terminals, agents, `orch
  run`) find the installed orch as `orch`, without the person editing their
  shell configuration. *Acceptance:* `orch --version` in a remote terminal
  opened by the IDE prints the desktop app's version; the server's shell
  startup files are unchanged.

### Agents and chat on the server

- **FR-44** — In a remote folder or project the person can start an agent
  chat that runs on the server, in that folder, with the server's
  installation and login of that agent CLI and the project's agent
  configuration. The agent picker lists the agents found on that server.
  *Acceptance:* asking the agent to run `hostname` returns the server's name;
  the picker for a `devbox` folder lists the CLIs installed on `devbox`, not
  the Mac's.
- **FR-45** — An agent that is installed on the server but not logged in
  there, or not installed, gives a message saying so and how to fix it (run
  its login command in a terminal on that server); nothing is copied from the
  Mac. *Acceptance:* starting Claude on a server where `claude` is not logged
  in shows the message naming `claude login` and offers to open a terminal on
  that server; after that login, starting it works; the server's agent
  configuration folders contain no file that came from the Mac.
- **FR-46** — A remote agent session keeps working while the Mac is
  disconnected or the app is closed. On reconnect its chat reattaches and
  shows everything that happened meanwhile — messages, tool calls, plans,
  and any question or permission request it is waiting on — then the person
  can continue. *Acceptance:* asking the agent for a task that takes several
  minutes, then dropping the network for 2 minutes, the chat after reconnect
  shows the agent's messages from those 2 minutes in order and accepts a new
  message.
- **FR-47** — A permission request or question an agent asks while the Mac is
  disconnected waits for the person; it is neither answered nor dropped.
  *Acceptance:* an agent that asks for permission to run a command during a
  disconnect has not run it when the IDE reconnects, and the request is shown
  and can be answered.
- **FR-48** — @-mentions in a remote chat refer to the server's files and are
  confined to the chat's folder. *Acceptance:* mentioning `@src/main.go` in a
  `devbox` chat lets the agent read the server's `src/main.go`; a mention
  resolving outside the folder is refused.
- **FR-49** — An agent CLI can also be run interactively in a remote terminal
  tab, which behaves as FR-15 to FR-21. *Acceptance:* opening Claude in a
  terminal tab for a `devbox` folder starts it on the server and it survives
  a 30 s drop.
- **FR-50** — A saved conversation of a remote folder resumes on the same
  server; when that server is offline, resuming says so and the transcript
  stays readable. *Acceptance:* resuming a `devbox` conversation after a
  relaunch continues the agent session on `devbox`; with `devbox` offline, the
  transcript shows and resuming shows the offline message.
- **FR-51** — A remote agent session can use orch's tools for its project
  (the orch MCP server), reading the project's state on the server.
  *Acceptance:* a remote agent asked to list the project's tasks through orch
  lists the tasks of the server's project.

### Added at the scope gate (2026-12-05)

- **FR-52** — In a remote folder the person can delete a file or folder from
  the file tree with the same gesture and the same confirmation as in a local
  folder. The item is moved, never copied and never erased, into a trash on
  the server's filesystem that holds it: `~/.orch/trash/` when it is on the
  same filesystem as the home folder, else `<that filesystem's
  root>/.orch-trash/<uid>/` (private to the user, like the XDG trash's
  per-volume `.Trash-$uid`). An index under `~/.orch/trash/` records every
  item's original path and where it went, whatever the filesystem, so every
  deleted item can be found and put back until the person empties the trash
  by hand. The folder itself is refused, as locally; when the filesystem's
  root is not writable by the user, the delete is refused with a message
  saying to delete the item from a terminal on the server, and nothing moves
  (user decision 8, amended at the design gate 2026-12-05). *Acceptance:*
  deleting `src/old.go` in `devbox: /srv/app`, with `/srv/app` on the same
  disk as the home folder, after confirming leaves no `src/old.go` there and
  a file with its content under `~/.orch/trash/`, with `/srv/app/src/old.go`
  and that location recorded in the index; with the project on another disk
  mounted at `/data` (`/data/app`), deleting `src/old.go` leaves it under
  `/data/.orch-trash/<uid>/` (mode 0700, owned by the user), recorded in the
  same index, and the disk's free space and the file's inode are unchanged (a
  rename, not a copy); moving either back with `mv` to its recorded path in
  a remote terminal restores it; with `/data` not writable by the user, the
  delete shows the refusal and the file stays; the same gesture on a local
  file still uses the Mac's Trash; deleting the folder `/srv/app` itself is
  refused.

## Non-functional requirements

- **NFR-1 — SSH is the only transport (user constraint).** Every byte between
  the Mac and a server goes through an SSH connection that uses the person's
  own SSH setup (`~/.ssh/config`, keys, ssh-agent, `known_hosts`), and works
  the same over a Tailscale IP, a Tailscale name or Tailscale SSH. No
  Tailscale-native dependency. *Acceptance:* the features work against a
  server whose firewall allows only port 22 (or the configured SSH port), and
  against a Tailscale SSH host.
- **NFR-2 — No new open ports on the server.** Connecting, installing and
  using the remote workspace creates no listener reachable from another
  machine; anything the server side opens locally is reachable only by the
  same Unix user, and of that user's processes only to the ones that can read
  a token kept in `~/.orch/run/` (a task agent confined by `dispatch.sandbox`
  cannot). *Acceptance:* the server's listening sockets before
  connecting and while connected with terminals, a chat and a run open differ
  by nothing reachable from another host; any local endpoint orch creates is
  refused to another Unix user on the server, and to a process of the same
  user that does not present the token.
- **NFR-3 — No credentials stored, forwarded or logged.** orch never writes
  under `~/.ssh` (on the Mac or the server), never stores a key, passphrase,
  password or second-factor code, never sends one to the page or to a log,
  and forwards nothing from the Mac (no ssh-agent forwarding, no Mac
  environment, no agent logins). Agents on the server use the server's own
  logins (user decision 6). *Acceptance:* `~/.ssh/` on the Mac and the
  server are byte-for-byte unchanged after adding, connecting, installing and
  disconnecting; in a remote terminal opened by the IDE, `ssh-add -l` does
  not list the Mac's keys even when `~/.ssh/config` sets `ForwardAgent yes`
  for that host; a search of orch's files and logs for a test passphrase
  finds nothing.
- **NFR-4 — Host keys are never accepted automatically.** An unknown or
  changed host key stops the connection before any data is sent (FR-9);
  `known_hosts` is only read. *Acceptance:* automated tests for both cases.
- **NFR-5 — Confinement enforced on the server.** The boundary of FR-29 is
  checked by the server side itself, not only by the Mac, and covers file
  operations, listings, searches, git, and the working folder of every
  terminal and agent. *Acceptance:* a test that sends the server side
  requests directly, bypassing the IDE's interface, for each PRD 001 FR-4
  case and for a terminal and an agent started outside the added folders,
  is refused for every one.
  *(Amended 2026-12-17, #815: the boundary the server checks is the
  registered folders after FR-29's breadth check, not whatever list a client
  synced; the suite now also syncs `/`, home, an ancestor of home, system
  roots and links to `/` and home before it tries to escape, and checks that
  a terminal in home needs the explicit request and an agent never gets one.)*
- **NFR-6 — A project's orch database is opened only on its own machine
  (operator rule).** The Mac never opens, copies or mounts a server's
  project database; every read and write of a remote project's orch state is
  done by orch on the server. *Acceptance:* during a full session on a remote
  project (tasks, runs, operator actions), no orch database file of that
  project exists on the Mac and no network filesystem is mounted.
- **NFR-7 — Responsiveness over a slow link (accepted at the scope gate,
  2026-12-05).** On the reference link — 100 ms round-trip time, 10 Mbit/s
  each way — and the 50,000-file target repository of PRD 001:
  - typing in an editor shows each character within 100 ms, whatever the
    link (editing never waits for the server);
  - a remote terminal echoes a keystroke within the round-trip time plus
    150 ms, 95 times in 100;
  - a text file up to 1 MiB opens within 1.5 s; a save completes within 1 s;
    a folder in the tree expands within 1 s;
  - quick open shows its first results within 1.5 s the first time in a
    scope and 500 ms on later presses, and re-ranks on each keystroke within
    100 ms;
  - a search shows its first results within 2 s and completes within 6 s;
  - a task diff's changed-file list appears within 3 s, and a file up to
    1 MiB shows side by side within 1.5 s.
- **NFR-8 — Connect, detect, reattach (accepted at the scope gate).** On the reference
  link, with orch already installed and no prompt to answer, a server is
  connected within 5 s of *Connect*. A lost connection shows as reconnecting
  within 15 s. Once the network is back, terminals, chats and the run state
  are reattached and show their backlog within 10 s (or within 5 s of the SSH
  connection being re-established).
- **NFR-9 — First install time.** On the reference link, installing orch on a
  fresh server (FR-10) completes within 90 s, and its progress updates at
  least every 2 s.
- **NFR-10 — Bounded streamed output (operator rule).** Output streamed from
  the server (terminals, agent updates, run output, search results) travels in
  batches with a named size and time cap and with backpressure, and a
  reattach resumes from a known point or shows an explicit gap marker
  (FR-17). *Acceptance:* `yes` running in one remote terminal neither grows
  memory on the Mac or the server beyond a bound named by the architecture,
  nor pushes another terminal's echo or the editor past NFR-7.
- **NFR-11 — Idle traffic.** With one remote project of 100 tasks open,
  connected and idle (no typing, no run), the connection averages at most
  5 KB/s over 5 minutes (accepted at the scope gate).
- **NFR-12 — Footprint on the server.** Everything orch installs or keeps on
  the server for the remote workspace, outside the project folders and the
  files its features write there (orch's project state, task worktrees),
  lives under `~/.orch/` — except the per-filesystem trash of FR-52,
  `<filesystem root>/.orch-trash/<uid>/`, created only when something on
  that filesystem is deleted from the IDE. It needs no root or `sudo`, adds no
  system service and nothing that starts at boot, and edits no shell startup
  file. At most two installed versions are kept, plus any version a running
  process still uses; the two take at most 200 MB together. The server side,
  idle (connected or not, no session running), uses under 1% of one CPU
  averaged over a minute and under 150 MB of memory. *Acceptance:* a listing
  of the SSH user's home before and after install and a session differs only
  under `~/.orch/` and in the project folders; after three upgrades with no
  `orch run` running two versions remain, and with an `orch run` started on
  the first version still running, that version is kept as well until it
  ends; idle CPU and memory measured on each supported platform. *(Reworded
  at the design gate, 2026-12-05.)*
- **NFR-13 — Compatibility.** The orch on the server is always the desktop
  app's version (user decision 4); a server side of another version is never
  used. Supported servers: Linux and macOS, x86_64 and arm64 (user decision
  3), Linux with any C library (Alpine included). The server needs nothing
  installed beforehand but an SSH server and a POSIX shell — git for the git
  features, and the agent CLIs for the agents — and needs no internet access
  for the install. *Acceptance:* install, a terminal, a file edit and a
  commit are verified on each of the four OS/arch pairs before a release; the
  install succeeds on a server with outbound internet blocked.
- **NFR-14 — One server never blocks the rest.** A slow, hung or offline
  server delays nothing in the window but its own folders, tabs and projects.
  *Acceptance:* with one server's link stalled (packets dropped), PRD 001's
  NFR-9 responsiveness holds for local folders and for a second server.
- **NFR-15 — Local work unchanged.** Folders on the Mac behave exactly as
  before this feature. *Acceptance:* the desktop's existing tests and PRD
  001's acceptance checks pass unchanged for local folders.
- **NFR-16 — Languages.** Every message, label, state and notice these
  features show exists in English, Spanish and Portuguese, each with a
  stable code (operator rule). *Acceptance:* the frontend's typecheck fails
  if any of them lacks one of the three.

## Decisions by the user (2026-12-05)

Recorded as decided; the requirements above follow from them.

1. **Scope: a remote workspace, like VS Code Remote-SSH.** Files, git,
   terminals, task worktrees, search and quick open, `orch run` and the agents
   run on the server; the Mac app is the interface.
2. **Transport: SSH**, with the user's `~/.ssh/config`, keys and ssh-agent,
   the same over a Tailscale IP or Tailscale SSH. No Tailscale-native (tsnet)
   dependency.
3. **Servers: Linux and macOS, x86_64 and arm64.**
4. **Install: the desktop installs orch on the server by itself**: on connect
   it uploads the orch binary of its own version to the server's `~/.orch/`
   when it is missing or a different version. No manual steps; the versions
   always match.
5. **Disconnects: work keeps running and the IDE reattaches.** Terminals,
   agent chats and `orch run` live in a server-side process that survives the
   connection dropping (WiFi, the Mac sleeping); on reconnect the IDE
   reattaches and recovers the output produced meanwhile.
6. **Credentials: agents use their own login on the server** (`claude login`,
   `codex login` run there once). Nothing travels from the Mac; orch never
   stores or forwards credentials, never writes under `~/.ssh` and stores no
   SSH secret.

Taken at the scope gate (2026-12-05):

7. **No ssh-agent forwarding**, even when `~/.ssh/config` asks for it for
   that host (NFR-3). Git on the server pushes and pulls with the server's own
   keys and `gh auth`, so an `orch run` started from the IDE can push while
   the Mac is asleep or disconnected; with forwarding it would lose its
   credentials the moment the Mac went away. This departs from "exactly as in
   the terminal" (FR-7) on purpose.
8. **Deleting in a remote folder moves the item to a trash on the server**,
   recoverable, with the same gesture as a local delete (FR-52). Nothing is
   deleted outright. *Amended at the design gate (2026-12-05):* the trash is
   per filesystem — `~/.orch/trash/` on the home folder's filesystem,
   `<filesystem root>/.orch-trash/<uid>/` on any other — always a rename,
   never a copy, with one index under `~/.orch/trash/`.
9. **One operator per OS user.** Several people on one server are out of
   scope (*Non-goals*); each OS user has their own `~/.orch`.
10. **The performance targets** (NFR-7, NFR-8, NFR-9, NFR-11) and the
    reference link (100 ms RTT, 10 Mbit/s) are accepted as proposed. A worse
    link (300 ms, mobile tethering) is not a target in this release: the IDE
    must work there, without a number to meet.

## Assumptions

Decisions taken without the user, each open to challenge.

- **Mixed window.** Local and remote folders can be open in one window, each
  folder and project labelled by host (FR-31).
- **The transport is the system `ssh` program**, so `~/.ssh/config`,
  `ProxyJump`, the ssh-agent, `known_hosts`, second-factor prompts and
  Tailscale SSH behave exactly as in the person's terminal (FR-7). A Go SSH
  library is the alternative for the architecture to weigh; it would be a new
  dependency, which `CLAUDE.md` makes a decision stated in its PR.
- **Login prompts are answered outside the page.** FR-8's questions are shown
  in a system dialog, not in the web page, to keep the operator rule that no
  passphrase reaches the page. A host that needs a passphrase not held by the
  ssh-agent asks every time.
- **Unknown host keys** are refused, and the person is told to connect once
  from a terminal; the message is coded (FR-6, FR-9).
- **Several servers** can be saved; each is one connection (FR-1).
- **A host is given as an `ssh` target**: an alias, a host, `user@host`, with
  an optional port. Anything more (jump hosts, identities) lives in
  `~/.ssh/config`; the IDE has no fields for it.
- **Not offered on remote folders in this release**: Reveal in Finder and
  Open With (FR-27). Deleting goes to the server's trash (user decision 8,
  FR-52); a "delete permanently" action, and emptying the trash from the IDE,
  are candidates for a later release.
- **Port forwarding and previews of remote ports** are a later milestone.
- **Finder drops onto a remote folder** are capped at **100 MB per drop** and
  show progress (FR-28).
- **What stays per Mac**: the server list, the folder list, conversation
  transcripts, skills, the Usage panel and app settings. A
  project's orch configuration lives with the project on the server.
  Consequences: the Skills panel manages the Mac's skills, while agents on a
  server use that server's skills; the Usage panel shows the Mac's usage
  only; the Mac's terminal-shell preference applies to local terminals, and a
  remote terminal starts the SSH user's login shell.
- **Share for a remote project**, when it comes with the later milestone,
  runs its tunnel on the server.
- **The server's own `orch dashboard`**, if the person runs one there, keeps
  its own access model unchanged; the IDE's operator actions on a remote
  project go through the SSH connection, never through a public tunnel
  (FR-41).
- **Offline shows the last data, read-only** (FR-33). The alternative — an
  empty offline state with nothing shown — was rejected because the operator
  most often wants to see where the work stood when the link went away. File
  contents are only those already open in tabs; nothing else is cached to the
  Mac's disk.
- **Offline keystrokes in a terminal are dropped, not queued** (FR-21): a
  queued command running minutes later, in a state the person no longer
  sees, is worse than retyping it.
- **Reattach caps**: a terminal keeps the last **1 MiB** of output produced
  while nobody is attached; an agent session keeps every update until it is
  delivered, up to **10 MiB**, then drops the oldest with a marker; a run's
  output view keeps the last **1 MiB** (its events are in orch's database
  and are never lost).
- **No automatic expiry of server sessions.** A remote terminal or agent
  session lives until the person ends it, its process exits, or the server
  restarts; forgotten ones are found in the session list (FR-18). Whether an
  idle-expiry is needed is left to experience.
- **Hosts that kill user processes at logout.** On a Linux server where
  systemd-logind ends a user's processes when their last session closes
  (`KillUserProcesses=yes` without lingering for that user), nothing orch
  starts there can outlive the connection, so FR-3, FR-16, FR-37 and FR-46
  cannot hold. The IDE does not change the server's configuration: it
  detects the case on connect and says so on that server's entry, suggesting
  `loginctl enable-linger` run once in a terminal on the server (recorded at
  the design gate, 2026-12-05; `docs/arch/002-remote-workspace.md`,
  *Risks*).
- **One Mac at a time is the target.** A second Mac connecting to the same
  server account sees the same sessions (FR-18); typing into one terminal
  from two Macs at once is not designed for.
- **Upgrading does not end a running `orch run`** (FR-14): the run is its own
  process and finishes on the version it started with. Whether a newer orch
  can safely open the project's database while an older run holds it is the
  one open question left (*Open questions* 4), answered by the architecture.
- **The install needs no internet on the server** (NFR-13): the desktop app
  carries what it uploads for all four server platforms. The cost is a larger
  app download; the alternative (the server fetches the release itself) fails
  on air-gapped boxes and couples connecting to GitHub being up.
- **Starting and stopping `orch run` from the IDE** is required for remote
  projects (FR-36, FR-38). Offering the same control for local projects is
  not part of this PRD.
- **Notifications and the tray for remote projects: the same as local**
  (decided by the assistant under the user's delegation, scope gate
  2026-12-05). A remote task that finishes, blocks or asks raises the same
  system notification and counts in the tray label as a local one. They can
  only reflect what the IDE has seen: while a server is offline nothing is
  raised for it, and on reconnect the changes since the last contact are
  notified as a local project's changes are after the app was closed.
- **Reference link for the performance NFRs**: 100 ms round-trip time,
  10 Mbit/s each way, the server warm (repository in its file cache), the
  target repository of PRD 001 (50,000 tracked files).
- **Minimum OS versions** of the server are those orch itself supports; the
  architecture names them.

## Open questions

4. **Upgrading under a running `orch run`.** Can a newer orch (the IDE's,
   after an upgrade) read a project while an older `orch run` holds it, given
   database migrations? If not, FR-14 must either wait for the run to end or
   say what the IDE can show until then. *Owner: the architecture
   (`orch-arch`), confirmed by the user if it changes FR-14.* **Answered in
   `docs/arch/002-remote-workspace.md`, decision D9 (*Versions, migrations
   and upgrades*), for the user to confirm at the design gate.**

Closed at the scope gate (2026-12-05), numbers kept: **1** (several people on
one server) — out of scope, *Non-goals* and user decision 9; **2**
(notifications and the tray) — the same as local, *Assumptions*; **3**
(performance targets) — accepted as proposed, user decision 10.

## Milestones

- **M1 — Connect and a remote terminal**: FR-1, FR-2, FR-3, FR-4, FR-5,
  FR-6, FR-7, FR-8, FR-9, FR-10, FR-11, FR-12, FR-13, FR-14, FR-15, FR-16,
  FR-17, FR-18, FR-19, FR-20, FR-21, FR-43. Add a server, have orch
  installed on it, open a terminal there that survives a disconnect.
  Immediate value, and it proves the transport, the install and the
  persistence everything else depends on. The terminal opens in the SSH
  user's home (remote folders come with M2).
- **M2 — Remote folders**: FR-22, FR-23, FR-24, FR-25, FR-26, FR-27, FR-28,
  FR-29, FR-30, FR-31, FR-32, FR-33, FR-34, FR-52. The file tree, editing, quick
  open, search, git and Source Control on the server, local and remote side
  by side, and what offline means for them.
- **M3 — orch on the server**: FR-35, FR-36, FR-37, FR-38, FR-39, FR-40,
  FR-41, FR-42. A remote project's tasks and runs live, `orch run` started
  and stopped from the IDE and outliving the Mac, task worktrees and the
  task diff on the server.
- **M4 — Agents and chat on the server**: FR-44, FR-45, FR-46, FR-47, FR-48,
  FR-49, FR-50, FR-51. Agent sessions that run with the server's logins,
  survive a disconnect and reattach.
- **Later (not part of this PRD's milestones)** — port forwarding of the
  server's dev servers, the in-app browser previewing remote ports, the
  browser start page listing the server's listeners, and Share for a remote
  project. Each will get its own requirements when planned.

The non-functional requirements apply to every milestone that touches them:
NFR-1 to NFR-4, NFR-8, NFR-9, NFR-12, NFR-13 and NFR-16 from M1, with
NFR-10 for terminals; NFR-5, NFR-7, NFR-14 and NFR-15 from M2;
NFR-6 and NFR-11 from M3; NFR-10 again for agent updates in M4.
