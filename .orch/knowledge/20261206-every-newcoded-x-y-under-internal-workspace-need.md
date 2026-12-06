---
id: 20261206-every-newcoded-x-y-under-internal-workspace-need
title: Every NewCoded("x.y") under internal/workspace/** needs en/es/pt in desktop/frontend/src/i18n/parts
area:
    - internal/workspace/**
    - desktop/frontend/src/i18n/parts/remote.ts
tags:
    - i18n
    - coded
    - wire
source: agent
task: F5.1.T2
created: "2026-12-06"
---

internal/workspace/codes_test.go (TestSeamCodesAreTranslated) walks every non-test .go file under internal/workspace, subpackages included (wire/, daemon/, remote/…), and fails for any NewCoded("<literal code>") that has no "code.<code>" entry in en, es and pt under desktop/frontend/src/i18n/parts. So a new remote.* code emitted from a subpackage means editing parts/remote.ts in the same task, even if that file is not in the task's file list. F5.1.T2 emits remote.offline, remote.protocol and remote.busy. Also: wire.Conn's reader goroutine must never block on the writer (net.Pipe is synchronous, so two readers each waiting on their own writer deadlock). What the reader owes goes out elsewhere, always with a count bound: PONGs and $/cancel through bounded queues drained by one controlLoop goroutine, responses from the handler goroutines that MaxCallsInFlight bounds.
