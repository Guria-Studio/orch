---
id: 20261214-daemon-peer-uid-seam-and-tmp-fallback-package-va
title: 'daemon peer-uid seam and /tmp fallback: package vars tests must swap'
area:
    - internal/workspace/daemon/**
    - internal/cli/workspace.go
tags:
    - daemon
    - socket
    - peercred
    - tests
source: agent
task: F5.3.T1
created: "2026-12-14"
---

- daemon.peerUID (socket.go) is a package var seam (default socketPeerUID, SO_PEERCRED/LOCAL_PEERCRED). ServeListener reads it once, when it wraps the listener in `admitting`, so swap it BEFORE startDaemon and restore it in t.Cleanup. Tests that call d.serve directly (net.Pipe) skip the check on purpose.
- daemon.fallbackBase (default "/tmp") is where orch-<uid>/ws.sock goes when home/.orch/run/ws.sock is longer than 100 bytes. Tests must point it at shortDir (lock_test.go privateFallback) so they never touch the real /tmp/orch-<uid>. t.TempDir homes on macOS can be long enough to trigger the fallback.
- daemon.Serve derives the socket from Options.Home when Options.Socket is "", returns nil on ErrRunning, and logs "serving on <sock>" once listening. Tests wait on that log line, not on a sleep. The CLI's workspaceSocket uses daemon.SocketPath so attach dials the same path.
- The lock stays beside the socket (ws.lock), so with the fallback it is /tmp/orch-<uid>/ws.lock.
