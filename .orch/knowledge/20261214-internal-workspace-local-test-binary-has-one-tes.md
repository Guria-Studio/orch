---
id: 20261214-internal-workspace-local-test-binary-has-one-tes
title: internal/workspace/local test binary has ONE TestMain (init_test.go); other re-exec helpers hook into it
area:
    - internal/workspace/local/**
tags:
    - testmain
    - re-exec
    - merge
source: agent
task: F7.2.T1
created: "2026-12-14"
---

package local (internal test files) and package local_test (external) link into one test binary, so only one TestMain may exist across both. It lives in init_test.go (package local_test) and plays `orch init`; runs_test.go (package local) exports RunsTestHelper(), which TestMain calls first to play `orch run --project-root` when ORCH_RUNS_TEST_HELPER=1. A new re-exec helper: export it from an internal _test.go file and call it from that TestMain — the external package can see internal test exports, never the reverse. Merging two branches that each added a TestMain shows no git conflict, only "multiple definitions of TestMain" at test time.
