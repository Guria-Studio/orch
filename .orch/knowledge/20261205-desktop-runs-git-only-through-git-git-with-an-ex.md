---
id: 20261205-desktop-runs-git-only-through-git-git-with-an-ex
title: Desktop runs git only through Git.git with an explicit allow-list
kind: rule
area:
    - desktop/git*.go
tags:
    - desktop
    - git
    - security
source: operator
created: "2026-12-05"
---

git runs only through Git.git / runGit. A new subcommand is added to gitSubcommands explicitly, as a read with the read hardening, never with a denied flag. See desktop/git.go:299-383 and docs/arch/000-discovery.md section 3.4.
