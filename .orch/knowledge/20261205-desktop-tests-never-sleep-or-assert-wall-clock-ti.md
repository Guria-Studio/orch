---
id: 20261205-desktop-tests-never-sleep-or-assert-wall-clock-ti
title: Desktop tests never sleep or assert wall-clock time
kind: rule
area:
    - desktop/**/*_test.go
    - desktop/frontend/src/**/*.test.ts
tags:
    - desktop
    - tests
    - flaky
source: operator
created: "2026-12-05"
---

A test never waits with time.Sleep (or setTimeout) and never asserts elapsed time: loaded CI runners make both flaky, and the Gemini review blocks them (CHECKLIST rule 22). Synchronize on what the code under test signals: a channel, a sync.WaitGroup, a done context, or a returned promise. For timeouts and caps, inject the clock or the deadline (a context whose deadline the test controls) and assert the behaviour (cancelled, truncated, error code), not the duration. For performance, assert a deterministic proxy (calls made, items scanned, top-K on a large fixture). This cost #664, #666, #667 and #670 a CI round each on 2026-12-05.
