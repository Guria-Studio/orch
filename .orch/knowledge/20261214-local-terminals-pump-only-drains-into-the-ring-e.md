---
id: 20261214-local-terminals-pump-only-drains-into-the-ring-e
title: 'local terminals: pump only drains into the ring; each Attach has its own delivery goroutine'
area:
    - internal/workspace/local/**
    - internal/workspace/daemon/**
    - internal/workspace/remote/**
source: agent
task: F5.4.T2
created: "2026-12-14"
---

- local.terminals: the pty pump only writes to stream.Ring (1 MiB) and pokes the subscriber; it never waits on a sink (D14). Each Attach starts a delivery goroutine (one subscriber per session; a new Attach stops the old) that reads the ring from its offset, splits at 32 KiB, puts Gap on the first chunk after a jump, and holds live output up to 16 ms (terminals.after, which tests inject) once it has caught up.
- Attach fixes the start offset synchronously. Output printed after Attach returns counts as live and waits for the window, so tests that fire the window stay deterministic.
- OnExit can now fire BEFORE the attached sink gets the exit chunk, because the two run on different goroutines. The daemon's forgetTerm is idempotent, so both orders are fine.
- daemon attachment: sink -> stream.Batcher -> flush sends at `base`. A chunk whose offset does not follow the last one flushes first. Start/Gap in the term.attach answer stay (from, 0); the client works out the Gap from the first frame's offset jump.
- remote terminals expose Offset(id) (type-assert, not on workspace.Terminals): where the delivered output ends, kept across detach, dropped on exit.
- BSD seq prints 5000000 as 5e+06: use `seq -f %.0f`. Pausing a command without a sleep: block it on `read l < fifo`, and open the FIFO for write in the test (that open returns once the script reached the read).
- The daemon still forgets a session at exit, so a detached session that ENDED cannot be attached any more. Keep the command alive (FIFO) if a test needs to attach after its output.
