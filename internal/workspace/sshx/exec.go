package sshx

// The exec dialer (docs/arch/002-remote-workspace.md, *Testing strategy*):
// `orch workspace attach --stdio` run as a local process, the same command
// the ssh dialer's remote command execs on a server, without ssh. testscript
// and the desktop's integration tests reach a real daemon with it.

import (
	"context"
	"fmt"
	"io"
	"os"
)

// attachArgv is the exec dialer's argv: always this. argv[0] is "orch" even
// when the binary has another name (a test binary that re-execs itself
// dispatches on its arguments).
var attachArgv = []string{"orch", "workspace", "attach", "--stdio"}

// ExecOptions configure an ExecDialer.
type ExecOptions struct {
	// Path is the orch binary; "" is os.Executable().
	Path string
	// Env is the attach's environment (its HOME is the daemon's home); nil
	// is this process's.
	Env []string
}

// ExecDialer reaches this machine's daemon through a local `orch workspace
// attach --stdio`, which starts the daemon when none answers. Every target
// is this machine: the target only names the connection.
type ExecDialer struct {
	opts ExecOptions
}

// NewExecDialer is an exec dialer for opts.
func NewExecDialer(opts ExecOptions) *ExecDialer { return &ExecDialer{opts: opts} }

var _ Dialer = (*ExecDialer)(nil)

// Dial runs the attach and returns its stdin and stdout as the stream once
// it has written a first byte (the daemon's HELLO). An attach that exits
// first fails the dial with its status and the last line of its stderr. The
// process is killed when ctx ends or the stream is closed; the daemon it
// reached or started goes on.
func (d *ExecDialer) Dial(ctx context.Context, _ string) (io.ReadWriteCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path := d.opts.Path
	if path == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, fmt.Errorf("sshx: the orch binary: %w", err)
		}
		path = exe
	}
	env := d.opts.Env
	if env == nil {
		env = os.Environ()
	}
	p, err := startProc(ctx, procSpec{
		path: path,
		args: attachArgv,
		env:  env,
		silent: func(status int, stderr []byte) error {
			return fmt.Errorf("sshx: orch workspace attach exited with status %d: %s", status, lastLine(stderr))
		},
	})
	if err != nil {
		return nil, err
	}
	return p, nil
}
