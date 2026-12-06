package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"syscall"
	"time"
)

// drainTimeout bounds how long Attach keeps reading the socket after its
// input ended: a reply in flight gets through, a daemon that never closes its
// side does not hold Attach forever.
const drainTimeout = 5 * time.Second

// Attach copies bytes both ways between in/out (the ssh session's stdio)
// and the daemon's socket until either side closes or ctx ends. It holds no
// state: what it carries is the daemon's to keep (arch 002, C4). With no
// daemon on socket it fails naming the socket; the detached start is F5.3.T2.
//
// When in ends, Attach half-closes the socket and passes on what the daemon
// still sends, for at most drainTimeout. When the socket side ends first, a
// read of in that is still blocked (stdin) is left behind: it never touches
// out, and the process exits right after.
//
// out is used by one goroutine only, and never after Attach returns: every
// way out waits for that copy to finish, so a Write to out in progress when
// the end comes completes before Attach returns.
func Attach(ctx context.Context, socket string, in io.Reader, out io.Writer) error {
	var dialer net.Dialer
	sc, err := dialer.DialContext(ctx, "unix", socket)
	if err != nil {
		return fmt.Errorf("no orch workspace daemon on %s: %w", socket, err)
	}
	return bridge(ctx, sc, in, out, time.After)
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
