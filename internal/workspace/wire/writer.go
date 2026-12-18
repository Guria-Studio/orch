package wire

import (
	"io"
	"sync"
	"sync/atomic"
)

// Priority is the writer queue a frame waits in (arch 002, C3 *Fairness*).
// The writer always serves the highest non-empty queue, and inside one it
// takes a frame from each channel in turn.
type Priority uint8

const (
	// Control is PING, PONG, CREDIT, GOAWAY and $/cancel: small frames that
	// keep the connection alive and the flow moving.
	Control Priority = iota
	// Interactive is terminal DATA and RPC messages under InteractiveBelow
	// bytes: what a person waits on.
	Interactive
	// Bulk is everything large: the fragments of bigger messages, agent and
	// run DATA, search batches.
	Bulk

	priorities = 3
)

// InteractiveBelow is the size, in encoded bytes, under which an RPC message
// is Interactive; from it up the message is Bulk.
const InteractiveBelow = 4 << 10

// lane keys: a stream's lane is its channel number (never 0, never past
// 32 bits); RPC messages have two lanes of their own above that range.
const (
	laneControl   uint64 = 0
	laneMessages  uint64 = 1 << 32   // fragmented RPC messages, one after another
	laneSingleRPC uint64 = 1<<32 | 1 // RPC messages that fit in one frame
)

// laneFor is the lane an RPC message of n frames goes in. Every fragmented
// message shares one lane, so their fragments never interleave: the far
// side's reassembly budget (MaxMessage across every partial message) holds
// for one message at a time. A message in one frame has its own lane and
// may pass between another's fragments.
func laneFor(frames int) uint64 {
	if frames > 1 {
		return laneMessages
	}
	return laneSingleRPC
}

// item is what one sender handed over: one frame, or every frame of one
// fragmented message, which go out back to back within its lane.
type item struct {
	frames [][]byte      // encoded frames
	next   int           // frames already taken by the writer (guarded by writer.mu)
	done   chan struct{} // closed once the writer took the last frame
	lane   *lane
}

// lane is one channel's FIFO of items inside one queue.
type lane struct {
	key   uint64
	items []*item
}

// queue is one priority's channels, in the order they are served.
type queue struct {
	lanes map[uint64]*lane
	ring  []*lane // lanes with items; the head is served next
}

// writer sends frames out of three priority queues, one goroutine for every
// frame (run). Senders enqueue an item and wait for it to be taken, so each
// sender holds at most one item and a peer that stops reading costs one
// item per blocked sender, never an unbounded queue.
type writer struct {
	w    io.Writer
	stop <-chan struct{} // closed when the connection is gone
	fail func()          // called once a write fails; run returns after it

	mu sync.Mutex
	qs [priorities]queue

	kick chan struct{} // cap 1: something was enqueued while run may be idle

	// For tests: wakes counts the times run woke from waiting for work, and
	// idle (when set) hears, without blocking, each time run starts waiting.
	wakes atomic.Int64
	idle  chan struct{}
}

func newWriter(w io.Writer, stop <-chan struct{}, fail func()) *writer {
	wr := &writer{w: w, stop: stop, fail: fail, kick: make(chan struct{}, 1)}
	for i := range wr.qs {
		wr.qs[i].lanes = map[uint64]*lane{}
	}
	return wr
}

// enqueue queues frames as one item at the back of lane key of priority p,
// and returns it without waiting.
func (wr *writer) enqueue(p Priority, key uint64, frames [][]byte) *item {
	it := &item{frames: frames, done: make(chan struct{})}
	wr.mu.Lock()
	q := &wr.qs[p]
	l := q.lanes[key]
	if l == nil {
		l = &lane{key: key}
		q.lanes[key] = l
	}
	if len(l.items) == 0 {
		q.ring = append(q.ring, l)
	}
	l.items = append(l.items, it)
	it.lane = l
	wr.mu.Unlock()
	select {
	case wr.kick <- struct{}{}:
	default:
	}
	return it
}

// withdraw takes it out of its queue unless the writer already took a frame
// of it; started says it did (the writer then sends the rest).
func (wr *writer) withdraw(p Priority, it *item) (started bool) {
	wr.mu.Lock()
	defer wr.mu.Unlock()
	if it.next > 0 {
		return true
	}
	l := it.lane
	for i, x := range l.items {
		if x == it {
			l.items = append(l.items[:i], l.items[i+1:]...)
			break
		}
	}
	if len(l.items) == 0 {
		wr.retire(&wr.qs[p], l)
	}
	return false
}

// retire drops an empty lane from its queue.
func (wr *writer) retire(q *queue, l *lane) {
	delete(q.lanes, l.key)
	for i, x := range q.ring {
		if x == l {
			q.ring = append(q.ring[:i], q.ring[i+1:]...)
			return
		}
	}
}

// take is the next frame to write: the head lane of the highest non-empty
// queue gives one frame and, if it has more, moves to the back of the ring.
func (wr *writer) take() ([]byte, bool) {
	wr.mu.Lock()
	defer wr.mu.Unlock()
	for p := range wr.qs {
		q := &wr.qs[p]
		if len(q.ring) == 0 {
			continue
		}
		l := q.ring[0]
		it := l.items[0]
		b := it.frames[it.next]
		it.frames[it.next] = nil
		it.next++
		if it.next == len(it.frames) {
			l.items[0] = nil
			l.items = l.items[1:]
			close(it.done)
		}
		q.ring = q.ring[1:]
		if len(l.items) > 0 {
			q.ring = append(q.ring, l)
		} else {
			delete(q.lanes, l.key)
		}
		return b, true
	}
	return nil, false
}

// run writes frames until the connection stops or a write fails. With
// nothing queued it waits on kick, so an idle writer costs no CPU.
func (wr *writer) run() {
	for {
		select {
		case <-wr.stop:
			return
		default:
		}
		b, ok := wr.take()
		if !ok {
			if wr.idle != nil {
				select {
				case wr.idle <- struct{}{}:
				default:
				}
			}
			select {
			case <-wr.kick:
				wr.wakes.Add(1)
				continue
			case <-wr.stop:
				return
			}
		}
		if _, err := wr.w.Write(b); err != nil {
			wr.fail()
			return
		}
	}
}
