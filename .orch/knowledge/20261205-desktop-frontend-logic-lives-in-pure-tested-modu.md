---
id: 20261205-desktop-frontend-logic-lives-in-pure-tested-modu
title: Desktop frontend logic lives in pure tested modules; Monaco only lazy
kind: rule
area:
    - desktop/frontend/src/**
tags:
    - desktop
    - frontend
    - monaco
source: operator
created: "2026-12-05"
---

Logic goes in a pure src/*.ts with a sibling *.test.ts; components stay thin. Monaco is imported only through shell/monacoSetup.ts inside a lazy chunk, never into the main bundle. See src/editor.ts:1-4, shell/Files.tsx:582-584, shell/monacoSetup.ts:6-7.
