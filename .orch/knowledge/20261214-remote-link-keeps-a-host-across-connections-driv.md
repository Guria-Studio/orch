---
id: 20261214-remote-link-keeps-a-host-across-connections-driv
title: remote.Link keeps a Host across connections; drive reconnect tests with a cuttable transport and FIFOs
area:
    - internal/workspace/remote/**
    - desktop/servers.go
tags:
    - reconnect
    - remote
    - testing
    - fifo
source: agent
task: F5.7.T2
created: "2026-12-14"
---

F5.7.T2 added remote.Keep(ctx, LinkOptions{ConnectOptions, Jitter}) -> *Link, a workspace.Host that outlives each Dial'd *Client. Link owns the backoff loop (Backoff(attempt, r): 1s x2 capped 30s, +-20%), RetryNow/Stop, and its own attachment registry (linkTerminals) that re-attaches each stream from the offset after the last byte its sink got. It publishes connected only AFTER re-attach; reconnect dials forward only Dial's connecting steps. Before re-attaching it calls Client.wait() (terms.wg) so chunks of two connections never interleave.
Tests (reconnect_test.go): linkTransport over sshx.PipeDialer has cut() (closes live streams, later dials fail ssh.unreachable) and restore(); fakeClock.Advance(next-now) fires the backoff timer; fakeClock.liveTimers() proves Stop left nothing scheduled. To make a shell print output while the link is down without sleeping: syscall.Mkfifo a gate and a done fifo in the daemon home, have the loop `read g < gate` mid-way and `echo ok > done` at the end.
Trap: daemon's UID socket tests (socket_test.go ~195 vs daemon_test.go:68 log buffer) race intermittently under -race; unrelated to remote.
