---
id: 20261214-sshx-install-installcommand-classifyinstall-uplo
title: 'sshx install: InstallCommand, ClassifyInstall, Upload and the current-symlink flip trap'
area:
    - internal/workspace/sshx/**
    - internal/workspace/remote/**
tags:
    - install
    - ssh
    - symlink
    - progress
source: agent
task: F5.6.T2
created: "2026-12-14"
---

internal/workspace/sshx/install.go: InstallCommand(InstallSpec{Key, Version, SHA256, Gzip}) fills InstallScript ({key},{version},{sha},{gz}; version must pass ValidInstallKey, sha 64 hex). The script writes "ORCH-INSTALL <reason>" on stderr before exit 1 and "ORCH-INSTALLED <key>" on stdout on success; it requires `orch --version` stdout == "orch version <Version>" exactly (cobra's default template).
ClassifyInstall(status, stderr, host): 0 -> nil; 255 -> Classify (ssh failure); else "No space left on device" -> remote.no_space, home_not_writable marker / Read-only fs / Disk quota exceeded -> remote.home_not_writable, noexec marker (exit 126) -> remote.noexec, checksum marker -> remote.checksum, else remote.install_failed {detail}.
Upload(dst, src, Ticker, report) copies to ssh's stdin and reports bytes every ProgressInterval (500ms) plus a final total; inject a Ticker in tests (sshx.RealTicker in prod).
TRAP: `mv -f tmplink current` when current is a symlink to a directory moves the link INTO that directory. The script uses `mv -T` (GNU) || `mv -h` (BSD/macOS) || `ln -sfn` fallback; a test seeding an old current catches the regression.
