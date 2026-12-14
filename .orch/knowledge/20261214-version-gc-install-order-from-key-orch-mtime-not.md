---
id: 20261214-version-gc-install-order-from-key-orch-mtime-not
title: 'version GC: install order from <key>/orch mtime, not the key dir''s; Build "" never collects'
area:
    - internal/workspace/daemon/**
tags:
    - gc
    - daemon
    - install
source: agent
task: F5.3.T5
created: "2026-12-14"
---

- daemon/gc.go picks the "previous" install by the mtime of <key>/orch (written once at install), falling back to the directory's mtime. A directory's mtime moves whenever an entry inside it is added or removed, so ordering by it is fragile (a test caught this).
- The GC runs once per daemon (Daemon.gc, a versionGC with sync.Once), in the background, after the HELLO of a client whose Build equals opts.Build. A daemon with Build "" never collects. `orch workspace serve` sets Build to sshx.InstalledKey(home, os.Executable()): the <key> of ~/.orch/bin/<key>/orch, else "" (a dev or PATH binary). Its own key may be older than current's target; collectVersions keeps it anyway.
- Everything goes through ~/.orch/bin opened as an os.Root (a bin that is a link is refused). Symlinks are removed as links (Root.Remove / Root.RemoveAll). Dot-entries other than .install.* (e.g. the install's .current.<pid>) are left alone. If the process lookup fails, nothing is deleted.
- Process lookup seam: Daemon.gc.exes (tests set it). procExes(procRoot, uid) and parsePS(out) are tested on fixtures.
- Pre-existing flake: TestAConnectionFromAnotherUIDIsClosedBeforeHello (socket_test.go) races under -race. It reads f.logs.lines without waiting or locking, while the daemon logs the refusal after closing the connection.
