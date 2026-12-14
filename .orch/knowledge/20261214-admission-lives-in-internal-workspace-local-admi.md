---
id: 20261214-admission-lives-in-internal-workspace-local-admi
title: Admission lives in internal/workspace/local (Admit, TaskWorktree, ListWorktrees over Roots)
area:
    - internal/workspace/local/**
    - internal/workspace/daemon/**
    - desktop/files.go
    - desktop/worktrees.go
    - desktop/terminal.go
tags:
    - admission
    - worktree
    - roots
    - terminals
source: agent
task: F6.1.T2
created: "2026-12-14"
---

- local.Admit(ctx, roots, root) is the one admission: exact match of an added folder (projects or others), else a verified task worktree (local.TaskWorktree, C1 steps 1-6); refusals are files.not_added / files.not_a_worktree / files.worktree_gone (local.ErrNotAdded etc.). A nil Roots admits nothing; an error from Roots is returned as is.
- The local host implements local.Admitter (Admit over Options.Roots). local Terminals.Open admits any non-empty dir itself; "" still means Options.Home, which is how the daemon (Roots nil until its folder registry) keeps opening terminals.
- Desktop: Files.open, Projects.taskWorktree/liveWorktree and Files.Worktrees delegate to local through Projects.roots (an adapter over portfolioRoots). newLocalHost now takes *Projects (main.go passes it) so the desktop host's Open does not refuse added folders. desktop's maxWorktrees var is passed as ListWorktrees' limit, so the desktop test that lowers it still works.
