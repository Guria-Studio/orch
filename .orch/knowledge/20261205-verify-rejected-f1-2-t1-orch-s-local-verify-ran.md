---
id: 20261205-verify-rejected-f1-2-t1-orch-s-local-verify-ran
title: 'Verify rejected F1.2.T1: orch''s local verify ran `cd desktop/frontend && pnpm typecheck && pnpm test…'
area:
    - desktop/worktrees.go
    - desktop/worktrees_test.go
    - desktop/files_test.go
tags:
    - verify
source: verify
task: F1.2.T1
created: "2026-12-05"
---

The local verify rejected an attempt at F1.2.T1:
orch's local verify ran `cd desktop/frontend && pnpm typecheck && pnpm test` in your working dir and it failed (exit status 1):
```
> orch-desktop@0.0.0 typecheck /Users/al3jandro/orca/orch.worktrees/F1.2.T1/desktop/frontend
> tsc
sh: tsc: command not found
ELIFECYCLE  Command failed.

The attempt that passed: Completed C1 in desktop/worktrees.go. Files.Worktrees and taskWorktree now Lstat the parent and the root and refuse symlinks, open the worktree with os.Root.OpenRoot, and resolve the .git gitdir (including relative links) with EvalSymlinks into <P>/.git/worktrees/<name>. They also check that the back-pointer leads back to the root, accept the legacy <P>/.worktrees layout (Legacy: true), return files.worktree_gone when the root is missing, and cap the listing at maxWorktrees=500 with Truncated. desktop/worktrees_test.go has a table test that refuses every FR-4 case with a coded error, plus tests for relative links, the legacy layout, a removed worktree and truncation. desktop/files_test.go checks that Read, Write and List refuse a symlink pointing out of a worktree, and that Git.Status does not follow it. The earlier rejection came from missing frontend node_modules, not the code. After pnpm install, typecheck and vitest pass (458 tests), and go test in desktop/ passes.
