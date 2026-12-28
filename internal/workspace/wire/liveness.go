package wire

import (
	"context"
	"fmt"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// Liveness (arch 002, C3 *Liveness*; NFR-8): the client pings every
// PingInterval, and when no frame of any kind has come in for DeadAfter the
// link is dead. A hung daemon is then noticed like a dropped network: the
// connection closes with remote.timeout and every pending call fails with it.
// The daemon only answers PINGs: a live client never leaves it 15 s without
// a frame, and the ssh session dropping closes its stdio anyway.
const (
	PingInterval = 5 * time.Second
	DeadAfter    = 15 * time.Second
)

// Clock is the time liveness reads. Tests inject one they advance by hand;
// nil in Options is the real clock.
type Clock interface {
	Now() time.Time
	NewTicker(d time.Duration) Ticker
}

// Ticker is the part of *time.Ticker liveness uses.
type Ticker interface {
	C() <-chan time.Time
	Stop()
}

// Options tunes a Conn. The zero value is what NewConn uses.
type Options struct {
	Clock Clock // nil: the real clock
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func (realClock) NewTicker(d time.Duration) Ticker { return realTicker{time.NewTicker(d)} }

type realTicker struct{ t *time.Ticker }

func (r realTicker) C() <-chan time.Time { return r.t.C }
func (r realTicker) Stop()               { r.t.Stop() }

// errTimeout is why a connection whose peer went silent for DeadAfter ended.
func errTimeout() error {
	return workspace.NewCoded("remote.timeout", "the server stopped answering")
}

// IsTimeout reports whether err is a remote.timeout refusal.
func IsTimeout(err error) bool {
	code, _ := workspace.CodeOf(err)
	return code == "remote.timeout"
}

// noteFrame records that a frame came in now. Times are kept as the
// duration since the Conn was made, so the real clock's monotonic reading
// is what counts and a wall-clock jump cannot kill a link.
func (c *Conn) noteFrame() {
	c.lastFrame.Store(int64(c.clock.Now().Sub(c.born)))
}

// silentFor is how long it has been since the last frame came in.
func (c *Conn) silentFor() time.Duration {
	return c.clock.Now().Sub(c.born) - time.Duration(c.lastFrame.Load())
}

// livenessLoop runs on the client: at each tick it first checks the
// deadline, then queues a PING. It never waits on the writer (the PING goes
// through controlLoop, dropped when one is still queued), so a writer stuck
// on a peer that stopped reading cannot keep a dead link from being noticed.
func (c *Conn) livenessLoop(t Ticker) {
	defer t.Stop()
	var nonce uint64
	for {
		select {
		case <-t.C():
			if c.silentFor() >= DeadAfter {
				c.shutdown(errTimeout())
				return
			}
			nonce++
			select {
			case c.pings <- nonce:
			default:
			}
		case <-c.done:
			return
		}
	}
}

// maxReasonLen bounds a GOAWAY reason: a code, not a sentence.
const maxReasonLen = 64

// validReason says whether s reads as a workspace code: lowercase letters,
// digits and underscores in at least two dot-separated parts, such as
// "remote.version_mismatch".
func validReason(s string) bool {
	if s == "" || len(s) > maxReasonLen || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	dot, prev := false, byte(0)
	for i := 0; i < len(s); i++ {
		b := s[i]
		switch {
		case b >= 'a' && b <= 'z', b >= '0' && b <= '9', b == '_':
		case b == '.':
			if prev == '.' || i == len(s)-1 {
				return false
			}
			dot = true
		default:
			return false
		}
		prev = b
	}
	return dot
}

// goawayCause is what a GOAWAY with payload means for this side's pending
// calls and streams: the reason as a *workspace.Coded, remote.offline when
// the peer gave none, and remote.protocol when it is not a code.
func goawayCause(payload []byte) error {
	reason := string(payload)
	switch {
	case reason == "":
		return errOffline()
	case !validReason(reason):
		return errProtocol()
	}
	return workspace.NewCoded(reason, "the other end closed the connection ("+reason+")")
}

// GoAway closes the connection cleanly, telling the peer why: reason is a
// workspace code (such as "remote.version_mismatch") that both ends' pending
// calls and streams then fail with, as a *workspace.Coded, and that both
// ends' Err report. The GOAWAY goes out ahead of any queued RPC or DATA
// (it is Control); this side closes once it has been written, the peer once
// it reads it. When ctx ends before the GOAWAY could be written (a peer that
// stopped reading), the connection closes all the same and GoAway returns
// ctx's error. A reason that is not a code is refused, and nothing changes.
func (c *Conn) GoAway(ctx context.Context, reason string) error {
	if !validReason(reason) {
		return fmt.Errorf("wire: GOAWAY reason %q is not a code", reason)
	}
	cause := goawayCause([]byte(reason))
	c.mu.Lock()
	if c.closed {
		err := c.cause
		c.mu.Unlock()
		return err
	}
	if c.leaving == nil {
		c.leaving = cause // from now on, whatever ends the conn, this is why
	}
	c.mu.Unlock()
	if c.sendFrame(ctx, Control, laneControl, Frame{Type: TypeGoaway, Payload: []byte(reason)}) == nil {
		// The writer marks an item taken before it writes it, so closing now
		// could cut the GOAWAY short. One more Control item, empty (nothing
		// reaches the wire), is taken only after that write returned.
		_, _ = c.handOver(ctx, Control, laneControl, [][]byte{{}})
	}
	c.shutdown(cause)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return nil
}

// SilentFor is how long it has been since a frame of any kind came in. A
// daemon reads it to tell a client that went quiet, which a live one that
// pings never is for DeadAfter.
func (c *Conn) SilentFor() time.Duration { return c.silentFor() }
