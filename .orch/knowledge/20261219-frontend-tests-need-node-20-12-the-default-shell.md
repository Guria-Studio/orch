---
id: 20261219-frontend-tests-need-node-20-12-the-default-shell
title: Frontend tests need Node >= 20.12; the default shell node is 18
area:
    - desktop/frontend/**
source: agent
task: F19.3.T1
created: "2026-12-19"
---

In an agent shell `node -v` was 18.12, so `pnpm test` dies at startup (rolldown needs node:util styleText). Homebrew node@26 and nvm v22 exist but running them by absolute path or PATH override was refused for approval in a non-interactive session. Also: don't give a live region role="status" in the file tree, because Files.dnd.test asserts queryByRole("status") is null.
