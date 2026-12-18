---
id: 20261205-orch-db-only-on-the-machine-that-holds-the-project
title: orch.db is opened only on the machine that holds the project
kind: rule
area:
    - desktop/*.go
    - internal/state/**
    - internal/project/**
tags:
    - desktop
    - remote
    - state
source: operator
created: "2026-12-05"
---

orch.db uses SQLite WAL, the run lock is a file lock and liveness is a pid check, and stop reaches a run as an event row (internal/state/open.go, internal/project/steer.go). None of that works across machines or over a network filesystem. For a remote project the desktop asks the server side, which opens the database locally; it never opens, copies or mounts a remote orch.db.
