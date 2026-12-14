---
id: 20261214-server-trash-files-trash-trashed-seams-index-jso
title: 'Server trash: Files.Trash/Trashed seams, index.jsonl format, go fmt trap'
area:
    - internal/workspace/local/trash*.go
    - internal/workspace/daemon/hostopts.go
source: agent
task: F6.3.T4
created: "2026-12-14"
---

internal/workspace/local/trash.go: with Options.PerVolumeTrash, Trash calls trashVolumeFor(TrashDir).dest(from) and records each move in TrashDir/index.jsonl. Every line is a full trashRecord {from,to,volume,dev,at,state}, with state "moving" (written before the rename), then "done" or "failed". For each `to`, the last line wins. Trashed skips "failed" lines and any whose `to` is gone, and returns ErrNotImplemented without PerVolumeTrash (the Mac keeps no index).
The test seams are the package vars trashRename (to inject EXDEV) and trashVolumeFor (to swap in fakeVolume). The tests in package local do not use t.Parallel, so swapping them with t.Cleanup is safe.
The rename and the free-name check run under a process mutex (trashMu), so two moves never pick the same destination name.
Trap: on macOS, resolve t.TempDir() with EvalSymlinks before building the fake volume. Trash renames from EvalSymlinks paths (/private/var/...), so prefix matching on the unresolved path misses.
Trap: `go fmt ./internal/workspace/local/` rewrites several existing unformatted files outside your scope. Revert them with git checkout.
