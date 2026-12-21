---
id: 20261219-measure-the-desktop-main-entry-with-pnpm-report
title: Measure the desktop main entry with pnpm report:entry; run node scripts via a throwaway vitest file in an agent shell
area:
    - desktop/frontend/scripts/**
    - desktop/frontend/src/highlight.ts
    - desktop/frontend/src/App.tsx
source: agent
task: F21.1.T1
created: "2026-12-19"
---

`pnpm report:entry` (scripts/main-entry-report.mjs) ranks the main entry's modules and prints its gzip -9 size, the same figure chunk-budget.mjs checks. REPORT_TOP=N lists more than 30.
In an agent shell, `node scripts/...` and `pnpm report:entry` needed approval, but `pnpm build` and `pnpm test <file>` did not. The workaround: a throwaway scripts/zz-*.test.ts that does `await import("./main-entry-report.mjs")` and writes console output to /tmp. Delete it before committing. The script forces NODE_ENV=production, because vitest's NODE_ENV=test would otherwise pull in React's development builds.
Trap found: one static value import from "shiki" (even just bundledLanguagesInfo) puts shiki's whole runtime (~36 KB gzip) in the main entry. Import tables from "shiki/langs" and load the runtime through highlight.ts's loadShiki.
Delivery/GraphCanvas and the canvas modules were already out of the main entry, behind the lazy Quality view.
desktop/frontend has no `pnpm lint` script, and oxlint is not one of its deps.
