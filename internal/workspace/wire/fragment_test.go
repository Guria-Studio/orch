package wire

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// noise is n bytes that deflate barely shrinks, the same on every run.
func noise(n int, seed byte) []byte {
	b := make([]byte, n)
	_, _ = rand.NewChaCha8([32]byte{seed}).Read(b)
	return b
}

// bigCtx bounds a test that moves tens of MiB: under -race, with the other
// packages' tests sharing the machine, the JSON passes over them take far
// longer than testCtx allows. Still a deadline, not a sleep.
func bigCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	return ctx
}

func TestTwentyMiBResultArrivesIntactThroughFragments(t *testing.T) {
	client, daemon := pair(t)
	// 20 MiB of a repeating 16 KiB block: deflate finds the repeats in its
	// window, so this is cheap even under -race, and still travels in many
	// fragments. TestLargeMessageGoesOutInFragments covers barely-compressible
	// data frame by frame.
	block := base64.StdEncoding.EncodeToString(noise(12<<10, 1))
	want := strings.Repeat(block, (20<<20)/len(block)+1)
	if len(want) < 20<<20 {
		t.Fatalf("payload is %d bytes, want at least 20 MiB", len(want))
	}
	daemon.Handle(MethodHostInfo, func(context.Context, json.RawMessage) (any, error) { return want, nil })
	var got string
	if err := client.Call(bigCtx(t), MethodHostInfo, nil, &got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("result of %d bytes differs from the %d sent", len(got), len(want))
	}
	if client.Err() != nil || daemon.Err() != nil {
		t.Fatalf("connection: client %v, daemon %v", client.Err(), daemon.Err())
	}
}

// What a Conn puts on the wire for a large message: frames of at most
// MaxPayload, all numbered alike, MORE on all but the last, Z on every one.
func TestLargeMessageGoesOutInFragments(t *testing.T) {
	c, peer := rawPeer(t)
	params := hex.EncodeToString(noise(1<<20, 2)) // 2 MiB, deflates to about half
	errc := make(chan error, 1)
	go func() { errc <- c.Notify("test.big", params) }()

	var r reassembler
	var id uint32
	for n := 0; ; n++ {
		f, err := ReadFrame(peer)
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			id = f.ID
		}
		if f.Type != TypeRPC || f.ID != id || f.Flags&FlagZ == 0 {
			t.Fatalf("fragment %d: type %s id %d flags %#x, want RPC id %d with Z", n, f.Type, f.ID, f.Flags, id)
		}
		msg, whole, err := r.add(f)
		if err != nil {
			t.Fatal(err)
		}
		if !whole {
			if len(f.Payload) != MaxPayload {
				t.Fatalf("fragment %d carries %d bytes, want a full %d", n, len(f.Payload), MaxPayload)
			}
			continue
		}
		if n < 2 {
			t.Fatalf("a 2 MiB message went out in %d frames", n+1)
		}
		var m struct{ Params string }
		if err := json.Unmarshal(msg, &m); err != nil || m.Params != params {
			t.Fatalf("reassembled message does not carry the params (%v)", err)
		}
		break
	}
	if err := waitErr(t, errc, "the notify"); err != nil {
		t.Fatal(err)
	}
}

func TestNineKiBTravelsDeflatedTwoKiBDoesNot(t *testing.T) {
	c, peer := rawPeer(t)
	for _, tc := range []struct {
		size    int
		deflate bool
	}{{9 << 10, true}, {2 << 10, false}} {
		params := strings.Repeat("a", tc.size)
		errc := make(chan error, 1)
		go func() { errc <- c.Notify("test.size", params) }()
		f, err := ReadFrame(peer)
		if err != nil {
			t.Fatal(err)
		}
		if err := waitErr(t, errc, "the notify"); err != nil {
			t.Fatal(err)
		}
		if f.Flags&FlagMore != 0 {
			t.Fatalf("%d bytes: MORE set on a message that fits one frame", tc.size)
		}
		body := f.Payload
		if tc.deflate {
			if f.Flags&FlagZ == 0 || len(body) >= tc.size {
				t.Fatalf("%d bytes: flags %#x, %d bytes on the wire, want deflated", tc.size, f.Flags, len(body))
			}
			if body, err = inflate(body); err != nil {
				t.Fatal(err)
			}
		} else if f.Flags != 0 {
			t.Fatalf("%d bytes: flags %#x, want none", tc.size, f.Flags)
		}
		var m struct{ Method, Params string }
		if err := json.Unmarshal(body, &m); err != nil || m.Method != "test.size" || m.Params != params {
			t.Fatalf("%d bytes: payload is not the message (%v)", tc.size, err)
		}
	}

	// The receiving side inflates a deflated frame before decoding it.
	got := make(chan string, 1)
	c.HandleNotify("test.in", func(p json.RawMessage) {
		var s string
		_ = json.Unmarshal(p, &s)
		got <- s
	})
	want := strings.Repeat("b", 9<<10)
	msg, _ := json.Marshal(message{JSONRPC: "2.0", Method: "test.in", Params: json.RawMessage(`"` + want + `"`)})
	if err := WriteFrame(peer, Frame{Type: TypeRPC, Flags: FlagZ, ID: 1, Payload: deflate(msg)}); err != nil {
		t.Fatal(err)
	}
	notifyBarrier(t, c, peer)
	if s := <-got; s != want {
		t.Fatalf("inflated notification carried %d bytes, want %d", len(s), len(want))
	}
}

func TestMessageOverTheCapIsRefusedWithProtocol(t *testing.T) {
	big := strings.Repeat("x", 33<<20)

	t.Run("request is refused unsent", func(t *testing.T) {
		c, peer := rawPeer(t)
		if err := c.Call(testCtx(t), MethodHostInfo, big, nil); !IsProtocol(err) {
			t.Fatalf("33 MiB request: %v, want remote.protocol", err)
		}
		if c.Err() != nil {
			t.Fatalf("connection: %v", c.Err())
		}
		// The next request is the first thing on the wire, and it is whole.
		go func() { _ = c.Call(testCtx(t), MethodHostInfo, nil, nil) }()
		readRequests(t, peer, 1)
	})

	t.Run("result is refused, the caller told", func(t *testing.T) {
		client, daemon := pair(t)
		daemon.Handle(MethodHostInfo, func(context.Context, json.RawMessage) (any, error) { return big, nil })
		daemon.Handle(MethodSessionsList, func(context.Context, json.RawMessage) (any, error) { return "ok", nil })
		if err := client.Call(bigCtx(t), MethodHostInfo, nil, nil); !IsProtocol(err) {
			t.Fatalf("33 MiB result: %v, want remote.protocol", err)
		}
		if err := client.Call(testCtx(t), MethodSessionsList, nil, nil); err != nil {
			t.Fatalf("the connection did not survive a refused result: %v", err)
		}
	})

	t.Run("incoming fragments past the cap close the connection", func(t *testing.T) {
		c, peer := rawPeer(t)
		chunk := make([]byte, MaxPayload)
		frames := 0
		for {
			if err := WriteFrame(peer, Frame{Type: TypeRPC, Flags: FlagMore, ID: 5, Payload: chunk}); err != nil {
				break // the reader gave up and the pipe closed
			}
			frames++
			if frames > MaxMessage/MaxPayload+4 {
				t.Fatalf("%d fragments of one message taken without a refusal", frames)
			}
		}
		<-c.Done()
		if !IsProtocol(c.Err()) {
			t.Fatalf("Err = %v, want remote.protocol", c.Err())
		}
	})

	t.Run("a deflated message inflating past the cap closes the connection", func(t *testing.T) {
		c, peer := rawPeer(t)
		z := deflate(make([]byte, 33<<20))
		for len(z) > 0 {
			n := min(len(z), MaxPayload)
			f := Frame{Type: TypeRPC, Flags: FlagZ, ID: 9, Payload: z[:n]}
			if z = z[n:]; len(z) > 0 {
				f.Flags |= FlagMore
			}
			if err := WriteFrame(peer, f); err != nil {
				t.Fatal(err)
			}
		}
		<-c.Done()
		if !IsProtocol(c.Err()) {
			t.Fatalf("Err = %v, want remote.protocol", c.Err())
		}
	})
}

// The reassembler refuses the fragment that would take it past MaxMessage
// before keeping it: what it holds never passes the cap.
func TestReassemblerNeverHoldsPastTheCap(t *testing.T) {
	var r reassembler
	chunk := make([]byte, MaxPayload)
	for i := 0; i < MaxMessage/MaxPayload; i++ {
		if _, _, err := r.add(Frame{Type: TypeRPC, Flags: FlagMore, ID: 1, Payload: chunk}); err != nil {
			t.Fatalf("fragment %d within the cap: %v", i, err)
		}
	}
	if r.held != MaxMessage {
		t.Fatalf("held %d, want %d", r.held, MaxMessage)
	}
	// One byte more, in this message or another, is refused.
	for _, id := range []uint32{1, 2} {
		if _, _, err := r.add(Frame{Type: TypeRPC, ID: id, Flags: FlagMore, Payload: []byte{0}}); !IsProtocol(err) {
			t.Fatalf("message %d past the cap: %v, want remote.protocol", id, err)
		}
	}
	if r.held > MaxMessage {
		t.Fatalf("held %d past the cap", r.held)
	}

	// Empty fragments cannot open messages without bound either.
	var e reassembler
	var err error
	for id := uint32(0); err == nil; id++ {
		if id > MaxCallsInFlight {
			t.Fatalf("%d empty partial messages held", id)
		}
		_, _, err = e.add(Frame{Type: TypeRPC, Flags: FlagMore, ID: id})
	}
	if !IsProtocol(err) {
		t.Fatalf("too many partial messages: %v, want remote.protocol", err)
	}

	// A fragment whose Z differs from its message's first is a break.
	var z reassembler
	_, _, _ = z.add(Frame{Type: TypeRPC, Flags: FlagMore | FlagZ, ID: 3, Payload: []byte{1}})
	if _, _, err := z.add(Frame{Type: TypeRPC, ID: 3, Payload: []byte{2}}); !IsProtocol(err) {
		t.Fatalf("Z dropped mid-message: %v, want remote.protocol", err)
	}
}

func TestSixtyFifthConcurrentCallIsBusy(t *testing.T) {
	client, daemon := pair(t)
	var ran atomic.Int32
	entered := make(chan struct{}, MaxCallsInFlight)
	release := make(chan struct{})
	daemon.Handle(MethodHostInfo, func(context.Context, json.RawMessage) (any, error) {
		ran.Add(1)
		entered <- struct{}{}
		<-release
		return "ok", nil
	})
	var wg sync.WaitGroup
	errc := make(chan error, MaxCallsInFlight)
	for range MaxCallsInFlight {
		wg.Go(func() { errc <- client.Call(testCtx(t), MethodHostInfo, nil, nil) })
	}
	ctx := testCtx(t)
	for i := range MaxCallsInFlight {
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatalf("only %d of %d handlers started", i, MaxCallsInFlight)
		}
	}

	err := client.Call(testCtx(t), MethodHostInfo, nil, nil)
	if code, _ := workspace.CodeOf(err); code != "remote.busy" {
		t.Fatalf("call %d: %v, want remote.busy", MaxCallsInFlight+1, err)
	}

	close(release)
	wg.Wait()
	close(errc)
	for err := range errc {
		if err != nil {
			t.Errorf("blocked call: %v", err)
		}
	}
	if n := ran.Load(); n != MaxCallsInFlight {
		t.Errorf("%d handlers ran, want %d: the busy call was sent", n, MaxCallsInFlight)
	}
}

func TestInterleavedFragmentsReassembleBoth(t *testing.T) {
	c, peer := rawPeer(t)
	got := make(chan [2]string, 3)
	for _, m := range []string{"test.a", "test.b", "test.c"} {
		c.HandleNotify(m, func(p json.RawMessage) {
			var s string
			_ = json.Unmarshal(p, &s)
			got <- [2]string{m, s}
		})
	}
	encode := func(method, params string, id uint32) []Frame {
		t.Helper()
		b, _ := json.Marshal(message{JSONRPC: "2.0", Method: method, Params: json.RawMessage(`"` + params + `"`)})
		frames, err := fragments(id, b)
		if err != nil {
			t.Fatal(err)
		}
		return frames
	}
	a := hex.EncodeToString(noise(64<<10, 3)) // deflated, several frames
	b := strings.Repeat("b", 7<<10) + hex.EncodeToString(noise(1, 4))
	fa := encode("test.a", a, 7)
	// b is not deflated: cut it by hand so it too spans frames.
	fb := encode("test.b", b, 8)
	if len(fb) != 1 {
		t.Fatalf("b went out in %d frames", len(fb))
	}
	whole := fb[0].Payload
	fb = []Frame{
		{Type: TypeRPC, Flags: FlagMore, ID: 8, Payload: whole[:len(whole)/3]},
		{Type: TypeRPC, Flags: FlagMore, ID: 8, Payload: whole[len(whole)/3 : 2*len(whole)/3]},
		{Type: TypeRPC, ID: 8, Payload: whole[2*len(whole)/3:]},
	}
	if len(fa) < 3 {
		t.Fatalf("a went out in %d frames, want several", len(fa))
	}
	fc := encode("test.c", "single", 9) // one frame, between the fragments

	var wire []Frame
	for i := 0; i < max(len(fa), len(fb)); i++ {
		if i < len(fa) {
			wire = append(wire, fa[i])
		}
		if i < len(fb) {
			wire = append(wire, fb[i])
		}
		if i == 0 {
			wire = append(wire, fc[0])
		}
	}
	for _, f := range wire {
		if err := WriteFrame(peer, f); err != nil {
			t.Fatal(err)
		}
	}
	notifyBarrier(t, c, peer)
	want := map[string]string{"test.a": a, "test.b": b, "test.c": "single"}
	for range want {
		m := <-got
		if m[1] != want[m[0]] {
			t.Errorf("%s arrived with %d bytes, want %d", m[0], len(m[1]), len(want[m[0]]))
		}
		delete(want, m[0])
	}
	if c.Err() != nil {
		t.Fatalf("connection: %v", c.Err())
	}
}

// A sender whose ctx ends after the first fragment went out still finishes
// the message, so the far side is not left holding a partial one, and the
// call stays in flight until answered.
func TestCallCancelledMidMessageFinishesIt(t *testing.T) {
	c, peer := rawPeer(t)
	params := hex.EncodeToString(noise(256<<10, 5)) // a few hundred KiB deflated
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- c.Call(ctx, MethodHostInfo, params, nil) }()

	f, err := ReadFrame(peer) // the first fragment
	if err != nil {
		t.Fatal(err)
	}
	if f.Flags&FlagMore == 0 {
		t.Fatal("the request fit in one frame")
	}
	cancel()
	if err := waitErr(t, errc, "the cancelled call"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled call: %v", err)
	}
	var r reassembler
	if _, _, err := r.add(f); err != nil {
		t.Fatal(err)
	}
	var req []byte
	for req == nil {
		f, err := ReadFrame(peer)
		if err != nil {
			t.Fatal(err)
		}
		msg, whole, err := r.add(f)
		if err != nil {
			t.Fatal(err)
		}
		if whole { // a $/cancel may pass between the fragments
			var m struct{ Method string }
			if json.Unmarshal(msg, &m) == nil && m.Method == MethodHostInfo {
				req = msg
			}
		}
	}
	var m struct {
		ID     uint64
		Params string
	}
	if err := json.Unmarshal(req, &m); err != nil || m.Params != params {
		t.Fatalf("the request did not arrive whole (%v)", err)
	}
	c.mu.Lock()
	_, inFlight := c.pending[m.ID]
	c.mu.Unlock()
	if !inFlight {
		t.Fatal("a request that went out is no longer in flight")
	}
}

// The flate helpers round-trip, and inflate refuses what is not deflate.
func TestDeflateRoundTripAndGarbage(t *testing.T) {
	in := bytes.Repeat([]byte("orch "), 4<<10)
	out, err := inflate(deflate(in))
	if err != nil || !bytes.Equal(out, in) {
		t.Fatalf("round trip: %v", err)
	}
	if _, err := inflate([]byte{0xff, 0xff, 0xff}); !IsProtocol(err) {
		t.Fatalf("garbage: %v, want remote.protocol", err)
	}
}
