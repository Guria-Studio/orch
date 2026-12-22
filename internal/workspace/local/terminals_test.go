package local

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// recorder collects what a session printed and says when it ends; the tests
// wait on it, never on the clock.
type recorder struct {
	mu     sync.Mutex
	out    bytes.Buffer
	chunks []workspace.TermChunk
	sig    chan struct{} // a chunk arrived
	exit   chan workspace.TermExit
}

func newStream() *recorder {
	return &recorder{sig: make(chan struct{}, 1), exit: make(chan workspace.TermExit, 1)}
}

func (s *recorder) sink(c workspace.TermChunk) {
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

func (s *recorder) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.out.String()
}

func (s *recorder) got() []workspace.TermChunk {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]workspace.TermChunk(nil), s.chunks...)
}

// waitFor returns once the output contains want; each turn blocks on the
// sink's signal (the test binary's own timeout ends a run that never prints it).
func (s *recorder) waitFor(t *testing.T, want string) string {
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

func attach(t *testing.T, terms workspace.Terminals, id string) *recorder {
	t.Helper()
	s := newStream()
	if _, err := terms.Attach(context.Background(), id, 0, s.sink); err != nil {
		t.Fatal(err)
	}
	return s
}

// piped is a session whose output a test writes and whose batch window it
// fires: the pump drains it into the ring as it does a pty, with no clock
// involved.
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

// settle returns once the pump has put every earlier write in the ring: an
// empty pipe write returns only when the pump reads again, which it does
// after writing the previous read to the ring.
func (p *piped) settle(t *testing.T) { p.write(t, nil) }

// flush fires the batch window; it returns once the delivery took it.
func (p *piped) flush() { p.fire <- time.Time{} }

// waitBytes returns once the sink got at least n bytes of output.
func (s *recorder) waitBytes(n int) []workspace.TermChunk {
	for {
		s.mu.Lock()
		got := s.out.Len()
		s.mu.Unlock()
		if got >= n {
			return s.got()
		}
		<-s.sig
	}
}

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

// TestOpenAdmitsItsDir: a non-empty dir starts nothing unless Roots admits
// it, and an admitted one is where the command runs.
func TestOpenAdmitsItsDir(t *testing.T) {
	home := t.TempDir()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	added, stranger := filepath.Join(base, "added"), filepath.Join(base, "stranger")
	for _, d := range []string{added, stranger} {
		if err := os.Mkdir(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	var started []string
	start := func(cmd *exec.Cmd, ws *pty.Winsize) (*os.File, error) {
		started = append(started, cmd.Dir)
		return pty.StartWithSize(cmd, ws)
	}
	terms := NewWithStart(Options{
		Home:  home,
		Env:   []string{"PATH=/usr/bin:/bin", "HOME=" + home, "SHELL=/bin/sh"},
		Roots: fixedRoots(nil, []string{added}),
	}, start).Terminals()
	ctx := context.Background()
	argv := []string{"/bin/sh", "-c", "pwd; exit 0"}
	size := workspace.Size{Cols: 80, Rows: 24}

	_, err = terms.Open(ctx, stranger, argv, size)
	if code, params := workspace.CodeOf(err); code != "files.not_added" || params["root"] != stranger {
		t.Errorf("Open(%s) = %v (%q %v); want files.not_added {root}", stranger, err, code, params)
	}
	if len(started) != 0 {
		t.Fatalf("a refused Open started %v", started)
	}

	id, err := terms.Open(ctx, added, argv, size)
	if err != nil {
		t.Fatalf("Open(%s) = %v", added, err)
	}
	s := attach(t, terms, id)
	<-s.exit
	if !slices.Equal(started, []string{added}) || !strings.Contains(s.text(), added) {
		t.Errorf("started in %v, pwd printed %q; want %s", started, s.text(), added)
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

// OnForget hears of every session the host lets go: the oldest ended one
// past maxEnded, and one whose exit was handed to a sink; never of one it
// still keeps for its first Attach.
func TestOnForgetHearsOfEvictionAndHandoff(t *testing.T) {
	forgot := make(chan string, maxEnded+2)
	tm := newTerminals(Options{OnForget: func(id string) { forgot <- id }}, nil)
	var ps []*piped
	for range maxEnded + 1 {
		p := addPiped(t, tm)
		_ = p.w.Close() // the command ends with nobody attached
		<-p.s.done
		ps = append(ps, p)
	}
	next := func() string {
		t.Helper()
		select {
		case id := <-forgot:
			return id
		case <-time.After(10 * time.Second):
			t.Fatal("timed out waiting for OnForget")
			return ""
		}
	}
	if got := next(); got != ps[0].id {
		t.Errorf("forgot %s; want the oldest, %s", got, ps[0].id)
	}
	select {
	case got := <-forgot:
		t.Errorf("forgot %s too, which is still kept", got)
	default:
	}
	last := newStream()
	if _, err := tm.Attach(context.Background(), ps[maxEnded].id, 0, last.sink); err != nil {
		t.Fatal(err)
	}
	<-last.exit
	if got := next(); got != ps[maxEnded].id {
		t.Errorf("forgot %s after the handoff; want %s", got, ps[maxEnded].id)
	}
}

// --- F5.4.T2: the ring, attach from an offset ---

// An Attach from an offset the ring still holds starts there, with no gap.
func TestAttachFromAnOffsetInsideTheRingHasNoGap(t *testing.T) {
	p := newPiped(t)
	p.write(t, []byte("hello world"))
	p.settle(t) // nobody is attached: it is in the ring only
	s := newStream()
	if _, err := p.tm.Attach(context.Background(), p.id, 6, s.sink); err != nil {
		t.Fatal(err)
	}
	got := s.waitBytes(len("world"))
	if len(got) != 1 || got[0].Offset != 6 || got[0].Gap != 0 || string(got[0].Data) != "world" {
		t.Errorf("chunks = %+v; want world at offset 6 with no gap", got)
	}
}

// Output printed while nobody was attached is kept up to the ring's size; an
// Attach from before what it holds is told how much is missing on its first
// chunk, and the rest comes in chunks of at most batchCap, back to back.
func TestAttachFromAnOffsetThatFellOutReportsTheGap(t *testing.T) {
	p := newPiped(t)
	p.write(t, []byte("early"))
	all := make([]byte, ringSize)
	for i := range all {
		all[i] = byte('a' + i%26)
	}
	p.write(t, all) // pushes "early" out of the ring
	p.settle(t)
	s := newStream()
	if _, err := p.tm.Attach(context.Background(), p.id, 0, s.sink); err != nil {
		t.Fatal(err)
	}
	got := s.waitBytes(ringSize)
	if got[0].Offset != 5 || got[0].Gap != 5 {
		t.Fatalf("first chunk at offset %d gap %d; want offset 5 after a gap of 5", got[0].Offset, got[0].Gap)
	}
	next := got[0].Offset
	for i, c := range got {
		if len(c.Data) > batchCap {
			t.Errorf("chunk %d has %d bytes; want at most %d", i, len(c.Data), batchCap)
		}
		if c.Offset != next || (i > 0 && c.Gap != 0) {
			t.Errorf("chunk %d at offset %d gap %d; want %d and no gap", i, c.Offset, c.Gap, next)
		}
		next = c.Offset + int64(len(c.Data))
	}
	if !bytes.Equal([]byte(s.text()), all) {
		t.Error("the ring's bytes were not handed over whole and in order")
	}
}

// Detached and reattached from where it stopped, a sink gets what came
// meanwhile and nothing twice; from 0 it gets everything again, still held.
func TestReattachFromTheLastOffsetResumes(t *testing.T) {
	p := newPiped(t)
	ctx := context.Background()
	a := newStream()
	detach, err := p.tm.Attach(ctx, p.id, 0, a.sink)
	if err != nil {
		t.Fatal(err)
	}
	p.write(t, []byte("one"))
	<-p.arms // live output waits for its window
	p.flush()
	a.waitBytes(3)
	detach()
	p.write(t, []byte("two"))
	p.settle(t)

	b := newStream()
	if _, err := p.tm.Attach(ctx, p.id, 3, b.sink); err != nil {
		t.Fatal(err)
	}
	if got := b.waitBytes(3); len(got) != 1 || got[0].Offset != 3 || got[0].Gap != 0 || string(got[0].Data) != "two" {
		t.Errorf("from 3: %+v; want two at offset 3 with no gap", got)
	}
	c := newStream()
	if _, err := p.tm.Attach(ctx, p.id, 0, c.sink); err != nil {
		t.Fatal(err)
	}
	if got := c.waitBytes(6); got[0].Gap != 0 || c.text() != "onetwo" {
		t.Errorf("from 0: %q (gap %d); want onetwo with no gap", c.text(), got[0].Gap)
	}
	if a.text() != "one" {
		t.Errorf("the detached sink got %q; want one", a.text())
	}
}

// seqCommand prints 1..n on the pty and exits: more than the ring holds.
func seqCommand(t *testing.T, n int) []string {
	t.Helper()
	seq, err := exec.LookPath("seq")
	if err != nil {
		t.Skip("no seq on PATH")
	}
	return []string{seq, "-f", "%.0f", "1", strconv.Itoa(n)} // BSD seq prints large numbers as 5e+06 without -f
}

// lastLine is the last non-empty line of out.
func lastLine(out string) string {
	lines := strings.Fields(strings.ReplaceAll(out, "\r", ""))
	if len(lines) == 0 {
		return ""
	}
	return lines[len(lines)-1]
}

// A command nobody reads runs to its end (D14): the pty is drained into the
// ring, and the first Attach gets its tail behind a gap, then the exit.
func TestADetachedCommandNeverStalls(t *testing.T) {
	terms, _ := newHost(t)
	ctx := context.Background()
	id, err := terms.Open(ctx, "", seqCommand(t, 200000), workspace.Size{Cols: 80, Rows: 24}) // ~1.3 MB
	if err != nil {
		t.Fatal(err)
	}
	sess, err := terms.(*terminals).get(id)
	if err != nil {
		t.Fatal(err)
	}
	<-sess.done // ended with nobody attached: nothing held it
	s := attach(t, terms, id)
	if exit := <-s.exit; exit.Code != 0 || exit.Reason != "exited" {
		t.Errorf("exit = %+v; want code 0, exited", exit)
	}
	got := s.got()
	if got[0].Gap == 0 {
		t.Errorf("first chunk %+v has no gap; the ring cannot hold all of seq's output", got[0])
	}
	if l := lastLine(s.text()); l != "200000" {
		t.Errorf("last line %q; want 200000", l)
	}
}

// A sink that does not return holds only itself: the command still ends,
// and the sink, once it returns, resumes with a gap, the tail and the exit.
func TestASlowSinkDoesNotStallTheCommand(t *testing.T) {
	terms, _ := newHost(t)
	ctx := context.Background()
	id, err := terms.Open(ctx, "", seqCommand(t, 200000), workspace.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	sess, err := terms.(*terminals).get(id)
	if err != nil {
		t.Fatal(err)
	}
	s := newStream()
	blocked, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	if _, err := terms.Attach(ctx, id, 0, func(c workspace.TermChunk) {
		s.sink(c)
		once.Do(func() {
			close(blocked)
			<-release
		})
	}); err != nil {
		t.Fatal(err)
	}
	<-blocked
	<-sess.done // seq ended while the sink was stuck in its first chunk
	close(release)
	if exit := <-s.exit; exit.Reason != "exited" {
		t.Errorf("exit = %+v", exit)
	}
	gaps := 0
	for _, c := range s.got()[1:] {
		if c.Gap > 0 {
			gaps++
		}
	}
	if gaps != 1 {
		t.Errorf("%d chunks with a gap after the first; want one", gaps)
	}
	if l := lastLine(s.text()); l != "200000" {
		t.Errorf("last line %q; want 200000", l)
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

// The sink is called with no lock held: a sink may call back into the host
// (Write, Resize, Attach, its own detach) without blocking anything.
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
	again.waitFor(t, "r2r") // delivery kept going after the sink's calls
	_ = terms.Close(ctx, id)
	<-again.exit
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
		t.Errorf("window %v; want batchWindow (%v)", d, batchWindow)
	}
	if n := len(s.got()); n != 0 {
		t.Fatalf("%d chunks before the window ended; want none", n)
	}
	p.flush()
	_ = p.w.Close()
	<-s.exit
	got := s.got()
	if len(got) != 2 || len(got[0].Data) != 100 || got[1].Exit == nil {
		t.Errorf("chunks = %d (first %d bytes); want one of 100 bytes, then the exit", len(got), len(got[0].Data))
	}
}

// Live output that fills a batch goes out at once, without its window.
func TestFullBatchGoesOutWithoutTheWindow(t *testing.T) {
	p := newPiped(t)
	s := newStream()
	if _, err := p.tm.Attach(context.Background(), p.id, 0, s.sink); err != nil {
		t.Fatal(err)
	}
	p.write(t, bytes.Repeat([]byte("x"), batchCap)) // one read of the pump
	got := s.waitBytes(batchCap)
	if len(got) != 1 || len(got[0].Data) != batchCap || got[0].Offset != 0 {
		t.Fatalf("%d chunks; want one full batch of %d bytes at 0", len(got), batchCap)
	}
	if n := len(p.arms); n != 0 {
		t.Errorf("%d windows armed for a full batch; want none", n)
	}
}

// When the command ends, live output still in its window goes out before
// the exit, without waiting for the window.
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

// With KeepHanded an exit handed to a sink does not forget the session: a
// later Attach replays it again, until Close lets it go (#814: the daemon
// hands exits to connections that may already be dead).
func TestKeepHandedKeepsTheSessionUntilClose(t *testing.T) {
	forgot := make(chan string, 4)
	tm := newTerminals(Options{KeepHanded: true, OnForget: func(id string) { forgot <- id }}, nil)
	p := addPiped(t, tm)
	_ = p.w.Close() // the command ends with nobody attached
	<-p.s.done
	first := newStream()
	if _, err := tm.Attach(context.Background(), p.id, 0, first.sink); err != nil {
		t.Fatal(err)
	}
	<-first.exit
	again := newStream()
	if _, err := tm.Attach(context.Background(), p.id, 0, again.sink); err != nil {
		t.Fatalf("Attach after the handoff with KeepHanded = %v; want the exit again", err)
	}
	<-again.exit
	select {
	case id := <-forgot:
		t.Fatalf("forgot %s before Close", id)
	default:
	}
	if err := tm.Close(context.Background(), p.id); !errors.Is(err, ErrNoTerminal) {
		t.Errorf("Close of the ended session = %v; want ErrNoTerminal", err)
	}
	select {
	case id := <-forgot:
		if id != p.id {
			t.Errorf("forgot %s; want %s", id, p.id)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Close did not forget the session")
	}
}

// TestCloseEndsACommandThatIgnoresHangups: a command that ignores SIGHUP,
// SIGINT and SIGTERM (a CLI that traps them, a job under nohup) still ends
// once Close hung it up: Close escalates to SIGKILL on its process group,
// so a daemon shutting down is not left waiting on it.
func TestCloseEndsACommandThatIgnoresHangups(t *testing.T) {
	terms, _ := newHost(t)
	ctx := context.Background()
	argv := []string{"/bin/sh", "-c", `trap '' HUP INT TERM; echo ready; while :; do sleep 1; done`}
	id, err := terms.Open(ctx, "", argv, workspace.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	s := attach(t, terms, id)
	s.waitFor(t, "ready")
	if err := terms.Close(ctx, id); err != nil {
		t.Fatalf("Close: %v", err)
	}
	select {
	case e := <-s.exit:
		if e.Reason != "closed" {
			t.Errorf("exit reason %q, want closed", e.Reason)
		}
	case <-time.After(4 * time.Second): // within the daemon's sessionEndTimeout (5s)
		t.Fatal("the command that ignores hangups is still running after Close")
	}
}
