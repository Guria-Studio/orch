---
id: 20261214-chat-data-channels-a-batch-is-split-into-16-kib
title: 'chat DATA channels: a batch is split into ~16 KiB wire frames, so the client must reassemble JSON lines'
area:
    - internal/workspace/daemon/**
    - internal/workspace/remote/**
tags:
    - chat
    - wire
    - framing
    - stream.Log
source: agent
task: F8.2.T3
created: "2026-12-14"
---

wire.Stream.Send cuts a payload into DATA frames of at most wire.MaxDataChunk (16 KiB - 8) and at credit boundaries. A 64 KiB chat batch of JSON lines therefore reaches the client cut in the middle of a line. remote.pumpChat keeps the unfinished tail of a line and joins it with the next Recv. Parsing one Recv at a time only worked while events were tiny.
Daemon chat state (D17): Daemon.chatLogs[id] is a *chatLog, which holds a stream.Log, the pending permissions and the wake subscribers. Its sink is attached with local.Chats.OpenAttached when agents.open runs. Attach delivery pulls from the log (ReadFrom(next)), so a reader that falls behind the cap gets a gap event. Synthesized state and pending-permission lines carry Seq 0 and are never acked.
Tests wait on log state without sleeping by calling cl.subscribe(). Append and Ack both wake subscribers. The batch clock is Daemon.chatClock, set through startDaemon's setup func.
Separate issue: TestAConnectionFromAnotherUIDIsClosedBeforeHello already had a -race failure (test logs helper vs socket.go) before this work.
