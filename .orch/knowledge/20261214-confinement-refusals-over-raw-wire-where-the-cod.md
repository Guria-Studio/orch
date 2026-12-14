---
id: 20261214-confinement-refusals-over-raw-wire-where-the-cod
title: 'Confinement refusals over raw wire: where the code lives and which ones are plain errors'
area:
    - internal/workspace/daemon/**
    - internal/workspace/local/**
tags:
    - confinement
    - wire
    - NFR-5
source: agent
task: F6.6.T1
created: "2026-12-14"
---

internal/workspace/daemon/confine_test.go replays PRD 001 FR-4 cases against a loopback daemon with bare wire.Conn calls (folders.sync registers P, then files.*/git.*/search.paths/term.open/upload.begin).
- Root refusals arrive coded (-32001): files.not_added / files.not_a_worktree. files.Worktrees always says files.not_added for a non-project root.
- git.Status and git.Commit carry the refusal in their result (errorCode), not as an error. Status dropped the code until F6.6.T1 (local/git.go).
- A path leaving an admitted root (absolute rel, .., a symlink out) is refused by os.Root ("path escapes from parent") or by the Files rel check ("leaves the folder", "is not a path inside the folder"): plain -32603 errors, no code. Giving them one means editing files.go and the page's translations.
- files.Image refuses a non-image extension before it admits: use .png names to exercise its admission.
- A fake task worktree without git: <P>.worktrees/T1/.git = "gitdir: <P>/.git/worktrees/T1" plus <P>/.git/worktrees/T1/gitdir naming the worktree's .git back.
