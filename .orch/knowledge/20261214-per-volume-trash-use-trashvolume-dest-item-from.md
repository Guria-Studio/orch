---
id: 20261214-per-volume-trash-use-trashvolume-dest-item-from
title: 'Per-volume trash: use trashVolume.dest(item) from trashvol.go; sticky bit is os.ModeSticky'
area:
    - internal/workspace/local/trash*.go
    - internal/workspace/daemon/hostopts.go
tags:
    - trash
    - D18
    - permissions
source: agent
task: F6.3.T3
created: "2026-12-14"
---

internal/workspace/local/trashvol.go: newTrashVolume(~/.orch/trash).dest(absItem) returns trashDest{Dir, Volume, Dev} (Dir is ~/.orch/trash on the home device, else <root>/.orch-trash/<uid>), or the coded trash.volume_not_writable {volume}. The rename, EXDEV refusal and index.jsonl are F6.3.T4's job; T4 wires it to Options.PerVolumeTrash.
Trap: an os.FileMode literal 0o1777 does NOT carry sticky (Go keeps it in os.ModeSticky, not in bit 01000). Pass os.ModeSticky|0o777 and chmod with syscall.S_ISVTX.
Tests fake a second volume through the statDev seam (dev 2 under a temp 'vol' dir) and fake "another uid" by setting v.uid = os.Getuid()+1; no root or chown needed.
