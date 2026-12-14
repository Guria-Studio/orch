---
id: 20261214-run-stop-tests-count-sigterms-through-local-sign
title: 'run stop tests: count SIGTERMs through local.signalPID, not helper output (signals coalesce)'
area:
    - internal/workspace/local/**
    - internal/workspace/daemon/**
tags:
    - run.stop
    - signals
    - testing
source: agent
task: F7.2.T2
created: "2026-12-14"
---

- local/runstop.go sends signals through the package var signalPID (= syscall.Kill). Two SIGTERMs sent close together can merge into one pending signal, so a helper printing "term N" cannot prove an extra signal was NOT sent. Wrap signalPID in the test to count sends (no t.Parallel in package local, so swapping the var is safe).
- A test helper with its own mode can live in a test file's init() (package local), checked before TestMain (which lives in init_test.go, package local_test): env ORCH_RUNSTOP_TEST_HELPER + argv "orch run --project-root <root>".
- A run started outside RunStart: exec the test binary yourself, read its stdout through a pipe ("locked", "term N") and cmd.Wait on it. No sleeps.
- Start-time check: RunJSON.ProcStart equality when run.json names the lock's pid, else the process start (/proc btime+ticks, or macOS `ps -o lstart=` with LC_ALL=C) must be at or before the lock's started time + 2 s.
- daemon TestAConnectionWhoseUIDCannotBeReadIsClosed has a pre-existing -race data race in the test's log capture (daemon_test.go:68 vs socket_test.go:204).
