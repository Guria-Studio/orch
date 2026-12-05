---
id: 20261205-desktop-walks-reads-and-git-calls-are-capped-tim
title: Desktop walks, reads and git calls are capped, timed out and report truncation
kind: rule
area:
    - desktop/*.go
tags:
    - desktop
    - performance
source: operator
created: "2026-12-05"
---

Every walk, read or git call has a named cap and a timeout, skips .git and node_modules, and reports truncation in its result. See desktop/files.go:219-222, desktop/prompt.go:171, desktop/git.go:64-76.
