package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// Terminals over the wire (arch 002, *Wire methods*): term.open, term.attach
// returning a DATA channel that carries output down and input up,
// term.detach, term.resize, term.close, and the term.exit notification that
// ends an attachment. Ids are the daemon's session ids.
//
// The client keeps one attachment per session id. Attach and detach reach
// the daemon one at a time (ops), in the order the registry here decided
// them, so a detach never lands after a later attach of the same session
// and ends it there. The daemon runs each request on its own goroutine, so
// the order is kept by waiting for each answer before the next one goes.

const (
	// attachTimeout bounds a term.attach the caller stopped waiting for: it
	// is finished (and undone) in the background, holding the next attach
	// or detach of every session for at most this long, plus the undoing's
	// own term.detach.
	attachTimeout = 30 * time.Second
	// tellTimeout bounds one term.detach.
	tellTimeout = 15 * time.Second
	// detachTimeout bounds a detach's work with the daemon: waiting for an
	// attach in flight and its undoing, then its own term.detach.
	detachTimeout = attachTimeout + 2*tellTimeout
)

// ErrNotAttached is what Write returns for a session this client is not
// attached to (never attached, detached, ended, or still attaching): input
// travels only on an attachment's channel.
var ErrNotAttached = errors.New("remote: the terminal is not attached")

type termOpenParams struct {
	Dir  string   `json:"dir"`
	Argv []string `json:"argv,omitempty"`
	Cols int      `json:"cols"`
	Rows int      `json:"rows"`
	// Home asks the daemon for a terminal in home (dir ""), which it refuses
	// without it (#815). Set from the context (workspace.WithHomeTerminal).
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

type termExitParams struct {
	ID     string `json:"id"`
	Code   int    `json:"code"`
	Reason string `json:"reason"`
}

// terminals is a Client's workspace.Terminals.
type terminals struct {
	c   *Client
	ops chan struct{} // cap 1: held across each attach or detach exchange with the daemon
	wg  sync.WaitGroup

	mu       sync.Mutex
	attached map[string]*attachment // by session id: the latest Attach of each
	// delivered is, by session id, the offset after the last byte a sink of
	// this client was handed: where a reattach resumes (Offset). It outlives
	// a detach and goes with the session's exit.
	delivered map[string]int64
}

func newTerminals(c *Client) *terminals {
	return &terminals{c: c, ops: make(chan struct{}, 1), attached: map[string]*attachment{}, delivered: map[string]int64{}}
}

// Offset is where the output this client handed to a sink of session id
// ends: attaching from it resumes the stream with no byte repeated and none
// skipped but what the server no longer holds (FR-16). ok is false when
// nothing was delivered for id yet, or the session ended.
func (t *terminals) Offset(id string) (off int64, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	off, ok = t.delivered[id]
	return off, ok
}

// noteDelivered records that session id's sink was handed the stream up to
// end; it never moves back.
func (t *terminals) noteDelivered(id string, end int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if cur, ok := t.delivered[id]; !ok || end > cur {
		t.delivered[id] = end
	}
}

// forgetDelivered drops session id's offset: it ended.
func (t *terminals) forgetDelivered(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.delivered, id)
}

func errProtocol(what string) error {
	return workspace.NewCoded("remote.protocol", "the server sent "+what)
}

// Open starts a session on the server, argv nil its login shell. dir is a
// folder the server admits; "" is the server's home, which the server starts
// only when ctx asks for home (workspace.WithHomeTerminal) and refuses with
// files.not_added otherwise.
func (t *terminals) Open(ctx context.Context, dir string, argv []string, size workspace.Size) (string, error) {
	var r termOpenResult
	p := termOpenParams{Dir: dir, Argv: argv, Cols: size.Cols, Rows: size.Rows, Home: workspace.HomeTerminal(ctx)}
	if err := t.c.conn.Call(ctx, wire.MethodTermOpen, p, &r); err != nil {
		return "", err
	}
	if r.ID == "" {
		return "", errProtocol("a term.open answer with no id")
	}
	return r.ID, nil
}

// Write sends data to the session as input, on its attachment's channel.
// While the connection is down it returns remote.offline and the bytes are
// dropped (FR-21: nothing is queued); with no attachment it returns
// ErrNotAttached. Writes to one session go out one at a time, each whole.
func (t *terminals) Write(ctx context.Context, id string, data []byte) error {
	if err := t.c.conn.Err(); err != nil {
		return err
	}
	a := t.get(id)
	if a == nil {
		return fmt.Errorf("%w: %s", ErrNotAttached, id)
	}
	if len(data) == 0 {
		return nil
	}
	select {
	case a.in <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-a.in }()
	st := a.stream()
	if st == nil {
		return fmt.Errorf("%w: %s", ErrNotAttached, id)
	}
	if _, err := st.WriteCtx(ctx, data); err != nil {
		if errors.Is(err, wire.ErrStreamClosed) {
			return fmt.Errorf("%w: %s", ErrNotAttached, id)
		}
		return err
	}
	return nil
}

// Resize changes the session's grid.
func (t *terminals) Resize(ctx context.Context, id string, size workspace.Size) error {
	return t.c.conn.Call(ctx, wire.MethodTermResize, termResizeParams{ID: id, Cols: size.Cols, Rows: size.Rows}, nil)
}

// Close hangs the session up (FR-19). An attached sink gets the exit chunk,
// reason "closed", once the daemon reaped the shell.
func (t *terminals) Close(ctx context.Context, id string) error {
	return t.c.conn.Call(ctx, wire.MethodTermClose, termIDParams{ID: id}, nil)
}

// Attach hands sink the session's output from offset from, then live, each
// chunk with its offset and the bytes skipped before it (Gap); the last
// chunk carries the exit when the session ends. sink is called from the
// attachment's own goroutine, one chunk at a time, with no lock held, so it
// may call any method of the client; a slow sink holds only its own
// session's output: the client grants the daemon wire.StreamWindow bytes
// past what the sink took, and the daemon's session drains into its ring
// meanwhile (a reattach then shows a gap). A daemon that ignores the window
// fails the attachment past wire.MaxStreamBuffer, and the client closes the
// connection, so the loss is reported, not silent.
//
// A second Attach of the same id replaces the first: the first sink gets
// nothing more, and its detach no longer does anything. The returned detach
// stops delivery at once (a chunk being delivered when it is called may
// still reach sink) and tells the daemon in the background; the session
// keeps running. When ctx ends first Attach returns its error, and an
// attach the daemon makes after that is undone.
//
// An attachment ends quietly with the connection (Done and Err say why);
// its sink gets what had arrived, then nothing. Offset says where the
// delivered output ends, the from of a reattach; a Link's Terminals
// re-attach from there on the next connection (reconnect.go).
func (t *terminals) Attach(ctx context.Context, id string, from int64, sink func(workspace.TermChunk)) (func(), error) {
	if err := t.acquire(ctx); err != nil {
		return nil, err
	}
	a := t.register(id, sink)

	// The call runs on its own goroutine, bounded by attachTimeout rather
	// than ctx: when ctx ends first, it still learns whether the daemon
	// attached, and undoes it. ops stays held until one side is done.
	type answer struct {
		r   termAttachResult
		err error
	}
	answers := make(chan answer) // unbuffered: a handoff either happens or is abandoned
	abandoned := make(chan struct{})
	t.wg.Add(1)
	go func() {
		defer t.wg.Done()
		callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), attachTimeout)
		defer cancel()
		var r termAttachResult
		err := t.c.conn.Call(callCtx, wire.MethodTermAttach, termAttachParams{ID: id, From: from}, &r)
		select {
		case answers <- answer{r, err}:
		case <-abandoned:
			defer t.release()
			t.undo(a, r, err)
		}
	}()

	var ans answer
	select {
	case ans = <-answers:
	case <-ctx.Done():
		close(abandoned)
		return nil, ctx.Err()
	}
	defer t.release()
	if ans.err != nil {
		t.forget(a)
		a.stop()
		return nil, ans.err
	}
	st, err := t.accept(ans.r.Channel)
	if err != nil {
		t.forget(a)
		a.stop()
		return nil, err
	}
	a.begin(st)
	t.wg.Add(1)
	go a.pump(st, ans.r.Start, ans.r.Gap)
	return func() { t.detach(a) }, nil
}

// accept takes the channel a term.attach answered with. One the
// connection cannot take is the daemon breaking the protocol (it streams
// where the client cannot read), so the client closes the connection.
func (t *terminals) accept(ch uint32) (*wire.Stream, error) {
	st, err := t.c.conn.AcceptStream(ch)
	if err == nil {
		return st, nil
	}
	if cause := t.c.conn.Err(); cause != nil {
		return nil, cause
	}
	perr := errProtocol(fmt.Sprintf("a term.attach answer with a channel it cannot be read on (%d)", ch))
	t.c.fail(fmt.Errorf("%w: %w", perr, err))
	return nil, perr
}

// undo ends what an abandoned term.attach left: the attachment leaves the
// registry and, when the daemon did attach, its channel is closed and the
// daemon told to detach. ops is held, so no later Attach of the id is
// registered meanwhile.
func (t *terminals) undo(a *attachment, r termAttachResult, callErr error) {
	t.forget(a)
	a.stop()
	if callErr != nil { // nothing attached, or the connection is gone
		return
	}
	st, err := t.accept(r.Channel)
	if err != nil {
		return // the connection is gone, or accept closed it
	}
	_ = st.Close() // Stream.Close never fails
	ctx, cancel := context.WithTimeout(context.Background(), tellTimeout)
	defer cancel()
	t.tellDetach(ctx, a.id)
}

// detach is an attachment's detach: delivery stops now, and the daemon is
// told in the background, unless a later Attach of the id took over (the
// daemon replaces the attachment then) or the session ended.
func (t *terminals) detach(a *attachment) {
	if !a.stop() {
		return
	}
	t.forget(a)
	t.wg.Add(1) // a's goroutine, or the Attach that returned it, still counts: never zero here
	go func() {
		defer t.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), detachTimeout)
		defer cancel()
		if err := t.acquire(ctx); err != nil {
			if t.c.conn.Err() == nil {
				t.c.fail(fmt.Errorf("remote: terminal %s: detach: %w", a.id, err))
			}
			return
		}
		defer t.release()
		if a.ended() || t.get(a.id) != nil {
			return
		}
		t.tellDetach(ctx, a.id)
	}()
}

// tellDetach sends term.detach for id. A failure while the connection is up
// leaves the daemon streaming to a channel the client dropped, so the
// client closes the connection, which F5.7 reports and reconnects after.
func (t *terminals) tellDetach(ctx context.Context, id string) {
	err := t.c.conn.Call(ctx, wire.MethodTermDetach, termIDParams{ID: id}, nil)
	if err != nil && !wire.IsOffline(err) {
		t.c.fail(fmt.Errorf("remote: terminal %s: term.detach: %w", id, err))
	}
}

// acquire takes ops, unless ctx ends or the connection goes first.
func (t *terminals) acquire(ctx context.Context) error {
	select {
	case t.ops <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-t.c.conn.Done():
		return t.c.conn.Err()
	}
}

func (t *terminals) release() { <-t.ops }

func (t *terminals) get(id string) *attachment {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.attached[id]
}

// register makes a the session's attachment, stopping the one it replaces.
func (t *terminals) register(id string, sink func(workspace.TermChunk)) *attachment {
	ctx, cancel := context.WithCancel(context.Background())
	a := &attachment{t: t, id: id, sink: sink, ctx: ctx, cancel: cancel, in: make(chan struct{}, 1)}
	t.mu.Lock()
	old := t.attached[id]
	t.attached[id] = a
	t.mu.Unlock()
	if old != nil {
		old.stop()
	}
	return a
}

// forget takes a out of the registry, if it is still the session's.
func (t *terminals) forget(a *attachment) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.attached[a.id] == a {
		delete(t.attached, a.id)
	}
}

// onExit takes a term.exit, on the connection's reader: it records the
// exit on the session's attachment, whose goroutine hands the sink every
// chunk that came before it (they are queued already: the daemon sends the
// exit after the output, and the reader takes frames in order), then the
// exit. It never blocks. A malformed one is the daemon breaking the
// protocol: the client closes the connection.
func (t *terminals) onExit(params json.RawMessage) {
	var e termExitParams
	if err := json.Unmarshal(params, &e); err != nil || e.ID == "" {
		t.c.fail(errProtocol("a malformed term.exit"))
		return
	}
	if a := t.get(e.ID); a != nil {
		a.exited(workspace.TermExit{Code: e.Code, Reason: e.Reason})
	}
}

// attachment is one Attach of a session: its channel and the goroutine
// (pump) that hands the channel's output to sink.
type attachment struct {
	t    *terminals
	id   string
	sink func(workspace.TermChunk)
	// ctx ends the pump's wait for output: on stop, or on the exit, after
	// which the pump takes what is queued and stops.
	ctx    context.Context
	cancel context.CancelFunc
	in     chan struct{} // cap 1: one Write at a time on the channel

	mu      sync.Mutex
	st      *wire.Stream        // once term.attach answered
	exit    *workspace.TermExit // term.exit arrived
	stopped bool                // detached, replaced, abandoned, or done
}

func (a *attachment) begin(st *wire.Stream) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.st = st
}

// stream is the channel input goes on, nil until Attach took it or once the
// attachment stopped.
func (a *attachment) stream() *wire.Stream {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stopped {
		return nil
	}
	return a.st
}

// stop ends delivery to sink; false when it had stopped already.
func (a *attachment) stop() bool {
	a.mu.Lock()
	first := !a.stopped
	a.stopped = true
	a.mu.Unlock()
	a.cancel()
	return first
}

func (a *attachment) exited(e workspace.TermExit) {
	a.mu.Lock()
	if a.exit == nil {
		a.exit = &e
	}
	a.mu.Unlock()
	a.cancel()
}

func (a *attachment) ended() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.exit != nil
}

// deliver hands c to sink unless the attachment stopped; false when it did.
// No lock is held while sink runs. Output (not the exit) is recorded as
// delivered up to end before sink runs, so whoever saw its bytes in the
// sink finds Offset past them: once deliver got here the chunk reaches the
// sink, whatever stops the attachment meanwhile.
func (a *attachment) deliver(c workspace.TermChunk, end int64) bool {
	a.mu.Lock()
	stopped := a.stopped
	a.mu.Unlock()
	if stopped {
		return false
	}
	if c.Exit == nil {
		a.t.noteDelivered(a.id, end)
	}
	a.sink(c)
	return true
}

// pump hands the channel's output to sink until the attachment stops, the
// session exits (then the exit is the last chunk) or the channel fails. The
// daemon's answer says where the stream starts (start) and how many bytes
// before it from the asked offset are gone (gap); a chunk whose offset
// jumps past the last one reports the skipped bytes as its Gap too.
func (a *attachment) pump(st *wire.Stream, start, gap int64) {
	defer a.t.wg.Done()
	defer func() { _ = st.Close() }() // Stream.Close never fails
	next := start - gap               // where the caller asked to start
	var err error
	for {
		var ch wire.Chunk
		// Once ctx ended Recv still hands over what is queued, then fails.
		if ch, err = st.Recv(a.ctx); err != nil {
			break
		}
		off := int64(ch.Offset) // #nosec G115 -- the daemon's offsets come from an int64 stream position
		end := max(next, off+int64(len(ch.Data)))
		if !a.deliver(workspace.TermChunk{Offset: off, Data: ch.Data, Gap: max(off-next, 0)}, end) {
			return
		}
		// The sink has handed the bytes on: grant them back to the daemon
		// (wire credits). Recv's own count, so it never fails.
		_ = st.Consumed(len(ch.Data))
		next = end
	}
	a.mu.Lock()
	exit, stopped := a.exit, a.stopped
	a.mu.Unlock()
	if stopped {
		return
	}
	defer a.stop() // a later detach has nothing to do
	a.t.forget(a)
	if exit != nil {
		a.t.forgetDelivered(a.id)
		off := max(next, start)
		a.deliver(workspace.TermChunk{Offset: off, Gap: off - next, Exit: exit}, off)
		return
	}
	if a.t.c.conn.Err() == nil { // the channel failed, not the connection (an overflow)
		a.t.c.fail(fmt.Errorf("remote: terminal %s: output: %w", a.id, err))
	}
}
