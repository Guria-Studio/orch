---
id: 20261205-regenerate-and-commit-desktop-bindings-with-ever
title: Regenerate and commit desktop bindings with every bound-method change
kind: rule
area:
    - desktop/*.go
    - desktop/frontend/bindings/**
tags:
    - desktop
    - wails
source: operator
created: "2026-12-05"
---

After adding or changing a bound method, regenerate with 'wails3 generate bindings' and commit frontend/bindings/ in the same change. CI does not check that they match (docs/arch/000-discovery.md section 8.2; desktop/build/Taskfile.yml:191).
