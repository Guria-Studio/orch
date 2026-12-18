---
id: 20261214-daemon-idle-exit-and-session-count-the-registry
title: 'daemon idle exit and session count: the registry feeds idleWatch, serve counts clients'
area:
    - internal/workspace/daemon/**
tags:
    - idle
    - sessions
    - daemon
    - fake-clock
source: agent
task: F5.3.T3
created: "2026-12-14"
---

- Idle exit lives in idle.go: idleWatch holds ONE timer (Clock.AfterFunc, injected via Daemon.clock) armed only while clients==0 && sessions==0; a gen counter makes a stale fire a no-op. serve() starts it and stops it on return; firing cancels serve's ctx, so ServeListener returns nil and Close/l.Close run as usual.
- Clients are counted in serve() right after Accept (addClients(1), deferred -1 when ServeConn ends). Sessions are counted by the registry itself: memRegistry.onCount(len) runs under its lock on Register/End. Lock order: d.mu -> registry.mu -> idleWatch.mu; idleWatch never calls back into either.
- memRegistry.Gone(id) is a channel closed when the session leaves the registry; sessions.end hangs up, then waits on it (bounded by d.after(sessionEndTimeout)), so its answer means the process was reaped (OnExit fires after cmd.Wait).
- Session ids = sha256(salt || 8 random bytes)[:6], salt = start UnixNano + pid (registrySalt); newRegistry(io.Reader, salt) takes a seeded source in tests.
- sessions.list returns []SessionInfo with lowercase json tags (frozen v1), never null. daemon_test.go already has a type named fakeTimer: idle_test.go's fake is fakeClock/clockTimer; tests wait on fakeClock.arms and idleWatch.onChange, never sleep.
