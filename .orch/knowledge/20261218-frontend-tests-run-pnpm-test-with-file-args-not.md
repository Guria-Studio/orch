---
id: 20261218-frontend-tests-run-pnpm-test-with-file-args-not
title: 'Frontend tests: run pnpm test with file args, not --'
area:
    - desktop/frontend/src/**
tags:
    - vitest
    - pnpm
    - worktree
source: agent
task: F12.3.T1
created: "2026-12-18"
---

A fresh worktree has no desktop/frontend/node_modules: run `pnpm install --frozen-lockfile` there first. Then `pnpm test src/x.test.ts src/y.test.ts` runs only those files. `pnpm test -- src/x.test.ts` ignores the filter and runs all ~114 files. Under that full-suite load App.remote.test.tsx can fail one findByRole at 2s; it passes alone, so rerun it alone before blaming your change. Node is v26 here, so vitest 5 runs without a Node 18 workaround.
