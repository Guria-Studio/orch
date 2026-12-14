---
id: 20261214-sshx-probe-attach-probeattachcommand-parseprobe
title: 'sshx probe+attach: ProbeAttachCommand, ParseProbe, Probe.Platform and the /bin/sh wrapper'
area:
    - internal/workspace/sshx/**
tags:
    - ssh
    - bootstrap
    - probe
source: agent
task: F5.6.T1
created: "2026-12-14"
---

internal/workspace/sshx/bootstrap.go: ProbeAttachCommand(key) builds the remote command from the constant ProbeAttachScript. The script is wrapped in `exec /bin/sh -c '…'` because ssh hands it to the user's login shell, which may be fish or tcsh. /bin/sh is an absolute path so a minimal PATH still finds it. The inner script must never contain ' or ! (a test checks this). Exit ProbeExit (3) plus a line "ORCH-PROBE <os> <arch> <gz|> <shatool|>" means the key is not installed. Empty fields keep their space: "ORCH-PROBE Linux aarch64  \n". ParseProbe(stdout) returns Probe{OS, Arch, Gzip, ShaTool}; it takes the last ORCH-PROBE line so a login banner is skipped, and a malformed line gives remote.protocol. Probe.Platform() returns (goos, goarch) as linux|darwin and amd64|arm64, or remote.unsupported_platform {os, arch} with cleaned values. Install (F5.6.T2) should use p.Gzip and p.ShaTool; when the base name is shasum, pass "-a 256". Tests run the command with /bin/sh against a temp HOME and a PATH that holds only testdata/fakebin/uname (copied at 0755, driven by FAKE_UNAME_S/M) plus whatever real tools a test symlinks in.
