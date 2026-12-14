---
id: 20261214-wire-property-test-keep-it-cheap-under-race-cut
title: 'wire property test: keep it cheap under -race, cut frames few times not byte by byte'
area:
    - internal/workspace/wire/**
tags:
    - wire
    - property-test
    - fuzz
    - race
source: agent
task: F5.2.T5
created: "2026-12-14"
---

internal/workspace/wire/property_test.go runs 1,000 seeded workloads (the seed is in the subtest name: -run 'TestWireDeliversEverythingOnceInOrder/seed=N$'). Splitting every write into tiny pieces over net.Pipe made it take 145 s under -race. Each net.Pipe Write is a goroutine handoff, so the cost grows with the number of pieces. The chopper now makes 0-4 cuts at random places per frame, and only frames of at most HeaderLen+8 bytes may go byte by byte. The runs use t.Parallel and stream sizes past StreamWindow come up 3% of the time: about 22 s with -race. A mutation must be a delivery bug to fail it. Interleaving two fragmented messages is NOT one, because the reassembler accepts interleaving. FuzzReadFrame measures allocation with runtime.MemStats TotalAlloc around each ReadFrame (cap MaxPayload + 4 KiB). Its corpus is testdata/fuzz/FuzzReadFrame.
