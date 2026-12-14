package wire

import (
	"context"
	"errors"
	"fmt"
)

// Per-channel flow control (arch 002, C3 *Streams*; NFR-10). Each direction
// of each stream channel has a window of StreamWindow bytes: the sender may
// have at most that many DATA bytes out that the receiver's consumer has not
// handed on. The receiver grants them back with CREDIT once its consumer
// says so (Stream.Consumed), not when the bytes arrive, so a slow consumer
// slows its own sender and nothing else.
//
// Deadlock freedom: a sender waits for credit before it hands a frame to the
// writer (reserve), never inside it, so a channel at zero credit holds only
// the goroutine writing to it; the writer's queues hold nothing that waits on
// credit, and every other channel keeps flowing. Grants never wait either:
// Consumed adds them to a per-channel tally (Conn.credits) that controlLoop
// sends, so a consumer is never held by a writer stuck on a peer that stopped
// reading, and a grant is coalesced, never dropped.
//
// The producer side of a terminal never blocks on this (D14): the daemon's
// session drains into its ring, and only the attachment that copies the ring
// into the channel waits for credit.
const (
	// StreamWindow is a channel's window, each way: the most DATA bytes a
	// sender has out before the receiver's consumer handed them on.
	StreamWindow = 256 << 10
	// CreditBatch is how many consumed bytes the receiver gathers before it
	// grants them, so a consumer taking one frame at a time costs one CREDIT
	// per CreditBatch bytes, not one per frame. It divides StreamWindow, so a
	// sender stopped at zero credit always gets a grant once its consumer
	// handed on what it holds.
	CreditBatch = StreamWindow / 4
)

// reserve waits until the stream has credit and takes up to n bytes of it
// (at least one). It returns the stream's error once it has one (its Close,
// an overflow, the connection's end), the connection's when it closes, and
// ctx's when ctx ends first. Concurrent writers share the credit.
func (s *Stream) reserve(ctx context.Context, n int) (int, error) {
	for {
		s.mu.Lock()
		if s.err != nil {
			err := s.err
			s.mu.Unlock()
			return 0, err
		}
		if s.credit > 0 {
			k := int(min(int64(n), s.credit))
			s.credit -= int64(k)
			s.mu.Unlock()
			return k, nil
		}
		wake := s.creditWake
		s.mu.Unlock()
		select {
		case <-wake:
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-s.c.done:
			return 0, s.c.Err()
		}
	}
}

// refund gives back credit reserve took for a frame that never went out.
func (s *Stream) refund(n int) {
	if n == 0 {
		return
	}
	s.mu.Lock()
	s.credit += int64(n)
	s.wakeWriters()
	s.mu.Unlock()
}

// wakeWriters releases every writer waiting in reserve, so each looks again
// at the credit and the stream's error. s.mu must be held.
func (s *Stream) wakeWriters() {
	close(s.creditWake)
	s.creditWake = make(chan struct{})
}

// Credit is the stream's send credit: how many more bytes it may send before
// the receiver grants more. A fresh stream has StreamWindow.
func (s *Stream) Credit() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return int(s.credit)
}

// Consumed tells the far side that the consumer handed on n more of the
// bytes Recv gave it (the sink emitted them, the terminal took the input),
// so its sender may send n more. Grants go out in CreditBatch steps and
// never wait for the writer. A consumer that never calls it stops its sender
// after StreamWindow bytes. Calling it for more bytes than Recv handed out
// is an error and grants nothing; after the stream's Close it does nothing.
func (s *Stream) Consumed(n int) error {
	if n < 0 {
		return fmt.Errorf("wire: stream %d: consumed %d bytes", s.id, n)
	}
	s.mu.Lock()
	if errors.Is(s.err, ErrStreamClosed) {
		s.mu.Unlock()
		return nil
	}
	if n > s.taken {
		taken := s.taken
		s.mu.Unlock()
		return fmt.Errorf("wire: stream %d: %d bytes consumed, but only %d were received and not yet consumed", s.id, n, taken)
	}
	s.taken -= n
	s.unacked += n
	grant := 0
	if s.unacked >= CreditBatch {
		grant, s.unacked = s.unacked, 0
	}
	s.mu.Unlock()
	if grant > 0 {
		s.c.grant(s.id, grant)
	}
	return nil
}

// grant adds n bytes to what channel ch is owed and has controlLoop send it.
// The tally per channel never passes StreamWindow from a consumer that
// counts right (Consumed checks), so it fits CREDIT's uint32.
func (c *Conn) grant(ch uint32, n int) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.credits[ch] += uint32(n) // #nosec G115 -- n is at most StreamWindow, see above
	c.mu.Unlock()
	select {
	case c.creditKick <- struct{}{}:
	default:
	}
}

// sendCredits hands every owed grant to the writer, one CREDIT per channel.
// It runs on controlLoop; it returns the writer's error once the connection
// is gone.
func (c *Conn) sendCredits() error {
	c.mu.Lock()
	owed := c.credits
	c.credits = map[uint32]uint32{}
	c.mu.Unlock()
	for ch, n := range owed {
		if err := c.send(Frame{Type: TypeCredit, ID: ch, Payload: Uint32Payload(n)}); err != nil {
			return err
		}
	}
	return nil
}

// takeCredit applies a CREDIT the peer sent for channel ch. A grant for a
// channel that is not open here (closed, or never opened) is late and
// ignored. One that would lift the channel's credit past StreamWindow means
// the peer granted bytes it never received: remote.protocol.
func (c *Conn) takeCredit(ch uint32, payload []byte) error {
	n, err := ParseUint32(payload)
	if err != nil {
		return err
	}
	c.mu.Lock()
	s := c.streams[ch]
	c.mu.Unlock()
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.credit+int64(n) > StreamWindow {
		return errProtocol()
	}
	s.credit += int64(n)
	s.wakeWriters()
	return nil
}
