---
id: 20261213-sshx-classify-status-stderr-host-and-approvalurl
title: 'sshx.Classify(status, stderr, host) and ApprovalURL(line): how F5.5.T4 consumes them'
area:
    - internal/workspace/sshx/**
tags:
    - ssh
    - classifier
    - fixtures
source: agent
task: F5.5.T2
created: "2026-12-13"
---

internal/workspace/sshx/classify.go: Classify(status int, stderr []byte, host string) (approvalURL string, err error). err is nil unless status == 255; then a *workspace.Coded: ssh.host_key_changed / host_key_unknown / auth_refused / dns / timeout / unreachable with {host}, or ssh.failed {detail} (the last non-blank stderr line, cut after a password/passphrase prompt, control characters stripped, capped at 300 bytes). ApprovalURL(line) is meant for streaming stderr while ssh runs (the Tailscale check-mode step); it accepts https URLs only. The fixtures under testdata/stderr/ were TRANSCRIBED from OpenSSH 9.9p2 format strings, not captured, because the agent could not run ssh. Their README lists a capture command for each one. Replace them with real captures once ssh can run.
