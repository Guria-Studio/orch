---
id: 20261214-link-has-no-sessions-endsession-use-remote-hands
title: 'Link has no Sessions/EndSession: use remote.Handshake + wire sessions.* on a side connection; client HELLO.Build must be the server platform''s install key'
area:
    - desktop/servers.go
    - desktop/servers_test.go
    - internal/workspace/remote/**
source: agent
task: F5.7.T4
created: "2026-12-14"
---

remote.Link/Client expose no sessions.list or sessions.end (conn is private), and term.close does not wait for the session to be gone while sessions.end does. desktop/servers.go opens a side connection (transport.ProbeAttach + remote.Handshake) and calls wire.MethodSessionsList / MethodSessionsEnd on the *wire.Conn.
ConnectOptions.Hello is fixed per Keep, but the daemon's Build is the install key of the SERVER's platform. Servers.identify probes the platform first (probe-only key), then sets Hello.Build and ConnectOptions.Platform; tests with a dialer leave binaries nil and Build "".
The router now returns *remote.Link (survives reconnects), not *remote.Client.
Tests: a manualClock (timers never fire) plus RetryNow/StopRetrying keeps reconnect tests off the wall clock. Build orch for the exec-dialer test BEFORE serversEnv sets HOME, or go build writes a read-only module cache into t.TempDir. `go fmt .` in desktop/ reformats three unrelated test files: do not run it package-wide.
