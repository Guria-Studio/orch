// Package sshx is the remote workspace's transport to a server
// (docs/arch/002-remote-workspace.md, C7): a Dialer gives the byte stream a
// remote.Client speaks the wire protocol over.
//
// The arch's *Testing strategy* has three: the in-process pipe dialer here,
// the ssh dialer (ssh.go: the system ssh with a fixed argv) and the exec
// dialer (exec.go: `orch workspace attach --stdio` as a local process). The
// last two share the process stream at the end of this file.
package sshx

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace/daemon"
)

// Dialer reaches a server's daemon. What it returns is the raw byte stream:
// the daemon's HELLO comes first on it (wire.ReadServerHello), and closing
// it hangs up. ctx bounds the dial; a dialer that runs a process (ssh, exec)
// also kills that process when ctx ends, so the caller passes a context that
// lives as long as the connection, not a dial timeout.
type Dialer interface {
	Dial(ctx context.Context, target string) (io.ReadWriteCloser, error)
}

// PipeOptions configure a PipeDialer.
type PipeOptions struct {
	// Dir holds the daemons' homes, one fresh directory per target (a test's
	// t.TempDir()). It must exist.
	Dir string
	// Version is the daemons' orch version, in their HELLO and host.info.
	Version string
	// Logf records what the daemons cannot tell a client; nil is the
	// standard logger.
	Logf func(format string, args ...any)
}

// PipeDialer serves every target from an in-process daemon over net.Pipe,
// for tests: each target gets its own daemon on its own home under
// PipeOptions.Dir, started by its first dial, and later dials of the same
// target reach the same daemon, so its sessions outlive a connection as
// they do on a server. Nothing runs a process but the daemons' terminals.
type PipeDialer struct {
	opts   PipeOptions
	logf   func(format string, args ...any)
	ctx    context.Context // ends every connection the daemons serve
	cancel context.CancelFunc
	wg     sync.WaitGroup // one per connection being served

	mu      sync.Mutex
	closed  bool
	daemons map[string]*pipeDaemon // by target
}

type pipeDaemon struct {
	d    *daemon.Daemon
	home string
}

// NewPipeDialer is a pipe dialer for opts; it starts nothing until a dial.
func NewPipeDialer(opts PipeOptions) *PipeDialer {
	ctx, cancel := context.WithCancel(context.Background())
	p := &PipeDialer{opts: opts, logf: opts.Logf, ctx: ctx, cancel: cancel, daemons: map[string]*pipeDaemon{}}
	if p.logf == nil {
		p.logf = log.Printf
	}
	return p
}

// errClosed is what Dial returns after Close.
var errClosed = errors.New("sshx: the pipe dialer is closed")

// Dial connects to target's daemon, starting it on a fresh home the first
// time, and returns the client's end of a net.Pipe whose other end the
// daemon serves (HELLO first). The connection is served until either end
// closes it or the dialer closes.
func (p *PipeDialer) Dial(ctx context.Context, target string) (io.ReadWriteCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, errClosed
	}
	pd, err := p.daemonLocked(target)
	if err != nil {
		return nil, err
	}
	client, server := net.Pipe()
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		if err := pd.d.ServeConn(p.ctx, server); err != nil {
			p.logf("sshx: pipe %s: %v", target, err)
		}
	}()
	return client, nil
}

// daemonLocked is target's daemon, started on a fresh home under Dir the
// first time. The home's name comes from os.MkdirTemp, never from target.
// Called with p.mu held.
func (p *PipeDialer) daemonLocked(target string) (*pipeDaemon, error) {
	if pd := p.daemons[target]; pd != nil {
		return pd, nil
	}
	home, err := os.MkdirTemp(p.opts.Dir, "home-")
	if err != nil {
		return nil, fmt.Errorf("sshx: a home for %s: %w", target, err)
	}
	d, err := daemon.New(daemon.Options{Home: home, Version: p.opts.Version, Logf: p.logf})
	if err != nil {
		return nil, errors.Join(err, os.Remove(home))
	}
	pd := &pipeDaemon{d: d, home: home}
	p.daemons[target] = pd
	return pd, nil
}

// Home is the home of target's daemon, once a dial started it.
func (p *PipeDialer) Home(target string) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pd := p.daemons[target]
	if pd == nil {
		return "", false
	}
	return pd.home, true
}

// Close ends every connection the daemons serve, waits for them, then ends
// every daemon's sessions, as a server's daemon does when it exits. Later
// dials fail; a second Close does nothing.
func (p *PipeDialer) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	daemons := p.daemons
	p.daemons = map[string]*pipeDaemon{}
	p.mu.Unlock()
	p.cancel()
	p.wg.Wait()
	var errs []error
	for target, pd := range daemons {
		if err := pd.d.Close(); err != nil {
			errs = append(errs, fmt.Errorf("sshx: daemon of %s: %w", target, err))
		}
	}
	return errors.Join(errs...)
}

// MaxStderr is how much of a dialed process's stderr is kept: the last 64
// KiB, where ssh writes why it ended (an attach's stderr flows there for the
// whole session, so keeping the head would grow without limit).
const MaxStderr = 64 << 10

// maxStderrLine is how much of one stderr line reaches a line callback; the
// rest of a longer line is dropped (an approval line is far shorter).
const maxStderrLine = 4 << 10

// procWaitDelay bounds how long Wait waits for the stderr copy after the
// process exits, when a child it left behind still holds the pipe.
const procWaitDelay = 2 * time.Second

// stderrTail keeps the last MaxStderr bytes written to it and hands every
// complete line, capped at maxStderrLine, to onLine as it arrives. exec's
// stderr copy is its only writer.
type stderrTail struct {
	mu     sync.Mutex
	buf    []byte
	line   []byte
	onLine func(string) // nil: lines are not watched
}

func (s *stderrTail) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.buf = append(s.buf, p...)
	if over := len(s.buf) - MaxStderr; over > 0 {
		n := copy(s.buf, s.buf[over:])
		s.buf = s.buf[:n]
	}
	if s.onLine == nil {
		return len(p), nil
	}
	for rest := p; len(rest) > 0; {
		i := bytes.IndexByte(rest, '\n')
		if i < 0 {
			s.addLine(rest)
			break
		}
		s.addLine(rest[:i])
		s.onLine(string(s.line))
		s.line = s.line[:0]
		rest = rest[i+1:]
	}
	return len(p), nil
}

func (s *stderrTail) addLine(b []byte) {
	if room := maxStderrLine - len(s.line); room > 0 {
		if len(b) > room {
			b = b[:room]
		}
		s.line = append(s.line, b...)
	}
}

// Bytes is a copy of what is kept.
func (s *stderrTail) Bytes() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return bytes.Clone(s.buf)
}

// procSpec is a process for startProc: argv only, never a shell.
type procSpec struct {
	path   string   // the program
	args   []string // argv, argv[0] included
	env    []string
	onLine func(string) // each stderr line as it arrives; may be nil
	// ended is the stream's error for how the process ended: nil reads as
	// a plain io.EOF.
	ended func(status int, stderr []byte) error
	// silent is the dial's error when the process exits before writing a
	// byte to stdout and ended has nothing to say.
	silent func(status int, stderr []byte) error
}

// Proc is the stream a process dialer returns: reads come from the
// process's stdout, writes go to its stdin. Its process is killed by Close
// and when the dial's context ends.
type Proc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	stderr *stderrTail
	ended  func(status int, stderr []byte) error

	waitOnce sync.Once
	status   int
	err      error // ended's verdict
}

// startProc starts spec under ctx and returns once the process has written
// its first byte to stdout (the daemon's HELLO begins it), which the stream
// still holds. A process that ends first is reaped and its error returned:
// ctx's when ctx ended, else ended's, else silent's.
func startProc(ctx context.Context, spec procSpec) (*Proc, error) {
	cmd := exec.CommandContext(ctx, spec.path) // #nosec G204 -- spec.path is ssh or this orch binary, chosen by this package
	cmd.Args = spec.args
	cmd.Env = spec.env
	cmd.WaitDelay = procWaitDelay
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("sshx: stdin of %s: %w", spec.path, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("sshx: stdout of %s: %w", spec.path, err)
	}
	tail := &stderrTail{onLine: spec.onLine}
	cmd.Stderr = tail
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("sshx: start %s: %w", spec.path, err)
	}
	p := &Proc{cmd: cmd, stdin: stdin, stdout: bufio.NewReader(stdout), stderr: tail, ended: spec.ended}
	if _, err := p.stdout.Peek(1); err != nil {
		status, ended := p.Wait()
		if cerr := ctx.Err(); cerr != nil {
			return nil, cerr
		}
		if ended != nil {
			return nil, ended
		}
		return nil, spec.silent(status, tail.Bytes())
	}
	return p, nil
}

// Read reads the process's stdout. At its end it waits for the process and
// returns the dialer's error for how it ended, or io.EOF.
func (p *Proc) Read(b []byte) (int, error) {
	n, err := p.stdout.Read(b)
	if errors.Is(err, io.EOF) {
		if _, ended := p.Wait(); ended != nil {
			return n, ended
		}
	}
	return n, err
}

// Write writes to the process's stdin.
func (p *Proc) Write(b []byte) (int, error) { return p.stdin.Write(b) }

// Close hangs up: it closes stdin, kills the process and reaps it. It never
// fails; how the process ended is Wait's.
func (p *Proc) Close() error {
	_ = p.stdin.Close()      // a process already gone closed its end
	_ = p.cmd.Process.Kill() // fails only once it has exited
	_, _ = p.Wait()          // the verdict stays with Wait
	return nil
}

// Wait waits for the process to exit and returns its exit status (-1 when a
// signal ended it) and the dialer's error for how it ended (nil for an end
// the dialer does not count as a failure). Every call returns the same.
func (p *Proc) Wait() (status int, err error) {
	p.waitOnce.Do(func() {
		_ = p.cmd.Wait() // the status below says how it ended
		p.status = -1
		if ps := p.cmd.ProcessState; ps != nil {
			p.status = ps.ExitCode()
		}
		if p.ended != nil {
			p.err = p.ended(p.status, p.stderr.Bytes())
		}
	})
	return p.status, p.err
}

// Stderr is the last MaxStderr bytes the process wrote to stderr so far.
func (p *Proc) Stderr() []byte { return p.stderr.Bytes() }
