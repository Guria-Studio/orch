package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// drainTimeout bounds how long Attach keeps reading the socket after its
// input ended: a reply in flight gets through, a daemon that never closes its
// side does not hold Attach forever.
const drainTimeout = 5 * time.Second

const (
	// startWait bounds how long AttachOrStart waits for a daemon it started
	// to answer on the socket (arch 002, C4).
	startWait = 5 * time.Second
	// retryEvery is the pause between connects while it waits.
	retryEvery = 50 * time.Millisecond
)

// Attach copies bytes both ways between in/out (the ssh session's stdio)
// and the daemon's socket until either side closes or ctx ends. It holds no
// state: what it carries is the daemon's to keep (arch 002, C4). With no
// daemon on socket it fails naming the socket; AttachOrStart starts one.
//
// Before it copies anything it presents the token in tokenFile (TokenPath of
// the home, auth.go) and waits for the daemon's HELLO, which is the first
// thing out gets: a daemon that refuses the token ends Attach with an error
// that says so, and out gets nothing.
//
// When in ends, Attach half-closes the socket and passes on what the daemon
// still sends, for at most drainTimeout. When the socket side ends first, a
// read of in that is still blocked (stdin) is left behind: it never touches
// out, and the process exits right after.
//
// out is used by one goroutine only, and never after Attach returns: every
// way out waits for that copy to finish, so a Write to out in progress when
// the end comes completes before Attach returns.
func Attach(ctx context.Context, socket, tokenFile string, in io.Reader, out io.Writer) error {
	sc, err := Dial(ctx, socket, tokenFile)
	if err != nil {
		return err
	}
	return bridge(ctx, sc, in, out, time.After)
}

// AttachOrStart is Attach that starts the daemon when none answers on
// socket (no socket there, or a dead daemon's): it runs start once
// (StartServe in orch) and connects again every 50 ms for up to 5 s. A
// daemon that has not answered by then is remote.timeout. Once connected it
// presents the token and bridges as Attach does, and holds no state either.
func AttachOrStart(ctx context.Context, socket, tokenFile string, start func() error, in io.Reader, out io.Writer) error {
	wctx, cancel := context.WithTimeout(ctx, startWait)
	sc, err := connectStarting(wctx, socket, start, func() <-chan time.Time { return time.After(retryEvery) })
	cancel()
	if err != nil {
		if ctx.Err() != nil { // a signal, not the wait: say so as Attach does
			return fmt.Errorf("no orch workspace daemon on %s: %w", socket, ctx.Err())
		}
		return err
	}
	if sc, err = present(ctx, sc, socket, tokenFile); err != nil {
		return err
	}
	return bridge(ctx, sc, in, out, time.After)
}

// connectStarting connects to socket, running start once and retrying when
// nothing answers there, until ctx ends. ctx's deadline is the wait and tick
// paces the retries (a test drives both). A deadline that passes is
// remote.timeout; a ctx cancelled for another reason is its error. A connect
// that fails for a reason other than a missing or refused socket (a
// permission) is not retried: starting a daemon would not change it.
func connectStarting(ctx context.Context, socket string, start func() error, tick func() <-chan time.Time) (net.Conn, error) {
	var dialer net.Dialer
	sc, err := dialer.DialContext(ctx, "unix", socket)
	if err == nil {
		return sc, nil
	}
	if !noDaemon(err) || ctx.Err() != nil {
		return nil, waitErr(ctx, socket, err)
	}
	if err := start(); err != nil {
		return nil, fmt.Errorf("no orch workspace daemon on %s, and starting one failed: %w", socket, err)
	}
	for {
		select {
		case <-ctx.Done():
			return nil, waitErr(ctx, socket, err)
		case <-tick():
		}
		if sc, err = dialer.DialContext(ctx, "unix", socket); err == nil {
			return sc, nil
		}
		if !noDaemon(err) && ctx.Err() == nil {
			return nil, waitErr(ctx, socket, err)
		}
	}
}

// noDaemon is a connect error that says no daemon listens on the socket: it
// is not there, or it is a dead daemon's (refused).
func noDaemon(err error) bool {
	return errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED)
}

// waitErr is how connectStarting fails, naming the socket: remote.timeout
// once ctx's deadline passed, ctx's error when it was cancelled, else the
// last connect's error.
func waitErr(ctx context.Context, socket string, last error) error {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return workspace.NewCoded("remote.timeout",
			"no orch workspace daemon on "+socket+": one was started and did not answer in time (its log: ~/.orch/log/workspace.log)",
			"socket", socket)
	case ctx.Err() != nil:
		return fmt.Errorf("no orch workspace daemon on %s: %w", socket, ctx.Err())
	default:
		return fmt.Errorf("no orch workspace daemon on %s: %w", socket, last)
	}
}

// bridge is Attach on a connected socket, which it closes. after starts the
// drain bound (tests fire it themselves).
func bridge(ctx context.Context, sc net.Conn, in io.Reader, out io.Writer, after func(time.Duration) <-chan time.Time) error {
	up := make(chan error, 1)
	down := make(chan error, 1)
	go func() { up <- copyUp(sc, in) }()
	go func() { down <- copyDown(out, sc) }()

	// finish closes the socket, which ends the copy to out at its next read,
	// waits for that copy, and joins what it said to err.
	finish := func(err error) error {
		_ = sc.Close() // the copies report what failed; closing adds nothing
		return errors.Join(err, <-down)
	}

	select {
	case err := <-down: // the daemon closed its side, or out failed
		_ = sc.Close() // unblocks the copy of in at its next write
		return err
	case <-ctx.Done():
		return finish(ctx.Err())
	case err := <-up:
		if err != nil {
			return finish(err)
		}
	}
	// in ended cleanly: say so to the daemon, and pass on what it still
	// sends (a reply in flight) until it closes its side or the bound passes.
	if cw, ok := sc.(interface{ CloseWrite() error }); ok {
		if err := cw.CloseWrite(); err != nil && !peerGone(err) {
			return finish(fmt.Errorf("attach: half-close: %w", err))
		}
	} else {
		return finish(nil) // no half-close on this socket: in ending ends it
	}
	select {
	case err := <-down:
		_ = sc.Close() // both copies are over; nothing is left to say
		return err
	case <-after(drainTimeout):
		return finish(nil) // the daemon kept its side open: what came is passed on
	case <-ctx.Done():
		return finish(ctx.Err())
	}
}

// copyUp copies in to the socket. The end of in is nil; a socket the daemon
// already closed is nil too (the copy down sees the same end).
func copyUp(sc net.Conn, in io.Reader) error {
	buf := make([]byte, 32<<10)
	for {
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, err := sc.Write(buf[:n]); err != nil {
				if peerGone(err) {
					return nil
				}
				return fmt.Errorf("attach: to the daemon: %w", err)
			}
		}
		if rerr != nil {
			if rerr == io.EOF || closed(rerr) {
				return nil
			}
			return fmt.Errorf("attach: input: %w", rerr)
		}
	}
}

// copyDown copies the socket to out until the daemon closes its side or the
// socket is closed under it. A failed write to out is an error unless out's
// reader is gone (the ssh session ended).
func copyDown(out io.Writer, sc net.Conn) error {
	buf := make([]byte, 32<<10)
	for {
		n, rerr := sc.Read(buf)
		if n > 0 {
			if _, err := out.Write(buf[:n]); err != nil {
				if closed(err) {
					return nil
				}
				return fmt.Errorf("attach: output: %w", err)
			}
		}
		if rerr != nil {
			if rerr == io.EOF || peerGone(rerr) {
				return nil
			}
			return fmt.Errorf("attach: from the daemon: %w", rerr)
		}
	}
}

// peerGone is a socket error that only says the connection is over: the
// daemon hung up, or the socket was closed here.
func peerGone(err error) bool {
	return closed(err) || errors.Is(err, syscall.ENOTCONN) || errors.Is(err, syscall.ECONNRESET)
}

// closed is an error that only says the other end of a pipe went away.
func closed(err error) bool {
	return errors.Is(err, net.ErrClosed) || errors.Is(err, io.ErrClosedPipe) || errors.Is(err, syscall.EPIPE)
}
