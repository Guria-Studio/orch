---
id: 20261219-local-files-transfer-test-hook-by-root-and-tests
title: 'local.Files.Transfer: test hook by root, and tests in package local that hang or fail for unrelated reasons'
area:
    - internal/workspace/local/**
tags:
    - transfer
    - tests
    - files
source: agent
task: F19.2.T1
created: "2026-12-19"
---

- files_transfer.go has `transferBeforeItem sync.Map` (root -> func(item string)). It runs before each item's turn, after the preflight and while the per-root lock is held. Tests use it to delete an item (files.vanished), cancel the context, or hold one batch so they can check that a second batch waits (transfer_lock.go). It is keyed by root so tests running in parallel never see each other's hook. Delete it in t.Cleanup.
- The helper and type are called `transfer`, so a test helper can't use that name (doTransfer is used).
- Preflight also counts names claimed by earlier items of the same batch (x/a.txt + y/a.txt → a conflict on y/a.txt).
- A copy copies under `.<name>.orch-partial-<hex>` and trashes the existing entry only once the copy is complete, then renames.
- Running all of internal/workspace/local with -race and -count>1 times out on TestListPaths50kFiles. Narrow it with -run. On a Mac with codex/gemini installed, agents_test.go (TestFindCLI, TestConnectedAgents*) fails locally for reasons that have nothing to do with your change.
