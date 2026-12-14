---
id: 20261214-sshx-dialers-sshdialer-execdialer-semantics-ctx
title: 'sshx dialers: SSHDialer/ExecDialer semantics (ctx kills the process, Dial waits for first byte, *Proc.Wait)'
area:
    - internal/workspace/sshx/**
    - internal/workspace/remote/**
source: agent
task: F5.5.T4
created: "2026-12-14"
---

internal/workspace/sshx: NewSSHDialer(SSHOptions{Command, CacheDir, Askpass, OnStep}) and NewExecDialer(ExecOptions{Path, Env}) both return a *Proc (io.ReadWriteCloser).
- Dial blocks until the process writes its first stdout byte (HELLO or an ORCH-PROBE line). If ssh exits before that, Dial returns Classify's coded error, or ssh.failed {detail}.
- The process is killed when the Dial ctx ends, so pass a context that lasts as long as the connection, not a dial timeout. Close also kills it.
- If ssh exits 255 after the stream started, the stream's last Read returns the classified coded error, not io.EOF.
- *Proc.Wait() returns (exit status, err). Use it after EOF to spot the probe's exit 3: Classify gives nil there.
- OnStep(Step{Step:"approving", URL}) runs on exec's stderr-copy goroutine, so it must not block.
- The sshx tests now have a TestMain (exec_test.go) that re-execs the test binary as `orch workspace attach --stdio` / `serve`.
- Golden argv tests swap in the ControlPath line because the cache dir must be short. They use os.MkdirTemp("/tmp", ...), since t.TempDir on macOS falls back to /tmp/orch-uid.
