---
id: 20261205-desktop-no-folder-without-files-open-agents-included
title: No folder reaches a process or a read without Files.open, agent working directories included
kind: rule
area:
    - desktop/*.go
tags:
    - desktop
    - security
    - remote
source: operator
created: "2026-12-05"
---

A folder that comes from the page is admitted only through Files.open (the os.Root confinement, task worktrees included), on whichever side serves it, local or remote. That covers the working directory of a terminal, an agent (ChatService.Open projectDir), a git call and a search, not only file reads. See docs/arch/000-discovery.md 3.7 (chat.go skips the check today).
