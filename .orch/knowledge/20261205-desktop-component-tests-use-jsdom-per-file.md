---
id: 20261205-desktop-component-tests-use-jsdom-per-file
title: Desktop component tests mount with @testing-library in jsdom, per file
kind: rule
area:
    - desktop/frontend/src/**
tags:
    - desktop
    - tests
    - frontend
source: operator
created: "2026-12-05"
---

Logic still goes in a pure src/*.ts with a sibling *.test.ts. When the behaviour lives in a component (effects, refs, event wiring), add a *.test.tsx whose first line is `// @vitest-environment jsdom`, mount it with @testing-library/react (render, screen, fireEvent; call cleanup in afterEach, there are no vitest globals) and assert what the user sees, not component internals. The default environment stays node: never switch it in vite.config.ts. No time.Sleep/setTimeout waits and no wall-clock asserts: wait with findBy*/waitFor on the DOM, or on resolved promises. See src/shell/ErrorBoundary.test.tsx.
