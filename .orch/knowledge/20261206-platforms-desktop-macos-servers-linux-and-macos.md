---
id: 20261206-platforms-desktop-macos-servers-linux-and-macos
title: 'Targets: desktop on macOS, servers on Linux and macOS; Windows is not a target'
kind: rule
area:
    - internal/workspace/**
    - desktop/**
    - cmd/**
tags:
    - platform
    - remote
source: operator
created: "2026-12-06"
---

The desktop app runs on macOS. The remote workspace's server side runs on Linux and macOS, on x86_64 and arm64 (docs/prd/002-remote-workspace.md, user decision 3). Windows behaviour is not a requirement: a review must not ask for it or block on it (drive letters, backslash separators, UNC paths, Windows-only APIs). Tests still prefer portable fixtures (t.TempDir, filepath.Join) over hard-coded absolute paths such as /Users/me/app.
