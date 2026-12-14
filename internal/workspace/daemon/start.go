package daemon

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

// serveArgv is the argv of the daemon a detached start runs: always this,
// never a shell, never a value from the connection. argv[0] is "orch" even
// when the running binary has another name (a test binary that re-execs
// itself dispatches on it).
var serveArgv = []string{"orch", "workspace", "serve"}

// StartServe is the start that AttachOrStart runs when no daemon answers:
// the running binary (os.Executable) as `orch workspace serve`, detached in a
// session of its own, stdin /dev/null, stdout and stderr appended to
// home/.orch/log/workspace.log (rotated at 1 MiB, two kept), working
// directory home. It returns once the process is started; it does not wait
// for the socket (AttachOrStart retries the connect) and keeps nothing of the
// process: the daemon outlives the attach and the ssh session (FR-16).
func StartServe(home string) func() error {
	return func() error {
		exe, err := os.Executable()
		if err != nil {
			return fmt.Errorf("daemon: the running binary: %w", err)
		}
		p, err := startDetached(exe, serveArgv, home, LogPath(home))
		if err != nil {
			return err
		}
		// Released, not waited for: once the attach exits, the daemon's
		// parent is init, which reaps it.
		return p.Release()
	}
}

// startDetached starts exe with argv in a new session (Setsid: no
// controlling terminal, and a hang-up of the ssh session's process group
// does not reach it), stdin /dev/null and stdout and stderr appended to the
// rotating log at logPath. The caller owns the returned process.
func startDetached(exe string, argv []string, dir, logPath string) (*os.Process, error) {
	devnull, err := os.Open(os.DevNull)
	if err != nil {
		return nil, fmt.Errorf("daemon: %s: %w", os.DevNull, err)
	}
	defer func() { _ = devnull.Close() }() // the child has its own copy
	lg, err := openLog(logPath, logMax)
	if err != nil {
		return nil, err
	}
	defer func() { _ = lg.Close() }() // the child has its own copy
	if err := lg.rotateIfFull(); err != nil {
		return nil, err
	}
	out := lg.file()
	if out == nil {
		return nil, errors.New("daemon: log " + logPath + " is closed")
	}
	cmd := &exec.Cmd{
		Path:        exe,
		Args:        argv,
		Dir:         dir,
		Stdin:       devnull,
		Stdout:      out,
		Stderr:      out,
		SysProcAttr: &syscall.SysProcAttr{Setsid: true},
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("daemon: start %s: %w", exe, err)
	}
	return cmd.Process, nil
}
