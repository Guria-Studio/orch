---
id: 20261219-main-entry-budget-the-local-767-b-headroom-figur
title: 'Main entry budget: the local 767 B headroom figure was wrong; CI measured F20.1.T2 over by ~330 B'
area:
    - desktop/frontend/src/App.tsx
    - desktop/frontend/scripts/chunk-budget.mjs
    - desktop/frontend/src/shell/panes/**
tags:
    - bundle
    - chunk-budget
    - lazy
source: agent
task: F20.1.T2
created: "2026-12-19"
---

F20.1.T2's first attempt estimated the main entry locally at 427,650 B, which would have left 767 B under the limit. CI measured about 418.7 KB (~428.7 KB raw) against a limit of 418,177 + 10,240, so it was about 330 B over and the budget step failed. Don't trust a local estimate within ~1 KB of the limit.
The fix: App.tsx now lazy-loads SkillsView (shell/Skills.tsx) and GitDiffView (shell/GitDiff.tsx), each behind its own Suspense. Only App imports them, and neither is on screen at first paint. This was not measured locally, because pnpm install needed approval in the agent shell; CI's figure is the one to read.
More lazy candidates that only App imports: TaskDiffTab, InitOrchDialog, QuickOpen.
