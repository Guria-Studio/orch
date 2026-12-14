---
id: 20261214-wire-writer-priority-queues-lanes-and-how-to-sen
title: 'wire writer: priority queues, lanes, and how to send a frame now'
area:
    - internal/workspace/wire/**
tags:
    - wire
    - writer
    - fairness
    - priority
source: agent
task: F5.2.T2
created: "2026-12-14"
---

F5.2.T2 replaced Conn's FIFO `out` chan, the `bulk` lock (cap-1 chan) and finishMessage with writer.go: three queues (Control, Interactive, Bulk), each a ring of lanes served one frame per lane per turn.
- Send through c.sendFrame(ctx, priority, lane, f) / c.send(f) (picks Control for PING/PONG/CREDIT/GOAWAY) / sendMessageAs(ctx, m, control). They enqueue one item and wait until the writer took its last frame (backpressure: one item per blocked sender). ctx ending before the first frame withdraws the item; after it, the item stays queued and the writer finishes it (no background goroutine).
- Lane keys are uint64: a stream's lane is its channel id; laneMessages (1<<32) holds every fragmented RPC message, so their fragments never interleave (reassembly budget); laneSingleRPC (1<<32|1) lets one-frame messages pass between them. Keep that split.
- RPC < InteractiveBelow (4 KiB encoded) is Interactive, else Bulk; $/cancel is Control. Stream DATA is Interactive unless Stream.SetPriority(Bulk) (use it for agent/run streams).
- Tests drive the writer through a gate io.Writer (writer_test.go) and count wakes (writer.wakes, writer.idle) to prove it parks; credits (F5.2.T3) should hook into take(): skip a lane with no credit rather than spinning.
