---
id: 20261214-remote-must-not-import-sshx-outside-tests-import
title: remote must not import sshx outside tests (import cycle via daemon's internal tests)
area:
    - internal/workspace/remote/**
    - internal/workspace/sshx/**
    - desktop/servers.go
tags:
    - import-cycle
    - transport
    - connect
source: agent
task: F5.7.T1
created: "2026-12-14"
---

sshx imports daemon (PipeDialer), and daemon's internal tests (package daemon, term_test.go) import remote. So any non-test file in internal/workspace/remote that imports sshx breaks `go test ./internal/workspace/daemon` with "import cycle not allowed in test"; the remote package's own tests still pass, so run ./internal/workspace/... to catch it.
F5.7.T1's fix: remote.Transport owns the sshx parts. ProbeAttach(ctx, key, onStep func(remote.Step)), ParseProbe(out) (remote.Probe, error) wrapping sshx.ParseProbe + Probe.Platform, Install(ctx, remote.Binary) (InstallSession, error) building sshx.InstallSpec, and InstallSession.Upload, which wraps sshx.Upload. The ssh transport (desktop side) implements them with sshx. connect_test.go's fakeTransport is the reference implementation.
Also: the HELLO frame's first byte is always 0 (a big-endian uint32 length that is at most 16 KiB), so the first byte tells a probe+attach stream's HELLO apart from probe text.
Separately, daemon's TestAConnectionFromAnotherUIDIsClosedBeforeHello races under -race. The race was already there and is unrelated to remote: the test reads f.logs.lines while the daemon is still logging.
