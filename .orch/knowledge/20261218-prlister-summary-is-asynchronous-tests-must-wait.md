---
id: 20261218-prlister-summary-is-asynchronous-tests-must-wait
title: 'PRLister.Summary is asynchronous: tests must wait for the background listing'
area:
    - internal/workspace/local/**
    - desktop/sidebar*.go
    - internal/workspace/daemon/**
tags:
    - prs
    - async
    - tests
source: agent
task: F13.5.T3
created: "2026-12-18"
---

Since F13.5.T3, local.PRLister.Summary returns at once (pending first) and lists in a goroutine, once per PRMinInterval per root, single-flight.
- Tests inside package local call lister.wait() (a sync.WaitGroup) before checking call counts or the next Summary; count calls with atomic.
- Tests outside the package (desktop/sidebar_test.go) cannot call wait(): close a channel on the first List call, then re-read Snapshot until it is not pending (with a deadline).
- Drive time with a fake Clock (prs_test.go fakeClock) rather than sleeping.
- An orch project's forge comes from config.ResolvePaths(root) plus config.Load(paths.ConfigYAML, paths.Root); a plain folder's comes from vcs.DescribeRepo(root).Host.
