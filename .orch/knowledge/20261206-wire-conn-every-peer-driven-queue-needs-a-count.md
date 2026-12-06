---
id: 20261206-wire-conn-every-peer-driven-queue-needs-a-count
title: 'wire.Conn: every peer-driven queue needs a count bound, and responses decode result/error raw'
area:
    - internal/workspace/wire/**
tags:
    - wire
    - dos
    - json-rpc
    - review
source: agent
task: F5.1.T2
created: "2026-12-06"
---

The second codex review of F5.1.T2 blocked on three points that F5.2 must keep fixed:
- A byte budget alone does not bound a stream: empty or tiny DATA frames add chunks without adding bytes. Streams also cap the chunk count (MaxStreamChunks = 4096), and past it they overflow the same way.
- The reader must not spawn a goroutine per PING. PONGs go into a buffered chan (MaxPendingPongs = 4) that a single pongLoop drains. The reader does a non-blocking send and drops the PING when the chan is full. TestPingFloodDoesNotBlockTheReader counts goroutines: a test that only checks the reader keeps going passes on the leaky version too.
- Responses decode into `incoming`, with Result and Error as json.RawMessage, so that `"error":null` counts as present. Exactly one of result and error may be present, and error must decode to a non-nil object; otherwise the response is remote.protocol. A *rpcError field cannot tell null apart from absent.
- Incoming requests hold a place from the read until the reply is handed to the writer; past MaxCallsInFlight (64), or reusing an id in flight, is remote.protocol. That is safe only because the caller counts the same way, longer: Call refuses the 65th with remote.busy unsent, and a cancelled call keeps its place until its late response arrives.
- An overflowed stream stays registered (empty, failed) until its own Close. An unaccepted one keeps its MaxUnaccepted place, so the gone map grows only with this side's own Close calls, never with what the peer sends.
