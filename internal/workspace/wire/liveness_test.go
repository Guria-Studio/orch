package wire

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// fakeClock is a Clock the test advances by hand. Its tickers behave like
// time.Ticker: a tick that finds the previous one unread is dropped.
type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	tickers []*fakeTicker
}

type fakeTicker struct {
	c       chan time.Time
	every   time.Duration
	next    time.Time
	stopped bool
}

func newFakeClock() *fakeClock { return &fakeClock{now: time.Unix(1_000_000, 0)} }

func (f *fakeClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *fakeClock) NewTicker(d time.Duration) Ticker {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := &fakeTicker{c: make(chan time.Time, 1), every: d, next: f.now.Add(d)}
	f.tickers = append(f.tickers, t)
	return &fakeTickerHandle{f: f, t: t}
}

// Advance moves the clock by d and fires every ticker that came due.
func (f *fakeClock) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
	for _, t := range f.tickers {
		if t.stopped || f.now.Before(t.next) {
			continue
		}
		select {
		case t.c <- f.now:
		default:
		}
		for !f.now.Before(t.next) {
			t.next = t.next.Add(t.every)
		}
	}
}

type fakeTickerHandle struct {
	f *fakeClock
	t *fakeTicker
}

func (h *fakeTickerHandle) C() <-chan time.Time { return h.t.c }

func (h *fakeTickerHandle) Stop() {
	h.f.mu.Lock()
	h.t.stopped = true
	h.f.mu.Unlock()
}

// clockedPeer is a client Conn on clock whose far side is a bare pipe.
func clockedPeer(t *testing.T, clock Clock) (*Conn, net.Conn) {
	t.Helper()
	a, b := net.Pipe()
	c := NewConnWith(a, Client, Options{Clock: clock})
	t.Cleanup(func() {
		_ = c.Close()
		_ = b.Close()
	})
	return c, b
}

// readPing reads the next frame off peer and fails unless it is a PING.
func readPing(t *testing.T, peer net.Conn) uint64 {
	t.Helper()
	f, err := ReadFrame(peer)
	if err != nil {
		t.Fatal(err)
	}
	if f.Type != TypePing {
		t.Fatalf("got a %s frame, want PING", f.Type)
	}
	n, err := ParseUint64(f.Payload)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func waitDone(t *testing.T, c *Conn, what string) {
	t.Helper()
	select {
	case <-c.Done():
	case <-testCtx(t).Done():
		t.Fatalf("%s: the connection is still open", what)
	}
}

func codeOf(err error) string {
	code, _ := workspace.CodeOf(err)
	return code
}

func TestSilentLinkIsDeadAfter15s(t *testing.T) {
	clock := newFakeClock()
	client, peer := clockedPeer(t, clock)
	errc := make(chan error, 1)
	go func() { errc <- client.Call(context.Background(), MethodHostInfo, nil, nil) }()
	readRequests(t, peer, 1) // the call is in flight; the peer never answers

	clock.Advance(DeadAfter)
	waitDone(t, client, "15 s without a frame")
	if !IsTimeout(client.Err()) {
		t.Errorf("Err = %v, want remote.timeout", client.Err())
	}
	if err := waitErr(t, errc, "the pending call"); !IsTimeout(err) {
		t.Errorf("pending call = %v, want remote.timeout", err)
	}
}

func TestPongResetsTheDeadline(t *testing.T) {
	clock := newFakeClock()
	client, peer := clockedPeer(t, clock)

	clock.Advance(10 * time.Second)
	n := readPing(t, peer)
	if err := WriteFrame(peer, Frame{Type: TypePong, Payload: Uint64Payload(n)}); err != nil {
		t.Fatal(err)
	}
	notifyBarrier(t, client, peer) // the PONG was taken, at t = 10 s

	// t = 20 s: 20 s since the start, but 10 s since the PONG. The tick
	// checks the deadline before it pings, so a PING means it found the link
	// alive.
	clock.Advance(10 * time.Second)
	readPing(t, peer)
	if err := client.Err(); err != nil {
		t.Fatalf("Err = %v at 10 s after a PONG, want the link alive", err)
	}

	// t = 25 s: 15 s since the PONG.
	clock.Advance(5 * time.Second)
	waitDone(t, client, "15 s after the PONG")
	if !IsTimeout(client.Err()) {
		t.Errorf("Err = %v, want remote.timeout", client.Err())
	}
}

func TestClientPingsEvery5s(t *testing.T) {
	clock := newFakeClock()
	client, peer := clockedPeer(t, clock)
	var last uint64
	for i := 0; i < 3; i++ {
		clock.Advance(PingInterval)
		n := readPing(t, peer)
		if n <= last {
			t.Fatalf("PING nonce %d after %d", n, last)
		}
		last = n
		// Answer, so the link stays alive past DeadAfter.
		if err := WriteFrame(peer, Frame{Type: TypePong, Payload: Uint64Payload(n)}); err != nil {
			t.Fatal(err)
		}
		notifyBarrier(t, client, peer)
	}
}

func TestDaemonDoesNotPingOrTimeOut(t *testing.T) {
	clock := newFakeClock()
	a, b := net.Pipe()
	daemon := NewConnWith(a, Daemon, Options{Clock: clock})
	t.Cleanup(func() { _ = daemon.Close(); _ = b.Close() })
	clock.Advance(time.Minute)
	// The reader still answers a PING, and a PONG (not a PING of its own) is
	// the next frame out: nothing else was queued.
	if err := WriteFrame(b, Frame{Type: TypePing, Payload: Uint64Payload(7)}); err != nil {
		t.Fatal(err)
	}
	f, err := ReadFrame(b)
	if err != nil {
		t.Fatal(err)
	}
	if f.Type != TypePong {
		t.Fatalf("got %s, want the PONG", f.Type)
	}
	if err := daemon.Err(); err != nil {
		t.Errorf("daemon Err = %v after a silent minute, want open", err)
	}
}

func TestCancelledCallerHandlerSeesDone(t *testing.T) {
	client, daemon := pair(t)
	entered, sawDone := make(chan struct{}), make(chan struct{})
	daemon.Handle(MethodTermOpen, func(ctx context.Context, _ json.RawMessage) (any, error) {
		close(entered)
		<-ctx.Done()
		close(sawDone)
		return nil, ctx.Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- client.Call(ctx, MethodTermOpen, nil, nil) }()
	<-entered
	cancel()
	if err := waitErr(t, errc, "the cancelled call"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled call = %v, want context.Canceled", err)
	}
	select {
	case <-sawDone:
	case <-testCtx(t).Done():
		t.Fatal("the handler never saw ctx.Done()")
	}
	if client.Err() != nil || daemon.Err() != nil {
		t.Errorf("a cancel closed the connection: %v / %v", client.Err(), daemon.Err())
	}
}

func TestGoawayFailsPendingCallsWithTheReasonAndClosesBothEnds(t *testing.T) {
	client, daemon := pair(t)
	const reason = "remote.version_mismatch"
	block := func(entered chan struct{}) Handler {
		return func(ctx context.Context, _ json.RawMessage) (any, error) {
			close(entered)
			<-ctx.Done()
			return nil, ctx.Err()
		}
	}
	daemonIn, clientIn := make(chan struct{}), make(chan struct{})
	daemon.Handle(MethodTermOpen, block(daemonIn))
	client.Handle(MethodTermOpen, block(clientIn))
	clientCall, daemonCall := make(chan error, 1), make(chan error, 1)
	go func() { clientCall <- client.Call(context.Background(), MethodTermOpen, nil, nil) }()
	go func() { daemonCall <- daemon.Call(context.Background(), MethodTermOpen, nil, nil) }()
	<-daemonIn
	<-clientIn

	if err := daemon.GoAway(testCtx(t), reason); err != nil {
		t.Fatalf("GoAway: %v", err)
	}
	waitDone(t, daemon, "the side that said GOAWAY")
	waitDone(t, client, "the side that read GOAWAY")
	for name, c := range map[string]*Conn{"client": client, "daemon": daemon} {
		if got := codeOf(c.Err()); got != reason {
			t.Errorf("%s Err = %v, want %s", name, c.Err(), reason)
		}
	}
	for name, errc := range map[string]chan error{"client's call": clientCall, "daemon's call": daemonCall} {
		err := waitErr(t, errc, name)
		var coded *workspace.Coded
		if !errors.As(err, &coded) || coded.Code != reason {
			t.Errorf("%s = %v, want the coded %s", name, err, reason)
		}
	}
}

func TestGoawayReasonIsChecked(t *testing.T) {
	client, _ := pair(t)
	for _, bad := range []string{"", "nodot", "Remote.x", "remote.", "remote..x", "remote.x y"} {
		if err := client.GoAway(testCtx(t), bad); err == nil {
			t.Errorf("GoAway(%q) was accepted", bad)
		}
	}
	if err := client.Err(); err != nil {
		t.Fatalf("a refused GoAway closed the connection: %v", err)
	}

	// From the wire: no reason is a plain hang-up, a reason that is not a
	// code is a protocol break.
	for payload, want := range map[string]string{"": "remote.offline", "not a code": "remote.protocol"} {
		c, peer := rawPeer(t)
		if err := WriteFrame(peer, Frame{Type: TypeGoaway, Payload: []byte(payload)}); err != nil {
			t.Fatal(err)
		}
		waitDone(t, c, "GOAWAY "+payload)
		if got := codeOf(c.Err()); got != want {
			t.Errorf("GOAWAY %q: Err = %v, want %s", payload, c.Err(), want)
		}
	}
}
