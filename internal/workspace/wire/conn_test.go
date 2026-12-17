package wire

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"reflect"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// pair is a client and a daemon Conn joined by net.Pipe, closed with the test.
func pair(t *testing.T) (client, daemon *Conn) {
	t.Helper()
	a, b := net.Pipe()
	client, daemon = NewConn(a, Client), NewConn(b, Daemon)
	t.Cleanup(func() {
		_ = client.Close()
		_ = daemon.Close()
	})
	return client, daemon
}

// testCtx bounds a test's waits; it is a deadline, not a sleep.
func testCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestCallReturnsItsResult(t *testing.T) {
	client, daemon := pair(t)
	daemon.Handle(MethodHostInfo, func(_ context.Context, params json.RawMessage) (any, error) {
		if params != nil {
			t.Errorf("params = %s, want none", params)
		}
		return workspace.HostInfo{OS: "linux", Arch: "arm64", Home: "/home/me"}, nil
	})
	daemon.Handle(MethodTermResize, func(_ context.Context, params json.RawMessage) (any, error) {
		var p struct{ ID, Cols, Rows int }
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, err
		}
		return p.Cols * p.Rows, nil
	})
	var info workspace.HostInfo
	if err := client.Call(testCtx(t), MethodHostInfo, nil, &info); err != nil {
		t.Fatal(err)
	}
	if info.OS != "linux" || info.Arch != "arm64" || info.Home != "/home/me" {
		t.Errorf("host.info = %+v", info)
	}
	var area int
	if err := client.Call(testCtx(t), MethodTermResize, map[string]int{"id": 1, "cols": 80, "rows": 24}, &area); err != nil || area != 1920 {
		t.Errorf("term.resize = %d, %v", area, err)
	}

	// The daemon calls the client too: one protocol, both ways.
	client.Handle("ping.back", func(context.Context, json.RawMessage) (any, error) { return "pong", nil })
	var s string
	if err := daemon.Call(testCtx(t), "ping.back", nil, &s); err != nil || s != "pong" {
		t.Errorf("daemon → client call = %q, %v", s, err)
	}

	var rerr *Error
	if err := client.Call(testCtx(t), "no.such", nil, nil); !errors.As(err, &rerr) || rerr.Code != CodeMethodNotFound {
		t.Errorf("unknown method: %v, want -32601", err)
	}
}

func TestHandlerCodedErrorReachesCaller(t *testing.T) {
	client, daemon := pair(t)
	sent := workspace.NewCoded("files.not_added", "not an added folder: /srv/app", "path", "/srv/app", "server", "box")
	daemon.Handle(MethodTermOpen, func(context.Context, json.RawMessage) (any, error) { return nil, sent })
	daemon.Handle(MethodTermClose, func(context.Context, json.RawMessage) (any, error) {
		return nil, errors.New("plain failure")
	})

	err := client.Call(testCtx(t), MethodTermOpen, map[string]any{"dir": "/srv/app"}, nil)
	var got *workspace.Coded
	if !errors.As(err, &got) {
		t.Fatalf("error %T %v, want *workspace.Coded", err, err)
	}
	if got.Code != sent.Code || !reflect.DeepEqual(got.Params, sent.Params) || got.Error() != sent.Error() {
		t.Errorf("got %q %v %q, want %q %v %q", got.Code, got.Params, got.Error(), sent.Code, sent.Params, sent.Error())
	}

	// A plain error is not dressed up as a refusal.
	err = client.Call(testCtx(t), MethodTermClose, nil, nil)
	var rerr *Error
	if code, _ := workspace.CodeOf(err); code != "" || !errors.As(err, &rerr) || rerr.Code != CodeInternal || rerr.Message != "plain failure" {
		t.Errorf("plain error came back as %T %v", err, err)
	}
}

func TestTwoStreamsDataInOrderWithOffsets(t *testing.T) {
	client, daemon := pair(t)
	ctx := testCtx(t)

	// The daemon opens two channels and answers each attach with its number.
	opened := make(chan *Stream, 2)
	daemon.Handle(MethodTermAttach, func(context.Context, json.RawMessage) (any, error) {
		s, err := daemon.OpenStream()
		if err != nil {
			return nil, err
		}
		opened <- s
		return map[string]uint32{"channel": s.ID()}, nil
	})
	accept := func() *Stream {
		var r struct{ Channel uint32 }
		if err := client.Call(ctx, MethodTermAttach, map[string]any{"id": "t", "from": 0}, &r); err != nil {
			t.Fatal(err)
		}
		s, err := client.AcceptStream(r.Channel)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	ca, cb := accept(), accept()
	da, db := <-opened, <-opened
	if ca.ID() == cb.ID() || ca.ID() != da.ID() || cb.ID() != db.ID() {
		t.Fatalf("channels: client %d %d, daemon %d %d", ca.ID(), cb.ID(), da.ID(), db.ID())
	}

	// Downstream, interleaved on the one connection; b starts mid-ring.
	big := make([]byte, MaxDataChunk+10) // splits into two frames
	for i := range big {
		big[i] = byte(i)
	}
	done := make(chan error, 1)
	go func() {
		for _, step := range []func() error{
			func() error { _, err := da.Write([]byte("a0")); return err },
			func() error { return db.Send(1000, []byte("b0")) },
			func() error { _, err := da.Write([]byte("a1")); return err },
			func() error { _, err := db.Write([]byte("b1")); return err },
			func() error { _, err := da.Write(big); return err },
		} {
			if err := step(); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	expect := func(s *Stream, off uint64, data []byte) {
		t.Helper()
		c, err := s.Recv(ctx)
		if err != nil {
			t.Fatalf("channel %d: %v", s.ID(), err)
		}
		if c.Offset != off || string(c.Data) != string(data) {
			t.Fatalf("channel %d: got %d %q…, want %d %q…", s.ID(), c.Offset, trim(c.Data), off, trim(data))
		}
	}
	expect(ca, 0, []byte("a0"))
	expect(ca, 2, []byte("a1"))
	expect(ca, 4, big[:MaxDataChunk])
	expect(ca, 4+MaxDataChunk, big[MaxDataChunk:])
	expect(cb, 1000, []byte("b0"))
	expect(cb, 1002, []byte("b1"))
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	// Upstream on the same channel (input to a terminal).
	if _, err := ca.Write([]byte("ls\n")); err != nil {
		t.Fatal(err)
	}
	expect(da, 0, []byte("ls\n"))
}

func trim(b []byte) []byte { return b[:min(len(b), 8)] }

func TestCloseFailsPendingCallOffline(t *testing.T) {
	client, daemon := pair(t)
	entered := make(chan struct{})
	daemon.Handle(MethodSessionsList, func(ctx context.Context, _ json.RawMessage) (any, error) {
		close(entered)
		<-ctx.Done() // never answers on its own
		return nil, ctx.Err()
	})
	errc := make(chan error, 1)
	go func() { errc <- client.Call(context.Background(), MethodSessionsList, nil, nil) }()
	<-entered
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-errc:
		if !IsOffline(err) {
			t.Fatalf("pending call: %v, want remote.offline", err)
		}
	case <-testCtx(t).Done():
		t.Fatal("pending call still waiting after Close")
	}
	// A call after Close fails the same way, at once.
	if err := client.Call(context.Background(), MethodSessionsList, nil, nil); !IsOffline(err) {
		t.Errorf("call after Close: %v, want remote.offline", err)
	}
	// The far side sees the pipe end too.
	select {
	case <-daemon.Done():
	case <-testCtx(t).Done():
		t.Fatal("daemon did not notice the closed pipe")
	}
	if !IsOffline(client.Err()) || !IsOffline(daemon.Err()) {
		t.Errorf("Err after Close: client %v, daemon %v; want remote.offline", client.Err(), daemon.Err())
	}
}

// stuckRWC is a transport whose peer stopped reading: Write blocks until
// Close, after saying it was entered.
type stuckRWC struct {
	writing chan struct{}
	closed  chan struct{}
	once    sync.Once
}

func newStuckRWC() *stuckRWC {
	return &stuckRWC{writing: make(chan struct{}, 1), closed: make(chan struct{})}
}

func (s *stuckRWC) Read([]byte) (int, error) { <-s.closed; return 0, io.EOF }
func (s *stuckRWC) Write([]byte) (int, error) {
	select {
	case s.writing <- struct{}{}:
	default:
	}
	<-s.closed
	return 0, io.ErrClosedPipe
}
func (s *stuckRWC) Close() error { s.once.Do(func() { close(s.closed) }); return nil }

func waitErr(t *testing.T, errc <-chan error, what string) error {
	t.Helper()
	select {
	case err := <-errc:
		return err
	case <-testCtx(t).Done():
		t.Fatalf("%s still blocked", what)
		return nil
	}
}

func TestCancelledCallReturnsWhileWriterIsStuck(t *testing.T) {
	rwc := newStuckRWC()
	c := NewConn(rwc, Client)
	t.Cleanup(func() { _ = c.Close() })

	// The first request reaches the writer, which then blocks on the peer.
	ctx1, cancel1 := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- c.Call(ctx1, MethodHostInfo, nil, nil) }()
	<-rwc.writing
	cancel1() // its $/cancel cannot go out either: it must not hold the return
	if err := waitErr(t, errc, "a cancelled call"); !errors.Is(err, context.Canceled) {
		t.Fatalf("first call: %v, want context.Canceled", err)
	}

	// The next request cannot even be handed to the writer; cancelling it
	// must still return.
	ctx2, cancel2 := context.WithCancel(context.Background())
	go func() { errc <- c.Call(ctx2, MethodHostInfo, nil, nil) }()
	cancel2()
	if err := waitErr(t, errc, "a call cancelled before the handoff"); !errors.Is(err, context.Canceled) {
		t.Fatalf("second call: %v, want context.Canceled", err)
	}
}

func TestStreamWriteCtxReturnsWhileWriterIsStuck(t *testing.T) {
	rwc := newStuckRWC()
	c := NewConn(rwc, Client)
	t.Cleanup(func() { _ = c.Close() })
	st, err := c.OpenStream()
	if err != nil {
		t.Fatal(err)
	}

	// The first frame reaches the writer, which then blocks on the peer; a
	// write after it cannot be handed over, and its ctx ending returns it.
	if _, err := st.Write([]byte("first")); err != nil { // the writer took it
		t.Fatal(err)
	}
	<-rwc.writing
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	nc := make(chan int, 1)
	go func() { n, err := st.WriteCtx(ctx, []byte("second")); nc <- n; errc <- err }()
	cancel()
	if err := waitErr(t, errc, "a cancelled stream write"); !errors.Is(err, context.Canceled) {
		t.Fatalf("WriteCtx = %v, want context.Canceled", err)
	}
	if n := <-nc; n != 0 {
		t.Errorf("WriteCtx handed over %d bytes, want 0", n)
	}
}

func TestStreamWriteCtxCutShortCountsWhatWentOut(t *testing.T) {
	rwc := newStuckRWC()
	c := NewConn(rwc, Client)
	t.Cleanup(func() { _ = c.Close() })
	st, err := c.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	// Two frames' worth: the writer takes the first and blocks on the peer,
	// so the second is never handed over before ctx ends.
	ctx, cancel := context.WithCancel(context.Background())
	type result struct {
		n   int
		err error
	}
	res := make(chan result, 1)
	go func() { n, err := st.WriteCtx(ctx, make([]byte, 2*MaxDataChunk)); res <- result{n, err} }()
	<-rwc.writing
	cancel()
	var r result
	select {
	case r = <-res:
	case <-testCtx(t).Done():
		t.Fatal("WriteCtx still blocked")
	}
	if r.n != MaxDataChunk || !errors.Is(r.err, context.Canceled) {
		t.Fatalf("WriteCtx = %d, %v; want %d, context.Canceled", r.n, r.err, MaxDataChunk)
	}
	// The next write starts where the frames that went out ended.
	st.mu.Lock()
	next := st.next
	st.mu.Unlock()
	if next != MaxDataChunk {
		t.Errorf("next offset = %d, want %d", next, MaxDataChunk)
	}
}

// rawPeer is a client Conn whose far side is a bare pipe the test drives.
// Its clock never moves: the test reads frames by hand and never answers a
// PING, so on the real clock a test running past PingInterval (a 16 MiB
// message under -race on a busy runner) would read a PING it did not expect,
// and one past DeadAfter would lose the connection to remote.timeout.
// Liveness has its own tests (liveness_test.go).
func rawPeer(t *testing.T) (*Conn, net.Conn) {
	t.Helper()
	a, b := net.Pipe()
	c := NewConnWith(a, Client, Options{Clock: newFakeClock()})
	t.Cleanup(func() {
		_ = c.Close()
		_ = b.Close()
	})
	return c, b
}

func TestMalformedResponseIsProtocolNotSuccess(t *testing.T) {
	for name, reply := range map[string]string{
		"id only":               `{"jsonrpc":"2.0","id":1}`,
		"result and error":      `{"jsonrpc":"2.0","id":1,"result":1,"error":{"code":-32603,"message":"x"}}`,
		"result and null error": `{"jsonrpc":"2.0","id":1,"result":1,"error":null}`,
		"null error only":       `{"jsonrpc":"2.0","id":1,"error":null}`,
		"error not an object":   `{"jsonrpc":"2.0","id":1,"error":"x"}`,
		"no version":            `{"id":1,"result":1}`,
		"wrong version":         `{"jsonrpc":"1.0","id":1,"result":1}`,
		"empty error object":    `{"jsonrpc":"2.0","id":1,"error":{}}`,
		"error without message": `{"jsonrpc":"2.0","id":1,"error":{"code":-32603}}`,
		"error without code":    `{"jsonrpc":"2.0","id":1,"error":{"message":"x"}}`,
		"refusal without code":  `{"jsonrpc":"2.0","id":1,"error":{"code":-32001,"message":"x"}}`,
		"empty method":          `{"jsonrpc":"2.0","id":1,"method":"","result":1}`,
		"response with params":  `{"jsonrpc":"2.0","id":1,"result":1,"params":{}}`,
	} {
		t.Run(name, func(t *testing.T) {
			c, peer := rawPeer(t)
			errc := make(chan error, 1)
			go func() { errc <- c.Call(testCtx(t), MethodHostInfo, nil, nil) }()
			if _, err := ReadFrame(peer); err != nil {
				t.Fatal(err)
			}
			if err := WriteFrame(peer, Frame{Type: TypeRPC, Payload: []byte(reply)}); err != nil {
				t.Fatal(err)
			}
			if err := waitErr(t, errc, "the call"); !IsProtocol(err) {
				t.Fatalf("call answered by %s: %v, want remote.protocol", reply, err)
			}
			<-c.Done()
			if !IsProtocol(c.Err()) {
				t.Errorf("Err = %v, want remote.protocol", c.Err())
			}
		})
	}

	// A handler's nil result travels as "result":null and is a success.
	client, daemon := pair(t)
	daemon.Handle(MethodDaemonShutdown, func(context.Context, json.RawMessage) (any, error) { return nil, nil })
	if err := client.Call(testCtx(t), MethodDaemonShutdown, nil, nil); err != nil {
		t.Errorf("null result: %v", err)
	}
}

func TestProtocolBreakIsTheObservableCause(t *testing.T) {
	c, peer := rawPeer(t)
	errc := make(chan error, 1)
	go func() { errc <- c.Call(testCtx(t), MethodSessionsList, nil, nil) }()
	if _, err := ReadFrame(peer); err != nil {
		t.Fatal(err)
	}
	// A frame of unknown type 99, empty payload.
	if _, err := peer.Write([]byte{0, 0, 0, 0, 99, 0, 0, 0, 0, 0}); err != nil {
		t.Fatal(err)
	}
	if err := waitErr(t, errc, "the pending call"); !IsProtocol(err) {
		t.Errorf("pending call: %v, want remote.protocol", err)
	}
	<-c.Done()
	if !IsProtocol(c.Err()) {
		t.Errorf("Err = %v, want remote.protocol", c.Err())
	}
	if err := c.Call(testCtx(t), MethodSessionsList, nil, nil); !IsProtocol(err) {
		t.Errorf("call after the break: %v, want remote.protocol", err)
	}
}

// syncCall returns once the client's reader has taken every frame the daemon
// sent before it: one connection, one FIFO writer, one reader.
func syncCall(t *testing.T, client, daemon *Conn) {
	t.Helper()
	client.Handle("test.sync", func(context.Context, json.RawMessage) (any, error) { return true, nil })
	if err := daemon.Call(testCtx(t), "test.sync", nil, nil); err != nil {
		t.Fatal(err)
	}
}

func TestStreamOverflowFailsOnlyThatStream(t *testing.T) {
	client, daemon := pair(t)
	ctx := testCtx(t)
	full, _ := daemon.OpenStream()
	fine, _ := daemon.OpenStream()
	ignoreCredit(full) // a peer that floods past its window, as only a broken one can
	cfull, err := client.AcceptStream(full.ID())
	if err != nil {
		t.Fatal(err)
	}
	cfine, err := client.AcceptStream(fine.ID())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := full.Write(make([]byte, MaxStreamBuffer)); err != nil { // exactly the budget
		t.Fatal(err)
	}
	if _, err := fine.Write([]byte("ok")); err != nil {
		t.Fatal(err)
	}
	if _, err := full.Write([]byte("x")); err != nil { // one byte past it
		t.Fatal(err)
	}
	syncCall(t, client, daemon)

	if _, err := cfull.Recv(ctx); !errors.Is(err, ErrStreamOverflow) {
		t.Errorf("overflowed stream: %v, want ErrStreamOverflow", err)
	}
	if c, err := cfine.Recv(ctx); err != nil || string(c.Data) != "ok" {
		t.Errorf("other stream: %q, %v", c.Data, err)
	}
	if client.Err() != nil {
		t.Errorf("an overflow closed the connection: %v", client.Err())
	}
	// Later DATA for the overflowed channel is ignored, not reopened.
	if _, err := full.Write([]byte("late")); err != nil {
		t.Fatal(err)
	}
	syncCall(t, client, daemon)
	if _, err := cfull.Recv(ctx); !errors.Is(err, ErrStreamOverflow) {
		t.Errorf("after late DATA: %v, want ErrStreamOverflow", err)
	}
}

func TestEmptyDataCannotBypassTheStreamBudget(t *testing.T) {
	client, daemon := pair(t)
	ctx := testCtx(t)
	s, _ := daemon.OpenStream()
	cs, err := client.AcceptStream(s.ID())
	if err != nil {
		t.Fatal(err)
	}
	// Offset-only DATA adds no bytes; the chunk bound still stops it.
	for i := 0; i <= MaxStreamChunks; i++ {
		if err := s.Send(0, nil); err != nil {
			t.Fatal(err)
		}
	}
	syncCall(t, client, daemon)
	if _, err := cs.Recv(ctx); !errors.Is(err, ErrStreamOverflow) {
		t.Errorf("after %d empty DATA: %v, want ErrStreamOverflow", MaxStreamChunks+1, err)
	}
	if client.Err() != nil {
		t.Errorf("an overflow closed the connection: %v", client.Err())
	}
}

func TestPingFloodDoesNotBlockTheReader(t *testing.T) {
	c, peer := rawPeer(t)
	got := make(chan struct{})
	c.HandleNotify("test.after", func(json.RawMessage) { close(got) })
	before := runtime.NumGoroutine()
	// The peer sends PINGs and reads none of the PONGs: the writer blocks
	// on the first one, the queue fills, and the reader must go on without
	// leaving anything (a goroutine, a payload) behind per dropped PING.
	const pings = 50 * MaxPendingPongs
	for i := 0; i < pings; i++ {
		if err := WriteFrame(peer, Frame{Type: TypePing, ID: 1, Payload: Uint64Payload(uint64(i))}); err != nil { // #nosec G115 -- small i
			t.Fatal(err)
		}
	}
	if err := WriteFrame(peer, Frame{Type: TypeRPC, Payload: []byte(`{"jsonrpc":"2.0","method":"test.after"}`)}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-got:
	case <-testCtx(t).Done():
		t.Fatal("the reader stopped behind unread PONGs")
	}
	if n := len(c.pongs); n > MaxPendingPongs {
		t.Errorf("%d PONGs queued, want at most %d", n, MaxPendingPongs)
	}
	if grown := runtime.NumGoroutine() - before; grown > MaxPendingPongs {
		t.Errorf("%d PINGs left %d more goroutines, want a fixed bound", pings, grown)
	}
}

func TestTooManyUnacceptedStreamsIsProtocol(t *testing.T) {
	client, daemon := pair(t)
	open := func() *Stream {
		t.Helper()
		s, err := daemon.OpenStream()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		return s
	}
	first := open()
	for i := 1; i < MaxUnaccepted; i++ {
		open()
	}
	syncCall(t, client, daemon)
	// Accepting one frees its place.
	if _, err := client.AcceptStream(first.ID()); err != nil {
		t.Fatal(err)
	}
	open()
	syncCall(t, client, daemon)
	if client.Err() != nil {
		t.Fatalf("at the limit: %v", client.Err())
	}
	// One more is a peer flooding channels.
	s, err := daemon.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = s.Write([]byte("x"))
	select {
	case <-client.Done():
	case <-testCtx(t).Done():
		t.Fatal("past MaxUnaccepted the connection stayed open")
	}
	if !IsProtocol(client.Err()) {
		t.Errorf("Err = %v, want remote.protocol", client.Err())
	}
}

func TestCancelledCallCancelsHandler(t *testing.T) {
	client, daemon := pair(t)
	entered, cancelled := make(chan struct{}), make(chan struct{})
	daemon.Handle(MethodTermOpen, func(ctx context.Context, _ json.RawMessage) (any, error) {
		close(entered)
		<-ctx.Done()
		close(cancelled)
		return nil, ctx.Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- client.Call(ctx, MethodTermOpen, nil, nil) }()
	<-entered
	cancel()
	if err := <-errc; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled call: %v", err)
	}
	select {
	case <-cancelled:
	case <-testCtx(t).Done():
		t.Fatal("$/cancel did not reach the handler")
	}
}

func TestNotifyAndProtocolBreak(t *testing.T) {
	client, daemon := pair(t)
	got := make(chan string, 1)
	client.HandleNotify(MethodTermExit, func(p json.RawMessage) { got <- string(p) })
	if err := daemon.Notify(MethodTermExit, map[string]any{"id": "t1", "code": 0, "reason": "exited"}); err != nil {
		t.Fatal(err)
	}
	if p := <-got; p != `{"code":0,"id":"t1","reason":"exited"}` {
		t.Errorf("term.exit params = %s", p)
	}
	// A protocol break (a second HELLO) closes the connection.
	if err := daemon.send(Frame{Type: TypeHello, Payload: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-client.Done():
	case <-testCtx(t).Done():
		t.Fatal("a HELLO after the handshake did not close the connection")
	}
}

// settle waits, without sleeping, until at most max goroutines run; it
// fails the test at its deadline. Goroutines that already handed over their
// result may still be on their way out, so a count is polled, not read once.
// waitUntil yields until cond holds, failing the test past testCtx.
func waitUntil(t *testing.T, cond func() bool, what string) {
	t.Helper()
	ctx := testCtx(t)
	for !cond() {
		if ctx.Err() != nil {
			t.Fatalf("timed out waiting for %s", what)
		}
		runtime.Gosched()
	}
}

func settle(t *testing.T, max int) {
	t.Helper()
	ctx := testCtx(t)
	for runtime.NumGoroutine() > max {
		if ctx.Err() != nil {
			t.Fatalf("%d goroutines, want at most %d", runtime.NumGoroutine(), max)
		}
		runtime.Gosched()
	}
}

// readRequests reads n RPC frames off peer and returns their JSON-RPC ids.
func readRequests(t *testing.T, peer net.Conn, n int) []uint64 {
	t.Helper()
	ids := make([]uint64, 0, n)
	for len(ids) < n {
		f, err := ReadFrame(peer)
		if err != nil {
			t.Fatal(err)
		}
		var m struct {
			ID     *uint64
			Method string
			Params json.RawMessage
		}
		if err := json.Unmarshal(f.Payload, &m); err != nil || m.ID == nil {
			t.Fatalf("not a request: %s (%v)", f.Payload, err)
		}
		ids = append(ids, *m.ID)
	}
	return ids
}

// notifyBarrier returns once c's reader has taken every frame peer wrote
// before it: the reader handles frames in order, notifications inline.
func notifyBarrier(t *testing.T, c *Conn, peer net.Conn) {
	t.Helper()
	got := make(chan struct{})
	c.HandleNotify("test.barrier", func(json.RawMessage) { close(got) })
	if err := WriteFrame(peer, Frame{Type: TypeRPC, Payload: []byte(`{"jsonrpc":"2.0","method":"test.barrier"}`)}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-got:
	case <-c.Done():
		t.Fatalf("connection closed before the barrier: %v", c.Err())
	case <-testCtx(t).Done():
		t.Fatal("the reader never reached the barrier")
	}
}

// A peer that stops reading must not turn each cancelled call into a
// goroutine waiting to hand its $/cancel to the stuck writer.
func TestCancelledCallsLeaveNoGoroutineBehind(t *testing.T) {
	c, peer := rawPeer(t)
	base := runtime.NumGoroutine()
	const n = MaxCallsInFlight
	cancels := make([]context.CancelFunc, n)
	errc := make(chan error, n)
	for i := range cancels {
		ctx, cancel := context.WithCancel(context.Background())
		cancels[i] = cancel
		go func() { errc <- c.Call(ctx, MethodHostInfo, nil, nil) }()
	}
	readRequests(t, peer, n) // every request went out; the peer reads no more
	for _, cancel := range cancels {
		cancel()
	}
	for range n {
		if err := waitErr(t, errc, "a cancelled call"); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled call: %v", err)
		}
	}
	settle(t, base+2)
}

func TestCallsPastTheCapAreBusyAndNeverSent(t *testing.T) {
	c, peer := rawPeer(t)
	ctxs := make([]context.CancelFunc, MaxCallsInFlight)
	errc := make(chan error, MaxCallsInFlight)
	for i := range ctxs {
		ctx, cancel := context.WithCancel(context.Background())
		ctxs[i] = cancel
		go func() { errc <- c.Call(ctx, MethodHostInfo, nil, nil) }()
	}
	readRequests(t, peer, MaxCallsInFlight)

	err := c.Call(testCtx(t), MethodHostInfo, nil, nil)
	if code, _ := workspace.CodeOf(err); code != "remote.busy" {
		t.Fatalf("call %d: %v, want remote.busy", MaxCallsInFlight+1, err)
	}

	// A cancelled call stays in flight until the far side answers it: its
	// handler may still be running there.
	ctxs[0]()
	if err := waitErr(t, errc, "the cancelled call"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled call: %v", err)
	}
	cancelled := readCancel(t, peer)
	if code, _ := workspace.CodeOf(c.Call(testCtx(t), MethodHostInfo, nil, nil)); code != "remote.busy" {
		t.Fatal("a cancelled but unanswered call freed its place")
	}
	if err := WriteFrame(peer, Frame{Type: TypeRPC, Payload: []byte(`{"jsonrpc":"2.0","id":` + itoa(cancelled) + `,"result":null}`)}); err != nil {
		t.Fatal(err)
	}
	notifyBarrier(t, c, peer)
	go func() { errc <- c.Call(testCtx(t), MethodHostInfo, nil, nil) }()
	readRequests(t, peer, 1) // the late answer freed the place: this one is sent
	if c.Err() != nil {
		t.Fatalf("connection: %v", c.Err())
	}
}

// readCancel reads the $/cancel notification off peer and returns
// the id it cancels.
func readCancel(t *testing.T, peer net.Conn) uint64 {
	t.Helper()
	f, err := ReadFrame(peer)
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Method string
		Params cancelParams
	}
	if err := json.Unmarshal(f.Payload, &m); err != nil || m.Method != MethodCancel {
		t.Fatalf("want $/cancel, got %s (%v)", f.Payload, err)
	}
	return m.Params.ID
}

func itoa(v uint64) string { b, _ := json.Marshal(v); return string(b) }

// A peer that keeps sending requests but reads no replies holds every
// request's place until its reply is handed to the writer; past
// MaxCallsInFlight it is a protocol break, not one more goroutine. The
// writer takes one reply before it blocks on the peer, so the request that
// must break is the one after MaxCallsInFlight+1. The test waits for that
// one hand-over before sending the rest: left to the scheduler, the reader
// can take the 65th request before the first handler has run (GOMAXPROCS=1,
// a busy runner), and then the 65th is rightly the one that breaks.
func TestIncomingCallsPastTheCapCloseTheConn(t *testing.T) {
	c, peer := rawPeer(t)
	const sent = MaxCallsInFlight + 2
	ran := make(chan struct{}, sent)
	c.Handle(MethodHostInfo, func(context.Context, json.RawMessage) (any, error) {
		ran <- struct{}{}
		return "ok", nil // answers at once; the replies cannot go out
	})
	got := make(chan struct{})
	c.HandleNotify("test.after", func(json.RawMessage) { close(got) })
	base := runtime.NumGoroutine()
	for i := 1; i <= sent; i++ {
		req := `{"jsonrpc":"2.0","id":` + itoa(uint64(i)) + `,"method":"host.info"}` // #nosec G115 -- small i
		if err := WriteFrame(peer, Frame{Type: TypeRPC, Payload: []byte(req)}); err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
		if i == 1 { // its handler ran, then the writer took its reply and now blocks on the peer
			waitUntil(t, func() bool { return len(ran) == 1 }, "the first handler")
			waitUntil(t, func() bool { c.mu.Lock(); defer c.mu.Unlock(); return len(c.inflight) == 0 }, "the first reply handed over")
		}
	}
	_ = WriteFrame(peer, Frame{Type: TypeRPC, Payload: []byte(`{"jsonrpc":"2.0","method":"test.after"}`)})
	select {
	case <-c.Done():
	case <-got:
		t.Fatalf("%d requests with no reply read were all taken", sent)
	case <-testCtx(t).Done():
		t.Fatal("neither closed nor went on")
	}
	if !IsProtocol(c.Err()) {
		t.Errorf("Err = %v, want remote.protocol", c.Err())
	}
	if len(ran) > MaxCallsInFlight+1 {
		t.Errorf("%d handlers ran, want at most %d", len(ran), MaxCallsInFlight+1)
	}
	settle(t, base)
}

func TestDuplicateRequestIDIsProtocol(t *testing.T) {
	c, peer := rawPeer(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	c.Handle(MethodHostInfo, func(context.Context, json.RawMessage) (any, error) { <-release; return nil, nil })
	for range 2 {
		_ = WriteFrame(peer, Frame{Type: TypeRPC, Payload: []byte(`{"jsonrpc":"2.0","id":7,"method":"host.info"}`)})
	}
	select {
	case <-c.Done():
	case <-testCtx(t).Done():
		t.Fatal("a second request with an id still in flight was taken")
	}
	if !IsProtocol(c.Err()) {
		t.Errorf("Err = %v, want remote.protocol", c.Err())
	}
}

// Overflowing a fresh channel before AcceptStream must keep costing the
// peer one of its MaxUnaccepted places: retiring the channel would let it
// grow the connection's state one channel at a time.
func TestOverflowedUnacceptedChannelsStayCounted(t *testing.T) {
	client, daemon := pair(t)
	ctx := testCtx(t)
	var first *Stream
	for i := 0; i < MaxUnaccepted; i++ {
		s, err := daemon.OpenStream()
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = s
		}
		ignoreCredit(s) // a peer that floods past its window
		if _, err := s.Write(make([]byte, MaxStreamBuffer+1)); err != nil {
			t.Fatal(err)
		}
	}
	syncCall(t, client, daemon)
	if client.Err() != nil {
		t.Fatalf("at the limit: %v", client.Err())
	}
	client.mu.Lock()
	gone := len(client.gone)
	client.mu.Unlock()
	if gone != 0 {
		t.Errorf("%d channels retired by the peer's overflows, want 0", gone)
	}
	// Accepting an overflowed channel says what happened to it.
	cs, err := client.AcceptStream(first.ID())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cs.Recv(ctx); !errors.Is(err, ErrStreamOverflow) {
		t.Errorf("accepted overflowed stream: %v, want ErrStreamOverflow", err)
	}
	// That freed one place; the next two fresh channels fill it and break.
	for i := 0; i < 2; i++ {
		s, err := daemon.OpenStream()
		if err != nil {
			t.Fatal(err)
		}
		_, _ = s.Write([]byte("x"))
	}
	select {
	case <-client.Done():
	case <-ctx.Done():
		t.Fatal("overflowed channels did not count against MaxUnaccepted")
	}
	if !IsProtocol(client.Err()) {
		t.Errorf("Err = %v, want remote.protocol", client.Err())
	}
}

// A request or notification carrying a response's members, or a response
// carrying a request's, is malformed: it never runs a handler.
func TestMalformedRequestNeverRunsAHandler(t *testing.T) {
	for name, msg := range map[string]string{
		"request with result":      `{"jsonrpc":"2.0","id":1,"method":"host.info","result":1}`,
		"request with error":       `{"jsonrpc":"2.0","id":1,"method":"host.info","error":{"code":1,"message":"x"}}`,
		"request with null id":     `{"jsonrpc":"2.0","id":null,"method":"host.info"}`,
		"notification with result": `{"jsonrpc":"2.0","method":"test.n","result":1}`,
		"method not a string":      `{"jsonrpc":"2.0","id":1,"method":5}`,
		"no version":               `{"id":1,"method":"host.info"}`,
	} {
		t.Run(name, func(t *testing.T) {
			c, peer := rawPeer(t)
			ran := make(chan string, 2)
			c.Handle(MethodHostInfo, func(context.Context, json.RawMessage) (any, error) { ran <- "host.info"; return nil, nil })
			c.HandleNotify("test.n", func(json.RawMessage) { ran <- "test.n" })
			_ = WriteFrame(peer, Frame{Type: TypeRPC, Payload: []byte(msg)})
			select {
			case <-c.Done():
			case <-testCtx(t).Done():
				t.Fatalf("%s was taken", msg)
			}
			if !IsProtocol(c.Err()) {
				t.Errorf("Err = %v, want remote.protocol", c.Err())
			}
			if len(ran) > 0 {
				t.Errorf("%s ran %s", msg, <-ran)
			}
		})
	}
}

// closeErrRWC is a transport whose Close fails.
type closeErrRWC struct {
	*stuckRWC
	err error
}

func (c closeErrRWC) Close() error { _ = c.stuckRWC.Close(); return c.err }

func TestCloseReturnsTheTransportCloseError(t *testing.T) {
	want := errors.New("close: bad file descriptor")
	rwc := closeErrRWC{stuckRWC: newStuckRWC(), err: want}
	c := NewConn(rwc, Client)
	errc := make(chan error, 1)
	go func() { errc <- c.Call(context.Background(), MethodHostInfo, nil, nil) }()
	<-rwc.writing
	if err := c.Close(); !errors.Is(err, want) {
		t.Errorf("Close = %v, want %v", err, want)
	}
	if err := waitErr(t, errc, "the pending call"); !IsOffline(err) {
		t.Errorf("pending call: %v, want remote.offline", err)
	}
	if !IsOffline(c.Err()) {
		t.Errorf("Err = %v, want remote.offline", c.Err())
	}
	if err := c.Close(); !errors.Is(err, want) {
		t.Errorf("second Close = %v, want the same %v", err, want)
	}
}

// A handler's plain *Error that borrows the refusal number has no code to
// carry; it must not reach the caller as a malformed refusal and break the
// connection.
func TestPlainErrorWithTheRefusalNumberStaysAPlainError(t *testing.T) {
	client, daemon := pair(t)
	daemon.Handle(MethodTermClose, func(context.Context, json.RawMessage) (any, error) {
		return nil, &Error{Code: CodeRefused, Message: "not really coded"}
	})
	err := client.Call(testCtx(t), MethodTermClose, nil, nil)
	var rerr *Error
	if !errors.As(err, &rerr) || rerr.Code != CodeInternal || rerr.Message != "not really coded" {
		t.Errorf("got %T %v, want a -32603 *Error", err, err)
	}
	if client.Err() != nil {
		t.Errorf("connection: %v", client.Err())
	}
}

// A frame the writer took counts as sent even when the peer read it and
// hung up before the sender looked: both the item's done and the
// connection's are then ready, and the answer must not hang on which one
// select picks (#851: a daemon that closes the connection on input it
// refused made the client's Write of that very input fail). Each round
// holds the sender back until the connection is gone, so a random pick
// would fail about half of them.
func TestAFrameTakenBeforeThePeerHungUpIsSent(t *testing.T) {
	for i := range 32 {
		client, daemon := pair(t)
		client.HandleNotify("bye", func(json.RawMessage) { _ = client.Close() })
		hold := func() {
			select {
			case <-daemon.Done():
			case <-testCtx(t).Done():
			}
		}
		daemon.afterEnqueue.Store(&hold)
		if err := daemon.Notify("bye", nil); err != nil {
			t.Fatalf("round %d: Notify = %v; the peer read it, so it was sent", i, err)
		}
	}
}
