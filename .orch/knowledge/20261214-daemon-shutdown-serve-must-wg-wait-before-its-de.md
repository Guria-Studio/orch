---
id: 20261214-daemon-shutdown-serve-must-wg-wait-before-its-de
title: 'daemon.shutdown: serve must wg.Wait before its deferred cancel, or the answer is lost'
area:
    - internal/workspace/daemon/**
tags:
    - daemon
    - shutdown
    - version-mismatch
    - race
source: agent
task: F5.3.T4
created: "2026-12-14"
---

- daemon.shutdown (control.go) ends the sessions, then closes Daemon.shutdownCh. serve() closes the listener when it sees that, and on the accept error it calls wg.Wait() BEFORE returning. Its deferred cancel() runs before the deferred wg.Wait(), so returning straight away cancels ctx and cuts the requester's connection before the reply goes out. The race only showed up under parallel package load.
- ServeConn closes every other connection on shutdownCh at once. The connection that asked (conn.askedShutdown) stays open until its client hangs up, or for shutdownGrace (2 s) through d.after. Clients should Close once they get the reply.
- wire.Conn.Close does not flush queued replies. Any daemon-side "answer then exit" has to let the peer hang up first.
- Version mismatch: ServeConn compares ClientHello.Build with Options.Build. If they differ, c.mismatched(table) leaves only sessions.list and daemon.shutdown; every other registered method returns remote.version_mismatch {from: daemon build, to: client build, sessions: count}. Methods that are not registered still return -32601, because wire has no fallback handler. F5.3.T5 GC should skip mismatched clients the same way.
- The boot id comes from bootSource{goos, readFile, sysctl} (bootid.go), read once in New. Tests feed it captured outputs. macOS gives "<sec>.<usec>" from /usr/sbin/sysctl -n kern.boottime.
