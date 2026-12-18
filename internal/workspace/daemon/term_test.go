package daemon

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/remote"
	"github.com/Guria-Studio/orch/internal/workspace/stream"
)

// F5.4.T2: terminals drain into the ring, attach from an offset, exit
// reasons. Every test runs a loopback daemon and the remote client over a
// unix socket, and waits on what the sink receives, never on the clock.

// offsets is what remote's terminals add to workspace.Terminals: where the
// output a client delivered ends.
type offsets interface {
	Offset(id string) (int64, bool)
}

// client is a remote.Client on a fresh connection to f's daemon.
func client(t *testing.T, f fixture) (*remote.Client, workspace.Terminals) {
	t.Helper()
	c, _ := dial(t, f.sock)
	rc := remote.New(c, "0123abcd")
	return rc, rc.Terminals()
}

// sinkRec records the chunks a sink gets; tests wait on its signal.
type sinkRec struct {
	mu     sync.Mutex
	chunks []workspace.TermChunk
	out    strings.Builder
	sig    chan struct{}
	exit   chan workspace.TermExit
}

func newSinkRec() *sinkRec {
	return &sinkRec{sig: make(chan struct{}, 1), exit: make(chan workspace.TermExit, 1)}
}

func (r *sinkRec) sink(c workspace.TermChunk) {
	r.mu.Lock()
	r.chunks = append(r.chunks, c)
	r.out.Write(c.Data)
	r.mu.Unlock()
	if c.Exit != nil {
		r.exit <- *c.Exit
	}
	select {
	case r.sig <- struct{}{}:
	default:
	}
}

func (r *sinkRec) text() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.out.String()
}

func (r *sinkRec) got() []workspace.TermChunk {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]workspace.TermChunk(nil), r.chunks...)
}

// waitFor returns once the output matches re.
func (r *sinkRec) waitFor(t *testing.T, re *regexp.Regexp) string {
	t.Helper()
	for {
		if got := r.text(); re.MatchString(got) {
			return got
		}
		wait(t, r.sig, "output matching "+re.String()+" (so far "+strconv.Quote(tail(r.text()))+")")
	}
}

// waitForText returns once the output contains sub. It is waitFor for a
// megabyte of output: a regexp run over all of it after every chunk is
// quadratic, and under -race took seconds of a test's budget.
func (r *sinkRec) waitForText(t *testing.T, sub string) string {
	t.Helper()
	for {
		if got := r.text(); strings.Contains(got, sub) {
			return got
		}
		wait(t, r.sig, "output containing "+strconv.Quote(sub)+" (so far "+strconv.Quote(tail(r.text()))+")")
	}
}

func tail(s string) string {
	if len(s) > 200 {
		return "…" + s[len(s)-200:]
	}
	return s
}

// numbers is every line of out that is only a number, in order.
func numbers(out string) []string {
	return regexp.MustCompile(`(?m)^(\d+)\r?$`).FindAllString(strings.ReplaceAll(out, "\r", ""), -1)
}

// fifo is a fresh named pipe; a script blocks reading it until the test
// writes, which is how the tests pause a command without a sleep.
func fifo(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// openFIFO opens p for writing; it returns once the script opened it to read.
func openFIFO(t *testing.T, p string) *os.File {
	t.Helper()
	opened := make(chan *os.File, 1)
	failed := make(chan error, 1)
	go func() {
		w, err := os.OpenFile(p, os.O_WRONLY, 0) // #nosec G304 -- the test's own FIFO
		if err != nil {
			failed <- err
			return
		}
		opened <- w
	}()
	select {
	case w := <-opened:
		return w
	case err := <-failed:
		t.Fatal(err)
	case <-ctxT(t).Done():
		t.Fatalf("timed out waiting for the script to read %s", p)
	}
	return nil
}

// release lets the script blocked reading w go on.
func release(t *testing.T, w *os.File) {
	t.Helper()
	if _, err := w.WriteString("go\n"); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}

// A loop printing 1..60, detached midway and reattached from the last offset
// the client delivered, shows each number once and in order (FR-16): the
// second half ran with nobody attached and waited in the ring.
func TestDetachedMidwayAndReattachedFromTheLastOffsetShowsEachNumberOnce(t *testing.T) {
	f := startDaemon(t)
	_, terms := client(t, f)
	ctx := workspace.WithHomeTerminal(ctxT(t)) // a terminal in home, asked for by name (#815)
	mid, end := fifo(t, "mid"), fifo(t, "end")
	script := `i=1; while [ $i -le 30 ]; do echo $i; i=$((i+1)); done; read l < "$1"; ` +
		`while [ $i -le 60 ]; do echo $i; i=$((i+1)); done; read l < "$2"`
	id, err := terms.Open(ctx, "", []string{"/bin/sh", "-c", script, "sh", mid, end}, workspace.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	first := newSinkRec()
	detach, err := terms.Attach(ctx, id, 0, first.sink)
	if err != nil {
		t.Fatal(err)
	}
	first.waitFor(t, regexp.MustCompile(`(?m)^30\r?$`))
	detach()
	off, ok := terms.(offsets).Offset(id)
	if !ok || off != int64(len(first.text())) {
		t.Fatalf("Offset = %d, %v; want %d, the bytes delivered", off, ok, len(first.text()))
	}

	// 31..60 are printed with nobody attached; the script then waits on end.
	release(t, openFIFO(t, mid))
	w := openFIFO(t, end)

	second := newSinkRec()
	if _, err := terms.Attach(ctx, id, off, second.sink); err != nil {
		t.Fatal(err)
	}
	second.waitFor(t, regexp.MustCompile(`(?m)^60\r?$`))
	if c := second.got()[0]; c.Offset != off || c.Gap != 0 {
		t.Errorf("first chunk after the reattach at %d gap %d; want %d, no gap", c.Offset, c.Gap, off)
	}
	release(t, w)
	if e := wait(t, second.exit, "the exit"); e.Code != 0 || e.Reason != "exited" {
		t.Errorf("exit = %+v; want code 0, exited", e)
	}

	got := numbers(first.text() + second.text())
	want := make([]string, 60)
	for i := range want {
		want[i] = strconv.Itoa(i + 1)
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("numbers shown = %v; want 1..60 once each, in order", got)
	}
	if _, ok := terms.(offsets).Offset(id); ok {
		t.Error("the offset of an ended session is still kept")
	}
}

// Offset already covers a chunk while the sink is handed it, so whoever saw
// the bytes in the sink finds the offset past them (#851: a test that saw
// pwd in its sink asked Offset before the client had recorded the chunk,
// and found none).
func TestOffsetCoversTheChunkTheSinkIsHanded(t *testing.T) {
	f := startDaemon(t)
	_, terms := client(t, f)
	ctx := workspace.WithHomeTerminal(ctxT(t)) // a terminal in home, asked for by name (#815)
	hold := fifo(t, "hold")
	id, err := terms.Open(ctx, "", []string{"/bin/sh", "-c", `echo hi; read l < "$1"; echo bye`, "sh", hold}, workspace.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	rec := newSinkRec()
	var mu sync.Mutex
	var behind []string
	sink := func(c workspace.TermChunk) {
		if c.Exit == nil {
			off, ok := terms.(offsets).Offset(id)
			if want := c.Offset + int64(len(c.Data)); !ok || off < want {
				mu.Lock()
				behind = append(behind, "chunk ending at "+strconv.FormatInt(want, 10)+": Offset = "+strconv.FormatInt(off, 10)+", "+strconv.FormatBool(ok))
				mu.Unlock()
			}
		}
		rec.sink(c)
	}
	if _, err := terms.Attach(ctx, id, 0, sink); err != nil {
		t.Fatal(err)
	}
	rec.waitFor(t, regexp.MustCompile(`(?m)^hi\r?$`))
	release(t, openFIFO(t, hold))
	wait(t, rec.exit, "the exit")
	mu.Lock()
	defer mu.Unlock()
	if len(behind) > 0 {
		t.Errorf("Offset behind what the sink was handed: %s", strings.Join(behind, "; "))
	}
}

// seq 1 500000 run with nobody attached runs to its end (D14), and an
// attach from 0 gets a gap chunk first and 500000 as the last line (FR-17).
//
// FR-17's acceptance runs seq to 5000000 on a server; here 500000 lines
// (about 3.9 MB with the pty's CRs, nearly four times the 1 MiB ring) are
// what the gap needs. 5000000 is 44 MB through a pty, which macOS drains at
// about 9 MB/s (4.5 s for `script -q /dev/null seq ...` on an idle M-series
// Mac, as long as the daemon takes): on a shared CI runner that passed the
// 15 s every wait here allows, and the test failed waiting for seq to end.
func TestDetachedSeqEndsWithAGapAndItsLastLine(t *testing.T) {
	f := startDaemon(t)
	_, terms := client(t, f)
	ctx := workspace.WithHomeTerminal(ctxT(t)) // a terminal in home, asked for by name (#815)
	done := fifo(t, "done")
	id, err := terms.Open(ctx, "", []string{"/bin/sh", "-c", `seq -f %.0f 1 500000; read l < "$1"; echo live after the release`, "sh", done}, workspace.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	w := openFIFO(t, done)      // seq has ended: the script reads the FIFO
	const last = "\n500000\r\n" // the whole line: a chunk can end inside it

	// seq having ended does not mean the daemon read all of it: the tail of
	// its output can still sit in the pty (up to the 4 KiB line discipline
	// buffer on Linux) and reach the ring after an Attach, as live output.
	// Counting it as replay failed CI with 1052402 bytes (#826). A first
	// attach is the witness: once its sink has the last line, so has the
	// ring, and nothing more is written until the release.
	witness := newSinkRec()
	detach, err := terms.Attach(ctx, id, 0, witness.sink)
	if err != nil {
		t.Fatal(err)
	}
	witness.waitForText(t, last)
	detach()

	r := newSinkRec()
	if _, err := terms.Attach(ctx, id, 0, r.sink); err != nil {
		t.Fatal(err)
	}
	// The replay ends with the last line, and nothing else comes before the
	// release: all the sink has now is the replay, exactly the full ring.
	replayed := r.waitForText(t, last)
	if n := len(replayed); n != stream.TerminalRingSize {
		t.Errorf("%d bytes replayed; want the full ring, %d", n, stream.TerminalRingSize)
	}
	release(t, w)
	if e := wait(t, r.exit, "the exit"); e.Code != 0 || e.Reason != "exited" {
		t.Errorf("exit = %+v; want code 0, exited", e)
	}
	got := r.got()
	if got[0].Gap == 0 || got[0].Offset != got[0].Gap {
		t.Errorf("first chunk at %d gap %d; want a gap up to its offset", got[0].Offset, got[0].Gap)
	}
	for i, c := range got[1:] {
		if c.Gap != 0 {
			t.Errorf("chunk %d has a gap of %d; want only the first", i+1, c.Gap)
		}
	}
	if n := numbers(r.text()); len(n) == 0 || n[len(n)-1] != "500000" {
		t.Errorf("last line = %q; want 500000", tail(r.text()))
	}
	// What the script prints after the release comes live, after the replay.
	if all := r.text(); !strings.HasPrefix(all, replayed) || !strings.Contains(all[len(replayed):], "live after the release") {
		t.Errorf("output after the release = %q; want the live line after the replay", tail(r.text()))
	}
}

// exit 3 typed in a shell ends the session with code 3, reason exited.
func TestExit3GivesCode3Exited(t *testing.T) {
	f := startDaemon(t)
	_, terms := client(t, f)
	ctx := workspace.WithHomeTerminal(ctxT(t)) // a terminal in home, asked for by name (#815)
	id, err := terms.Open(ctx, "", nil, workspace.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	r := newSinkRec()
	if _, err := terms.Attach(ctx, id, 0, r.sink); err != nil {
		t.Fatal(err)
	}
	if err := terms.Write(ctx, id, []byte("exit 3\n")); err != nil {
		t.Fatal(err)
	}
	if e := wait(t, r.exit, "the exit"); e.Code != 3 || e.Reason != "exited" {
		t.Errorf("exit = %+v; want code 3, exited", e)
	}
}

// A shell killed by a signal ends with reason signal.
func TestKilledShellGivesSignal(t *testing.T) {
	f := startDaemon(t)
	_, terms := client(t, f)
	ctx := workspace.WithHomeTerminal(ctxT(t)) // a terminal in home, asked for by name (#815)
	id, err := terms.Open(ctx, "", nil, workspace.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	r := newSinkRec()
	if _, err := terms.Attach(ctx, id, 0, r.sink); err != nil {
		t.Fatal(err)
	}
	if err := terms.Write(ctx, id, []byte("kill -KILL $$\n")); err != nil {
		t.Fatal(err)
	}
	if e := wait(t, r.exit, "the exit"); e.Reason != "signal" {
		t.Errorf("exit = %+v; want reason signal", e)
	}
}

// term.close ends the session with reason closed, and the shell is gone.
func TestTermCloseGivesClosedAndTheShellIsGone(t *testing.T) {
	f := startDaemon(t)
	_, terms := client(t, f)
	ctx := workspace.WithHomeTerminal(ctxT(t)) // a terminal in home, asked for by name (#815)
	id, err := terms.Open(ctx, "", nil, workspace.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	r := newSinkRec()
	if _, err := terms.Attach(ctx, id, 0, r.sink); err != nil {
		t.Fatal(err)
	}
	if err := terms.Write(ctx, id, []byte("echo pid:$$:\n")); err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`pid:(\d+):`).FindStringSubmatch(r.waitFor(t, regexp.MustCompile(`pid:\d+:`)))
	pid, err := strconv.Atoi(m[1])
	if err != nil {
		t.Fatal(err)
	}
	if err := terms.Close(ctx, id); err != nil {
		t.Fatal(err)
	}
	if e := wait(t, r.exit, "the exit"); e.Reason != "closed" {
		t.Errorf("exit = %+v; want reason closed", e)
	}
	// The exit comes once the shell was reaped.
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("shell %d is still there after term.close: %v", pid, err)
	}
	if err := terms.Close(ctx, id); !isSessionEnded(err) {
		t.Errorf("second term.close = %v; want remote.session_ended", err)
	}
}

// F5.4.T3: a terminal on the server has ~/.orch/bin/current first on PATH,
// ORCH_BIN, and the terminal variables. The command is explicit because a
// login shell's /etc/profile (macOS path_helper) may reorder PATH after the
// daemon's environment is right. The script then waits on a FIFO until the
// test attached, so the output arrives live.
func TestServerTerminalEnvironmentHasCurrentFirst(t *testing.T) {
	f := startDaemon(t)
	_, terms := client(t, f)
	ctx := workspace.WithHomeTerminal(ctxT(t)) // a terminal in home, asked for by name (#815)
	hold := fifo(t, "hold")
	script := `echo P=$PATH; echo B=$ORCH_BIN; echo T=$TERM $COLORTERM; read l < "$1"`
	id, err := terms.Open(ctx, "", []string{"/bin/sh", "-c", script, "sh", hold}, workspace.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	w := openFIFO(t, hold) // the script has printed and waits
	r := newSinkRec()
	if _, err := terms.Attach(ctx, id, 0, r.sink); err != nil {
		t.Fatal(err)
	}
	out := r.waitFor(t, regexp.MustCompile(`T=\S+ \S+`))
	release(t, w)
	if e := wait(t, r.exit, "the exit"); e.Code != 0 || e.Reason != "exited" {
		t.Errorf("exit = %+v; want code 0, exited", e)
	}
	cur := filepath.Join(f.home, ".orch", "bin", "current")
	if !strings.Contains(out, "P="+cur+":") {
		t.Errorf("PATH does not start with %s: %q", cur, out)
	}
	if !strings.Contains(out, "B="+filepath.Join(cur, "orch")) {
		t.Errorf("ORCH_BIN missing: %q", out)
	}
	if !strings.Contains(out, "T=xterm-256color truecolor") {
		t.Errorf("TERM/COLORTERM missing: %q", out)
	}
}

// --- #814: an ended session stays attachable until its exit reached a client ---

// waitEnded returns once session id is no longer live: its command exited
// (or it left the registry). Gone is nil when that happened already.
func waitEnded(t *testing.T, f fixture, id string) {
	t.Helper()
	if gone := f.d.sessions.Gone(id); gone != nil {
		wait(t, gone, "session "+id+" to end")
	}
}

// isSessionEnded reports whether err is the daemon's remote.session_ended.
func isSessionEnded(err error) bool {
	code, _ := workspace.CodeOf(err)
	return code == "remote.session_ended"
}

// A command that prints and exits before anyone attached hands its output
// and its real exit code to the first attach; the session leaves the
// registry only then, and a later attach is told the session ended.
func TestAnAttachAfterAQuickExitGetsTheOutputAndTheCode(t *testing.T) {
	f := startDaemon(t)
	_, terms := client(t, f)
	ctx := workspace.WithHomeTerminal(ctxT(t)) // a terminal in home, asked for by name (#815)
	id, err := terms.Open(ctx, "", []string{"/bin/sh", "-c", "echo hi; exit 3"}, workspace.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	waitEnded(t, f, id)
	if l := f.d.sessions.List(); len(l) != 0 {
		t.Errorf("List = %+v after the exit; an ended session is not live", l)
	}
	r := newSinkRec()
	if _, err := terms.Attach(ctx, id, 0, r.sink); err != nil {
		t.Fatalf("attach after the exit: %v", err)
	}
	r.waitFor(t, regexp.MustCompile(`hi`))
	if e := wait(t, r.exit, "the exit"); e.Code != 3 || e.Reason != "exited" {
		t.Errorf("exit = %+v; want code 3, exited", e)
	}
	f.waitForgotten(t, id)
	if _, err := terms.Attach(ctx, id, 0, newSinkRec().sink); !isSessionEnded(err) {
		t.Errorf("attach after the exit was handed = %v; want remote.session_ended", err)
	}
}

// localMaxEnded is the local host's maxEnded: how many ended sessions it
// keeps for their first attach.
const localMaxEnded = 16

// Past the local host's cap of ended sessions, the oldest is evicted, and the
// daemon's registry lets it go with it: one retention policy, the host's.
func TestAnEndedSessionEvictedByTheHostLeavesTheRegistry(t *testing.T) {
	f := startDaemon(t)
	_, terms := client(t, f)
	ctx := workspace.WithHomeTerminal(ctxT(t)) // a terminal in home, asked for by name (#815)
	var ids []string
	for i := range localMaxEnded + 1 {
		id, err := terms.Open(ctx, "", []string{"/bin/sh", "-c", "echo n" + strconv.Itoa(i) + "; exit " + strconv.Itoa(i)}, workspace.Size{Cols: 80, Rows: 24})
		if err != nil {
			t.Fatal(err)
		}
		waitEnded(t, f, id)
		ids = append(ids, id)
	}
	f.waitForgotten(t, ids[0])
	if _, ok := f.d.sessions.Get(ids[0]); ok {
		t.Errorf("the evicted session %s is still registered", ids[0])
	}
	if _, err := terms.Attach(ctx, ids[0], 0, newSinkRec().sink); !isSessionEnded(err) {
		t.Errorf("attach to the evicted session = %v; want remote.session_ended", err)
	}
	last := ids[localMaxEnded]
	r := newSinkRec()
	if _, err := terms.Attach(ctx, last, 0, r.sink); err != nil {
		t.Fatalf("attach to the newest ended session: %v", err)
	}
	r.waitFor(t, regexp.MustCompile(`n16`))
	if e := wait(t, r.exit, "the exit"); e.Code != localMaxEnded || e.Reason != "exited" {
		t.Errorf("exit = %+v; want code %d, exited", e, localMaxEnded)
	}
}
