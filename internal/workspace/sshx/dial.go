// Package sshx is the remote workspace's transport to a server
// (docs/arch/002-remote-workspace.md, C7): a Dialer gives the byte stream a
// remote.Client speaks the wire protocol over.
//
// This is the skeleton of F5.1.T5: the Dialer interface and the in-process
// pipe dialer of the arch's *Testing strategy*. F5.5 adds the ssh dialer
// (the system ssh with a fixed argv) and the exec dialer (`orch workspace
// attach --stdio` as a local process).
package sshx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"sync"

	"github.com/Guria-Studio/orch/internal/workspace/daemon"
)

// Dialer reaches a server's daemon. What it returns is the raw byte stream:
// the daemon's HELLO comes first on it (wire.ReadServerHello), and closing
// it hangs up. ctx bounds the dial itself, not the stream it returns.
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
