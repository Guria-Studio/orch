package stream

import (
	"errors"
	"sync"
	"time"
)

// Batch caps (C5, NFR-10): a batch is flushed when its first byte is this
// old, or as soon as it holds this many bytes, whichever comes first.
const (
	TerminalBatchDelay = 16 * time.Millisecond
	TerminalBatchBytes = 32 << 10
	AgentBatchDelay    = 50 * time.Millisecond
	AgentBatchBytes    = 64 << 10
)

// BatchLimits are the two caps of a Batcher.
type BatchLimits struct {
	MaxDelay time.Duration // longest a byte waits before its batch is flushed
	MaxBytes int           // a batch is flushed as soon as it holds this many bytes
}

var (
	// TerminalBatch batches terminal output: 16 ms or 32 KiB.
	TerminalBatch = BatchLimits{MaxDelay: TerminalBatchDelay, MaxBytes: TerminalBatchBytes}
	// AgentBatch batches agent updates: 50 ms or 64 KiB.
	AgentBatch = BatchLimits{MaxDelay: AgentBatchDelay, MaxBytes: AgentBatchBytes}
)

// ErrClosed is returned by Write on a closed Batcher.
var ErrClosed = errors.New("stream: batcher closed")

// Timer is the part of *time.Timer a Batcher uses.
type Timer interface {
	Stop() bool
}

// Clock is the time source a Batcher arms its deadline on. Tests inject a
// fake one and advance it instead of sleeping.
type Clock interface {
	AfterFunc(d time.Duration, f func()) Timer
}

// RealClock is the wall clock.
type RealClock struct{}

// AfterFunc calls time.AfterFunc.
func (RealClock) AfterFunc(d time.Duration, f func()) Timer { return time.AfterFunc(d, f) }

// Batcher coalesces writes and hands them to a flush function in batches of
// at most MaxBytes, never holding a byte longer than MaxDelay. A write that
// fills a batch flushes it in the writer's goroutine, without waiting for the
// deadline; a deadline flush runs in the clock's callback. Flushes never
// overlap and keep the order of the writes. The Batcher owns no goroutine: it
// only arms one clock timer while a batch is pending, and Close stops it.
type Batcher struct {
	limits BatchLimits
	clock  Clock
	flush  func([]byte)

	flushMu sync.Mutex // held across a flush: keeps flushes ordered and serial

	mu     sync.Mutex // guards the fields below
	buf    []byte
	timer  Timer
	gen    uint64 // bumped whenever the pending batch is taken, so a stale timer is ignored
	closed bool
}

// NewBatcher returns a Batcher that passes each batch to flush. flush owns
// the slice it gets. A nil clock means RealClock; limits that are not
// positive fall back to TerminalBatch's.
func NewBatcher(limits BatchLimits, clock Clock, flush func([]byte)) *Batcher {
	if limits.MaxDelay <= 0 {
		limits.MaxDelay = TerminalBatchDelay
	}
	if limits.MaxBytes <= 0 {
		limits.MaxBytes = TerminalBatchBytes
	}
	if clock == nil {
		clock = RealClock{}
	}
	return &Batcher{limits: limits, clock: clock, flush: flush}
}

// Write adds p to the pending batch, flushing every batch it fills right
// away. It returns ErrClosed after Close.
func (b *Batcher) Write(p []byte) (int, error) {
	written := 0
	for {
		full, err := b.add(&p, &written)
		if err != nil {
			return written, err
		}
		if full == nil {
			return written, nil
		}
		b.emit(full)
	}
}

// add moves as much of *p as fits into the pending batch. When the batch is
// full it is taken and returned, still under flushMu, for the caller to emit.
func (b *Batcher) add(p *[]byte, written *int) ([]byte, error) {
	b.flushMu.Lock()
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		b.flushMu.Unlock()
		return nil, ErrClosed
	}
	if len(*p) == 0 {
		b.mu.Unlock()
		b.flushMu.Unlock()
		return nil, nil
	}
	room := b.limits.MaxBytes - len(b.buf)
	chunk := *p
	if len(chunk) > room {
		chunk = chunk[:room]
	}
	if len(b.buf) == 0 {
		b.armLocked()
	}
	b.buf = append(b.buf, chunk...)
	*p = (*p)[len(chunk):]
	*written += len(chunk)
	if len(b.buf) < b.limits.MaxBytes {
		b.mu.Unlock()
		b.flushMu.Unlock()
		return nil, nil
	}
	full := b.takeLocked()
	b.mu.Unlock()
	return full, nil // flushMu stays held until emit
}

// emit flushes a batch taken under flushMu and releases it.
func (b *Batcher) emit(batch []byte) {
	defer b.flushMu.Unlock()
	if len(batch) > 0 && b.flush != nil {
		b.flush(batch)
	}
}

// Flush hands the pending batch, if any, to the flush function now.
func (b *Batcher) Flush() {
	b.flushMu.Lock()
	b.mu.Lock()
	batch := b.takeLocked()
	b.mu.Unlock()
	b.emit(batch)
}

// Close flushes what is pending, stops the timer and makes later writes
// fail with ErrClosed. Closing twice is a no-op.
func (b *Batcher) Close() error {
	b.flushMu.Lock()
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		b.flushMu.Unlock()
		return nil
	}
	b.closed = true
	batch := b.takeLocked()
	b.mu.Unlock()
	b.emit(batch)
	return nil
}

// armLocked starts the deadline of a batch whose first byte is landing now.
func (b *Batcher) armLocked() {
	gen := b.gen
	b.timer = b.clock.AfterFunc(b.limits.MaxDelay, func() { b.fire(gen) })
}

// fire is the deadline callback of the batch of generation gen.
func (b *Batcher) fire(gen uint64) {
	b.flushMu.Lock()
	b.mu.Lock()
	if gen != b.gen {
		// That batch was already taken (by size, Flush or Close).
		b.mu.Unlock()
		b.flushMu.Unlock()
		return
	}
	b.timer = nil // it fired; nothing to stop
	batch := b.takeLocked()
	b.mu.Unlock()
	b.emit(batch)
}

// takeLocked removes the pending batch, stops its timer and retires its
// generation. It returns nil when nothing is pending.
func (b *Batcher) takeLocked() []byte {
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	b.gen++
	if len(b.buf) == 0 {
		return nil
	}
	batch := b.buf
	b.buf = nil
	return batch
}
