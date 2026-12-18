---
id: 20261205-desktop-streamed-output-is-batched-and-capped
title: Streamed output (terminals, agents, search) is batched, capped and resumable
kind: rule
area:
    - desktop/*.go
    - desktop/frontend/src/**
tags:
    - desktop
    - remote
    - performance
source: operator
created: "2026-12-05"
---

Output that streams to the page (PTY bytes, agent updates, search results) is sent in batches with a named size and time cap, with backpressure, and a client that reconnects can resume from a known offset or an explicit gap marker. One event per read with no cap is fine on loopback and breaks over SSH. Tests drive batching with injected clocks or channels, never sleeps.
