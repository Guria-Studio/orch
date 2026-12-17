package remote

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/sshx"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// linkTransport attaches every probe+attach session to the pipe dialer's
// daemon, whatever the key, until the test cuts the link: cut closes every
// stream it handed out and fails later dials as an unreachable host, until
// restore.
type linkTransport struct {
	pipe  *sshx.PipeDialer
	dials chan struct{} // one value per ProbeAttach

	mu   sync.Mutex
	down bool
	live []io.ReadWriteCloser
	n    int // ProbeAttach calls
}

func (f *linkTransport) ProbeAttach(ctx context.Context, _ string, _ func(Step)) (io.ReadWriteCloser, error) {
	f.mu.Lock()
	f.n++
	down := f.down
	f.mu.Unlock()
	f.dials <- struct{}{}
	if down {
		return nil, workspace.NewCoded("ssh.unreachable", "ssh: box is unreachable", "host", "box")
	}
	rwc, err := f.pipe.Dial(ctx, "box")
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	f.live = append(f.live, rwc)
	f.mu.Unlock()
	return rwc, nil
}

func (f *linkTransport) ParseProbe([]byte) (Probe, error) {
	return Probe{}, errors.New("linkTransport: no probe")
}

func (f *linkTransport) Install(context.Context, Binary) (InstallSession, error) {
	return nil, errors.New("linkTransport: no install")
}

// cut drops the link: the streams in use close, new dials fail.
func (f *linkTransport) cut() {
	f.mu.Lock()
	f.down = true
	live := f.live
	f.live = nil
	f.mu.Unlock()
	for _, rwc := range live {
		_ = rwc.Close() // net.Pipe's Close never fails
	}
}

func (f *linkTransport) restore() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down = false
}

func (f *linkTransport) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.n
}

// liveTimers counts the clock's timers that have neither fired nor been
// stopped.
func (c *fakeClock) liveTimers() int {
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

// linkHarness is a Link over a linkTransport to an in-process daemon on a
// temp HOME, with a fake clock and a fixed jitter draw.
type linkHarness struct {
	tr    *linkTransport
	clock *fakeClock
	rec   *stateRecorder
	home  string
	link  *Link
}

func newLinkHarness(t *testing.T, jitter func() float64) *linkHarness {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("HISTFILE", "")
	p := sshx.NewPipeDialer(sshx.PipeOptions{Dir: dir, Version: "v0.0.0-test", Logf: t.Logf})
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Errorf("PipeDialer.Close: %v", err)
		}
	})
	h := &linkHarness{
		tr:    &linkTransport{pipe: p, dials: make(chan struct{}, 1024)},
		clock: newFakeClock(),
		rec:   newStateRecorder(),
	}
	opts := LinkOptions{
		ConnectOptions: ConnectOptions{
			Server: server, Transport: h.tr, Binaries: &fakeBinaries{}, Clock: h.clock,
			Hello:    wire.ClientHello{Proto: wire.ProtoV1, Client: "test"},
			Publish:  h.rec.publish,
			Platform: Platform{"linux", "amd64"},
		},
		Jitter: jitter,
	}
	l, err := Keep(ctxT(t), opts)
	if err != nil {
		t.Fatalf("Keep: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	h.link = l
	h.home, _ = p.Home("box")
	h.until(t, "connected", StateConnected, 0)
	return h
}

// until waits for a state named state (and, for reconnecting, attempt).
func (h *linkHarness) until(t *testing.T, what, state string, attempt int) State {
	t.Helper()
	return h.rec.until(t, what, func(s State) bool {
		return s.State == state && (attempt == 0 || s.Attempt == attempt)
	})
}

// fixed is a jitter source that always draws r.
func fixed(r float64) func() float64 { return func() float64 { return r } }

// mkfifo makes a named pipe in dir.
func mkfifo(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatalf("mkfifo %s: %v", path, err)
	}
	return path
}

// --- The spec's "Done when" ---

func TestACutLinkReconnectsAndReattachesWithEveryLineOnceInOrder(t *testing.T) {
	h := newLinkHarness(t, fixed(0.5))
	terms := h.link.Terminals()
	id, err := terms.Open(workspace.WithHomeTerminal(ctxT(t)), "", nil, size)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	rec := newRecorder()
	if _, err := terms.Attach(ctxT(t), id, 0, rec.sink); err != nil {
		t.Fatalf("Attach: %v", err)
	}

	// The loop prints n:1..n:30, waits on gate, prints n:31..n:60, then
	// says it finished on done. The test opens gate and done while the
	// link is cut, so the second half is printed with nobody attached.
	gate := mkfifo(t, h.home, "gate")
	fin := mkfifo(t, h.home, "done")
	loop := `i=1; while [ $i -le 60 ]; do echo n:$i; if [ $i -eq 30 ]; then read g < '` + gate +
		`'; fi; i=$((i+1)); done; echo ok > '` + fin + "'\n"
	if err := terms.Write(ctxT(t), id, []byte(loop)); err != nil {
		t.Fatalf("Write: %v", err)
	}
	rec.waitText(t, "n:30")

	h.tr.cut()
	r1 := h.until(t, "reconnecting", StateReconnecting, 1)

	// Offline input is refused and dropped: the shell never sees it.
	err = terms.Write(ctxT(t), id, []byte("echo X$((6*7))Y\n"))
	if !isCode(err, "remote.offline") {
		t.Fatalf("Write while reconnecting: %v, want remote.offline", err)
	}

	released := done(func() {
		f, err := os.OpenFile(gate, os.O_WRONLY, 0)
		if err != nil {
			t.Errorf("open gate: %v", err)
			return
		}
		_, _ = f.WriteString("go\n")
		_ = f.Close()
	})
	wait(t, released, "the loop to take the gate")
	finished := make(chan string, 1)
	go func() {
		b, err := os.ReadFile(fin) // blocks until the loop writes it
		if err != nil {
			t.Errorf("read done: %v", err)
		}
		finished <- string(b)
	}()
	if got := wait(t, finished, "the loop to finish while the link is down"); strings.TrimSpace(got) != "ok" {
		t.Fatalf("done said %q", got)
	}

	h.tr.restore()
	h.clock.Advance(r1.Next.Sub(h.clock.Now()))
	h.until(t, "connected again", StateConnected, 0)

	if err := terms.Write(ctxT(t), id, []byte("echo after:$((1+2))\n")); err != nil {
		t.Fatalf("Write after reconnecting: %v", err)
	}
	chunks := rec.waitText(t, "after:3")
	out := text(chunks)

	var got []int
	for _, m := range regexp.MustCompile(`n:(\d+)`).FindAllStringSubmatch(out, -1) {
		n, _ := strconv.Atoi(m[1])
		got = append(got, n)
	}
	if len(got) != 60 {
		t.Fatalf("saw %d loop lines, want 60: %v", len(got), got)
	}
	for i, n := range got {
		if n != i+1 {
			t.Fatalf("loop lines out of order or repeated at %d: %v", i, got)
		}
	}
	next := chunks[0].Offset
	for _, c := range chunks {
		if c.Gap != 0 || c.Offset != next {
			t.Fatalf("chunk at %d (gap %d) after %d: the stream skipped or repeated bytes", c.Offset, c.Gap, next)
		}
		next = c.Offset + int64(len(c.Data))
	}
	if strings.Contains(out, "X42Y") || strings.Contains(out, "$((6*7))") {
		t.Errorf("the write made while reconnecting reached the shell:\n%s", out)
	}
	equalSteps(t, h.rec.steps(), []string{
		"connecting/dialing", "connecting/probing", "connecting/attaching", "connected",
		"reconnecting", "connecting/dialing", "connecting/probing", "connecting/attaching", "connected",
	})
}

func TestBackoffDelaysDoubleFromOneSecondCappedAtThirty(t *testing.T) {
	draws := []float64{0, 0.5, 0.999, 0.25, 0.75, 0, 0.999, 0.5, 0.1}
	var mu sync.Mutex
	k := 0
	jitter := func() float64 {
		mu.Lock()
		defer mu.Unlock()
		r := draws[k%len(draws)]
		k++
		return r
	}
	h := newLinkHarness(t, jitter)
	h.tr.cut()

	base := []time.Duration{1, 2, 4, 8, 16, 30, 30, 30, 30}
	for i, b := range base {
		attempt := i + 1
		s := h.until(t, "reconnecting attempt "+strconv.Itoa(attempt), StateReconnecting, attempt)
		d := s.Next.Sub(h.clock.Now())
		nominal := b * time.Second
		lo, hi := time.Duration(float64(nominal)*0.8), time.Duration(float64(nominal)*1.2)
		if d < lo || d > hi {
			t.Fatalf("attempt %d waits %s, want %s ±20%% [%s, %s]", attempt, d, nominal, lo, hi)
		}
		if want := Backoff(attempt, draws[i]); d != want {
			t.Errorf("attempt %d waits %s, want %s for draw %v", attempt, d, want, draws[i])
		}
		calls := h.tr.calls()
		h.clock.Advance(d - time.Millisecond)
		if h.tr.calls() != calls {
			t.Fatalf("attempt %d dialed before its delay", attempt)
		}
		h.clock.Advance(time.Millisecond)
		wait(t, h.tr.dials, "attempt "+strconv.Itoa(attempt)+" to dial")
	}
	if got := Backoff(1, 0.5); got != time.Second {
		t.Errorf("Backoff(1, 0.5) = %s, want 1s", got)
	}
	if got := Backoff(40, 0.5); got != 30*time.Second {
		t.Errorf("Backoff(40, 0.5) = %s, want 30s", got)
	}
}

func TestRetryNowDialsBeforeTheNextDelay(t *testing.T) {
	h := newLinkHarness(t, fixed(0.5))
	for len(h.tr.dials) > 0 {
		<-h.tr.dials
	}
	h.tr.cut()
	h.until(t, "reconnecting", StateReconnecting, 1)
	before := h.clock.Now()
	h.tr.restore()
	h.link.RetryNow()
	wait(t, h.tr.dials, "RetryNow to dial")
	h.until(t, "connected", StateConnected, 0)
	if !h.clock.Now().Equal(before) {
		t.Fatalf("the clock moved: RetryNow should not wait for the delay")
	}
	if n := h.clock.liveTimers(); n != 0 {
		t.Errorf("%d timers still pending once connected", n)
	}
}

func TestStopGoesOfflineAndMakesNoMoreAttempts(t *testing.T) {
	h := newLinkHarness(t, fixed(0.5))
	h.tr.cut()
	h.until(t, "reconnecting", StateReconnecting, 1)
	h.clock.Advance(time.Second)
	wait(t, h.tr.dials, "the first attempt")
	h.until(t, "reconnecting", StateReconnecting, 2)

	h.link.Stop()
	off := h.until(t, "offline", StateOffline, 0)
	if !isCode(off.Err, "remote.offline") || off.Since.IsZero() {
		t.Errorf("offline state: err %v, since %v; want remote.offline and a since", off.Err, off.Since)
	}
	if n := h.clock.liveTimers(); n != 0 {
		t.Fatalf("%d timers pending after Stop: an attempt is still scheduled", n)
	}
	calls := h.tr.calls()
	h.tr.restore()
	for range 10 {
		h.clock.Advance(time.Hour)
	}
	if got := h.tr.calls(); got != calls {
		t.Errorf("%d dials after Stop, want none", got-calls)
	}
	if s := h.link.State(); s.State != StateOffline {
		t.Errorf("state after Stop and an hour: %s, want offline", s.State)
	}
	if _, err := h.link.Terminals().Open(workspace.WithHomeTerminal(ctxT(t)), "", nil, size); !isCode(err, "remote.offline") {
		t.Errorf("Open while offline: %v, want remote.offline", err)
	}

	// RetryNow brings it back.
	h.link.RetryNow()
	h.until(t, "connected", StateConnected, 0)
}

func TestAWriteWhileReconnectingIsOfflineAndNeverReachesTheShell(t *testing.T) {
	h := newLinkHarness(t, fixed(0.5))
	terms := h.link.Terminals()
	id, err := terms.Open(workspace.WithHomeTerminal(ctxT(t)), "", nil, size)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	rec := newRecorder()
	if _, err := terms.Attach(ctxT(t), id, 0, rec.sink); err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if err := terms.Write(ctxT(t), id, []byte("echo be$((0+1))fore\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	rec.waitText(t, "be1fore")

	h.tr.cut()
	r := h.until(t, "reconnecting", StateReconnecting, 1)
	err = terms.Write(ctxT(t), id, []byte("echo dro$((2+2))pped\n"))
	if !isCode(err, "remote.offline") {
		t.Fatalf("Write while reconnecting: %v, want remote.offline", err)
	}
	code, params := workspace.CodeOf(err)
	if code != "remote.offline" || params["server"] != server || params["state"] != StateReconnecting {
		t.Errorf("offline error params %v, want server %s and state reconnecting", params, server)
	}

	h.tr.restore()
	h.clock.Advance(r.Next.Sub(h.clock.Now()))
	h.until(t, "connected", StateConnected, 0)
	if err := terms.Write(ctxT(t), id, []byte("echo af$((3+4))ter\n")); err != nil {
		t.Fatalf("Write after reconnecting: %v", err)
	}
	out := text(rec.waitText(t, "af7ter"))
	if strings.Contains(out, "dro4pped") || strings.Contains(out, "dro$((2+2))pped") {
		t.Errorf("the dropped write reached the shell:\n%s", out)
	}
}

// --- Edges ---

func TestADetachedStreamIsNotReattached(t *testing.T) {
	h := newLinkHarness(t, fixed(0.5))
	terms := h.link.Terminals()
	id, err := terms.Open(workspace.WithHomeTerminal(ctxT(t)), "", nil, size)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	rec := newRecorder()
	detach, err := terms.Attach(ctxT(t), id, 0, rec.sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	detach()
	h.tr.cut()
	r := h.until(t, "reconnecting", StateReconnecting, 1)
	h.tr.restore()
	h.clock.Advance(r.Next.Sub(h.clock.Now()))
	h.until(t, "connected", StateConnected, 0)
	h.link.terms.mu.Lock()
	n := len(h.link.terms.attached)
	h.link.terms.mu.Unlock()
	if n != 0 {
		t.Errorf("%d streams registered after detach, want 0", n)
	}
}

func TestASessionGoneWhileOfflineEndsItsStreamWithAnExit(t *testing.T) {
	h := newLinkHarness(t, fixed(0.5))
	terms := h.link.Terminals()
	id, err := terms.Open(workspace.WithHomeTerminal(ctxT(t)), "", nil, size)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	rec := newRecorder()
	if _, err := terms.Attach(ctxT(t), id, 0, rec.sink); err != nil {
		t.Fatalf("Attach: %v", err)
	}
	// A second client on its own connection ends the session while the
	// link is down.
	h.tr.cut()
	r := h.until(t, "reconnecting", StateReconnecting, 1)
	other, err := h.tr.pipe.Dial(ctxT(t), "box")
	if err != nil {
		t.Fatal(err)
	}
	oc, err := Connect(ctxT(t), other, server, wire.ClientHello{Proto: wire.ProtoV1, Client: "test"})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = oc.Close() })
	orec := newRecorder()
	if _, err := oc.Terminals().Attach(ctxT(t), id, 0, orec.sink); err != nil {
		t.Fatalf("Attach from the other client: %v", err)
	}
	if err := oc.Terminals().Close(ctxT(t), id); err != nil {
		t.Fatalf("Close: %v", err)
	}
	orec.waitExit(t)

	h.tr.restore()
	h.clock.Advance(r.Next.Sub(h.clock.Now()))
	h.until(t, "connected", StateConnected, 0)
	rec.waitExit(t)
}

// --- #814: work that ends while the link is down ---

// writeFIFO writes line to the named pipe path once its reader opened it.
func writeFIFO(t *testing.T, path, line string) {
	t.Helper()
	wrote := done(func() {
		f, err := os.OpenFile(path, os.O_WRONLY, 0) // #nosec G304 -- the test's own fifo
		if err != nil {
			t.Errorf("open %s: %v", path, err)
			return
		}
		_, _ = f.WriteString(line + "\n")
		_ = f.Close()
	})
	wait(t, wrote, "the shell to take "+path)
}

// waitUnlisted returns once the daemon's sessions.list, asked on c, no longer
// has id: its command ended.
func waitUnlisted(t *testing.T, c *Client, id string) {
	t.Helper()
	ctx := ctxT(t)
	for {
		list, err := c.Sessions(ctx)
		if err != nil {
			t.Fatalf("Sessions: %v", err)
		}
		if !slices.ContainsFunc(list, func(s workspace.Session) bool { return s.ID == id }) {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("timed out waiting for session %s to end", id)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// A command that finishes while the link is down (the Mac asleep) is not
// lost: on reconnect its tab gets the output printed meanwhile, then the
// command's real exit code (FR-16, G3).
func TestAnExitWhileOfflineIsReplayedWithItsOutputAndCode(t *testing.T) {
	h := newLinkHarness(t, fixed(0.5))
	terms := h.link.Terminals()
	id, err := terms.Open(workspace.WithHomeTerminal(ctxT(t)), "", nil, size) // a terminal in home, asked for by name (#815)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	rec := newRecorder()
	if _, err := terms.Attach(ctxT(t), id, 0, rec.sink); err != nil {
		t.Fatalf("Attach: %v", err)
	}
	gate := mkfifo(t, h.home, "gate")
	if err := terms.Write(ctxT(t), id, []byte("echo ready; read g < '"+gate+"'; echo after:$g; exit 3\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	rec.waitText(t, "ready\r\n")

	h.tr.cut()
	r := h.until(t, "reconnecting", StateReconnecting, 1)
	writeFIFO(t, gate, "late")
	other, err := h.tr.pipe.Dial(ctxT(t), "box")
	if err != nil {
		t.Fatal(err)
	}
	oc, err := Connect(ctxT(t), other, server, wire.ClientHello{Proto: wire.ProtoV1, Client: "test"})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = oc.Close() })
	waitUnlisted(t, oc, id)

	h.tr.restore()
	h.clock.Advance(r.Next.Sub(h.clock.Now()))
	h.until(t, "connected", StateConnected, 0)
	chunks := rec.waitExit(t)
	if out := text(chunks); !strings.Contains(out, "after:late") {
		t.Errorf("the output printed while offline is missing: %q", out)
	}
	if e := chunks[len(chunks)-1].Exit; e.Code != 3 || e.Reason != "exited" {
		t.Errorf("exit = %+v; want code 3, exited", *e)
	}
}

// A re-attach the server refuses for another reason than the session's end
// (a transient failure) does not end the stream as exited: the link tries
// again, and the stream goes on.
func TestATransientReattachErrorIsNotAnExit(t *testing.T) {
	h := newLinkHarness(t, fixed(0.5))
	terms := h.link.Terminals()
	id, err := terms.Open(workspace.WithHomeTerminal(ctxT(t)), "", nil, size) // a terminal in home, asked for by name (#815)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	rec := newRecorder()
	if _, err := terms.Attach(ctxT(t), id, 0, rec.sink); err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if err := terms.Write(ctxT(t), id, []byte("echo one:$((1))\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	rec.waitText(t, "one:1")

	var failed sync.Once
	h.link.mu.Lock()
	h.link.attachTerm = func(ctx context.Context, cl *Client, id string, from int64, sink func(workspace.TermChunk)) (func(), error) {
		var transient error
		failed.Do(func() { transient = &wire.Error{Code: wire.CodeInternal, Message: "the daemon is busy"} })
		if transient != nil {
			return nil, transient
		}
		return cl.terms.Attach(ctx, id, from, sink)
	}
	h.link.mu.Unlock()

	h.tr.cut()
	r1 := h.until(t, "reconnecting", StateReconnecting, 1)
	h.tr.restore()
	h.clock.Advance(r1.Next.Sub(h.clock.Now()))
	r2 := h.until(t, "reconnecting after the refused re-attach", StateReconnecting, 2)
	h.clock.Advance(r2.Next.Sub(h.clock.Now()))
	h.until(t, "connected", StateConnected, 0)

	if err := terms.Write(ctxT(t), id, []byte("echo two:$((2))\n")); err != nil {
		t.Fatalf("Write after reconnecting: %v", err)
	}
	chunks := rec.waitText(t, "two:2")
	for _, c := range chunks {
		if c.Exit != nil {
			t.Fatalf("the stream ended with %+v after a transient re-attach error", *c.Exit)
		}
	}
}
