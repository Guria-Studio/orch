---
id: 20261205-verify-rejected-f1-1-t1-orch-s-local-verify-ran
title: 'Verify rejected F1.1.T1: orch''s local verify ran `cd desktop/frontend && pnpm typecheck && pnpm test…'
area:
    - desktop/worktrees.go
    - desktop/worktrees_test.go
    - desktop/files.go
    - desktop/browser.go
    - desktop/frontend/bindings/
tags:
    - verify
source: verify
task: F1.1.T1
created: "2026-12-05"
---

The local verify rejected an attempt at F1.1.T1:
orch's local verify ran `cd desktop/frontend && pnpm typecheck && pnpm test` in your working dir and it failed (exit status 1):
```
> orch-desktop@0.0.0 typecheck /Users/al3jandro/orca/orch.worktrees/F1.1.T1/desktop/frontend
> tsc
sh: tsc: command not found
ELIFECYCLE  Command failed.

The attempt that passed: Added desktop/worktrees.go (TaskWorktree/WorktreeList, Files.Worktrees, Projects.taskWorktree with C1 steps 1, 2 and 5), widened Files.open to fall back to the worktree resolver with coded files.not_added/not_a_worktree/worktree_gone errors, added strict Files.openAdded (used by Browser.listening and FileURL), regenerated the frontend bindings, and added desktop/worktrees_test.go. The Go tests in desktop/ pass, and the frontend typecheck and tests pass after pnpm install (the earlier failure was only a missing node_modules).
