---
id: 20261214-moving-desktop-git-go-keep-runner-aliases-in-des
title: 'Moving desktop git.go: keep runner aliases in desktop, white-box tests go with the code'
area:
    - internal/workspace/local/**
    - desktop/git*.go
    - desktop/taskdiff*.go
    - desktop/grep.go
source: agent
task: F6.4.T1
created: "2026-12-14"
---

local.GitService (internal/workspace/local/git.go) holds the git logic; desktop/git.go only routes (remote vs local.GitService) and keeps gitCall/gitOut/runGit/errGitMissing/failure/containedIn/gitRelPath as aliases of local exports, plus g.git/g.gitCtx built on local.GitArgs, because taskdiff*.go, grep.go and their tests still use them (F6.4.T2/T4 can drop them). desktop tests swap g.run/g.now/g.trash after newGit: newGit's closures read the fields at call time. White-box tests (parsers, allow-list, tokens, invalidate) moved to local/git_test.go behind a gitT wrapper that keeps context-free calls; desktop test uses a ticking g.now instead of invalidate. Never run `go fmt ./pkg`: it reformats files you do not own. Untracked-file Discard on the bare local host answers not implemented until Files.Trash moves (GitOptions.Trash nil).
