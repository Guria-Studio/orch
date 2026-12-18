---
id: 20261214-daemon-tests-test-binary-re-exec-via-testmain-ar
title: 'daemon tests: test-binary re-exec via TestMain, argv[0]="orch", stopping a detached daemon'
area:
    - internal/workspace/daemon/**
    - internal/cli/workspace.go
    - internal/cli/testscript_bg_test.go
tags:
    - daemon
    - testscript
    - re-exec
    - detached
source: agent
task: F5.3.T2
created: "2026-12-14"
---

- daemon.StartServe runs os.Executable() with argv {"orch","workspace","serve"} — argv[0] is set explicitly to "orch" so testscript's Main (which dispatches on filepath.Base(os.Args[0])) and the daemon package's TestMain (attach_test.go: os.Args[1:]=="workspace serve" → childServe) both work when the running binary is a test binary.
- daemon package TestMain also has ORCH_DAEMON_TEST_ATTACH=1 → childAttach (an attach process a test kills by process group). Check argv before the env var: the daemon grandchild inherits the env.
- A detached daemon isn't the test's child once the attach exits: stop it from the HELLO's pid (attach_test.go stopDaemonAt: SIGTERM, Wait4, else watch kill(pid,0)); in testscript use `stoppid TERM` (testscript_bg_test.go), which reads "pid": from the last command's stdout.
- connectStarting(ctx, socket, start, tick) is the seam: ctx's deadline is the 5 s wait, tick the retry clock; a passed deadline is remote.timeout.
- Pre-existing flakes seen (not from F5.3.T2): socket_test TestAConnectionFromAnotherUIDIsClosedBeforeHello races under -race -count>1; cli TestDoctorSmokeThroughTheFakeRunner and TestOnboardingMarkerIsFoundFromInsideTheProject fail locally.
