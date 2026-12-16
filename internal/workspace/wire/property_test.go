package wire

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"slices"
	"sync"
	"testing"
	"time"
)

// Property tests of the wire (arch 002, *Risks / Framing bugs*): random
// workloads of calls, notifications and streams, both ways at once, over a
// transport that cuts every write the writer makes into pieces of random
// size, so frame headers and payloads arrive split anywhere. Every run's
// workload comes from its seed alone; the seed is in the subtest's name, so a
// failure replays with -run 'TestWireDeliversEverythingOnceInOrder/seed=N'.
// Goroutine scheduling still varies between replays, which is the point:
// the properties must hold under every interleaving.

const (
	propertyRuns     = 1000
	propertyBaseSeed = 0x5eed_0f_f52_75 // fixed: the runs are the same every time
)

// chopper writes each Write of the Conn's writer (one whole frame) as
// several Writes cut at random places, so the far side's reader sees frames
// split anywhere: inside the header, at its end, inside the payload. Up to
// cuts cuts a frame; a frame of at most HeaderLen+8 bytes may also go byte
// by byte. Few cuts per frame keep a run cheap: what matters is where they
// fall, not how many there are.
type chopper struct {
	net.Conn
	mu   sync.Mutex
	rng  *rand.Rand
	cuts int
}

func (c *chopper) Write(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var at []int
	switch {
	case len(b) <= HeaderLen+8 && c.rng.IntN(4) == 0:
		for i := 1; i < len(b); i++ {
			at = append(at, i)
		}
	case len(b) > 1:
		for range c.rng.IntN(c.cuts + 1) {
			at = append(at, 1+c.rng.IntN(len(b)-1))
		}
		slices.Sort(at)
		at = slices.Compact(at)
	}
	n := 0
	for _, end := range append(at, len(b)) {
		m, err := c.Conn.Write(b[n:end])
		n += m
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// echoParams is a call's params, which the handler sends back as its result.
type echoParams struct {
	Tok int    `json:"tok"`
	B   []byte `json:"b"`
}

// noteParams is a notification's params: its place in the sender's sequence.
type noteParams struct {
	Seq int    `json:"seq"`
	B   []byte `json:"b"`
}

// streamPlan is one stream: the bytes each end sends, and how each end cuts
// them into Write calls.
type streamPlan struct {
	up, down             []byte // opener -> acceptor, acceptor -> opener
	upWrites, downWrites []int
}

// sidePlan is what one side of the connection does.
type sidePlan struct {
	calls   []echoParams // calls it makes (its peer echoes them)
	notes   [][]byte     // notifications it sends, in order, from one goroutine
	streams []streamPlan // streams it opens
	cuts    int          // the most cuts its transport makes in one frame
}

type propertyPlan struct {
	sides [2]sidePlan // [0] client, [1] daemon
}

// payload is n bytes, either random (deflate cannot shrink it) or a short
// random run repeated (deflate shrinks it a lot), so both paths are taken.
func payload(rng *rand.Rand, n int) []byte {
	var key [32]byte
	binary.LittleEndian.PutUint64(key[:], rng.Uint64())
	src := rand.NewChaCha8(key) // its Read fills bytes; the key comes from the run's seed
	b := make([]byte, n)
	if rng.IntN(2) == 0 {
		_, _ = src.Read(b)
		return b
	}
	run := make([]byte, 1+rng.IntN(32))
	_, _ = src.Read(run)
	for i := range b {
		b[i] = run[i%len(run)]
	}
	return b
}

// messageSize picks a message's size so that single frames, interactive and
// bulk messages, deflated ones and multi-fragment ones all come up.
func messageSize(rng *rand.Rand) int {
	switch r := rng.IntN(100); {
	case r < 45:
		return rng.IntN(64)
	case r < 70:
		return 64 + rng.IntN(InteractiveBelow)
	case r < 95:
		return InteractiveBelow + rng.IntN(MaxPayload) // across DeflateFrom and MaxPayload
	default:
		return MaxPayload + rng.IntN(3*MaxPayload) // several fragments even deflated
	}
}

// streamSize picks a stream direction's byte count; now and then past
// StreamWindow, so senders stop for credit and resume on the grants.
func streamSize(rng *rand.Rand) int {
	switch r := rng.IntN(100); {
	case r < 15:
		return 0
	case r < 65:
		return 1 + rng.IntN(2*MaxDataChunk)
	case r < 97:
		return rng.IntN(32 << 10)
	default:
		return StreamWindow + rng.IntN(StreamWindow/4)
	}
}

// cuts splits n bytes into the sizes of successive Write calls.
func cuts(rng *rand.Rand, n int) []int {
	var out []int
	for n > 0 {
		var k int
		switch rng.IntN(3) {
		case 0:
			k = 1 + rng.IntN(64)
		case 1:
			k = 1 + rng.IntN(2*MaxDataChunk)
		default:
			k = n
		}
		k = min(k, n)
		out = append(out, k)
		n -= k
	}
	return out
}

// cutCount is the most cuts a run's transport makes in one frame; 0 sends
// frames whole.
func cutCount(rng *rand.Rand) int { return rng.IntN(5) }

func makePlan(seed uint64) propertyPlan {
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)) // #nosec G404 -- a seeded PRNG, so a failing case replays
	var p propertyPlan
	tok := 0
	for s := range p.sides {
		sp := &p.sides[s]
		sp.cuts = cutCount(rng)
		for range rng.IntN(9) {
			tok++
			sp.calls = append(sp.calls, echoParams{Tok: tok, B: payload(rng, messageSize(rng))})
		}
		for range rng.IntN(9) {
			sp.notes = append(sp.notes, payload(rng, messageSize(rng)))
		}
		for range rng.IntN(4) {
			st := streamPlan{up: payload(rng, streamSize(rng)), down: payload(rng, streamSize(rng))}
			st.upWrites, st.downWrites = cuts(rng, len(st.up)), cuts(rng, len(st.down))
			sp.streams = append(sp.streams, st)
		}
	}
	return p
}

// The runs are independent, so they run in parallel; a failing one is
// reported under its own seed=N name.
func TestWireDeliversEverythingOnceInOrder(t *testing.T) {
	for i := range propertyRuns {
		seed := uint64(propertyBaseSeed) + uint64(i) // #nosec G115 -- i is below propertyRuns
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			t.Parallel()
			runProperty(t, seed, makePlan(seed))
			if t.Failed() {
				t.Logf("replay with -run 'TestWireDeliversEverythingOnceInOrder/seed=%d$'", seed)
			}
		})
	}
}

// propertyPeer is one end's received state.
type propertyPeer struct {
	conn *Conn

	mu    sync.Mutex
	seen  map[int]int // call tokens its handler served, and how many times
	notes [][]byte    // notifications in the order its reader took them
	bad   []string    // notifications that did not come in sequence
}

func runProperty(t *testing.T, seed uint64, plan propertyPlan) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	a, b := net.Pipe()
	// #nosec G404 -- seeded PRNGs, so a failing case replays
	rng := rand.New(rand.NewPCG(seed, 1))
	// #nosec G404 -- seeded from rng, so a failing case replays
	ca := &chopper{Conn: a, rng: rand.New(rand.NewPCG(rng.Uint64(), 2)), cuts: plan.sides[0].cuts}
	// #nosec G404 -- seeded from rng, so a failing case replays
	cb := &chopper{Conn: b, rng: rand.New(rand.NewPCG(rng.Uint64(), 3)), cuts: plan.sides[1].cuts}
	peers := [2]*propertyPeer{
		{conn: NewConnWith(ca, Client, Options{Clock: newFakeClock()}), seen: map[int]int{}},
		{conn: NewConnWith(cb, Daemon, Options{Clock: newFakeClock()}), seen: map[int]int{}},
	}
	defer func() {
		_ = peers[0].conn.Close()
		_ = peers[1].conn.Close()
	}()
	for _, p := range peers {
		p.conn.Handle("echo", func(_ context.Context, raw json.RawMessage) (any, error) {
			var in echoParams
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			p.mu.Lock()
			p.seen[in.Tok]++
			p.mu.Unlock()
			return in, nil
		})
		p.conn.Handle("sync", func(context.Context, json.RawMessage) (any, error) { return true, nil })
		p.conn.HandleNotify("note", func(raw json.RawMessage) {
			var in noteParams
			p.mu.Lock()
			defer p.mu.Unlock()
			if err := json.Unmarshal(raw, &in); err != nil || in.Seq != len(p.notes) {
				p.bad = append(p.bad, fmt.Sprintf("note %d arrived as #%d (%v)", in.Seq, len(p.notes), err))
			}
			p.notes = append(p.notes, in.B)
		})
	}

	var wg sync.WaitGroup
	errs := make(chan error, 256)
	fail := func(format string, args ...any) {
		select {
		case errs <- fmt.Errorf(format, args...):
		default:
		}
		cancel() // the rest of the run gives up instead of waiting out the deadline
	}
	goDo := func(f func()) {
		wg.Add(1)
		go func() { defer wg.Done(); f() }()
	}

	type openStream struct {
		mine, theirs *Stream
		plan         streamPlan
	}
	var streams []openStream
	for s := range peers {
		me, peer := peers[s].conn, peers[1-s].conn
		sp := plan.sides[s]

		for _, call := range sp.calls {
			goDo(func() {
				var got echoParams
				if err := me.Call(ctx, "echo", call, &got); err != nil {
					fail("side %d call %d: %v", s, call.Tok, err)
					return
				}
				if got.Tok != call.Tok || !bytes.Equal(got.B, call.B) {
					fail("side %d call %d: result is not what was sent (%d bytes back, %d sent)", s, call.Tok, len(got.B), len(call.B))
				}
			})
		}

		goDo(func() {
			for i, n := range sp.notes {
				if err := me.Notify("note", noteParams{Seq: i, B: n}); err != nil {
					fail("side %d note %d: %v", s, i, err)
					return
				}
			}
		})

		for k, st := range sp.streams {
			mine, err := me.OpenStream()
			if err != nil {
				t.Fatalf("side %d open stream %d: %v", s, k, err)
			}
			theirs, err := peer.AcceptStream(mine.ID())
			if err != nil {
				t.Fatalf("side %d accept stream %d: %v", s, k, err)
			}
			if k%2 == 1 {
				mine.SetPriority(Bulk)
			}
			streams = append(streams, openStream{mine, theirs, st})
			what := fmt.Sprintf("side %d stream %d", s, mine.ID())
			goDo(func() { writeAll(ctx, mine, st.up, st.upWrites, fail, what+" up") })
			goDo(func() { writeAll(ctx, theirs, st.down, st.downWrites, fail, what+" down") })
			goDo(func() { readAll(ctx, theirs, st.up, fail, what+" up") })
			goDo(func() { readAll(ctx, mine, st.down, fail, what+" down") })
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if t.Failed() {
		return
	}

	// Every writer is done, so everything either side sent is on the wire
	// ahead of these round trips: once both have answered, both readers have
	// taken all of it.
	for s := range peers {
		if err := peers[s].conn.Call(ctx, "sync", nil, nil); err != nil {
			t.Fatalf("side %d sync: %v", s, err)
		}
	}

	for s, p := range peers {
		sent := plan.sides[1-s]
		p.mu.Lock()
		for _, c := range sent.calls {
			if p.seen[c.Tok] != 1 {
				t.Errorf("side %d served call %d %d times, want once", s, c.Tok, p.seen[c.Tok])
			}
		}
		if len(p.seen) != len(sent.calls) {
			t.Errorf("side %d served %d distinct calls, want %d", s, len(p.seen), len(sent.calls))
		}
		for _, b := range p.bad {
			t.Errorf("side %d: %s", s, b)
		}
		if len(p.notes) != len(sent.notes) {
			t.Errorf("side %d took %d notifications, want %d", s, len(p.notes), len(sent.notes))
		}
		for i := range min(len(p.notes), len(sent.notes)) {
			if !bytes.Equal(p.notes[i], sent.notes[i]) {
				t.Errorf("side %d notification %d: %d bytes, want the %d sent", s, i, len(p.notes[i]), len(sent.notes[i]))
			}
		}
		p.mu.Unlock()
	}

	// Nothing past what each stream sent: no chunk arrived twice.
	done, stop := context.WithCancel(context.Background())
	stop()
	for _, os := range streams {
		for _, s := range []*Stream{os.mine, os.theirs} {
			if c, err := s.Recv(done); !errors.Is(err, context.Canceled) {
				t.Errorf("stream %d has more than was sent: chunk at %d of %d bytes, err %v", s.ID(), c.Offset, len(c.Data), err)
			}
		}
	}
	for s, p := range peers {
		if err := p.conn.Err(); err != nil {
			t.Errorf("side %d connection ended: %v", s, err)
		}
	}
}

// writeAll sends data on s in Write calls of the planned sizes.
func writeAll(ctx context.Context, s *Stream, data []byte, writes []int, fail func(string, ...any), what string) {
	for _, n := range writes {
		k, err := s.WriteCtx(ctx, data[:n])
		if err != nil || k != n {
			fail("%s: wrote %d of %d bytes: %v", what, k, n, err)
			return
		}
		data = data[n:]
	}
}

// readAll takes want's bytes off s, checking that every chunk starts where
// the last one ended, and hands each on (Consumed) so credit flows back.
func readAll(ctx context.Context, s *Stream, want []byte, fail func(string, ...any), what string) {
	got := make([]byte, 0, len(want))
	for len(got) < len(want) {
		c, err := s.Recv(ctx)
		if err != nil {
			fail("%s: after %d of %d bytes: %v", what, len(got), len(want), err)
			return
		}
		if c.Offset != uint64(len(got)) {
			fail("%s: chunk at offset %d, want %d", what, c.Offset, len(got))
			return
		}
		got = append(got, c.Data...)
		if err := s.Consumed(len(c.Data)); err != nil {
			fail("%s: consumed: %v", what, err)
			return
		}
	}
	if !bytes.Equal(got, want) {
		fail("%s: %d bytes arrived but differ from those sent", what, len(got))
	}
}
