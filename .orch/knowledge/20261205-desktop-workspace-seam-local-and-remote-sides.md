---
id: 20261205-desktop-workspace-seam-local-and-remote-sides
title: Desktop work goes through one workspace seam with a local and a remote side
kind: rule
area:
    - desktop/*.go
tags:
    - desktop
    - remote
    - architecture
source: operator
created: "2026-12-05"
---

A bound method that touches files, git, processes or orch state calls the workspace seam, never os/exec or the filesystem directly from the Wails layer. The seam has a local side (this machine) and a remote side (a server over SSH); the page and the bound methods must not care which one serves a folder. New services start behind the seam. See docs/arch/000-discovery.md section 3.7 (65 of 97 bound methods would have to run on the server).
