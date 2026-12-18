package daemon

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// F5.3.T3: the idle exit, driven by a fake clock; nothing here sleeps.

// fakeClock fires its timers only when Advance moves past them.
type fakeClock struct {
	mu     sync.Mutex
	now    time.Duration
	timers []*clockTimer
	arms   chan struct{} // a receive per AfterFunc
}

type clockTimer struct {
	c    *fakeClock
	at   time.Duration
	f    func()
	dead bool // stopped or fired
}

func (c *fakeClock) AfterFunc(d time.Duration, f func()) Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &clockTimer{c: c, at: c.now + d, f: f}
	c.timers = append(c.timers, t)
	select {
	case c.arms <- struct{}{}:
	default:
	}
	return t
}

func (t *clockTimer) Stop() bool {
	t.c.mu.Lock()
	defer t.c.mu.Unlock()
	was := !t.dead
	t.dead = true
	return was
}

// Advance moves the clock by d and runs every timer it passed; it returns
// how many fired.
func (c *fakeClock) Advance(d time.Duration) int {
	c.mu.Lock()
	c.now += d
	var due []*clockTimer
	for _, t := range c.timers {
		if !t.dead && t.at <= c.now {
			t.dead = true
			due = append(due, t)
		}
	}
	c.mu.Unlock()
	for _, t := range due {
		t.f()
	}
	return len(due)
}

// armed is how many timers are live.
func (c *fakeClock) armed() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, t := range c.timers {
		if !t.dead {
			n++
		}
	}
	return n
}

type counts struct{ clients, sessions int }

type idleFixture struct {
	sock   string
	clock  *fakeClock
	served chan error
	counts chan counts
}

// startIdle serves a daemon on a fake clock; served receives what
// ServeListener returned, counts every change of the idle watch's counts.
func startIdle(t *testing.T) idleFixture {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SHELL", "/bin/sh")
	sock := filepath.Join(shortDir(t), "run", "ws.sock")
	d, err := New(Options{Socket: sock, Version: "v0.0.0-test", Logf: (&logs{}).logf})
	if err != nil {
		t.Fatal(err)
	}
	f := idleFixture{sock: sock, clock: &fakeClock{arms: make(chan struct{}, 64)}, served: make(chan error, 1), counts: make(chan counts, 64)}
	d.clock = f.clock
	d.idle.onChange = func(c, s int) { f.counts <- counts{c, s} }
	ln, err := Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { f.served <- d.ServeListener(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-f.served:
		case <-time.After(testTimeout):
			t.Error("ServeListener did not return after its context ended")
		}
	})
	// Serving has begun once the idle timer is armed.
	wait(t, f.clock.arms, "the idle timer to be armed")
	return f
}

// waitCounts waits until the idle watch saw clients and sessions.
func (f idleFixture) waitCounts(t *testing.T, clients, sessions int) {
	t.Helper()
	for {
		if got := wait(t, f.counts, "idle counts"); got == (counts{clients, sessions}) {
			return
		}
	}
}

func (f idleFixture) stillServing(t *testing.T) {
	t.Helper()
	select {
	case err := <-f.served:
		t.Fatalf("the daemon stopped: %v", err)
	default:
	}
}

func (f idleFixture) stopped(t *testing.T) {
	t.Helper()
	if err := wait(t, f.served, "the daemon to stop"); err != nil {
		t.Fatalf("ServeListener: %v", err)
	}
	f.served <- nil // for the cleanup
	if _, err := os.Lstat(f.sock); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the socket is still there after the idle exit: %v", err)
	}
}

// connect dials the daemon and returns the client and its raw connection.
func (f idleFixture) connect(t *testing.T) (*wire.Conn, net.Conn) {
	t.Helper()
	nc, err := Dial(ctxT(t), f.sock, homeToken(t))
	if err != nil {
		t.Fatal(err)
	}
	c, _ := handshake(t, nc)
	return c, nc
}

func TestNoClientAndNoSessionFor15MinutesStopsTheDaemon(t *testing.T) {
	f := startIdle(t)
	if n := f.clock.Advance(15*time.Minute - time.Nanosecond); n != 0 {
		t.Fatalf("%d timers fired before 15 minutes", n)
	}
	f.stillServing(t)
	if n := f.clock.Advance(time.Nanosecond); n != 1 {
		t.Fatalf("%d timers fired at 15 minutes, want 1", n)
	}
	f.stopped(t)
}

func TestALiveSessionKeepsTheDaemonRunning(t *testing.T) {
	f := startIdle(t)
	c, nc := f.connect(t)
	f.waitCounts(t, 1, 0)
	open(t, c, "/bin/sh")
	f.waitCounts(t, 1, 1)
	_ = nc.Close()
	f.waitCounts(t, 0, 1)

	if n := f.clock.Advance(time.Hour); n != 0 {
		t.Fatalf("%d timers fired with a live session", n)
	}
	f.stillServing(t)

	// The session ended and nobody attached: 15 minutes later, it stops.
	c2, nc2 := f.connect(t)
	f.waitCounts(t, 1, 1)
	ids := listSessions(t, c2)
	if len(ids) != 1 {
		t.Fatalf("sessions.list = %+v", ids)
	}
	if err := c2.Call(ctxT(t), wire.MethodSessionsEnd, termIDParams{ID: ids[0].ID}, nil); err != nil {
		t.Fatalf("sessions.end: %v", err)
	}
	f.waitCounts(t, 1, 0)
	_ = nc2.Close()
	f.waitCounts(t, 0, 0)
	if n := f.clock.Advance(15 * time.Minute); n != 1 {
		t.Fatalf("%d timers fired 15 minutes after going idle, want 1", n)
	}
	f.stopped(t)
}

// A command that ended with nobody attached is kept for a late attach, but
// it is not live: it does not hold the daemon past its idle exit.
func TestAnEndedSessionKeptForItsAttachIsNotLive(t *testing.T) {
	f := startIdle(t)
	c, nc := f.connect(t)
	f.waitCounts(t, 1, 0)
	open(t, c, "/bin/sh", "-c", "exit 0")
	f.waitCounts(t, 1, 1)
	f.waitCounts(t, 1, 0) // its command exited
	_ = nc.Close()
	f.waitCounts(t, 0, 0)
	if n := f.clock.Advance(15 * time.Minute); n != 1 {
		t.Fatalf("%d timers fired 15 minutes after going idle, want 1", n)
	}
	f.stopped(t)
}

func TestAnAttachedClientKeepsTheDaemonRunning(t *testing.T) {
	f := startIdle(t)
	_, nc := f.connect(t)
	f.waitCounts(t, 1, 0)
	if n := f.clock.Advance(time.Hour); n != 0 {
		t.Fatalf("%d timers fired with a client attached", n)
	}
	f.stillServing(t)

	_ = nc.Close()
	f.waitCounts(t, 0, 0)
	// The wait starts over from the client leaving.
	if n := f.clock.Advance(15*time.Minute - time.Nanosecond); n != 0 {
		t.Fatalf("%d timers fired before 15 minutes", n)
	}
	if n := f.clock.Advance(time.Nanosecond); n != 1 {
		t.Fatalf("%d timers fired at 15 minutes, want 1", n)
	}
	f.stopped(t)
}
