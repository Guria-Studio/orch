package wire

import (
	"bufio"
	"bytes"
	"runtime"
	"testing"
)

// These tests assert the writer's scheduling by the order frames come out,
// never by time: a gate holds the writer inside each Write until the test
// lets it go, so everything the test queues meanwhile is in the queues when
// the writer picks its next frame.

// gate is an io.Writer that hands each frame it is given to the test and
// waits there until the test asks for the next one.
type gate struct {
	t       *testing.T
	wrote   chan Frame
	release chan struct{}
	stop    chan struct{}
	held    bool // the writer is inside Write, waiting for release
}

func newGate(t *testing.T) (*gate, *writer) {
	t.Helper()
	g := &gate{t: t, wrote: make(chan Frame), release: make(chan struct{}), stop: make(chan struct{})}
	wr := newWriter(g, g.stop, func() { t.Error("a write failed") })
	go wr.run()
	t.Cleanup(func() { close(g.stop) })
	return g, wr
}

func (g *gate) Write(b []byte) (int, error) {
	f, err := ReadFrame(bytes.NewReader(b))
	if err != nil {
		g.t.Errorf("the writer wrote a bad frame: %v", err)
	}
	select {
	case g.wrote <- f:
	case <-g.stop:
		return len(b), nil
	}
	select {
	case <-g.release:
	case <-g.stop:
	}
	return len(b), nil
}

// next lets the writer finish the frame it holds and returns the one it
// writes after it.
func (g *gate) next() Frame {
	g.t.Helper()
	ctx := testCtx(g.t)
	if g.held {
		select {
		case g.release <- struct{}{}:
		case <-ctx.Done():
			g.t.Fatal("the writer never came back for its release")
		}
	}
	select {
	case f := <-g.wrote:
		g.held = true
		return f
	case <-ctx.Done():
		g.t.Fatal("the writer wrote nothing")
		return Frame{}
	}
}

func encode(t *testing.T, fs ...Frame) [][]byte {
	t.Helper()
	out := make([][]byte, len(fs))
	for i, f := range fs {
		b, err := AppendFrame(nil, f)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = b
	}
	return out
}

func dataFrame(ch uint32, off uint64) Frame {
	return Frame{Type: TypeData, ID: ch, Payload: DataPayload(off, []byte("x"))}
}

// bigMessage is the frames of one 16 MiB RPC message, numbered id.
func bigMessage(id uint32) []Frame {
	const size = 16 << 20
	payload := make([]byte, MaxPayload)
	var fs []Frame
	for sent := 0; sent < size; sent += MaxPayload {
		f := Frame{Type: TypeRPC, ID: id, Payload: payload}
		if sent+MaxPayload < size {
			f.Flags = FlagMore
		}
		fs = append(fs, f)
	}
	return fs
}

func TestInteractiveFrameFollowsAtMostOneBulkFrame(t *testing.T) {
	g, wr := newGate(t)
	msg := bigMessage(7)
	wr.enqueue(Bulk, laneFor(len(msg)), encode(t, msg...))

	first := g.next() // the writer is now inside Write with a bulk frame
	if first.Type != TypeRPC || first.ID != 7 {
		t.Fatalf("first frame = %v %d, want the bulk message's first fragment", first.Type, first.ID)
	}
	wr.enqueue(Interactive, 1, encode(t, dataFrame(1, 0)))

	bulkBefore := 0
	for {
		f := g.next()
		if f.Type == TypeData {
			break
		}
		bulkBefore++
		if bulkBefore > len(msg) {
			t.Fatal("the interactive frame never went out")
		}
	}
	// The frame being written when it was queued is the one bulk frame it
	// may wait behind; none goes out between.
	if bulkBefore != 0 {
		t.Errorf("%d bulk frames went out after the interactive frame was queued, want 0", bulkBefore)
	}
	// The bulk message then resumes where it stopped.
	if f := g.next(); f.Type != TypeRPC || f.ID != 7 {
		t.Errorf("after the interactive frame got %v %d, want the bulk message again", f.Type, f.ID)
	}
}

func TestControlFrameOvertakesQueuedInteractiveFrames(t *testing.T) {
	g, wr := newGate(t)
	wr.enqueue(Interactive, 1, encode(t, dataFrame(1, 0)))
	if f := g.next(); f.Type != TypeData {
		t.Fatalf("first frame = %v, want DATA", f.Type)
	}
	// Queued while the writer is busy: three interactive frames, then a PONG.
	for i := range 3 {
		wr.enqueue(Interactive, 1, encode(t, dataFrame(1, uint64(i+1))))
	}
	wr.enqueue(Interactive, laneSingleRPC, encode(t, Frame{Type: TypeRPC, ID: 9, Payload: []byte(`{}`)}))
	wr.enqueue(Control, laneControl, encode(t, Frame{Type: TypePong, Payload: Uint64Payload(42)}))

	if f := g.next(); f.Type != TypePong {
		t.Fatalf("next frame = %v, want the PONG ahead of the queued interactive frames", f.Type)
	}
	var got []FrameType
	for range 4 {
		got = append(got, g.next().Type)
	}
	want := []FrameType{TypeData, TypeRPC, TypeData, TypeData} // channel 1 and the RPC lane take turns
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("interactive frames after the PONG = %v, want %v", got, want)
		}
	}
}

func TestTwoTerminalChannelsAlternateFrameByFrame(t *testing.T) {
	g, wr := newGate(t)
	wr.enqueue(Control, laneControl, encode(t, Frame{Type: TypePing, Payload: Uint64Payload(1)}))
	g.next() // the writer is busy; both terminals queue their output meanwhile

	// Terminal 1 queues four frames before terminal 3 queues any: a `yes` in
	// one terminal must not hold the other's echo behind all of it.
	for i := range 4 {
		wr.enqueue(Interactive, 1, encode(t, dataFrame(1, uint64(i))))
	}
	// Terminal 3's output is one item of several frames (a Send cut in
	// chunks): it still takes turns frame by frame.
	wr.enqueue(Interactive, 3, encode(t, dataFrame(3, 0), dataFrame(3, 1), dataFrame(3, 2), dataFrame(3, 3)))

	var chans []uint32
	offs := map[uint32]uint64{}
	for range 8 {
		f := g.next()
		off, _, err := ParseData(f.Payload)
		if err != nil {
			t.Fatal(err)
		}
		if off != offs[f.ID] {
			t.Errorf("channel %d: offset %d, want %d (each channel stays in order)", f.ID, off, offs[f.ID])
		}
		offs[f.ID]++
		chans = append(chans, f.ID)
	}
	want := []uint32{1, 3, 1, 3, 1, 3, 1, 3}
	for i := range want {
		if chans[i] != want[i] {
			t.Fatalf("channels in write order = %v, want %v", chans, want)
		}
	}
}

func TestFragmentedMessagesNeverInterleave(t *testing.T) {
	g, wr := newGate(t)
	wr.enqueue(Control, laneControl, encode(t, Frame{Type: TypePing, Payload: Uint64Payload(1)}))
	g.next()

	msg := func(id uint32) [][]byte {
		return encode(t,
			Frame{Type: TypeRPC, Flags: FlagMore, ID: id, Payload: []byte("a")},
			Frame{Type: TypeRPC, Flags: FlagMore, ID: id, Payload: []byte("b")},
			Frame{Type: TypeRPC, ID: id, Payload: []byte("c")})
	}
	wr.enqueue(Bulk, laneFor(3), msg(10))
	wr.enqueue(Bulk, laneFor(3), msg(11))
	wr.enqueue(Bulk, laneFor(1), encode(t, Frame{Type: TypeRPC, ID: 12, Payload: []byte("{}")}))
	wr.enqueue(Bulk, 5, encode(t, dataFrame(5, 0), dataFrame(5, 1)))

	pos := map[uint32][]int{}
	for i := range 9 {
		f := g.next()
		pos[f.ID] = append(pos[f.ID], i)
	}
	if last10, first11 := pos[10][2], pos[11][0]; last10 > first11 {
		t.Errorf("message 11 started (frame %d) before message 10 ended (frame %d): %v", first11, last10, pos)
	}
	if pos[12][0] > pos[10][2] {
		t.Errorf("the one-frame message waited for message 10's last fragment: %v", pos)
	}
	if len(pos[5]) != 2 || pos[5][0] > pos[10][2] {
		t.Errorf("bulk DATA did not take turns with the fragments: %v", pos)
	}
}

func TestWithdrawnItemNeverGoesOut(t *testing.T) {
	g, wr := newGate(t)
	wr.enqueue(Control, laneControl, encode(t, Frame{Type: TypePing, Payload: Uint64Payload(1)}))
	g.next()
	it := wr.enqueue(Interactive, 1, encode(t, dataFrame(1, 0)))
	if wr.withdraw(Interactive, it) {
		t.Fatal("withdraw says an untouched item started")
	}
	wr.enqueue(Interactive, 3, encode(t, dataFrame(3, 0)))
	if f := g.next(); f.ID != 3 {
		t.Errorf("next frame is on channel %d, want 3: the withdrawn item went out", f.ID)
	}
	wr.mu.Lock()
	lanes := len(wr.qs[Interactive].lanes) + len(wr.qs[Interactive].ring)
	wr.mu.Unlock()
	if lanes != 0 {
		t.Errorf("%d lane entries left behind, want 0", lanes)
	}
}

// sink is an io.Writer that hands each write to the test without waiting.
type sink chan []byte

func (s sink) Write(b []byte) (int, error) { s <- append([]byte(nil), b...); return len(b), nil }

func TestEmptyWriterBlocksWithoutSpinning(t *testing.T) {
	out := make(sink, 8)
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	wr := newWriter(out, stop, func() { t.Error("a write failed") })
	wr.idle = make(chan struct{}, 1)
	go wr.run()
	ctx := testCtx(t)

	waitIdle := func() {
		t.Helper()
		select {
		case <-wr.idle:
		case <-ctx.Done():
			t.Fatal("the writer never went idle")
		}
	}
	waitIdle()
	// An idle writer is parked: however often the scheduler runs, it does
	// not wake up on its own.
	for range 1000 {
		runtime.Gosched()
	}
	if n := wr.wakes.Load(); n != 0 {
		t.Fatalf("an empty writer woke %d times, want 0", n)
	}
	// Each frame wakes it once; it writes the frame and parks again.
	for i := range 3 {
		wr.enqueue(Interactive, 1, encode(t, dataFrame(1, uint64(i))))
		select {
		case <-out:
		case <-ctx.Done():
			t.Fatal("the frame was not written")
		}
		waitIdle()
		if n := wr.wakes.Load(); n != int64(i+1) {
			t.Fatalf("after %d frames the writer woke %d times", i+1, n)
		}
	}
	for range 1000 {
		runtime.Gosched()
	}
	if n := wr.wakes.Load(); n != 3 {
		t.Errorf("the writer woke %d times for 3 frames", n)
	}
	select {
	case b := <-out:
		t.Errorf("an idle writer wrote %d bytes", len(b))
	default:
	}
}

// Through a Conn: a 16 MiB notification goes out as bulk, and a small one
// sent while it is on its way comes out after at most one more fragment.
func TestBigMessageHoldsASmallOneBackAtMostOneFragment(t *testing.T) {
	c, peer := rawPeer(t)
	ctx := bigCtx(t)
	r := bufio.NewReaderSize(peer, HeaderLen+MaxPayload)

	bigErr := make(chan error, 1)
	go func() { bigErr <- c.Notify("x.big", noise(12<<20, 3)) }() // ~16 MiB of base64
	first, err := ReadFrame(r)
	if err != nil {
		t.Fatal(err)
	}
	if first.Type != TypeRPC || first.Flags&FlagMore == 0 {
		t.Fatalf("first frame = %v flags %b, want the big message's first fragment", first.Type, first.Flags)
	}
	big := first.ID

	smallErr := make(chan error, 1)
	go func() { smallErr <- c.Notify("x.small", "hi") }()
	// Wait (by yielding, not sleeping) until the small message is queued, or
	// already taken: when it is queued before the writer came back for the
	// next fragment (the writer goroutine not yet scheduled after the read
	// above, as with GOMAXPROCS=1 or a busy runner), the writer takes it
	// first and it never shows in the queue. Notify returns once it is taken.
	var small error
	taken := false
	for !taken {
		c.w.mu.Lock()
		queued := len(c.w.qs[Interactive].ring) > 0
		c.w.mu.Unlock()
		if queued {
			break
		}
		select {
		case small = <-smallErr:
			taken = true
		default:
		}
		if ctx.Err() != nil {
			t.Fatal("the small message was never queued")
		}
		runtime.Gosched()
	}

	fragments := 0
	for {
		f, err := ReadFrame(r)
		if err != nil {
			t.Fatal(err)
		}
		if f.ID != big {
			if f.Type != TypeRPC || f.Flags&FlagMore != 0 {
				t.Fatalf("small message frame = %v flags %b", f.Type, f.Flags)
			}
			break
		}
		fragments++
	}
	if fragments > 1 {
		t.Errorf("the small message waited behind %d fragments, want at most 1", fragments)
	}
	if !taken {
		small = <-smallErr
	}
	if small != nil {
		t.Fatal(small)
	}
	for { // drain the rest so the big Notify returns
		f, err := ReadFrame(r)
		if err != nil {
			t.Fatal(err)
		}
		if f.ID != big {
			t.Fatalf("frame of message %d inside message %d", f.ID, big)
		}
		if f.Flags&FlagMore == 0 {
			break
		}
	}
	select {
	case err := <-bigErr:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("the big Notify never returned")
	}
}
