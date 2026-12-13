package local

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// ErrNoTerminal is wrapped by every call that names a session this host does
// not have (never opened, already ended, or already handed over).
var ErrNoTerminal = errors.New("no terminal")

// The caps of a terminal's stream (rule "streamed output is batched, capped
// and resumable"; arch 002, C5). The batch caps are C5's terminal Batcher
// values; F5.4.T1 turns them into stream.Batcher and F5.4.T2 puts the 1 MiB
// resumable ring in front of Attach in place of the backlog below.
const (
	// batchCap is the most bytes one chunk carries: a read that would pass it
	// is split, and a full batch goes out at once.
	batchCap = 32 << 10
	// batchWindow is the longest the first byte of a batch waits for more.
	batchWindow = 16 * time.Millisecond
	// readSize is one read of the pty.
	readSize = 32 << 10
	// backlogCap bounds what a session holds while no sink is attached; past
	// it the oldest bytes go and the next Attach is told how many (Gap).
	backlogCap = 256 << 10
	// maxEnded bounds the sessions kept after they ended with no sink
	// attached, each for its first Attach (a command that prints and exits
	// before anyone attaches); past it the oldest is dropped.
	maxEnded = 16
)

type terminals struct {
	opts  Options
	start StartFunc
	// after starts a batch's flush deadline; tests replace it with a channel
	// they fire, so nothing waits on the clock.
	after func(time.Duration) <-chan time.Time

	mu    sync.Mutex
	next  int
	open  map[string]*session
	ended []string // ended sessions nobody attached to yet, oldest first
}

func newTerminals(opts Options, start StartFunc) *terminals {
	return &terminals{opts: opts, start: start, after: time.After, open: map[string]*session{}}
}

// session is one command on a pty. Its pump goroutine is the only caller of a
// live session's sink, and calls it with no lock held, so chunks arrive in
// order and a sink may call any method of the host (Write, Resize, Close,
// Attach, its own detach). A slow sink holds the pump, which stops reading the
// pty, whose buffer then stops the program: backpressure, nothing dropped and
// no unbounded queue. Bytes are dropped only while no sink is attached, past
// backlogCap, and the next Attach reports them as Gap.
type session struct {
	cmd  *exec.Cmd // nil for a session a test drives
	pty  *os.File  // nil for a session a test drives
	wake chan struct{} // an Attach left chunks in pending for the pump
	done chan struct{} // closed once the command is gone and its exit is queued or delivered

	mu      sync.Mutex
	sink    func(workspace.TermChunk)
	subs    int                   // counts Attach calls: a detach only clears its own sink
	pending []workspace.TermChunk // owed to sink by its Attach, not delivered yet
	backlog []workspace.TermChunk // held while no sink is attached (capped)
	held    int                   // bytes in backlog
	offset  int64                 // of the next byte the command prints
	closed  bool                  // Close hung it up
	ended   bool                  // the command is gone and its exit is queued
	handed  bool                  // the exit reached a sink: nothing left to attach to
}

func newSession(cmd *exec.Cmd, f *os.File) *session {
	return &session{cmd: cmd, pty: f, wake: make(chan struct{}, 1), done: make(chan struct{})}
}

// Open starts argv (nil: the login shell) on a pty in dir ("" is Options.Home)
// and returns its id. dir is taken as given: the caller admits it.
func (t *terminals) Open(_ context.Context, dir string, argv []string, size workspace.Size) (string, error) {
	if dir == "" {
		dir = t.opts.Home
	}
	if len(argv) == 0 {
		argv = []string{t.loginShell(), "-l"}
	}
	cmd := exec.Command(argv[0], argv[1:]...) // #nosec G204 -- the person's own shell, or a detected CLI by path
	cmd.Dir = dir
	env := t.opts.Env
	if env == nil {
		env = os.Environ()
	}
	cmd.Env = append(append([]string(nil), env...), "TERM=xterm-256color", "COLORTERM=truecolor")
	f, err := t.start(cmd, winsize(size))
	if err != nil {
		return "", fmt.Errorf("starting %s: %w", argv[0], err)
	}
	s := newSession(cmd, f)
	id := t.add(s)
	go t.pump(id, s, f, func() *workspace.TermExit {
		_ = cmd.Wait() // the exit status is read from ProcessState
		_ = f.Close()
		return exitOf(cmd.ProcessState)
	})
	return id, nil
}

// add registers s under a new id.
func (t *terminals) add(s *session) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.next++
	id := "t" + strconv.Itoa(t.next)
	t.open[id] = s
	return id
}

// loginShell is $SHELL of the host's environment, else zsh.
func (t *terminals) loginShell() string {
	if t.opts.Env == nil {
		if sh := os.Getenv("SHELL"); sh != "" {
			return sh
		}
	}
	for _, kv := range t.opts.Env {
		if sh, ok := strings.CutPrefix(kv, "SHELL="); ok && sh != "" {
			return sh
		}
	}
	return "/bin/zsh"
}

// exitOf is how a command ended: its code, and whether a signal ended it.
func exitOf(st *os.ProcessState) *workspace.TermExit {
	exit := &workspace.TermExit{Reason: "exited"}
	if st != nil {
		exit.Code = st.ExitCode()
		if ws, ok := st.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			exit.Reason = "signal"
		}
	}
	return exit
}

// pump reads what the command prints from r and hands it out in batches of
// at most batchCap bytes, each sent once it is full or batchWindow after its
// first byte, whichever comes first. When r ends it sends what is left, then
// the exit wait reports. The reader goroutine hands each read over unbuffered,
// so the pump holding (a slow sink) stops the reads.
func (t *terminals) pump(id string, s *session, r io.Reader, wait func() *workspace.TermExit) {
	reads := make(chan []byte)
	go func() {
		defer close(reads)
		buf := make([]byte, readSize)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				reads <- append([]byte(nil), buf[:n]...)
			}
			if err != nil {
				return // EOF, or EIO once the command exits
			}
		}
	}()
	var b batch
	var due <-chan time.Time
	for {
		select {
		case data, ok := <-reads:
			if !ok {
				s.emit(b.take())
				t.finish(id, s, wait())
				return
			}
			full := b.add(data)
			for _, c := range full {
				s.emit(c)
			}
			switch {
			case len(b.held) == 0:
				due = nil
			case due == nil || len(full) > 0: // the held bytes start a new batch
				due = t.after(batchWindow)
			}
		case <-due:
			due = nil
			s.emit(b.take())
		case <-s.wake:
			s.emit(nil) // the replay a new Attach is owed
		}
	}
}

// batch coalesces a terminal's reads into chunks of at most batchCap bytes.
type batch struct{ held []byte }

// add appends data, split at the cap, and returns every chunk it filled; the
// rest stays held.
func (b *batch) add(data []byte) (full [][]byte) {
	for len(data) > 0 {
		n := min(batchCap-len(b.held), len(data))
		b.held = append(b.held, data[:n]...)
		data = data[n:]
		if len(b.held) == batchCap {
			full = append(full, b.held)
			b.held = nil
		}
	}
	return full
}

// take returns what is held and empties the batch.
func (b *batch) take() []byte {
	d := b.held
	b.held = nil
	return d
}

// emit hands the sink what its Attach is owed, then data as the next chunk;
// with no sink attached, data is held (capped) for the next Attach. Only the
// pump calls it.
func (s *session) emit(data []byte) {
	s.mu.Lock()
	out := s.pending
	s.pending = nil
	if len(data) > 0 {
		c := workspace.TermChunk{Offset: s.offset, Data: data}
		s.offset += int64(len(data))
		if s.sink != nil {
			out = append(out, c)
		} else {
			s.keep(c)
		}
	}
	sink := s.sink
	s.mu.Unlock()
	for _, c := range out {
		sink(c) // out is empty unless a sink is attached
	}
}

// finish queues the exit behind the output: to the attached sink, which ends
// the session, or kept for the first Attach.
func (t *terminals) finish(id string, s *session, exit *workspace.TermExit) {
	s.mu.Lock()
	if s.closed {
		exit.Reason = "closed"
	}
	s.ended = true
	c := workspace.TermChunk{Offset: s.offset, Exit: exit}
	sink := s.sink
	var out []workspace.TermChunk
	if sink != nil {
		out = append(s.pending, c)
		s.pending = nil
		s.handed = true
	} else {
		s.keep(c) // keep never drops the newest chunk
	}
	s.mu.Unlock()
	if sink == nil {
		t.retire(id)
	} else {
		t.drop(id)
	}
	close(s.done)
	for _, c := range out {
		sink(c)
	}
	if t.opts.OnExit != nil {
		t.opts.OnExit(id, *exit)
	}
}

// keep holds c for the next Attach; past backlogCap the oldest chunks go (the
// offsets tell Attach what is missing). Called with mu held.
func (s *session) keep(c workspace.TermChunk) {
	s.backlog = append(s.backlog, c)
	s.held += len(c.Data)
	for s.held > backlogCap && len(s.backlog) > 1 {
		s.held -= len(s.backlog[0].Data)
		s.backlog[0] = workspace.TermChunk{} // let the dropped bytes go now
		s.backlog = s.backlog[1:]
	}
}

// retire keeps an ended session nobody is attached to for its first Attach;
// past maxEnded the oldest such session is dropped with what it held.
func (t *terminals) retire(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.open[id]; !ok {
		return
	}
	t.ended = append(t.ended, id)
	for len(t.ended) > maxEnded {
		delete(t.open, t.ended[0])
		t.ended = t.ended[1:]
	}
}

// drop forgets session id.
func (t *terminals) drop(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.open, id)
	t.ended = slices.DeleteFunc(t.ended, func(e string) bool { return e == id })
}

func (t *terminals) get(id string) (*session, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s, ok := t.open[id]
	if !ok {
		return nil, fmt.Errorf("%w %s", ErrNoTerminal, id)
	}
	return s, nil
}

// live is get for calls that act on the command: an ended session, kept only
// for its first Attach, is as good as unknown.
func (t *terminals) live(id string) (*session, error) {
	s, err := t.get(id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	ended := s.ended
	s.mu.Unlock()
	if ended {
		return nil, fmt.Errorf("%w %s", ErrNoTerminal, id)
	}
	return s, nil
}

func (t *terminals) Write(_ context.Context, id string, data []byte) error {
	s, err := t.live(id)
	if err != nil {
		return err
	}
	_, err = s.pty.Write(data)
	return err
}

func (t *terminals) Resize(_ context.Context, id string, size workspace.Size) error {
	s, err := t.live(id)
	if err != nil {
		return err
	}
	return pty.Setsize(s.pty, winsize(size))
}

// Close hangs up the pty, as closing a terminal window does; the pump reaps
// the command and delivers the exit, whose reason is "closed".
func (t *terminals) Close(_ context.Context, id string) error {
	s, err := t.get(id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.ended { // only waiting for its first Attach: drop it
		s.mu.Unlock()
		t.drop(id)
		return fmt.Errorf("%w %s", ErrNoTerminal, id)
	}
	s.closed = true
	s.mu.Unlock()
	if err := s.pty.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		return err
	}
	if s.cmd.Process != nil {
		_ = s.cmd.Process.Signal(os.Interrupt)
	}
	return nil
}

// Attach hands sink what the session still holds from offset from, then every
// live chunk. Bytes it cannot serve (dropped past backlogCap, or delivered to
// an earlier sink: the replay ring is F5.4.T2) are reported as Gap, never
// skipped silently. A second Attach replaces the first sink. Attaching to a
// session that ended hands over its output and exit, after which the id is
// gone.
//
// The returned detach clears sink only while it is still the attached one. A
// chunk the pump is already delivering when detach is called may still reach
// sink.
func (t *terminals) Attach(_ context.Context, id string, from int64, sink func(workspace.TermChunk)) (func(), error) {
	s, err := t.get(id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.handed {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w %s", ErrNoTerminal, id)
	}
	out := replay(append(s.pending, s.backlog...), from, s.offset)
	s.pending, s.backlog, s.held = nil, nil, 0
	if s.ended {
		// The pump is gone: this caller delivers, with no lock held.
		s.handed = true
		s.mu.Unlock()
		t.drop(id)
		for _, c := range out {
			sink(c)
		}
		return func() {}, nil
	}
	s.subs++
	mine := s.subs
	s.sink, s.pending = sink, out
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default: // the pump has a wake-up queued already
	}
	return func() { s.detach(mine) }, nil
}

// detach unplugs subscription mine if it is still the attached one; what its
// Attach was owed and the pump has not delivered goes back to the backlog.
func (s *session) detach(mine int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.subs != mine || s.sink == nil {
		return
	}
	s.sink = nil
	for _, c := range s.pending {
		if len(c.Data) > 0 {
			s.keep(c)
		}
	}
	s.pending = nil
}

// replay is what an Attach from offset from is owed out of held (oldest first,
// at most one exit, last) with the stream at end: the held bytes at or past
// from, each stretch that is not held reported as Gap on the chunk after it,
// and a last chunk at end carrying the exit or the gap up to end.
func replay(held []workspace.TermChunk, from, end int64) []workspace.TermChunk {
	pos := min(max(from, 0), end)
	var out []workspace.TermChunk
	var exit *workspace.TermExit
	for _, c := range held {
		if c.Exit != nil {
			exit = c.Exit
			continue
		}
		cend := c.Offset + int64(len(c.Data))
		if len(c.Data) == 0 || cend <= pos {
			continue // a marker, or bytes the caller has
		}
		if c.Offset < pos {
			c.Data, c.Offset = c.Data[pos-c.Offset:], pos
		}
		c.Gap = c.Offset - pos
		pos = cend
		out = append(out, c)
	}
	if pos < end || exit != nil {
		out = append(out, workspace.TermChunk{Offset: end, Gap: end - pos, Exit: exit})
	}
	return out
}

func winsize(s workspace.Size) *pty.Winsize {
	return &pty.Winsize{Cols: uint16(max(s.Cols, 2)), Rows: uint16(max(s.Rows, 2))} //nolint:gosec // cell counts from the window
}
