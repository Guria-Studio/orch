---
id: 20261206-daemon-hello-order-gated-reader-before-handlers
title: 'daemon: HELLO order, gated reader before handlers, short socket paths in tests'
area:
    - internal/workspace/daemon/**
    - internal/workspace/remote/**
    - internal/cli/workspace.go
tags:
    - daemon
    - wire
    - hello
    - unix-socket
source: agent
task: F5.1.T4
created: "2026-12-06"
---

- HELLO order the daemon expects: the daemon writes ServerHello first, then reads ClientHello. A client (F5.1.T5 remote.Client) must read the server's HELLO before it writes its own, or net.Pipe deadlocks, because both sides would be writing.
- wire.NewConn starts reading right away, so handlers registered after it can race the client's first request (-32601). daemon.ServeConn wraps the net.Conn in a `gate` whose Read waits until Handle has been called for every method. Do the same anywhere handlers are registered after NewConn.
- macOS sun_path is 104 bytes and t.TempDir paths are often longer. Socket tests use os.MkdirTemp("", "orchd") for the socket and t.TempDir only for HOME.
- Use daemon.Listen (a *daemon.Listener) + (*Daemon).ServeListener in tests (no readiness wait). Serve(ctx, Options) = New + Listen + ServeListener. The HELLO deadline is Daemon.helloTimeout, which ctx ending interrupts (context.AfterFunc closes nc).
- Wire ids are the registry's 12-hex ids, never local's "tN". term.attach returns start=from and gap=0 until F5.4.T2's ring. An unknown session is a plain wire.Error -32602 (no new i18n code).
