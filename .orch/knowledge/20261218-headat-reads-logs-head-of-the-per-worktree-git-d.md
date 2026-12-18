---
id: 20261218-headat-reads-logs-head-of-the-per-worktree-git-d
title: headAt reads logs/HEAD of the per-worktree git dir, not the repo's
area:
    - internal/workspace/local/headactivity.go
    - internal/workspace/local/headactivity_test.go
tags:
    - headAt
    - git
    - worktree
    - overview
source: agent
task: F13.5.T1
created: "2026-12-18"
---

folderHeadAt(root) resolves the git dir: <root>/.git if it is a directory, else the gitdir: pointer in the .git file (a linked worktree's own dir, <repo>/.git/worktrees/<name>). headActivity stats logs/HEAD there, falling back to HEAD. A test that wants a worktree's time must set the worktree's git dir, not the main checkout's. Real commits leave logs/HEAD set, so overview tests that asserted headAt == "" against the stub now expect non-empty values. Tests set times with os.Chtimes on fixed Unix instants; no sleeps.
