---
id: 20261218-gosec-g304-on-the-git-file-read-needs-a-nosec-co
title: 'gosec G304 on the .git file read needs a #nosec comment'
area:
    - internal/workspace/local/
tags:
    - lint
    - gosec
    - G304
source: agent
task: F13.5.T1
created: "2026-12-18"
---

CI's go-lint (gosec, golangci v2.13.2) flags os.Open(path) with a variable path as G304. The repo's convention for an already-admitted path is an inline `// #nosec G304 -- <reason>` on that line (see internal/router/router.go, internal/tunnel/manager.go). headactivity.go firstLine now carries one. Tests are exempt from gosec via .golangci.yml, so only non-test code needs it.
