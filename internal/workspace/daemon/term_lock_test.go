package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// #819: term.open admits its folder and starts its command outside the
// daemon-wide lock, which it takes only to register the session.

// lockProbeTimeout bounds a call that must not wait on a term.open in progress.
// It is short on purpose: such a call takes no time once d.mu is free, and
// against a daemon that holds d.mu across the open it would wait forever.
const lockProbeTimeout = 2 * time.Second

// hookedTerms runs open around every Open; next is the real one.
type hookedTerms struct {
	workspace.Terminals
	open func(next func() (string, error)) (string, error)
}

func (t hookedTerms) Open(ctx context.Context, dir string, argv []string, size workspace.Size) (string, error) {
	return t.open(func() (string, error) { return t.Terminals.Open(ctx, dir, argv, size) })
}

// startHooked serves a daemon whose Terminals.Open runs through open. g is
// released at cleanup before the daemon shuts down, so nothing stays held.
func startHooked(t *testing.T, g *openGate, open func(next func() (string, error)) (string, error)) fixture {
	t.Helper()
	f := startDaemon(t, func(d *Daemon) {
		d.host = faultyHost{Host: d.host, terms: hookedTerms{Terminals: d.host.Terminals(), open: open}}
	})
	t.Cleanup(g.free) // runs before startDaemon's
	return f
}

// openGate holds the first Open that reaches it until released; the ones after
// pass. entered says the first one is held.
type openGate struct {
	once    sync.Once
	entered chan string // the local id when held after the start, else ""
	release chan struct{}
	free    func()
}

func newOpenGate() *openGate {
	g := &openGate{entered: make(chan string, 1), release: make(chan struct{})}
	var once sync.Once
	g.free = func() { once.Do(func() { close(g.release) }) }
	return g
}

// hold holds the first caller, with term its local id ("" before the start).
func (g *openGate) hold(term string) {
	first := false
	g.once.Do(func() { first = true })
	if !first {
		return
	}
	g.entered <- term
	<-g.release
}

// An admission that hangs (a registered folder on a stalled network mount)
// holds its own term.open, and nothing else: the calls that take d.mu (chat
// routing, another term.open) still answer.
func TestATermOpenStuckInAdmissionBlocksNoOtherCall(t *testing.T) {
	g := newOpenGate()
	f := startHooked(t, g, func(next func() (string, error)) (string, error) {
		g.hold("") // before admission and the start: the mount does not answer
		return next()
	})
	stuck, _ := dial(t, f.sock)
	other, _ := dial(t, f.sock)
	opened := make(chan error, 1)
	go func() {
		opened <- stuck.Call(context.Background(), wire.MethodTermOpen, termOpenParams{Home: true, Cols: 80, Rows: 24}, nil)
	}()
	wait(t, g.entered, "the first term.open to reach admission")

	ctx, cancel := context.WithTimeout(context.Background(), lockProbeTimeout)
	defer cancel()
	err := other.Call(ctx, wire.MethodChatState, chatIDParams{ID: "000000000000"}, nil)
	if err == nil || !strings.Contains(err.Error(), "no chat session") {
		t.Fatalf("chat.state while a term.open is stuck in admission = %v; want no chat session (the call waited on d.mu)", err)
	}
	var res termOpenResult
	if err := other.Call(ctx, wire.MethodTermOpen, termOpenParams{Home: true, Cols: 80, Rows: 24}, &res); err != nil {
		t.Fatalf("a second term.open while the first is stuck in admission = %v; want it opened", err)
	}

	g.free()
	if err := wait(t, opened, "the stuck term.open"); err != nil {
		t.Fatalf("the term.open once its admission answered = %v", err)
	}
	if got := len(f.d.sessions.List()); got != 2 {
		t.Errorf("live sessions = %d, want both terminals", got)
	}
}

// A daemon.shutdown whose expect is checked while a term.open has started
// its command but not registered it yet does not see that session; the open
// then finds the daemon closing, hangs its terminal up and is refused, so no
// session outlives the shutdown nor slips past expect.
func TestATermOpenThatFindsTheDaemonClosingAtRegistrationIsRefused(t *testing.T) {
	g := newOpenGate()
	f := startHooked(t, g, func(next func() (string, error)) (string, error) {
		term, err := next()
		if err == nil {
			g.hold(term) // started, not registered yet
		}
		return term, err
	})
	pidFile := filepath.Join(f.home, "pid")
	params, err := json.Marshal(termOpenParams{Home: true, Argv: []string{"/bin/sh", "-c", "echo $$ > " + pidFile + "; exec sleep 600"}, Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	opened := make(chan error, 1)
	go func() {
		_, err := (&conn{d: f.d}).termOpen(context.Background(), params)
		opened <- err
	}()
	wait(t, g.entered, "the term.open to start its command")
	pid := waitPID(t, pidFile)

	ended := make(chan error, 1)
	go func() { ended <- f.d.endSessions(context.Background(), &[]string{}) }()
	select {
	case err := <-ended:
		if err != nil {
			t.Fatalf("daemon.shutdown expecting no session = %v; the open in progress registered nothing yet", err)
		}
	case <-time.After(lockProbeTimeout):
		t.Fatal("daemon.shutdown waited on a term.open in progress (d.mu held across the start)")
	}

	g.free()
	if err := wait(t, opened, "the term.open"); !errors.Is(err, errShuttingDown) {
		t.Fatalf("term.open that found the daemon closing = %v, want it refused", err)
	}
	if l := f.d.sessions.List(); len(l) != 0 {
		t.Errorf("sessions after the refused open = %+v, want none", l)
	}
	f.d.mu.Lock()
	indexed := len(f.d.byTerm)
	f.d.mu.Unlock()
	if indexed != 0 {
		t.Errorf("byTerm holds %d terminal(s) after the refused open, want none", indexed)
	}
	waitNoProcess(t, pid)
}

// waitEarly waits until the daemon noted what want says of terminal term,
// which no session holds yet: its term.open is between start and register.
func waitEarly(t *testing.T, d *Daemon, term string, want func(termEarly) bool) {
	t.Helper()
	deadline := time.Now().Add(testTimeout)
	for time.Now().Before(deadline) {
		d.mu.Lock()
		e := d.termsEarly[term]
		d.mu.Unlock()
		if want(e) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("the daemon noted nothing of terminal %s before its registration", term)
}

// A command that exits before its term.open registered it (the open no
// longer holds d.mu, so termExited finds no session yet) still ends its
// session: not listed, attachable for its output and its code.
func TestACommandThatExitsBeforeItsRegistrationEndsItsSession(t *testing.T) {
	var d *Daemon
	g := newOpenGate()
	f := startHooked(t, g, func(next func() (string, error)) (string, error) {
		term, err := next()
		if err == nil {
			waitEarly(t, d, term, func(e termEarly) bool { return e.exited })
		}
		return term, err
	})
	d = f.d
	_, terms := client(t, f)
	ctx := workspace.WithHomeTerminal(ctxT(t))
	id, err := terms.Open(ctx, "", []string{"/bin/sh", "-c", "echo hi; exit 3"}, workspace.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	if l := f.d.sessions.List(); len(l) != 0 {
		t.Errorf("List = %+v; a session whose command exited before its registration is not live", l)
	}
	r := newSinkRec()
	if _, err := terms.Attach(ctx, id, 0, r.sink); err != nil {
		t.Fatalf("attach after the early exit: %v", err)
	}
	r.waitFor(t, regexp.MustCompile(`hi`))
	if e := wait(t, r.exit, "the exit"); e.Code != 3 || e.Reason != "exited" {
		t.Errorf("exit = %+v; want code 3, exited", e)
	}
	f.waitForgotten(t, id)
}

// A terminal the host let go before its term.open registered it leaves the
// registry with it: the open answers an id, which is already ended.
func TestATerminalForgottenBeforeItsRegistrationLeavesTheRegistry(t *testing.T) {
	var d *Daemon
	var inner workspace.Terminals
	g := newOpenGate()
	f := startHooked(t, g, func(next func() (string, error)) (string, error) {
		term, err := next()
		if err == nil {
			waitEarly(t, d, term, func(e termEarly) bool { return e.exited })
			// Closing an ended terminal drops it: the host's OnForget.
			if cerr := inner.Close(context.Background(), term); cerr == nil {
				t.Errorf("Close of the ended terminal %s = nil, want it dropped", term)
			}
			waitEarly(t, d, term, func(e termEarly) bool { return e.forgotten })
		}
		return term, err
	})
	d = f.d
	inner = f.d.host.(faultyHost).terms.(hookedTerms).Terminals
	_, terms := client(t, f)
	ctx := workspace.WithHomeTerminal(ctxT(t))
	id, err := terms.Open(ctx, "", []string{"/bin/sh", "-c", "exit 0"}, workspace.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	f.waitForgotten(t, id)
	if _, ok := f.d.sessions.Get(id); ok {
		t.Errorf("session %s of a forgotten terminal is still registered", id)
	}
	if _, err := terms.Attach(ctx, id, 0, newSinkRec().sink); !isSessionEnded(err) {
		t.Errorf("attach to it = %v; want remote.session_ended", err)
	}
	f.d.mu.Lock()
	indexed, early := len(f.d.byTerm), len(f.d.termsEarly)
	f.d.mu.Unlock()
	if indexed != 0 || early != 0 {
		t.Errorf("byTerm has %d and termsEarly %d entries, want none", indexed, early)
	}
}

// waitPID reads the pid a command wrote to p once it is there.
func waitPID(t *testing.T, p string) int {
	t.Helper()
	deadline := time.Now().Add(testTimeout)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(p); err == nil && strings.HasSuffix(string(b), "\n") {
			pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
			if err != nil {
				t.Fatal(err)
			}
			return pid
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no pid in %s", p)
	return 0
}

// waitNoProcess waits until pid is gone (exited and reaped).
func waitNoProcess(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(testTimeout)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("process %d of the refused open is still there", pid)
}
