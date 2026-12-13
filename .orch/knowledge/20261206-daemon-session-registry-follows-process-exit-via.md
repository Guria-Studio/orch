---
id: 20261206-daemon-session-registry-follows-process-exit-via
title: daemon session registry follows process exit via local.Options.OnExit
area:
    - internal/workspace/daemon/**
    - internal/workspace/local/**
tags:
    - daemon
    - sessions
    - exit
    - registry
source: agent
task: F5.1.T4
created: "2026-12-06"
---

- local.Options.OnExit(id, exit) fires once per ended terminal, attached or not, on the pump with no lock held. The daemon maps local term id -> session id (Daemon.byTerm) and holds d.mu from Terminals.Open until the mapping is written, so a command that exits at once still finds its session.
- A session leaves the registry only through Daemon.forgetTerm: on the process exit (OnExit, or the exit chunk an attachment receives, which forgets before sending term.exit), on Daemon.Close, or when the local host says ErrNoTerminal. term.close only hangs up; a failed hang-up keeps the session. Daemon.Close keeps a session whose Close failed and names its id in the error. Tests wait on Daemon.onForget, never sleep.
- term.exit reasons are a closed set the frontend renders (exited, signal, closed, daemon_restarted, server_restarted): do not invent new ones. A pty that refuses input is hung up, so the client hears term.exit with reason "closed".
- An attachment whose channel fails while its connection is up (a failed output Send, an input overflow, a hang-up that failed) is stopped and the daemon closes the connection, which the client reports and reattaches after; the session keeps running. Failures no client can be told go to Options.Logf (stderr, which F5.3.T2 sends to workspace.log).
- attachment.stop sets stopped, detaches, then takes the sending mutex that every output Send holds: when term.detach returns, no more DATA for that channel reaches the writer. The input goroutine owns the channel's Close: on a stop it takes what is queued (sent before the detach), closes, then writes it.
