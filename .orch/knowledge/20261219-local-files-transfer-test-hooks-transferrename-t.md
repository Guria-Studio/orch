---
id: 20261219-local-files-transfer-test-hooks-transferrename-t
title: 'local.Files.Transfer test hooks: transferRename / transferWriter are package vars, tests using them must not be parallel'
area:
    - internal/workspace/local/**
    - internal/workspace/daemon/**
tags:
    - transfer
    - exdev
    - tests
source: agent
task: F19.2.T2
created: "2026-12-19"
---

files_transfer.go has two package-level hooks besides transferBeforeItem: transferRename (the first rename of a move; tests return &os.LinkError{Err: syscall.EXDEV} to force the staged fallback) and transferWriter (wraps each file writer of a staged copy; tests fail or cancel half-way). They are plain vars, not keyed by root, so a test that swaps one must not call t.Parallel and must restore it in t.Cleanup (see files_transfer_exdev_test.go injectEXDEV/wrapWriter).
- The staged copy checks ctx on every Read (ctxReader) and between entries; on any error the staging entry (.<name>.orch-partial-*) is RemoveAll'd and the source is untouched. A staged move removes the source only after the final rename.
- Daemon-side cancellation can't use the local hooks (other package): TestRemoteFilesTransferOutlivesACancelledCall moves 2000 files, polls for the first on disk, cancels, then waits for the last. Removing WithoutCancel in handlers_files.go makes it fail.
- internal/workspace/local agents_test.go fails on a machine with codex/gemini installed (findCLI finds them); unrelated to Transfer.
