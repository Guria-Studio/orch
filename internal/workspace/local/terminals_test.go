package local

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// stream collects what a session printed and says when it ends; the tests
// wait on it, never on the clock.
type stream struct {
	mu     sync.Mutex
	out    bytes.Buffer
	chunks []workspace.TermChunk
	sig    chan struct{} // a chunk arrived
	exit   chan workspace.TermExit
}

func newStream() *stream {
	return &stream{sig: make(chan struct{}, 1), exit: make(chan workspace.TermExit, 1)}
}

func (s *stream) sink(c workspace.TermChunk) {
	s.mu.Lock()
	s.out.Write(c.Data)
	s.chunks = append(s.chunks, c)
	s.mu.Unlock()
	if c.Exit != nil {
		s.exit <- *c.Exit
	}
	select {
	case s.sig <- struct{}{}:
	default:
	}
}

func (s *stream) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.out.String()
}

func (s *stream) got() []workspace.TermChunk {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]workspace.TermChunk(nil), s.chunks...)
}

// waitFor returns once the output contains want; each turn blocks on the
// sink's signal (the test binary's own timeout ends a run that never prints it).
func (s *stream) waitFor(t *testing.T, want string) string {
	t.Helper()
	for {
		if got := s.text(); strings.Contains(got, want) {
			return got
		}
		<-s.sig
	}
}

func newHost(t *testing.T) (workspace.Terminals, string) {
	t.Helper()
	home := t.TempDir()
	h := New(Options{Home: home, Env: []string{"PATH=/usr/bin:/bin", "HOME=" + home, "SHELL=/bin/sh"}})
	return h.Terminals(), home
}

func attach(t *testing.T, terms workspace.Terminals, id string) *stream {
	t.Helper()
	s := newStream()
	if _, err := terms.Attach(context.Background(), id, 0, s.sink); err != nil {
		t.Fatal(err)
	}
	return s
}

// piped is a session whose output a test writes and whose batch deadline it
// fires: the pump runs as for a pty, with no clock involved.
type piped struct {
	tm   *terminals
	id   string
	s    *session
	w    *io.PipeWriter
	fire chan time.Time
	arms chan time.Duration
}

func newPiped(t *testing.T) *piped {
	t.Helper()
	tm := newTerminals(Options{}, nil)
	return addPiped(t, tm)
}

func addPiped(t *testing.T, tm *terminals) *piped {
	t.Helper()
	fire := make(chan time.Time)
	arms := make(chan time.Duration, 64)
	tm.after = func(d time.Duration) <-chan time.Time {
		arms <- d
		return fire
	}
	r, w := io.Pipe()
	s := newSession(nil, nil)
	id := tm.add(s)
	go tm.pump(id, s, r, func() *workspace.TermExit { return &workspace.TermExit{Reason: "exited"} })
	t.Cleanup(func() { _ = w.Close() })
	return &piped{tm: tm, id: id, s: s, w: w, fire: fire, arms: arms}
}

// write is what the command prints.
func (p *piped) write(t *testing.T, b []byte) {
	t.Helper()
	if _, err := p.w.Write(b); err != nil {
		t.Fatal(err)
	}
}

// settle returns once the pump has taken every earlier write: an empty pipe
// write returns only when the reader asks for more, and the reader hands each
// read to the pump unbuffered before it asks again.
func (p *piped) settle(t *testing.T) { p.write(t, nil) }

// flush fires the batch deadline; it returns once the pump has taken it.
func (p *piped) flush() { p.fire <- time.Time{} }

func TestOpenInHomeWhenDirIsEmpty(t *testing.T) {
	terms, home := newHost(t)
	ctx := context.Background()
	id, err := terms.Open(ctx, "", []string{"/bin/sh", "-c", "pwd; exit 0"}, workspace.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	s := attach(t, terms, id)
	if exit := <-s.exit; exit.Code != 0 || exit.Reason != "exited" {
		t.Errorf("exit = %+v; want code 0, exited", exit)
	}
	// The exit is the last chunk: everything pwd printed came before it.
	phys, err := filepath.EvalSymlinks(home) // pwd may print the physical path
	if err != nil {
		t.Fatal(err)
	}
	if got := s.text(); !strings.Contains(got, home) && !strings.Contains(got, phys) {
		t.Errorf("pwd printed %q; want %s", got, home)
	}
}

func TestEchoReachesTheSink(t *testing.T) {
	terms, _ := newHost(t)
	ctx := context.Background()
	id, err := terms.Open(ctx, "", nil, workspace.Size{Cols: 80, Rows: 24}) // the login shell: $SHELL
	if err != nil {
		t.Fatal(err)
	}
	s := attach(t, terms, id)
	if err := terms.Write(ctx, id, []byte("echo h$((1+1))i\n")); err != nil {
		t.Fatal(err)
	}
	s.waitFor(t, "h2i") // the shell's answer, not the echoed command line
	if err := terms.Write(ctx, id, []byte("exit\n")); err != nil {
		t.Fatal(err)
	}
	<-s.exit
	if err := terms.Write(ctx, id, []byte("x")); !errors.Is(err, ErrNoTerminal) {
		t.Errorf("Write after exit = %v; want ErrNoTerminal", err)
	}
}

func TestResizeChangesTheTerminalSize(t *testing.T) {
	terms, _ := newHost(t)
	ctx := context.Background()
	id, err := terms.Open(ctx, "", nil, workspace.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	s := attach(t, terms, id)
	if err := terms.Write(ctx, id, []byte("stty size\n")); err != nil {
		t.Fatal(err)
	}
	s.waitFor(t, "24 80")
	if err := terms.Resize(ctx, id, workspace.Size{Cols: 100, Rows: 30}); err != nil {
		t.Fatal(err)
	}
	if err := terms.Write(ctx, id, []byte("stty size\n")); err != nil {
		t.Fatal(err)
	}
	s.waitFor(t, "30 100")
	_ = terms.Close(ctx, id)
	<-s.exit
}

// Close hangs up a running sleep 600 and the process is gone. sleep is the
// command itself, not a child of a shell: exec.Cmd.Start returns only once the
// exec has happened, so when Open returns the pid already runs sleep.
func TestCloseEndsTheProcess(t *testing.T) {
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep on PATH")
	}
	terms, _ := newHost(t)
	ctx := context.Background()
	id, err := terms.Open(ctx, "", []string{sleep, "600"}, workspace.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	tm := terms.(*terminals)
	sess, err := tm.get(id)
	if err != nil {
		t.Fatal(err)
	}
	pid := sess.cmd.Process.Pid
	if err := syscall.Kill(pid, 0); err != nil {
		t.Fatalf("sleep %d is not running before Close: %v", pid, err)
	}
	s := attach(t, terms, id)

	if err := terms.Close(ctx, id); err != nil {
		t.Fatal(err)
	}
	exit := <-s.exit // sent after the pump reaped the process
	if exit.Reason != "closed" {
		t.Errorf("exit reason = %q; want closed", exit.Reason)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("process %d still there after Close: %v", pid, err)
	}
}

func TestUnknownIDIsAnError(t *testing.T) {
	terms, _ := newHost(t)
	ctx := context.Background()
	sz := workspace.Size{Cols: 80, Rows: 24}
	if err := terms.Write(ctx, "t99", []byte("x")); !errors.Is(err, ErrNoTerminal) {
		t.Errorf("Write = %v; want ErrNoTerminal", err)
	}
	if err := terms.Resize(ctx, "t99", sz); !errors.Is(err, ErrNoTerminal) {
		t.Errorf("Resize = %v; want ErrNoTerminal", err)
	}
	if err := terms.Close(ctx, "t99"); !errors.Is(err, ErrNoTerminal) {
		t.Errorf("Close = %v; want ErrNoTerminal", err)
	}
	if _, err := terms.Attach(ctx, "t99", 0, func(workspace.TermChunk) {}); !errors.Is(err, ErrNoTerminal) {
		t.Errorf("Attach = %v; want ErrNoTerminal", err)
	}
}

// A command that prints and exits before anyone attaches still hands its
// output and its exit to the first sink, and then the id is gone.
func TestFastExitIsHandedToTheFirstAttach(t *testing.T) {
	terms, _ := newHost(t)
	ctx := context.Background()
	id, err := terms.Open(ctx, "", []string{"/bin/sh", "-c", "echo quick"}, workspace.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	tm := terms.(*terminals)
	sess, err := tm.get(id)
	if err != nil {
		t.Fatal(err)
	}
	<-sess.done // the command is gone and its exit is queued; nobody has attached
	st := attach(t, terms, id)
	if exit := <-st.exit; exit.Reason != "exited" {
		t.Errorf("exit = %+v", exit)
	}
	if !strings.Contains(st.text(), "quick") {
		t.Errorf("handed over %q; want quick", st.text())
	}
	if _, err := terms.Attach(ctx, id, 0, func(workspace.TermChunk) {}); !errors.Is(err, ErrNoTerminal) {
		t.Errorf("second Attach after the handoff = %v; want ErrNoTerminal", err)
	}
}

// Ended sessions nobody attaches to are kept only up to maxEnded; the oldest
// goes first.
func TestEndedSessionsAreBounded(t *testing.T) {
	tm := newTerminals(Options{}, nil)
	var ps []*piped
	for range maxEnded + 1 {
		p := addPiped(t, tm)
		_ = p.w.Close() // the command ends with nobody attached
		<-p.s.done
		ps = append(ps, p)
	}
	tm.mu.Lock()
	n := len(tm.open)
	tm.mu.Unlock()
	if n != maxEnded {
		t.Errorf("%d sessions kept; want %d", n, maxEnded)
	}
	if _, err := tm.Attach(context.Background(), ps[0].id, 0, func(workspace.TermChunk) {}); !errors.Is(err, ErrNoTerminal) {
		t.Errorf("Attach to the oldest = %v; want ErrNoTerminal", err)
	}
	last := newStream()
	if _, err := tm.Attach(context.Background(), ps[maxEnded].id, 0, last.sink); err != nil {
		t.Fatal(err)
	}
	if exit := <-last.exit; exit.Reason != "exited" {
		t.Errorf("exit = %+v", exit)
	}
}

// Output printed before anyone attached is kept for the first sink, and what
// the cap dropped is reported as a gap.
func TestAttachAfterOutputGetsTheBacklog(t *testing.T) {
	tm := newTerminals(Options{}, nil)
	sess := newSession(nil, nil)
	id := tm.add(sess)
	sess.emit([]byte("early"))
	for range backlogCap / batchCap {
		sess.emit(make([]byte, batchCap)) // pushes "early" past the cap
	}

	s := newStream()
	if _, err := tm.Attach(context.Background(), id, 0, s.sink); err != nil {
		t.Fatal(err)
	}
	sess.emit(nil) // the pump's turn on the Attach's wake-up
	got := s.got()
	if len(got) != backlogCap/batchCap || got[0].Gap != int64(len("early")) || got[0].Offset != int64(len("early")) {
		t.Fatalf("first of %d chunks = offset %d gap %d; want %d chunks, the first at offset 5 after a gap of 5",
			len(got), got[0].Offset, got[0].Gap, backlogCap/batchCap)
	}
	sess.emit([]byte("live"))
	if got := s.got(); string(got[len(got)-1].Data) != "live" || got[len(got)-1].Gap != 0 {
		t.Errorf("live chunk = %+v", got[len(got)-1])
	}
}

// A reconnect from an offset the host no longer holds is told how much is
// missing at once, and a reconnect from the live edge is not.
func TestReattachReportsAGapForBytesAlreadyHandedOut(t *testing.T) {
	tm := newTerminals(Options{}, nil)
	sess := newSession(nil, nil)
	id := tm.add(sess)

	detach, err := tm.Attach(context.Background(), id, 0, func(workspace.TermChunk) {})
	if err != nil {
		t.Fatal(err)
	}
	sess.emit([]byte("seen"))
	detach()

	s := newStream()
	if _, err := tm.Attach(context.Background(), id, 0, s.sink); err != nil {
		t.Fatal(err)
	}
	sess.emit([]byte("live"))
	got := s.got()
	if len(got) != 2 || got[0].Gap != 4 || got[0].Offset != 4 || len(got[0].Data) != 0 ||
		string(got[1].Data) != "live" || got[1].Gap != 0 {
		t.Errorf("chunks = %+v; want a gap of 4 at offset 4, then live with none", got)
	}

	s = newStream()
	if _, err := tm.Attach(context.Background(), id, 8, s.sink); err != nil {
		t.Fatal(err)
	}
	sess.emit([]byte("x"))
	if got := s.got(); len(got) != 1 || got[0].Gap != 0 || string(got[0].Data) != "x" {
		t.Errorf("from the live edge: %+v; want x with no gap", got)
	}
}

// A sink that detaches before the pump delivered its replay leaves it for the
// next Attach.
func TestDetachBeforeReplayKeepsTheBacklog(t *testing.T) {
	tm := newTerminals(Options{}, nil)
	sess := newSession(nil, nil)
	id := tm.add(sess)
	sess.emit([]byte("early"))

	a := newStream()
	detach, err := tm.Attach(context.Background(), id, 0, a.sink)
	if err != nil {
		t.Fatal(err)
	}
	detach() // before the pump's turn
	b := newStream()
	if _, err := tm.Attach(context.Background(), id, 0, b.sink); err != nil {
		t.Fatal(err)
	}
	sess.emit(nil)
	if a.text() != "" || b.text() != "early" {
		t.Errorf("a got %q, b got %q; want b to get early", a.text(), b.text())
	}
}

// Detaching an old sink must not unplug the one that replaced it.
func TestOldDetachKeepsTheNewSink(t *testing.T) {
	p := newPiped(t)
	ctx := context.Background()
	a, b := newStream(), newStream()
	detachA, err := p.tm.Attach(ctx, p.id, 0, a.sink)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.tm.Attach(ctx, p.id, 0, b.sink); err != nil {
		t.Fatal(err)
	}
	detachA()
	p.write(t, []byte("z2z"))
	p.flush()
	b.waitFor(t, "z2z")
	_ = p.w.Close()
	<-b.exit
	if a.text() != "" {
		t.Errorf("the replaced sink got %q", a.text())
	}
}

// The pump calls the sink with no lock held: a sink may call back into the
// host (Write, Resize, Attach, its own detach) without blocking the pump.
func TestSinkMayCallTheHostWhileDelivering(t *testing.T) {
	terms, _ := newHost(t)
	ctx := context.Background()
	id, err := terms.Open(ctx, "", nil, workspace.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	called := make(chan error, 1)
	var once sync.Once
	var detach func()
	attached := make(chan struct{}) // detach is set
	again := newStream()
	detach, err = terms.Attach(ctx, id, 0, func(c workspace.TermChunk) {
		if len(c.Data) == 0 {
			return
		}
		once.Do(func() {
			<-attached
			err := errors.Join(
				terms.Write(ctx, id, []byte("echo r$((1+1))r\n")),
				terms.Resize(ctx, id, workspace.Size{Cols: 90, Rows: 20}),
			)
			detach()
			if _, aerr := terms.Attach(ctx, id, 0, again.sink); aerr != nil {
				err = errors.Join(err, aerr)
			}
			called <- err
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	close(attached)
	if err := terms.Write(ctx, id, []byte("echo start\n")); err != nil {
		t.Fatal(err)
	}
	if err := <-called; err != nil {
		t.Errorf("calls from the sink: %v", err)
	}
	again.waitFor(t, "r2r") // the pump kept going after the sink's calls
	_ = terms.Close(ctx, id)
	<-again.exit
}

func TestBatchSplitsReadsAtTheCap(t *testing.T) {
	var b batch
	var all, out []byte
	feed := func(n int) [][]byte {
		d := bytes.Repeat([]byte{byte('a' + n%26)}, n)
		all = append(all, d...)
		return b.add(d)
	}
	if full := feed(batchCap - 1024); len(full) != 0 {
		t.Fatalf("%d chunks below the cap", len(full))
	}
	for _, n := range []int{4096, 3*batchCap + 7} {
		for _, c := range feed(n) {
			if len(c) != batchCap {
				t.Errorf("chunk of %d bytes; want exactly %d", len(c), batchCap)
			}
			out = append(out, c...)
		}
	}
	out = append(out, b.take()...)
	if !bytes.Equal(out, all) {
		t.Error("bytes lost or reordered across chunks")
	}
	if b.take() != nil {
		t.Error("take left bytes held")
	}
}

// Many small writes inside one window go out as one chunk.
func TestSmallWritesInsideTheWindowFlushOnce(t *testing.T) {
	p := newPiped(t)
	s := newStream()
	if _, err := p.tm.Attach(context.Background(), p.id, 0, s.sink); err != nil {
		t.Fatal(err)
	}
	for i := range 100 {
		p.write(t, []byte{byte('0' + i%10)})
	}
	p.settle(t)
	if d := <-p.arms; d != batchWindow {
		t.Errorf("deadline %v; want batchWindow (%v)", d, batchWindow)
	}
	if n := len(s.got()); n != 0 {
		t.Fatalf("%d chunks before the deadline; want none", n)
	}
	p.flush()
	_ = p.w.Close()
	<-s.exit
	got := s.got()
	if len(got) != 2 || len(got[0].Data) != 100 || got[1].Exit == nil {
		t.Errorf("chunks = %d (first %d bytes); want one of 100 bytes, then the exit", len(got), len(got[0].Data))
	}
}

// A read that fills the batch goes out at once, split at the cap; the rest
// waits for the deadline.
func TestFullBatchFlushesWithoutWaiting(t *testing.T) {
	p := newPiped(t)
	s := newStream()
	if _, err := p.tm.Attach(context.Background(), p.id, 0, s.sink); err != nil {
		t.Fatal(err)
	}
	p.write(t, bytes.Repeat([]byte("x"), batchCap+8<<10)) // two reads: 32 KiB, then 8 KiB
	p.settle(t)
	got := s.got()
	if len(got) != 1 || len(got[0].Data) != batchCap {
		t.Fatalf("before the deadline: %d chunks; want one full batch of %d bytes", len(got), batchCap)
	}
	p.flush()
	_ = p.w.Close()
	<-s.exit
	got = s.got()
	if len(got) != 3 || len(got[1].Data) != 8<<10 || got[1].Offset != batchCap {
		t.Errorf("after the deadline: %d chunks; want the 8 KiB rest at offset %d, then the exit", len(got), batchCap)
	}
}

// When the command ends, what is still batched goes out before the exit,
// without waiting for the deadline.
func TestEndFlushesTheBatchBeforeTheExit(t *testing.T) {
	p := newPiped(t)
	s := newStream()
	if _, err := p.tm.Attach(context.Background(), p.id, 0, s.sink); err != nil {
		t.Fatal(err)
	}
	p.write(t, []byte("last words"))
	_ = p.w.Close()
	<-s.exit
	got := s.got()
	if len(got) != 2 || string(got[0].Data) != "last words" || got[1].Exit == nil || got[1].Offset != 10 {
		t.Errorf("chunks = %+v; want the data, then the exit at offset 10", got)
	}
}
