---
id: 20261214-orch-http-the-daemon-s-portfolio-is-a-getter-reo
title: 'orch.http: the daemon''s portfolio is a getter, reopened on folders.sync; Origin passes through to the gate'
area:
    - internal/workspace/**
    - desktop/bridge.go
    - internal/cli/workspace.go
source: agent
task: F7.1.T1
created: "2026-12-14"
---

- local.Options.Portfolio is func() (http.Handler, error), read on every request. The daemon fills it with d.portfolio.get (handlers_orch.go). portfolio.reopen(folders.union()) runs in New and after every folders.sync, and does nothing when the union did not change. Daemon.Close releases it.
- daemon.Options.Portfolio is a PortfolioFunc with the same signature as cli.PortfolioHandler. cli/workspace.go injects it, so daemon never imports cli. Daemon tests set d.portfolio.open in a startDaemon setup func, with a fake handler.
- local Orch.HTTP stamps RemoteAddr 127.0.0.1:0 and Host localhost, and drops the caller's Host and Content-Length. Every other header (Origin, relay headers) passes through unchanged, so a forged Origin is refused by the dashboard's operatorWrite. The bridge (F7.1.T2) must not forward the webview's Origin unless the gate would accept it.
- The ETag is the quoted hex of the first 16 bytes of the body's sha256. NotModified is only answered for a GET or HEAD with status 200. A body over 8 MiB either way is remote.too_large {cap}.
- local tests can import internal/cli from an external package (package local_test) without an import cycle.
- remote/unfilled.go implements workspace.Orch now: replace it when filling remote/orch.go.
