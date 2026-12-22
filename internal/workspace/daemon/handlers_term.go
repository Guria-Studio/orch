package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/stream"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// The terminal methods of arch 002's *Wire methods*. Ids on the wire are the
// registry's 12-hex session ids, never the local host's own.
//
// A session stops being live when its command is gone (the local host's
// OnExit): it is no longer listed, but stays attachable while the local host
// keeps its output and exit, so a term.attach after the end replays the ring
// and sends term.exit with the real code (#814). It leaves the registry when
// the host lets it go (OnForget: the host evicted it past its cap of ended
// sessions, or it was closed once ended, which an attachment does once its
// term.exit was sent), or when the daemon closes. term.close hangs
// the terminal up; the session ends with the exit that follows, so a command
// that ignores the hang-up stays listed, and term.close can be tried again.
//
// An attachment ends by the client's term.detach, a later term.attach of the
// same session on the same connection, the session's exit (term.exit), or
// its connection ending. When the daemon ends one for a failure the client
// could not otherwise see (its channel failed while the connection is up),
// it closes the connection, which the client reports and reattaches after.

type termOpenParams struct {
	Dir  string   `json:"dir"`
	Argv []string `json:"argv,omitempty"`
	Cols int      `json:"cols"`
	Rows int      `json:"rows"`
	// Home asks for a terminal in the SSH user's home: dir must then be ""
	// or home itself. Without it, dir must be an admitted folder (#815).
	Home bool `json:"home,omitempty"`
}

type termOpenResult struct {
	ID string `json:"id"`
}

type termIDParams struct {
	ID string `json:"id"`
}

type termAttachParams struct {
	ID   string `json:"id"`
	From int64  `json:"from"`
}

type termAttachResult struct {
	Channel uint32 `json:"channel"`
	Start   int64  `json:"start"`
	Gap     int64  `json:"gap"`
}

type termResizeParams struct {
	ID   string `json:"id"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

// TermExit is the term.exit notification's params.
type TermExit struct {
	ID     string `json:"id"`
	Code   int    `json:"code"`
	Reason string `json:"reason"`
}

// errNoSession is the answer for a session the daemon does not hold (any
// more): remote.session_ended, so a client tells it from a call that failed
// for another reason, after which the session may well still be there.
func errNoSession(id string) error {
	return workspace.NewCoded("remote.session_ended", "no terminal session "+id, "reason", "exited", "id", id)
}

var errShuttingDown = &wire.Error{Code: wire.CodeInternal, Message: "the daemon is shutting down"}

func (c *conn) terms() workspace.Terminals { return c.d.host.Terminals() }

// entry is the terminal session id names.
func (c *conn) entry(id string) (Entry, error) {
	e, ok := c.d.sessions.Get(id)
	if !ok || e.Term == "" {
		return Entry{}, errNoSession(id)
	}
	return e, nil
}

// noTerminal maps the local host's "no such terminal" for session e to the
// wire's no-session error. It forgets nothing: an ended session the host
// still keeps for its attach (Resize and Write say ErrNoTerminal for it) must
// stay attachable, and one the host let go was forgotten by its OnForget.
func (c *conn) noTerminal(e Entry, err error) error {
	if errors.Is(err, local.ErrNoTerminal) {
		return errNoSession(e.ID)
	}
	return err
}

func (c *conn) termOpen(ctx context.Context, params json.RawMessage) (any, error) {
	var p termOpenParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	d := c.d
	// Home is outside every folder the registry admits (it is too broad to
	// add, broad.go): a terminal starts there only when the request asks for
	// it by name, which the Mac does for a server's "Open terminal" alone
	// (desktop Terminals.OpenHome), never for an agent or a folder (#815).
	// Without the flag, "" is refused like any folder not added; home spelled
	// out goes to Admit below, which refuses it the same way.
	dir := p.Dir
	if p.Home {
		if dir != "" && dir != d.home {
			return nil, &wire.Error{Code: wire.CodeInvalidParams, Message: "term.open: home asks for a terminal in home; dir must then be empty or home"}
		}
		dir = ""
	} else if dir == "" {
		return nil, local.ErrNotAdded(d.home)
	}
	title := "shell"
	if len(p.Argv) > 0 {
		title = filepath.Base(p.Argv[0])
	}
	d.mu.Lock()
	if d.closing {
		d.mu.Unlock()
		return nil, errShuttingDown
	}
	d.termsOpening++
	d.mu.Unlock()
	// Admission and the start run outside d.mu (#819): admission stats,
	// resolves and reads files under a registered folder, which a hung
	// network mount can stall for as long as it likes, and every session
	// lookup, terminal exit and chat call takes d.mu. A non-empty dir is
	// admitted by the local host over the folder registry (a synced folder or
	// a verified task worktree of one; files.not_added, files.not_a_worktree
	// or files.worktree_gone otherwise); "" is home, reached only with the
	// Home flag above.
	term, openErr := c.terms().Open(ctx, dir, p.Argv, workspace.Size{Cols: p.Cols, Rows: p.Rows})
	id, early, err := d.registerTerm(term, openErr, Entry{
		Session: workspace.Session{
			Kind:    "terminal",
			Title:   title,
			Dir:     cmp.Or(dir, d.home),
			Started: time.Now().UTC().Format(time.RFC3339),
		},
		Term: term,
	})
	if err != nil {
		if openErr != nil { // nothing started
			return nil, err
		}
		// Started but not registered (the daemon began closing meanwhile, or
		// no id could be drawn): hang it up, outside d.mu, since a Close of a
		// terminal that already ended tells OnForget, which takes d.mu.
		if cerr := c.terms().Close(context.WithoutCancel(ctx), term); cerr != nil && !errors.Is(cerr, local.ErrNoTerminal) {
			err = errors.Join(err, fmt.Errorf("daemon: the unregistered terminal did not close: %w", cerr))
		}
		return nil, err
	}
	if early.forgotten && d.onForget != nil {
		d.onForget(id)
	}
	return termOpenResult{ID: id}, nil
}

// termEarly is what the local host said about a terminal between its start
// and its registration, when termExited and forgetTerm found no session for
// it yet.
type termEarly struct {
	exited    bool // its command is gone (OnExit)
	forgotten bool // the host no longer holds it (OnForget)
}

// registerTerm ends a term.open's window under d.mu: openErr is what the
// start returned, term the local id it started. Registering, indexing and
// the closing check are one critical section of d.mu, the one endSessions
// checks expect and sets closing under, so a shutdown either sees the
// session or the open is refused (errShuttingDown) and must hang term up.
// What the host said of term in the window is applied to the new session:
// an exit ends it (no longer live, still attachable), a forget takes it out
// of the registry again.
func (d *Daemon) registerTerm(term string, openErr error, e Entry) (string, termEarly, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	early := d.termsEarly[term]
	d.termsOpening--
	if d.termsOpening == 0 {
		clear(d.termsEarly)
	} else {
		delete(d.termsEarly, term)
	}
	if openErr != nil {
		return "", early, openErr
	}
	if d.closing {
		return "", early, errShuttingDown
	}
	id, err := d.sessions.Register(e)
	if err != nil {
		return "", early, err
	}
	switch {
	case early.forgotten:
		d.sessions.End(id)
	case early.exited:
		d.byTerm[term] = id
		d.sessions.Ended(id)
	default:
		d.byTerm[term] = id
	}
	return id, early, nil
}

// termAttach opens a DATA channel for session id: its output goes down the
// channel from offset from, replayed out of the session's ring and then live
// (each frame carries its offset), the client's DATA on it is the terminal's
// input, and the session's end comes as term.exit after the last frame. A
// second attach of the same session on this connection replaces the first.
//
// Start is from and Gap 0: the local host reads the ring after this answer,
// so what it no longer holds shows as the first frame's offset jumping past
// from, which the client reports as that chunk's Gap.
func (c *conn) termAttach(ctx context.Context, params json.RawMessage) (any, error) {
	var p termAttachParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	e, err := c.entry(p.ID)
	if err != nil {
		return nil, err
	}
	st, err := c.w.OpenStream()
	if err != nil {
		return nil, err
	}
	var ch channel = st
	if c.d.wrapChannel != nil {
		ch = c.d.wrapChannel(ch)
	}
	a := newAttachment(c, p.ID, e.Term, ch)
	c.mu.Lock()
	if c.ended { // the connection is gone: nothing would stop a so added
		c.mu.Unlock()
		_ = ch.Close() // Stream.Close never fails
		return nil, errors.New("daemon: the connection ended")
	}
	old := c.attached[p.ID]
	c.attached[p.ID] = a
	c.mu.Unlock()
	if old != nil {
		old.stop()
	}
	detach, err := c.terms().Attach(ctx, e.Term, p.From, a.sink)
	if err != nil {
		a.stop()
		return nil, c.noTerminal(e, err)
	}
	a.start(detach)
	return termAttachResult{Channel: ch.ID(), Start: max(p.From, 0)}, nil
}

// termDetach ends this connection's attachment to session id; the session
// keeps running and holds its output for the next attach. When it returns,
// no more output for that attachment is handed to the connection; input the
// client sent on the channel before the detach still reaches the terminal.
func (c *conn) termDetach(_ context.Context, params json.RawMessage) (any, error) {
	var p termIDParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	c.mu.Lock()
	a := c.attached[p.ID]
	c.mu.Unlock()
	if a != nil {
		a.stop()
	}
	return nil, nil
}

func (c *conn) termResize(ctx context.Context, params json.RawMessage) (any, error) {
	var p termResizeParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	e, err := c.entry(p.ID)
	if err != nil {
		return nil, err
	}
	if err := c.terms().Resize(ctx, e.Term, workspace.Size{Cols: p.Cols, Rows: p.Rows}); err != nil {
		return nil, c.noTerminal(e, err)
	}
	return nil, nil
}

// termClose hangs the session up (FR-19). An attached client gets its
// term.exit, reason "closed", and the session leaves the registry with that
// exit. A hang-up that fails keeps the session, so the client can retry and
// Daemon.Close still finds it.
func (c *conn) termClose(ctx context.Context, params json.RawMessage) (any, error) {
	var p termIDParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	e, err := c.entry(p.ID)
	if err != nil {
		return nil, err
	}
	if err := c.terms().Close(ctx, e.Term); err != nil {
		return nil, c.noTerminal(e, err)
	}
	return nil, nil
}

// stopAll ends every attachment of the connection (it is gone), and any
// attach still in flight; the sessions stay, holding their output for the
// next attach.
func (c *conn) stopAll() {
	c.mu.Lock()
	c.ended = true
	all := make([]*attachment, 0, len(c.attached))
	for _, a := range c.attached {
		all = append(all, a)
	}
	c.mu.Unlock()
	for _, a := range all {
		a.stop()
	}
}

// channel is what an attachment uses of its *wire.Stream.
type channel interface {
	ID() uint32
	Send(offset uint64, p []byte) error
	Recv(ctx context.Context) (wire.Chunk, error)
	Consumed(n int) error
	Close() error
}

// attachment is one session's DATA channel on one connection. Output goes
// down the channel from the local host's delivery goroutine for this attach
// (sink), batched; input comes up it to the
// input goroutine, which owns the channel's Close once it started.
type attachment struct {
	c    *conn
	id   string // the session id
	term string // the local Terminals id behind it
	ch   channel

	// sending is held across each Send of output, so stop can wait out the
	// one in progress: once stop returns, nothing more is sent.
	sending sync.Mutex
	// batch coalesces the output into DATA frames (C5: 16 ms or 32 KiB).
	// Only the sink writes to it; its flush sends each batch at base.
	batch *stream.Batcher
	next  int64 // the sink's own: the offset after the last byte it batched
	// baseMu guards base, which the sink sets after a Flush (the offsets
	// jumped) and the flush advances, in the sink's goroutine or the
	// batcher's timer.
	baseMu sync.Mutex
	base   int64 // the offset of the pending batch's first byte
	// inputCtx ends with stop: the input goroutine then writes what the
	// client sent before, and closes the channel.
	inputCtx  context.Context
	stopInput context.CancelFunc

	mu      sync.Mutex
	detach  func()
	started bool // the input goroutine runs (and will close ch)
	stopped bool
}

func newAttachment(c *conn, id, term string, ch channel) *attachment {
	ctx, cancel := context.WithCancel(context.Background())
	a := &attachment{c: c, id: id, term: term, ch: ch, inputCtx: ctx, stopInput: cancel, next: -1}
	a.batch = stream.NewBatcher(stream.TerminalBatch, nil, a.flush)
	return a
}

// sink takes the session's output; the local host calls it from the
// attachment's own goroutine, one chunk at a time, with no lock held. The
// bytes go through the batcher; a chunk whose offset does not follow the
// last one (the first, or one after a Gap) flushes the batch first, so a
// batch is always contiguous and its frame's offset says where it is. A
// Send blocked on a slow client holds only this attachment: the session
// keeps draining into its ring (D14), and the next chunk comes with a Gap
// when the ring moved past it. The exit flushes what is batched, then goes
// as term.exit.
func (a *attachment) sink(ch workspace.TermChunk) {
	if len(ch.Data) > 0 {
		if ch.Offset != a.next {
			a.batch.Flush()
			a.baseMu.Lock()
			a.base = ch.Offset
			a.baseMu.Unlock()
		}
		a.next = ch.Offset + int64(len(ch.Data))
		_, _ = a.batch.Write(ch.Data) // the batcher is never closed: ErrClosed cannot happen
	}
	if ch.Exit != nil {
		a.batch.Flush()
		a.exited(*ch.Exit)
	}
}

// flush is the batcher's: it sends one batch at its offset. It runs under the
// batcher's lock, so it never calls the batcher.
func (a *attachment) flush(p []byte) {
	a.baseMu.Lock()
	off := a.base
	a.base += int64(len(p))
	a.baseMu.Unlock()
	if err := a.send(off, p); err != nil {
		a.fail(fmt.Errorf("output: %w", err))
	}
}

// send hands one batch of output to the connection, unless the attachment
// has stopped (then the client asked to stop, or is gone).
func (a *attachment) send(off int64, p []byte) error {
	a.sending.Lock()
	defer a.sending.Unlock()
	if a.isStopped() {
		return nil
	}
	return a.ch.Send(uint64(off), p) // #nosec G115 -- offsets are never negative
}

// exited tells the client the session ended and ends the attachment. Only
// once term.exit was sent does the daemon let the session go (the local host
// keeps a handed exit, KeepHanded): when the attachment stopped meanwhile or
// the connection is already dead (a client that went away before the daemon
// noticed), the session stays attachable, and the next attach replays the
// output from its offset and the exit (#814).
func (a *attachment) exited(e workspace.TermExit) {
	if a.isStopped() {
		return
	}
	err := a.c.w.Notify(wire.MethodTermExit, TermExit{ID: a.id, Code: e.Code, Reason: e.Reason})
	a.stop()
	if err != nil {
		if a.c.w.Err() == nil {
			a.c.d.logf("session %s: term.exit not sent: %v", a.id, err)
		}
		return
	}
	a.c.d.discardTerm(a.term)
}

// fail ends the attachment because its channel failed. The session keeps
// running and stays listed. When the connection is still up the daemon
// closes it: otherwise the client's stream would just go quiet, while a
// closed connection is something it reports, and it can attach again from
// its last offset.
func (a *attachment) fail(err error) {
	if errors.Is(err, wire.ErrStreamClosed) { // stop closed it: nothing failed
		return
	}
	a.stop()
	if a.c.w.Err() != nil { // the connection is gone already: ServeConn sees why
		return
	}
	a.c.d.logf("session %s: attachment ended, closing its connection: %v", a.id, err)
	_ = a.c.w.Close() // the transport's close error tells nothing more
}

// input writes the client's DATA on the channel to the terminal until the
// attachment stops or the channel fails, and closes the channel. On a stop
// it takes what is already queued (the client sent it before the stop: the
// wire delivers DATA in order, ahead of the request that stopped it), closes
// the channel so nothing later is taken, and writes what it took.
//
// Input is never dropped in silence: when the terminal is gone its exit is
// on its way to the client as term.exit; when it refuses input (a broken
// pty) the daemon hangs it up, so the client gets term.exit too (reason
// "closed"). Either way the input that still arrives is discarded until that
// exit ends the attachment. When even the hang-up fails, the attachment
// fails (see fail) and the session stays listed.
func (a *attachment) input() {
	defer func() { _ = a.ch.Close() }() // Stream.Close never fails, and twice is fine
	w := inputWriter{a: a}
	for a.inputCtx.Err() == nil {
		ch, err := a.ch.Recv(a.inputCtx)
		if err != nil {
			if a.inputCtx.Err() != nil {
				break // stopped: take what is queued below
			}
			a.fail(fmt.Errorf("input: %w", err))
			return
		}
		if !w.write(ch.Data) {
			return
		}
		// Handed on (or discarded behind a coming exit): the client may send
		// that much more (wire credits; Recv's count, so it never fails).
		_ = a.ch.Consumed(len(ch.Data))
	}
	var queued [][]byte
	for { // inputCtx is done: Recv hands over what is queued, then fails
		ch, err := a.ch.Recv(a.inputCtx)
		if err != nil {
			break
		}
		queued = append(queued, ch.Data)
	}
	_ = a.ch.Close()
	for _, p := range queued {
		if !w.write(p) {
			return
		}
	}
}

// inputWriter writes one attachment's input to its terminal.
type inputWriter struct {
	a       *attachment
	refused bool // the terminal is gone or hung up: its exit is coming
}

// write writes p unless the terminal already refused input; false means the
// attachment failed and input must stop.
func (w *inputWriter) write(p []byte) bool {
	a := w.a
	if len(p) == 0 || w.refused {
		return true
	}
	err := a.c.terms().Write(context.Background(), a.term, p)
	if err == nil {
		return true
	}
	w.refused = true
	if errors.Is(err, local.ErrNoTerminal) {
		return true
	}
	a.c.d.logf("session %s: the terminal refused input, hanging it up: %v", a.id, err)
	if cerr := a.c.terms().Close(context.Background(), a.term); cerr != nil && !errors.Is(cerr, local.ErrNoTerminal) {
		a.fail(fmt.Errorf("input refused (%w), and the hang-up failed: %w", err, cerr))
		return false
	}
	return true
}

func (a *attachment) isStopped() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stopped
}

// start records the local host's detach and starts the input goroutine.
// When the attachment already stopped (the session ended during Attach, or
// the connection went), it runs detach at once and starts nothing.
func (a *attachment) start(detach func()) {
	a.mu.Lock()
	if a.stopped {
		a.mu.Unlock()
		detach()
		return
	}
	a.detach = detach
	a.started = true
	a.mu.Unlock()
	go a.input()
}

// stop unplugs the attachment once: the session keeps its output for the
// next attach, the Send in progress (if any) finishes and no other starts,
// and the input goroutine is told to finish (it closes the channel; with no
// input goroutine, stop closes it). It must not be called with sending held.
func (a *attachment) stop() {
	a.mu.Lock()
	if a.stopped {
		a.mu.Unlock()
		return
	}
	a.stopped = true
	detach, started := a.detach, a.started
	a.mu.Unlock()
	a.stopInput()
	if detach != nil {
		detach()
	}
	a.sending.Lock() // waits out a Send in progress; later ones see stopped
	if !started {
		_ = a.ch.Close() // Stream.Close never fails
	}
	a.sending.Unlock()
	a.c.mu.Lock()
	if a.c.attached[a.id] == a {
		delete(a.c.attached, a.id)
	}
	a.c.mu.Unlock()
}
