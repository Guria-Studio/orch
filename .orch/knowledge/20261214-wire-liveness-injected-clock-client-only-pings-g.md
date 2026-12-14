---
id: 20261214-wire-liveness-injected-clock-client-only-pings-g
title: 'wire liveness: injected Clock, client-only pings, GOAWAY needs a write fence'
area:
    - internal/workspace/wire/**
tags:
    - wire
    - liveness
    - goaway
    - clock
source: agent
task: F5.2.T4
created: "2026-12-14"
---

F5.2.T4 added liveness.go to internal/workspace/wire:
- NewConnWith(rwc, side, Options{Clock}) is the constructor that takes a clock; NewConn is NewConnWith with zero Options. Only the Client side runs livenessLoop (it pings every 5 s and is dead after 15 s with no frame, remote.timeout). The Daemon side only answers PINGs.
- Every frame read calls noteFrame(); silence is measured as clock.Now().Sub(born), so a wall-clock jump cannot kill the link. A tick checks the deadline BEFORE it queues a PING, so a test that reads a PING after Advance knows the link was found alive.
- PINGs go through controlLoop (c.pings, cap 1, non-blocking), so a stuck writer never stops the deadline check.
- Tests: fakeClock in liveness_test.go. After writing a PONG, call notifyBarrier before advancing the clock again: a WriteFrame on net.Pipe returns before the reader has processed the frame.
- writer marks an item taken BEFORE it writes it. To close right after a frame really went out, GoAway hands over an empty Control item as a fence. Reuse that if you need "written, then close".
- GoAway sets c.leaving, and shutdown then reports that reason whatever closes the conn (for example the EOF that follows). A GOAWAY read off the wire: an empty payload is remote.offline, a payload that is not a code is remote.protocol, otherwise it becomes NewCoded(reason).
