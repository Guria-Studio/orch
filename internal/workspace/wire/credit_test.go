package wire

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

// ignoreCredit lifts s's send credit out of reach, so the test drives s as a
// peer that does not honour credits would (the receive budget's tests).
func ignoreCredit(s *Stream) {
	s.mu.Lock()
	s.credit = 1 << 40
	s.wakeWriters()
	s.mu.Unlock()
}

// recvN takes chunks off s until n bytes arrived and returns them, checking
// that each chunk starts where the last one ended (from offset from).
func recvN(t *testing.T, ctx context.Context, s *Stream, from uint64, n int) []byte {
	t.Helper()
	var got []byte
	for len(got) < n {
		c, err := s.Recv(ctx)
		if err != nil {
			t.Fatalf("after %d of %d bytes: %v", len(got), n, err)
		}
		if want := from + uint64(len(got)); c.Offset != want {
			t.Fatalf("chunk at offset %d, want %d", c.Offset, want)
		}
		got = append(got, c.Data...)
	}
	if len(got) != n {
		t.Fatalf("%d bytes arrived, want exactly %d", len(got), n)
	}
	return got
}

// nothingQueued fails when s holds a chunk now.
func nothingQueued(t *testing.T, s *Stream) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if c, err := s.Recv(ctx); err == nil {
		t.Fatalf("a chunk of %d bytes at %d arrived past the window", len(c.Data), c.Offset)
	}
}

func pattern(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i % 251)
	}
	return b
}

func TestSenderStopsAtTheWindowAndResumesAfterConsumed(t *testing.T) {
	client, daemon := pair(t)
	ctx := testCtx(t)
	s, _ := daemon.OpenStream()
	cs, err := client.AcceptStream(s.ID())
	if err != nil {
		t.Fatal(err)
	}
	const extra = 1000
	want := pattern(StreamWindow + extra)
	wrote := make(chan error, 1)
	go func() {
		_, err := s.Write(want)
		wrote <- err
	}()

	// The whole window arrives; the rest waits for credit.
	got := recvN(t, ctx, cs, 0, StreamWindow)
	if c := s.Credit(); c != 0 {
		t.Errorf("sender credit = %d after a full window, want 0", c)
	}
	select {
	case err := <-wrote:
		t.Fatalf("Write returned (%v) with %d bytes unconsumed", err, StreamWindow)
	default:
	}
	nothingQueued(t, cs)

	// Handing the bytes on grants them back, and the sender finishes.
	if err := cs.Consumed(StreamWindow); err != nil {
		t.Fatal(err)
	}
	got = append(got, recvN(t, ctx, cs, StreamWindow, extra)...)
	if err := waitErr(t, wrote, "the Write to resume"); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Error("the bytes that arrived differ from the bytes sent")
	}
	if err := cs.Consumed(extra); err != nil {
		t.Fatal(err)
	}
	if client.Err() != nil || daemon.Err() != nil {
		t.Errorf("connection ended: %v / %v", client.Err(), daemon.Err())
	}
}

func TestConsumedBeyondWhatArrivedIsRefusedAndGrantsNothing(t *testing.T) {
	client, daemon := pair(t)
	ctx := testCtx(t)
	s, _ := daemon.OpenStream()
	cs, err := client.AcceptStream(s.ID())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	recvN(t, ctx, cs, 0, 3)
	if err := cs.Consumed(4); err == nil {
		t.Error("Consumed(4) after 3 bytes: nil, want an error")
	}
	if err := cs.Consumed(-1); err == nil {
		t.Error("Consumed(-1): nil, want an error")
	}
	if err := cs.Consumed(3); err != nil {
		t.Errorf("Consumed(3): %v", err)
	}
	_ = cs.Close()
	if err := cs.Consumed(1); err != nil {
		t.Errorf("Consumed after Close: %v, want nil (nothing to grant)", err)
	}
}

// The deadlock test (arch 002, *Risks / Framing bugs*): a channel stopped at
// zero credit, its writer waiting and its consumer gone, next to a live
// channel that moves many windows, and calls both ways. The live channel and
// the calls never wait on the stuck one.
func TestZeroCreditChannelNeverDelaysALiveOne(t *testing.T) {
	client, daemon := pair(t)
	ctx := testCtx(t)
	stuck, _ := daemon.OpenStream()
	live, _ := daemon.OpenStream()
	live.SetPriority(Bulk) // even the lower queue passes a stuck interactive channel
	if _, err := client.AcceptStream(stuck.ID()); err != nil {
		t.Fatal(err) // accepted and never read: its credit never comes back
	}
	clive, err := client.AcceptStream(live.ID())
	if err != nil {
		t.Fatal(err)
	}

	if _, err := stuck.Write(make([]byte, StreamWindow)); err != nil {
		t.Fatal(err)
	}
	stuckWrote := make(chan error, 1)
	go func() {
		_, err := stuck.Write([]byte("more"))
		stuckWrote <- err
	}()

	const total = 16 * StreamWindow
	want := pattern(total)
	liveWrote := make(chan error, 1)
	go func() {
		_, err := live.Write(want)
		liveWrote <- err
	}()
	var got []byte
	for len(got) < total {
		c, err := clive.Recv(ctx)
		if err != nil {
			t.Fatalf("live channel after %d of %d bytes: %v", len(got), total, err)
		}
		if c.Offset != uint64(len(got)) {
			t.Fatalf("live chunk at %d, want %d", c.Offset, len(got))
		}
		got = append(got, c.Data...)
		if err := clive.Consumed(len(c.Data)); err != nil {
			t.Fatal(err)
		}
		if len(got)%StreamWindow < MaxDataChunk { // now and then, a call each way
			syncCall(t, client, daemon)
		}
	}
	if err := waitErr(t, liveWrote, "the live channel's Write"); err != nil {
		t.Fatalf("live Write: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Error("the live channel's bytes differ from the bytes sent")
	}

	select {
	case err := <-stuckWrote:
		t.Fatalf("the stuck channel's Write returned (%v) without credit", err)
	default:
	}
	if c := stuck.Credit(); c != 0 {
		t.Errorf("stuck channel credit = %d, want 0", c)
	}
	_ = stuck.Close()
	if err := waitErr(t, stuckWrote, "the stuck Write to be released"); !errors.Is(err, ErrStreamClosed) {
		t.Errorf("stuck Write after Close: %v, want ErrStreamClosed", err)
	}
}

func TestCreditBeyondTheWindowIsProtocol(t *testing.T) {
	c, peer := rawPeer(t)
	s, err := c.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write(make([]byte, 100)); err != nil {
		t.Fatal(err)
	}
	f, err := ReadFrame(peer)
	if err != nil || f.Type != TypeData || f.ID != s.ID() {
		t.Fatalf("read %v %d, %v; want the stream's DATA", f.Type, f.ID, err)
	}
	if got := s.Credit(); got != StreamWindow-100 {
		t.Fatalf("credit after 100 bytes = %d, want %d", got, StreamWindow-100)
	}

	// A grant for a channel that is not open is late and ignored; giving
	// back what was sent fills the window exactly.
	for _, g := range []Frame{
		{Type: TypeCredit, ID: 99, Payload: Uint32Payload(StreamWindow)},
		{Type: TypeCredit, ID: s.ID(), Payload: Uint32Payload(100)},
	} {
		if err := WriteFrame(peer, g); err != nil {
			t.Fatal(err)
		}
	}
	notifyBarrier(t, c, peer)
	if got := s.Credit(); got != StreamWindow {
		t.Fatalf("credit after the grant = %d, want %d", got, StreamWindow)
	}

	// One byte more than the window is a peer that cannot count.
	if err := WriteFrame(peer, Frame{Type: TypeCredit, ID: s.ID(), Payload: Uint32Payload(1)}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-c.Done():
	case <-testCtx(t).Done():
		t.Fatal("a grant past the window did not close the connection")
	}
	if !IsProtocol(c.Err()) {
		t.Errorf("Err = %v, want remote.protocol", c.Err())
	}
}

func TestMalformedCreditIsProtocol(t *testing.T) {
	c, peer := rawPeer(t)
	s, _ := c.OpenStream()
	if err := WriteFrame(peer, Frame{Type: TypeCredit, ID: s.ID(), Payload: []byte{0, 1, 2}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-c.Done():
	case <-testCtx(t).Done():
		t.Fatal("a 3-byte CREDIT did not close the connection")
	}
	if !IsProtocol(c.Err()) {
		t.Errorf("Err = %v, want remote.protocol", c.Err())
	}
}

// fillWindow spends s's whole credit, so the next Write waits for a grant.
func fillWindow(t *testing.T, s *Stream) {
	t.Helper()
	if _, err := s.Write(make([]byte, StreamWindow)); err != nil {
		t.Fatal(err)
	}
	if c := s.Credit(); c != 0 {
		t.Fatalf("credit = %d after a full window, want 0", c)
	}
}

func TestClosingAChannelReleasesItsWaiters(t *testing.T) {
	client, daemon := pair(t)
	s, _ := daemon.OpenStream()
	if _, err := client.AcceptStream(s.ID()); err != nil {
		t.Fatal(err)
	}
	fillWindow(t, s)
	const writers = 3
	errs := make(chan error, writers)
	for range writers {
		go func() {
			_, err := s.Write([]byte("x"))
			errs <- err
		}()
	}
	syncCall(t, client, daemon)
	select {
	case err := <-errs:
		t.Fatalf("a Write returned (%v) at zero credit", err)
	default:
	}
	_ = s.Close()
	for i := range writers {
		if err := waitErr(t, errs, "a waiting Write to be released"); !errors.Is(err, ErrStreamClosed) {
			t.Errorf("writer %d: %v, want ErrStreamClosed", i, err)
		}
	}
}

func TestClosingTheConnectionReleasesCreditWaiters(t *testing.T) {
	client, daemon := pair(t)
	s, _ := daemon.OpenStream()
	if _, err := client.AcceptStream(s.ID()); err != nil {
		t.Fatal(err)
	}
	fillWindow(t, s)
	errs := make(chan error, 1)
	go func() {
		_, err := s.Write([]byte("x"))
		errs <- err
	}()
	_ = daemon.Close()
	if err := waitErr(t, errs, "the waiting Write to be released"); !IsOffline(err) {
		t.Errorf("Write after the connection closed: %v, want remote.offline", err)
	}
}

func TestWriteCtxWaitingForCreditReturnsWhenCtxEnds(t *testing.T) {
	client, daemon := pair(t)
	s, _ := daemon.OpenStream()
	if _, err := client.AcceptStream(s.ID()); err != nil {
		t.Fatal(err)
	}
	fillWindow(t, s)
	ctx, cancel := context.WithCancel(context.Background())
	errs := make(chan error, 1)
	go func() {
		n, err := s.WriteCtx(ctx, []byte("x"))
		if n != 0 {
			t.Errorf("WriteCtx handed over %d bytes without credit", n)
		}
		errs <- err
	}()
	cancel()
	if err := waitErr(t, errs, "WriteCtx to give up"); !errors.Is(err, context.Canceled) {
		t.Errorf("WriteCtx: %v, want context.Canceled", err)
	}
	if c := s.Credit(); c != 0 {
		t.Errorf("credit = %d after a cancelled wait, want 0 (nothing taken, nothing lost)", c)
	}
}

// Grants are coalesced per channel and sent off the consumer's goroutine:
// small Consumed calls add up to one CREDIT per CreditBatch, and a consumer
// is never held by the writer.
func TestSmallConsumedCallsAddUpToAGrant(t *testing.T) {
	client, daemon := pair(t)
	ctx := testCtx(t)
	s, _ := daemon.OpenStream()
	cs, err := client.AcceptStream(s.ID())
	if err != nil {
		t.Fatal(err)
	}
	wrote := make(chan error, 1)
	go func() {
		_, err := s.Write(make([]byte, StreamWindow+1))
		wrote <- err
	}()
	recvN(t, ctx, cs, 0, StreamWindow)
	for range StreamWindow / 1024 {
		if err := cs.Consumed(1024); err != nil {
			t.Fatal(err)
		}
	}
	recvN(t, ctx, cs, StreamWindow, 1)
	if err := waitErr(t, wrote, "the Write to resume"); err != nil {
		t.Fatal(err)
	}
}
