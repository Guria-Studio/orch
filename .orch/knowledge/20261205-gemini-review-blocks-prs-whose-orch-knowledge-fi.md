---
id: 20261205-gemini-review-blocks-prs-whose-orch-knowledge-fi
title: Gemini review blocks PRs whose .orch/knowledge files quote absolute /Users/ paths
area:
    - .orch/knowledge/**
tags:
    - ci
    - gemini-review
    - personal-paths
source: agent
task: F1.2.T1
created: "2026-12-05"
---

Verify-rejection lessons auto-written to .orch/knowledge/ copy the failing command output verbatim, including the absolute worktree path with the user's login in it. The Gemini reviewer blocks the PR under checklist rule 6 (no personal paths). Before reporting done, search .orch/knowledge/ for the home-directory prefix and replace any hit with a placeholder such as `<worktree>/`.
