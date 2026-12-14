---
id: 20261214-wire-one-fragmented-message-at-a-time-per-sender
title: 'wire: one fragmented message at a time per sender (bulk), reassembly budget is 32 MiB total'
area:
    - internal/workspace/wire/**
tags:
    - wire
    - fragments
    - reassembly
    - race
source: agent
task: F5.2.T1
created: "2026-12-14"
---

F5.2.T1 fragments RPC messages (fragment.go). Invariants F5.2.T2's priority writer must keep:
- Conn.sendMessageCtx holds c.bulk (chan cap 1) while it hands one fragmented message's frames over, so fragments of two messages from one sender never interleave; single-frame messages may pass between them. The receiver's reassembler caps the bytes held across ALL partial messages at MaxMessage (32 MiB) and the count at MaxCallsInFlight, so a writer that interleaves two big messages' fragments would trip remote.protocol on the far side. Keep each message's fragments FIFO inside the bulk queue.
- A sender whose ctx ends after the first fragment finishes the message in a goroutine (finishMessage, which still holds bulk), because the far side counts the partial message against its budget. Call keeps such a request in pending.
- Sending over the cap (raw or deflated) is refused with remote.protocol, unsent; serve() turns an over-cap result into a coded remote.protocol refusal for the caller.
- Tests moving 20+ MiB take ~20-30 s under -race (JSON scans, tsan), more when every package runs in parallel: use fragment_test.go's bigCtx (3 min), not testCtx (10 s).
