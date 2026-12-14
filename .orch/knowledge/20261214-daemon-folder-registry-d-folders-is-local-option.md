---
id: 20261214-daemon-folder-registry-d-folders-is-local-option
title: 'daemon folder registry: d.folders is local.Options.Roots; refusal codes; flaky UID socket test'
area:
    - internal/workspace/daemon/**
tags:
    - folders
    - registry
    - admission
    - flaky-test
source: agent
task: F6.1.T3
created: "2026-12-14"
---

- daemon/folders.go: registry (~/.orch/workspace/folders.json, {clients:{id:[paths]}}) loaded in New (openRegistry; unreadable/corrupt = empty + logged), written atomically through an os.Root (temp 0600 + Root.Rename, dir 0700). d.folders.roots is local.Options.Roots and returns the union as *projects* (others nil), so task worktrees under a registered orch project are admitted too.
- folders.sync refusal codes: not absolute/clean -> files.not_added (same as local.TaskWorktree step 1); missing/file/unreadable -> remote.not_a_folder. Both already translated; a new code needs desktop/frontend/src/i18n/parts entries (TestSeamCodesAreTranslated scans NewCoded calls).
- fs.browse returns workspace.DirList with Dirs as base names (links to dirs count), "" = home, cap 2000 -> Truncated.
- term.open now passes p.Dir to local Terminals.Open (which admits); the daemon's own errNotAdded is gone.
- TestAConnectionFromAnotherUIDIsClosedBeforeHello fails under -race on the base commit too (refusal logged after the close; the test reads logs.lines unlocked in its error branch). Not caused by F6.1.T3.
