---
id: 20261214-remote-tests-a-box-transport-over-daemon-new-for
title: 'remote tests: a box transport over daemon.New for build mismatch, crashes and reboots'
area:
    - internal/workspace/remote/**
tags:
    - upgrade
    - testing
    - daemon
source: agent
task: F5.7.T3
created: "2026-12-14"
---

sshx.PipeDialer can't change a daemon's build, pid or boot id. internal/workspace/remote/upgrade_test.go has a `box` Transport for that: daemon.New with Options.Build, served by ServeConn over net.Pipe. Each generation shows a new PID and the host's boot id because the client side rewrites the HELLO (wire.ReadServerHello, then WriteHello into a MultiReader). It spots daemon.shutdown by watching the frames the app's connection writes. box.restart(reboot) simulates a crash or a server reboot.
Trap: when the daemon shuts down it just closes other clients' connections. Their attached streams get NO exit chunk. To check that sessions ended, ask each shell for its pid ($$) and check syscall.Kill(pid,0) == ESRCH.
Link restart detection compares l.hello with the new cl.hello in reattach (remote.restartReason). Session ids are never reused, so a restarted daemon ends every stream instead of re-attaching it.
