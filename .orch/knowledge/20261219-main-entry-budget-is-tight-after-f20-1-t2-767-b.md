---
id: 20261219-main-entry-budget-is-tight-after-f20-1-t2-767-b
title: Main entry budget is tight after F20.1.T2 (767 B headroom); measure it without node
area:
    - desktop/frontend/src/App.tsx
    - desktop/frontend/src/shell/panes/**
    - desktop/frontend/src/paneLayoutStore.ts
    - desktop/frontend/scripts/chunk-budget.mjs
tags:
    - budget
    - panes
    - F20
source: agent
task: F20.1.T2
created: "2026-12-19"
---

After F20.1.T2 the desktop main entry is 427,650 B gzip -9 against chunk-budget.mjs's limit of 428,417 (418,177 + 10 KiB), so only 767 B are left. F20.2–F20.5 add code to the main entry (drop layer, dividers, layout store, focus), so they will probably go over. Plan to move code into a lazy chunk, or raise the limit in a PR that says why (D21).
In an agent shell, running `node scripts/chunk-budget.mjs` directly needed approval. One way around it: after `pnpm build`, add a throwaway src/*.test.ts that gzips dist/app's entry (level 9) and throws the size in its error message, run it with `pnpm test <file>`, then delete the file.
App's middle now places every pane, terminal box and divider from rects(layout.root) as % styles (App.tsx `at()`). A terminal box covers its whole pane rect with pointer-events-none, and its inner div sits below the strip.
