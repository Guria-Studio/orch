---
id: 20261205-desktop-bound-methods-reach-folders-only-through
title: Desktop bound methods reach folders only through Files.open
kind: rule
area:
    - desktop/*.go
tags:
    - desktop
    - security
source: operator
created: "2026-12-05"
---

Every bound method that touches a folder goes through Files.open (an os.Root on a folder the person added) and never builds an absolute path itself. See desktop/files.go:499-507 and docs/arch/000-discovery.md section 3.3.
