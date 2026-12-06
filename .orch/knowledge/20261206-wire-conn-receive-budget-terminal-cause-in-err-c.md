---
id: 20261206-wire-conn-receive-budget-terminal-cause-in-err-c
title: 'wire.Conn: receive budget, terminal cause in Err(), ctx-aware handoff'
area:
    - internal/workspace/wire/**
tags:
    - wire
    - flow-control
    - review
source: agent
task: F5.1.T2
created: "2026-12-06"
---

The codex review blocked F5.1.T2 on five points, and F5.2 should keep the fixes:
- Call's handoff to the writer waits on ctx (sendCtx). The $/cancel notification goes into a bounded queue (non-blocking, dropped when full) that controlLoop drains, because a writer stuck on a peer that stopped reading must not hold a cancelled call, and a goroutine per cancel would pile up behind it.
- A stream holds at most MaxStreamBuffer (1 MiB) bytes that Recv has not taken. Past that it fails with ErrStreamOverflow and its later DATA is ignored. DATA that opens more than MaxUnaccepted (16) peer channels before AcceptStream is remote.protocol. F5.2's credits replace this budget but must keep the memory bound.
- Every message is validated (decodeMessage) before it runs a handler or completes a call: jsonrpc "2.0"; requests and notifications have a non-empty string method and no result/error; a response has a number id, no method/params, exactly one of result/error, and an error object with integer code and string message (a -32001 refusal also needs data.code). Anything else is remote.protocol. A nil handler result travels as "result":null and is valid.
- Conn.Err() keeps the terminal cause: remote.protocol for a peer that broke the protocol, remote.offline for Close, EOF or GOAWAY. Pending calls fail with that cause. Conn.Close returns the transport's Close error.
- encoding/json accepts null into a struct without an error, so parseHello first checks that the payload starts with '{'.
Tests use syncCall (a daemon→client call) as a barrier proving the reader took every DATA frame sent before it, which avoids time.Sleep.
