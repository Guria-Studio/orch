---
id: 20261214-bridge-tests-a-daemon-with-the-real-portfolio-ov
title: 'Bridge tests: a daemon with the real portfolio over a cuttable net.Pipe; /api/portfolio rows use project_id'
area:
    - desktop/bridge*.go
    - internal/workspace/remote/orch.go
tags:
    - bridge
    - orch.http
    - testing
source: agent
task: F7.1.T2
created: "2026-12-14"
---

sshx.PipeDialer has no Portfolio option, so its daemons serve no project over orch.http. desktop/bridge_test.go's orchPipe runs daemon.New{Home: t.TempDir(), Portfolio: cli.PortfolioHandler} and serves it with d.ServeConn over net.Pipe. It keeps every client end so the test can cut the link. Copy testdata/parity-project under that home with os.CopyFS, then Servers.AddFolder it: folders.sync reopens the portfolio. Pass serversOptions{clock: manualClock{}} so a cut link stays reconnecting and never redials by itself. The /api/portfolio rows carry `project_id`, not `id`. The desktop package already defines readCapped, statusOf and wantCode, so the bridge helpers use a bridge prefix. The bridge's `wire` hook sees each orch.http answer as it arrived, which proves that a 304 carried no body.
