---
id: 20261214-wire-streams-every-consumer-must-call-stream-con
title: 'wire streams: every consumer must call Stream.Consumed(n) or its sender stops at 256 KiB'
area:
    - internal/workspace/wire/**
    - internal/workspace/remote/**
    - internal/workspace/daemon/**
tags:
    - wire
    - credit
    - flow-control
    - streams
source: agent
task: F5.2.T3
created: "2026-12-14"
---

F5.2.T3 added per-channel credit windows (credit.go). Each direction of a stream has StreamWindow (256 KiB). Senders wait in Stream.reserve before handing a DATA frame to the writer, so the writer never holds a frame that waits on credit.
- A consumer that Recv's must call st.Consumed(len(chunk.Data)) after handing the bytes on. If it never does, its peer's Write blocks for good after 256 KiB. remote/term.go's pump calls it after the sink, and daemon/handlers_term.go's input loop calls it after the pty write. Any new stream consumer (agent logs, uploads) needs the same.
- Grants are coalesced per channel in Conn.credits and sent by controlLoop in CreditBatch (64 KiB) steps. Consumed never blocks.
- A CREDIT that lifts credit past the window is remote.protocol. A CREDIT for an unknown or closed channel is ignored.
- Tests that need a peer that floods past the window (receive-budget/overflow tests) call ignoreCredit(s) from credit_test.go. A conforming sender can no longer reach MaxStreamBuffer.
- Stream.Close and the connection's shutdown wake waiting writers (wakeWriters: close-and-replace channel).
