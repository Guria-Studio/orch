---
id: 20261205-desktop-verify-fails-with-tsc-command-not-found
title: 'desktop verify fails with ''tsc: command not found'' in a fresh worktree: run pnpm install first'
area:
    - desktop/**
tags:
    - verify
    - pnpm
    - worktree
source: agent
task: F1.2.T1
created: "2026-12-05"
---

orch's local verify runs `cd desktop/frontend && pnpm typecheck && pnpm test`. A fresh task worktree has no desktop/frontend/node_modules (it is gitignored), so tsc is missing and verify rejects the task even when the Go work is correct. Fix: run `pnpm install --frozen-lockfile` in desktop/frontend before reporting done, then rerun typecheck + test. This happened to both F1.1.T1 and F1.2.T1.
