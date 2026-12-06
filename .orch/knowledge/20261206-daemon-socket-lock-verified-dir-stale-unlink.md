---
id: 20261206-daemon-socket-lock-verified-dir-stale-unlink
title: 'daemon socket: flock for the listener''s life, everything through the verified directory, unlink only a refused socket'
area:
    - internal/workspace/daemon/**
    - internal/cli/workspace.go
tags:
    - daemon
    - socket
    - lock
    - toctou
    - attach
source: agent
task: F5.1.T4
created: "2026-12-06"
---

- daemon.Listen opens the socket's directory as an os.Root after os.Mkdir (never MkdirAll on the directory itself) and checks the opened handle: Lstat(dir) and root.Stat(".") are the same inode, owned by this uid, mode exactly 0700. An existing directory is never chmodded; only one this call created gets its umask fixed, through the root.
- Startup is serialized by a LOCK_EX|LOCK_NB flock on ws.lock (beside ws.sock, opened through the root), held for the listener's life. A held lock is ErrRunning (F5.3.T1: serve exits 0 on it). Never delete the lock file.
- A socket left at the path is removed (root.Remove) only with the lock held and only when a connect is refused with ECONNREFUSED. Any other probe result (it answers, EACCES, timeout) leaves it and fails.
- bind(2) takes a path, so after the bind the socket must be found in the verified root (root.Lstat) before anything is accepted; it is chmodded 0600 through the root, and Close removes it through the root only if it is still the same inode. SetUnlinkOnClose(false): never unlink by path.
- ServeListener's order: stop accepting, wait for connections, Daemon.Close (sessions), then Listener.Close (socket, then lock). Releasing the lock earlier would let a second daemon start while sessions are still being ended.
- Attach/bridge: every exit path closes the socket and waits for the copy to out, so out is never written after Attach returns; on clean input EOF it half-closes and drains for at most drainTimeout (a const; tests inject the timer through bridge's after argument). A failed CloseWrite is returned unless it only says the peer is gone.
- Test helpers that do a HELLO register nc.Close in t.Cleanup before the exchange and bound it with a deadline (handshakeErr).
