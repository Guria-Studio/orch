---
id: 20261205-conflict-with-develop-in-desktop-frontend-src-i1
title: Conflict with develop in desktop/frontend/src/i18n/parts/worktrees.ts, desktop/frontend/src/shell/Si…
area:
    - desktop/frontend/src/i18n/parts/worktrees.ts
    - desktop/frontend/src/shell/Sidebar.tsx
    - desktop/frontend/src/shell/TaskPage.tsx
    - desktop/frontend/src/worktrees.test.ts
    - desktop/frontend/src/worktrees.ts
tags:
    - conflict
source: conflict
task: F1.3.T1
created: "2026-12-05"
---

F1.3.T1's pull request conflicted with develop in desktop/frontend/src/i18n/parts/worktrees.ts, desktop/frontend/src/shell/Sidebar.tsx, desktop/frontend/src/shell/TaskPage.tsx, desktop/frontend/src/worktrees.test.ts, desktop/frontend/src/worktrees.ts.
The base commits that touched them:
- ee08121 F1.1.T2: orch auto-commit (#657)

How the agent resolved it: Resolved the merge with develop's F1.1.T2 (worktrees.ts, worktrees.test.ts, i18n/parts/worktrees.ts, Sidebar.tsx, TaskPage.tsx), keeping F1.3.T1's side. The bare WorktreeButtons and the Files.Worktrees-on-click buttons are gone, replaced by the Worktrees list and the useWorktrees-gated task page actions. isGone/reportGone/onGone and the new i18n keys are kept. No conflict markers remain; pnpm typecheck passes and all 470 frontend tests pass (40 files).
