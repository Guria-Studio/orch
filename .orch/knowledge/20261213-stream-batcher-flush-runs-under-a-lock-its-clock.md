---
id: 20261213-stream-batcher-flush-runs-under-a-lock-its-clock
title: 'stream.Batcher: flush runs under a lock, its clock is injected, and it starts no goroutine'
area:
    - internal/workspace/stream/**
    - internal/workspace/local/**
    - internal/workspace/daemon/**
tags:
    - stream
    - batcher
    - ring
    - clock
source: agent
task: F5.4.T1
created: "2026-12-13"
---

- stream.Batcher calls its flush func while holding flushMu. That keeps batches in order and stops them overlapping. A flush func must not call Write, Flush or Close on the same batcher, or it deadlocks.
- A write that fills a batch is flushed in the writer's goroutine, so a slow flush (a DATA frame send) slows the writer. The ring is the part that never blocks: drain the PTY into stream.Ring and batch from the ring.
- The Clock interface only has AfterFunc. RealClock{} (or a nil clock) uses time.AfterFunc. Tests use a fakeClock (batcher_test.go) and call Advance, never sleep.
- Every timer has a generation number, so a timer that fires after a size flush, Flush or Close has already taken its batch does nothing.
- Ring.ReadFrom(off) returns start=End and no gap when off is at or past the end, and reads a negative off as 0. It returns a copy.
- In the sandbox golangci-lint is not installed and gofmt needs approval. `go vet` and `go fmt ./pkg/` both run.
