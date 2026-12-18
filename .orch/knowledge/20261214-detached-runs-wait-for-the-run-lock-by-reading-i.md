---
id: 20261214-detached-runs-wait-for-the-run-lock-by-reading-i
title: 'detached runs: wait for the run lock by reading its pid, never by flock probing; test helper blocks on a FIFO'
area:
    - internal/workspace/local/**
    - internal/workspace/daemon/**
tags:
    - run.start
    - runlock
    - flock
    - re-exec
    - fifo
source: agent
task: F7.2.T1
created: "2026-12-14"
---

- local/runs.go Runs.Start waits until the started `orch run` holds its lock by reading pid=<child> from the lock file (readLockFile), not by polling project.RunLockHeld. With a 10 ms RunLockHeld probe (it takes a shared flock) the rotation test stalled ~60 s per run on macOS and the test's blocking flock waited on a holder. The exact mechanism was not confirmed, but a repeated flock probe can also make the run's own LOCK_EX|LOCK_NB fail. Don't poll flocks while a run starts.
- runs_test.go TestMain: when ORCH_RUNS_TEST_HELPER=1 and argv is "orch run --project-root <root>", the test binary is the run. It takes the real engine.AcquireRunLock and blocks opening <root>/release.fifo (syscall.Mkfifo). The test releases it by opening the FIFO O_WRONLY, then waits for the exit with a blocking syscall.Flock LOCK_EX on run.lock. Nothing sleeps.
- local/runs_test.go must import internal/engine under an alias (orchengine): local/search.go already declares an `engine` identifier.
- local.Options.OrchBin != "" is what enables run.start on a host (the daemon sets it via runBinary(home, Build)). The desktop's local host leaves it "" and still answers "not implemented".
- `go fmt ./internal/workspace/...` rewrites a dozen files that are not yours (pre-existing drift). Format only the files you touched.
