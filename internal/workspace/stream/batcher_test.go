package stream

import (
	"bytes"
	"errors"
	"io"
	"runtime"
	"sort"
	"sync"
	"testing"
	"time"
)

// fakeClock is a Clock the test advances by hand. Due callbacks run in the
// goroutine that calls Advance, in deadline order.
type fakeClock struct {
	mu     sync.Mutex
	now    time.Duration
	timers []*fakeTimer
}

type fakeTimer struct {
	c       *fakeClock
	at      time.Duration
	f       func()
	stopped bool
}

func (c *fakeClock) AfterFunc(d time.Duration, f func()) Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTimer{c: c, at: c.now + d, f: f}
	c.timers = append(c.timers, t)
	return t
}

func (t *fakeTimer) Stop() bool {
	t.c.mu.Lock()
	defer t.c.mu.Unlock()
	was := !t.stopped
	t.stopped = true
	return was
}

// pending counts timers armed and neither fired nor stopped.
func (c *fakeClock) pending() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, t := range c.timers {
		if !t.stopped {
			n++
		}
	}
	return n
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now += d
	var due []*fakeTimer
	for _, t := range c.timers {
		if !t.stopped && t.at <= c.now {
			t.stopped = true
			due = append(due, t)
		}
	}
	c.mu.Unlock()
	sort.SliceStable(due, func(i, j int) bool { return due[i].at < due[j].at })
	for _, t := range due {
		t.f()
	}
}

// recorder collects flushed batches.
type recorder struct {
	mu      sync.Mutex
	batches [][]byte
}

func (r *recorder) flush(p []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.batches = append(r.batches, append([]byte(nil), p...))
}

func (r *recorder) got() [][]byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([][]byte(nil), r.batches...)
}

func TestBatcherHundredSmallWritesFlushOnce(t *testing.T) {
	clk := &fakeClock{}
	rec := &recorder{}
	b := NewBatcher(TerminalBatch, clk, rec.flush)

	var want []byte
	step := TerminalBatchDelay / 100 // 160 µs: all 100 land before 16 ms
	for i := 0; i < 100; i++ {
		p := []byte{byte(i), 'x'}
		if _, err := b.Write(p); err != nil {
			t.Fatal(err)
		}
		want = append(want, p...)
		if i < 99 {
			clk.Advance(step)
		}
	}
	if n := len(rec.got()); n != 0 {
		t.Fatalf("%d flushes before the deadline, want 0", n)
	}
	clk.Advance(TerminalBatchDelay) // past 16 ms from the first write
	got := rec.got()
	if len(got) != 1 || !bytes.Equal(got[0], want) {
		t.Fatalf("got %d flushes, want 1 with all 200 bytes", len(got))
	}
	// Nothing more turns up later.
	clk.Advance(time.Second)
	if len(rec.got()) != 1 {
		t.Fatalf("extra flush after the deadline")
	}
}

func TestBatcherFortyKiBFlushesAtThirtyTwoWithoutWaiting(t *testing.T) {
	clk := &fakeClock{}
	rec := &recorder{}
	b := NewBatcher(TerminalBatch, clk, rec.flush)

	data := pattern(0, 40<<10)
	if n, err := b.Write(data); err != nil || n != len(data) {
		t.Fatalf("Write = %d, %v", n, err)
	}
	got := rec.got() // the clock has not moved
	if len(got) != 1 || !bytes.Equal(got[0], data[:TerminalBatchBytes]) {
		t.Fatalf("before any time passed: %d flushes, want one of 32 KiB", len(got))
	}
	// The other 8 KiB waits for its own deadline.
	clk.Advance(TerminalBatchDelay - time.Millisecond)
	if len(rec.got()) != 1 {
		t.Fatalf("the 8 KiB rest flushed before its deadline")
	}
	clk.Advance(time.Millisecond)
	got = rec.got()
	if len(got) != 2 || !bytes.Equal(got[1], data[TerminalBatchBytes:]) {
		t.Fatalf("after the deadline: %d flushes, want the 8 KiB rest second", len(got))
	}
}

func TestBatcherLoneWriteFlushesAfterDelay(t *testing.T) {
	clk := &fakeClock{}
	rec := &recorder{}
	b := NewBatcher(TerminalBatch, clk, rec.flush)

	write(t, b, []byte("hi"))
	clk.Advance(TerminalBatchDelay - time.Nanosecond)
	if len(rec.got()) != 0 {
		t.Fatalf("flushed before 16 ms")
	}
	clk.Advance(time.Nanosecond)
	if got := rec.got(); len(got) != 1 || string(got[0]) != "hi" {
		t.Fatalf("after 16 ms: %q", got)
	}
	// A later write starts a fresh deadline of its own.
	clk.Advance(time.Hour)
	write(t, b, []byte("again"))
	clk.Advance(TerminalBatchDelay)
	if got := rec.got(); len(got) != 2 || string(got[1]) != "again" {
		t.Fatalf("second batch: %q", got)
	}
}

func TestBatcherAgentLimits(t *testing.T) {
	clk := &fakeClock{}
	rec := &recorder{}
	b := NewBatcher(AgentBatch, clk, rec.flush)

	write(t, b, pattern(0, 40<<10)) // under 64 KiB: no flush yet
	clk.Advance(TerminalBatchDelay)
	if len(rec.got()) != 0 {
		t.Fatalf("agent batch flushed at the terminal deadline")
	}
	write(t, b, pattern(40<<10, 30<<10)) // crosses 64 KiB
	if got := rec.got(); len(got) != 1 || len(got[0]) != AgentBatchBytes {
		t.Fatalf("crossing 64 KiB: %d flushes", len(got))
	}
	clk.Advance(AgentBatchDelay)
	if got := rec.got(); len(got) != 2 || len(got[1]) != 6<<10 {
		t.Fatalf("after 50 ms: %d flushes", len(got))
	}
}

func TestBatcherStaleTimerIsIgnored(t *testing.T) {
	clk := &fakeClock{}
	rec := &recorder{}
	b := NewBatcher(BatchLimits{MaxDelay: 10 * time.Millisecond, MaxBytes: 4}, clk, rec.flush)

	write(t, b, []byte("ab"))         // arms t=10
	clk.Advance(5 * time.Millisecond) // t=5
	write(t, b, []byte("cd"))         // fills: flushed now, timer retired
	write(t, b, []byte("e"))          // new batch, arms t=15
	clk.Advance(5 * time.Millisecond) // t=10: the first timer must not take "e"
	if got := rec.got(); len(got) != 1 {
		t.Fatalf("at t=10: %q, want only \"abcd\"", got)
	}
	clk.Advance(5 * time.Millisecond) // t=15
	if got := rec.got(); len(got) != 2 || string(got[1]) != "e" {
		t.Fatalf("at t=15: %q", got)
	}
}

func TestBatcherCloseFlushesAndStops(t *testing.T) {
	clk := &fakeClock{}
	rec := &recorder{}
	b := NewBatcher(TerminalBatch, clk, rec.flush)

	write(t, b, []byte("tail"))
	if clk.pending() != 1 {
		t.Fatalf("pending timers = %d, want 1", clk.pending())
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if got := rec.got(); len(got) != 1 || string(got[0]) != "tail" {
		t.Fatalf("Close did not flush the pending batch: %q", got)
	}
	if clk.pending() != 0 {
		t.Fatalf("Close left %d timers armed", clk.pending())
	}
	if _, err := b.Write([]byte("late")); !errors.Is(err, ErrClosed) {
		t.Fatalf("Write after Close = %v, want ErrClosed", err)
	}
	clk.Advance(time.Hour)
	if len(rec.got()) != 1 {
		t.Fatalf("a flush happened after Close")
	}
	if err := b.Close(); err != nil {
		t.Fatalf("second Close = %v", err)
	}
}

// With the real clock, a closed batcher leaves no goroutine behind.
func TestBatcherRealClockLeavesNoGoroutines(t *testing.T) {
	before := runtime.NumGoroutine()
	for i := 0; i < 50; i++ {
		b := NewBatcher(BatchLimits{MaxDelay: time.Hour, MaxBytes: 1 << 10}, nil, func([]byte) {})
		write(t, b, []byte("pending"))
		if err := b.Close(); err != nil {
			t.Fatal(err)
		}
	}
	// A stopped time.AfterFunc never starts its goroutine; give the
	// scheduler a chance to retire anything that did start.
	for i := 0; i < 100 && runtime.NumGoroutine() > before; i++ {
		runtime.Gosched()
	}
	if after := runtime.NumGoroutine(); after > before {
		t.Fatalf("goroutines: %d before, %d after closing", before, after)
	}
}

func TestBatcherConcurrentWritesKeepEveryByte(t *testing.T) {
	clk := &fakeClock{}
	rec := &recorder{}
	b := NewBatcher(BatchLimits{MaxDelay: time.Millisecond, MaxBytes: 100}, clk, rec.flush)

	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				write(t, b, []byte("abcdefg"))
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 500; i++ {
			clk.Advance(time.Millisecond)
		}
	}()
	wg.Wait()
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, p := range rec.got() {
		if len(p) > 100 {
			t.Fatalf("batch of %d bytes, over the 100-byte cap", len(p))
		}
		total += len(p)
	}
	if total != 4*500*7 {
		t.Fatalf("flushed %d bytes, want %d", total, 4*500*7)
	}
}

// write is w.Write(p) failing the test on an error; t.Errorf, so it is safe
// from the goroutines that call it.
func write(t *testing.T, w io.Writer, p []byte) {
	t.Helper()
	if _, err := w.Write(p); err != nil {
		t.Errorf("Write(%d bytes): %v", len(p), err)
	}
}
