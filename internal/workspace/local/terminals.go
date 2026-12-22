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
	"golang.org/x/sys/unix"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/stream"
)

// ErrNoTerminal is wrapped by every call that names a session this host does
// not have (never opened, already ended, or already handed over).
var ErrNoTerminal = errors.New("no terminal")

// The caps of a terminal's stream (rule "streamed output is batched, capped
// and resumable"; arch 002, C5, D14).
const (
	// ringSize is what a session keeps of its output, attached or not: the
	// pty is always drained into it, so a program never stalls because nobody
	// reads, and an Attach from an offset that fell out is told the Gap.
	ringSize = stream.TerminalRingSize
	// batchCap is the most bytes one chunk carries: a read of the ring that
	// would pass it is split.
	batchCap = stream.TerminalBatchBytes
	// batchWindow is the longest live output waits for more before it goes
	// to the sink, once the sink has caught up with the ring.
	batchWindow = stream.TerminalBatchDelay
	// readSize is one read of the pty.
	readSize = 32 << 10
	// maxEnded bounds the sessions kept after they ended with no sink
	// attached, each for its first Attach (a command that prints and exits
	// before anyone attaches); past it the oldest is dropped with its ring.
	maxEnded = 16
)

type terminals struct {
	opts  Options
	start StartFunc
	// after starts a batch's window; tests replace it with a channel they
	// fire, so nothing waits on the clock.
	after func(time.Duration) <-chan time.Time

	mu    sync.Mutex
	next  int
	open  map[string]*session
	ended []string // ended sessions nobody attached to yet, oldest first
}

func newTerminals(opts Options, start StartFunc) *terminals {
	return &terminals{opts: opts, start: start, after: time.After, open: map[string]*session{}}
}

// session is one command on a pty. Its pump goroutine reads the pty into the
// ring and never waits on anyone (D14): a detached session, or one whose sink
// is slow, keeps running, and what the ring overwrote is reported as Gap to
// the sink that asks for it. Each Attach gets a subscriber, whose goroutine
// is the only caller of its sink and reads the ring from the Attach's offset
// on; a session has at most one subscriber.
type session struct {
	cmd  *exec.Cmd // nil for a session a test drives
	pty  *os.File  // nil for a session a test drives
	ring *stream.Ring
	done chan struct{} // closed once the command is gone and its exit recorded

	mu     sync.Mutex
	sub    *subscriber         // the attached one, if any
	exit   *workspace.TermExit // set once the command is gone and the pty drained
	closed bool                // Close hung it up
	handed bool                // the exit reached a sink: nothing left to attach to
}

func newSession(cmd *exec.Cmd, f *os.File) *session {
	return &session{cmd: cmd, pty: f, ring: stream.NewRing(ringSize), done: make(chan struct{})}
}

// subscriber is one Attach of a session.
type subscriber struct {
	wake chan struct{} // cap 1: the ring grew or the session ended
	quit chan struct{} // closed by stop
	once sync.Once
}

func newSubscriber() *subscriber {
	return &subscriber{wake: make(chan struct{}, 1), quit: make(chan struct{})}
}

func (sub *subscriber) poke() {
	select {
	case sub.wake <- struct{}{}:
	default: // a wake-up is queued already
	}
}

func (sub *subscriber) stop() { sub.once.Do(func() { close(sub.quit) }) }

func (sub *subscriber) stopped() bool {
	select {
	case <-sub.quit:
		return true
	default:
		return false
	}
}

// AgentCLIBin is the bare name of the CLI that agent (an ACP id or a CLI id)
// runs in a terminal; the host that starts it looks the name up on its own
// PATH. ok is false for an agent the table does not know.
func AgentCLIBin(agent string) (bin string, ok bool) {
	cli := agent
	for _, m := range ACPCLIs {
		if m.ACP == agent {
			cli = m.CLI
		}
	}
	spec, ok := cliByID(cli)
	if !ok {
		return "", false
	}
	return spec.bin, true
}

// Open starts argv (nil: the login shell) on a pty in dir ("" is Options.Home)
// and returns its id. A non-empty dir must pass Admit over Options.Roots
// (files.not_added, files.not_a_worktree, files.worktree_gone otherwise).
func (t *terminals) Open(ctx context.Context, dir string, argv []string, size workspace.Size) (string, error) {
	if dir == "" {
		dir = t.opts.Home
	} else {
		// A folder from the page starts a process only once admitted, as
		// Files.open admits it (an added folder or a verified task worktree);
		// the root is only proof, closed at once.
		r, err := Admit(ctx, t.opts.Roots, dir)
		if err != nil {
			return "", err
		}
		_ = r.Close()
	}
	if len(argv) == 0 {
		argv = []string{t.loginShell(), "-l"}
	}
	// exec.Command looks a bare name up on this process's PATH as it builds
	// the command, so it is resolved first on the host's (the probed login
	// PATH on a server, #816) and run by full path.
	bin, err := lookPathIn(t.opts.Env, argv[0])
	if errors.Is(err, exec.ErrNotFound) {
		return "", workspace.NewCoded("agent.not_installed",
			argv[0]+" is not installed on this machine (searched PATH "+envPATH(t.opts.Env)+")",
			"agent", argv[0], "path", envPATH(t.opts.Env))
	} else if err != nil {
		return "", fmt.Errorf("starting %s: %w", argv[0], err)
	}
	cmd := exec.Command(bin, argv[1:]...) // #nosec G204 -- the person's own shell, or a detected CLI by path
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

// pump drains r (the pty) into the session's ring until it ends, waking the
// subscriber after each read, then records the exit wait reports. It never
// blocks on a sink.
func (t *terminals) pump(id string, s *session, r io.Reader, wait func() *workspace.TermExit) {
	buf := make([]byte, readSize)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			_, _ = s.ring.Write(buf[:n]) // never fails, never blocks
			s.poke()
		}
		if err != nil {
			break // EOF, or EIO once the command exits
		}
	}
	t.finish(id, s, wait())
}

// poke wakes the attached subscriber, if any.
func (s *session) poke() {
	s.mu.Lock()
	sub := s.sub
	s.mu.Unlock()
	if sub != nil {
		sub.poke()
	}
}

// finish records the exit behind the output: the attached subscriber hands it
// to its sink after the last byte, or the session is kept for the first
// Attach.
func (t *terminals) finish(id string, s *session, exit *workspace.TermExit) {
	s.mu.Lock()
	if s.closed {
		exit.Reason = "closed"
	}
	s.exit = exit
	sub := s.sub
	s.mu.Unlock()
	if sub == nil {
		t.retire(id)
	} else {
		sub.poke()
	}
	close(s.done)
	if t.opts.OnExit != nil {
		t.opts.OnExit(id, *exit)
	}
}

// retire keeps an ended session nobody is attached to for its first Attach;
// past maxEnded the oldest such session is dropped with what it held, and
// OnForget told.
func (t *terminals) retire(id string) {
	t.mu.Lock()
	if _, ok := t.open[id]; !ok || slices.Contains(t.ended, id) {
		t.mu.Unlock()
		return
	}
	t.ended = append(t.ended, id)
	var evicted []string
	for len(t.ended) > maxEnded {
		delete(t.open, t.ended[0])
		evicted = append(evicted, t.ended[0])
		t.ended = t.ended[1:]
	}
	t.mu.Unlock()
	for _, e := range evicted {
		t.forgotten(e)
	}
}

// drop forgets session id, and tells OnForget when it was held.
func (t *terminals) drop(id string) {
	t.mu.Lock()
	_, held := t.open[id]
	delete(t.open, id)
	t.ended = slices.DeleteFunc(t.ended, func(e string) bool { return e == id })
	t.mu.Unlock()
	if held {
		t.forgotten(id)
	}
}

// forgotten tells OnForget that session id is gone; t.mu must not be held.
func (t *terminals) forgotten(id string) {
	if t.opts.OnForget != nil {
		t.opts.OnForget(id)
	}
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
	ended := s.exit != nil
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
// the command and records the exit, whose reason is "closed".
func (t *terminals) Close(_ context.Context, id string) error {
	s, err := t.get(id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.exit != nil { // only waiting for its first Attach: drop it
		s.mu.Unlock()
		t.drop(id)
		return fmt.Errorf("%w %s", ErrNoTerminal, id)
	}
	s.closed = true
	s.mu.Unlock()
	fg := foreground(s.pty) // read before the master closes, while it still says
	if err := s.pty.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		return err
	}
	if s.cmd.Process != nil {
		_ = s.cmd.Process.Signal(os.Interrupt)
		go escalate(s.done, s.cmd.Process.Pid, fg)
	}
	return nil
}

// closeGrace is how long a hung-up command has to exit before Close sends
// the next signal (SIGTERM, then SIGKILL): both fit well inside the
// daemon's sessionEndTimeout (5s), so a shutdown never waits on a command
// that ignores the hang-up.
const closeGrace = time.Second

// escalate ends a hung-up command that is still running: after closeGrace
// each, SIGTERM and then SIGKILL go to the command's process group (pty
// starts it with Setsid, so its pid is its group) and to the terminal's
// foreground job, which a shell with job control runs in a group of its
// own. A command gone in the meantime (done closed) is left alone.
func escalate(done <-chan struct{}, pid, fg int) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		select {
		case <-done:
			return
		case <-time.After(closeGrace):
		}
		_ = syscall.Kill(-pid, sig)
		if fg > 0 && fg != pid {
			_ = syscall.Kill(-fg, sig)
		}
	}
}

// foreground is the process group of f's terminal's foreground job, 0 when
// it cannot be read. It goes through SyscallConn: Fd would switch f to
// blocking mode, and the pump's Read would then outlive the Close.
func foreground(f *os.File) int {
	if f == nil {
		return 0
	}
	rc, err := f.SyscallConn()
	if err != nil {
		return 0
	}
	pgid := 0
	_ = rc.Control(func(fd uintptr) {
		if g, err := unix.IoctlGetInt(int(fd), unix.TIOCGPGRP); err == nil {
			pgid = g
		}
	})
	return pgid
}

// Attach hands sink the session's output from offset from, out of its ring,
// then every live chunk, then the exit as the last chunk. When from fell out
// of the ring the first chunk says how many bytes are missing (Gap), never
// skipped silently; a from past the end starts at the live edge. A second
// Attach replaces the first sink. Attaching to a session that ended hands
// over what its ring holds and its exit, after which the id is gone.
//
// sink is called from the attachment's own goroutine, one chunk at a time,
// with no lock held, so it may call any method of the host (Write, Resize,
// Close, Attach, its own detach). A slow sink holds only itself: the command
// keeps running into the ring, and the sink resumes where it was, with a Gap
// if the ring moved past it.
//
// The returned detach stops delivery; a chunk being delivered when it is
// called may still reach sink. The session keeps running.
func (t *terminals) Attach(_ context.Context, id string, from int64, sink func(workspace.TermChunk)) (func(), error) {
	s, err := t.get(id)
	if err != nil {
		return nil, err
	}
	sub := newSubscriber()
	s.mu.Lock()
	if s.handed {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w %s", ErrNoTerminal, id)
	}
	old := s.sub
	s.sub = sub
	s.mu.Unlock()
	if old != nil {
		old.stop()
	}
	// Where delivery starts is fixed here, not when its goroutine first runs:
	// output the command prints after Attach returns is live output.
	end := s.ring.End()
	pos := min(max(from, 0), end)
	go t.deliver(id, s, sub, pos, pos == end, sink)
	return func() { t.detach(id, s, sub) }, nil
}

// detach unplugs sub if it is still the attached one. An ended session that
// loses its sink before the exit reached it is kept for the next Attach.
func (t *terminals) detach(id string, s *session, sub *subscriber) {
	sub.stop()
	s.mu.Lock()
	if s.sub != sub {
		s.mu.Unlock()
		return
	}
	s.sub = nil
	ended := s.exit != nil && !s.handed
	s.mu.Unlock()
	if ended {
		t.retire(id)
	}
}

// deliver is sub's goroutine: it hands sink the ring from pos on, in chunks
// of at most batchCap bytes, until the session ends (then the exit is the
// last chunk) or sub stops. Bytes already in the ring go out at once; once
// the sink has caught up (caughtUp: pos was the end), live output is held up
// to batchWindow, or until a full batch is there, so a chatty program does
// not cost a chunk per read.
func (t *terminals) deliver(id string, s *session, sub *subscriber, pos int64, caughtUp bool, sink func(workspace.TermChunk)) {
	for {
		if sub.stopped() {
			return
		}
		// The exit is read first: once it is set, the ring holds everything.
		s.mu.Lock()
		exit := s.exit
		s.mu.Unlock()
		end := s.ring.End()
		if pos < end {
			if caughtUp && exit == nil && end-pos < batchCap && !t.window(s, sub, pos) {
				return
			}
			caughtUp = false
			next, ok := sendRing(s.ring, pos, sub, sink)
			if !ok {
				return
			}
			pos = next
			continue
		}
		if exit != nil {
			if t.handExit(id, s, sub) {
				sink(workspace.TermChunk{Offset: pos, Exit: exit})
			}
			return
		}
		caughtUp = true
		select {
		case <-sub.wake:
		case <-sub.quit:
			return
		}
	}
}

// window waits until the live output from pos fills a batch, the session
// ends, or batchWindow passes; false when sub stopped meanwhile.
func (t *terminals) window(s *session, sub *subscriber, pos int64) bool {
	due := t.after(batchWindow)
	for {
		select {
		case <-due:
			return true
		case <-sub.quit:
			return false
		case <-sub.wake:
			s.mu.Lock()
			ended := s.exit != nil
			s.mu.Unlock()
			if ended || s.ring.End()-pos >= batchCap {
				return true
			}
		}
	}
}

// sendRing hands sink what ring holds from pos, split at batchCap, the first
// chunk carrying the Gap when pos fell out. It returns where the next read
// starts; false when sub stopped.
func sendRing(ring *stream.Ring, pos int64, sub *subscriber, sink func(workspace.TermChunk)) (int64, bool) {
	start, gap, data := ring.ReadFrom(pos)
	for len(data) > 0 {
		n := min(len(data), batchCap)
		if sub.stopped() {
			return start, false
		}
		sink(workspace.TermChunk{Offset: start, Data: data[:n:n], Gap: gap})
		start += int64(n)
		data, gap = data[n:], 0
	}
	return start, true
}

// handExit claims the session's exit for sub: false when sub is no longer
// the attached one. The session is forgotten before the exit reaches the
// sink, so an Attach after it says ErrNoTerminal; with KeepHanded it is kept
// among the ended sessions instead, still attachable, until Close or
// eviction lets it go.
func (t *terminals) handExit(id string, s *session, sub *subscriber) bool {
	s.mu.Lock()
	if s.sub != sub || sub.stopped() {
		s.mu.Unlock()
		return false
	}
	keep := t.opts.KeepHanded
	if !keep {
		s.handed = true
	}
	s.sub = nil
	s.mu.Unlock()
	sub.stop()
	if keep {
		t.retire(id) // the caller lets it go (Close) once the exit really reached someone
	} else {
		t.drop(id)
	}
	return true
}

func winsize(s workspace.Size) *pty.Winsize {
	return &pty.Winsize{Cols: uint16(max(s.Cols, 2)), Rows: uint16(max(s.Rows, 2))} //nolint:gosec // cell counts from the window
}
