package remote

// Reconnect and offline input (docs/arch/002-remote-workspace.md, C6
// *Reconnect* and *Offline input*; FR-3, FR-5, FR-16, FR-21, NFR-8).
//
// A Link is one server's workspace.Host across connections. Each connection
// is a Client from Dial; when it dies the Link publishes
// reconnecting{attempt, next} and dials again after a backoff of 1 s × 2 up
// to 30 s, ±20 % jitter, without limit until Stop. RetryNow dials at once.
// Once a dial attached, every terminal stream the Link had is re-attached
// from the offset after the last byte its sink was handed, so the output
// printed meanwhile shows once, in order (the daemon's ring holds it), and
// only then is the Link connected again.
//
// Nothing is queued while the link is down (session persistence: the
// sessions live on the server, the client holds no input): Terminals.Write
// returns remote.offline and the bytes are dropped, and every other call
// that needs the server returns remote.offline too.
//
// The clock and the jitter source are injected (LinkOptions), so tests
// drive the delays without sleeping.

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// The reconnect backoff (arch C6 *Reconnect*).
const (
	BackoffFirst  = time.Second      // the delay before the first attempt
	BackoffMax    = 30 * time.Second // the delay stops doubling here
	BackoffJitter = 0.2              // each delay is moved by up to ±20 %
)

// Backoff is the delay before reconnect attempt (1 for the first), with r a
// jitter draw in [0, 1): 0 shortens the delay by BackoffJitter, 0.5 leaves
// it, and values toward 1 lengthen it by up to BackoffJitter.
func Backoff(attempt int, r float64) time.Duration {
	d := BackoffFirst
	for i := 1; i < attempt && d < BackoffMax; i++ {
		d *= 2
	}
	d = min(d, BackoffMax)
	r = min(max(r, 0), 1)
	return time.Duration(float64(d) * (1 + BackoffJitter*(2*r-1)))
}

// LinkOptions configure Keep: Dial's options, used for every connection,
// and the jitter source. Publish is handed every state of every connection
// and of the reconnects between them, in order, from one goroutine at a
// time.
type LinkOptions struct {
	ConnectOptions
	// Jitter draws a number in [0, 1) for each backoff; nil is
	// math/rand/v2's Float64.
	Jitter func() float64
}

// Link is a server's workspace.Host that outlives its connections.
type Link struct {
	opts   LinkOptions
	clock  Clock
	ctx    context.Context // ends with Close; every connection's dial runs under it
	cancel context.CancelFunc
	terms  *linkTerminals
	chats  *linkChats
	ctl    chan struct{} // cap 1: Stop or RetryNow changed the flags below
	done   chan struct{} // closed when the reconnect loop has ended

	pubMu sync.Mutex // held across each publish, so states go out in order

	mu         sync.Mutex
	cl         *Client // the connection, nil while the link is not connected
	st         State   // the last state published
	platform   Platform
	stopped    bool               // Stop: no more attempts until RetryNow
	retry      bool               // RetryNow: dial at once
	dialCancel context.CancelFunc // ends the dial in progress, for Stop
	closed     bool
	hello      *wire.ServerHello // the connection's daemon, to tell a restart (upgrade.go)
	upgrade    *UpgradeNeeded    // the open upgrade question: the link stopped on it
	accepted   *UpgradeAsk       // AnswerUpgrade's yes, for the dials until one connects
	// attachTerm, when set, is what reattach calls instead of the
	// connection's term.attach (tests inject failures with it).
	attachTerm func(ctx context.Context, cl *Client, id string, from int64, sink func(workspace.TermChunk)) (func(), error)
}

// Keep connects to a server and keeps it connected: Dial, then a Link that
// reconnects whenever the connection dies. ctx bounds the Link's whole
// life, as Close does. When the first connect fails Keep returns its error
// (StateOffline was published with it) and there is no Link: a server that
// was never reached is not retried on its own.
func Keep(ctx context.Context, opts LinkOptions) (*Link, error) {
	if opts.Clock == nil {
		opts.Clock = RealClock{}
	}
	if opts.Jitter == nil {
		opts.Jitter = rand.Float64 // #nosec G404 -- jitter spreads reconnects, it guards nothing
	}
	l := &Link{opts: opts, clock: opts.Clock, ctl: make(chan struct{}, 1), done: make(chan struct{})}
	l.ctx, l.cancel = context.WithCancel(ctx)
	l.terms = &linkTerminals{l: l, attached: map[string]*linkAttachment{}}
	l.chats = &linkChats{l: l, attached: map[*linkChat]struct{}{}}
	l.st = State{State: StateConnecting, LastContact: opts.LastContact}
	l.platform = opts.Platform
	// A yes given before the Link existed (the desktop answers a first
	// connect's question with a new Keep) is the first dial's: dial reads
	// the answer from accepted, which is cleared once a dial connects.
	l.accepted, l.opts.Upgrade = opts.Upgrade, nil

	cl, err := l.dial(true)
	if err != nil {
		l.cancel()
		close(l.done)
		return nil, err
	}
	l.mu.Lock()
	l.cl = cl
	l.hello = cl.hello
	l.mu.Unlock()
	go l.loop(cl)
	return l, nil
}

// Server is the server's id.
func (l *Link) Server() string { return l.opts.Server }

// State is the link's state as last published.
func (l *Link) State() State {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.st
}

// RetryNow dials at once: while reconnecting it cuts the wait short, and
// after Stop it starts reconnecting again from the first attempt. While
// connected, or during a dial, it does nothing.
func (l *Link) RetryNow() {
	l.mu.Lock()
	if l.closed || l.cl != nil || l.dialCancel != nil {
		l.mu.Unlock()
		return
	}
	l.stopped, l.retry = false, true
	l.mu.Unlock()
	l.poke()
}

// Stop ends the reconnecting: a dial in progress is abandoned, the link
// goes offline and makes no more attempts until RetryNow. While connected
// it does nothing.
func (l *Link) Stop() {
	l.mu.Lock()
	if l.closed || l.cl != nil {
		l.mu.Unlock()
		return
	}
	l.stopped, l.retry = true, false
	cancel := l.dialCancel
	l.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	l.poke()
}

// Close hangs the link up for good: the connection is closed and nothing
// more is attempted or published. It returns what closing the connection
// returned.
func (l *Link) Close() error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		<-l.done
		return nil
	}
	l.closed = true
	cl := l.cl
	l.mu.Unlock()
	l.cancel()
	var err error
	if cl != nil {
		err = closeErr(cl.Close())
	}
	<-l.done
	return err
}

func (l *Link) poke() {
	select {
	case l.ctl <- struct{}{}:
	default:
	}
}

// client is the connection, or remote.offline while there is none.
func (l *Link) client() (*Client, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cl == nil || l.cl.conn.Err() != nil {
		return nil, l.offlineLocked()
	}
	return l.cl, nil
}

// offlineLocked is remote.offline {server, state, since}: the server, the
// link's state, and since when it was offline or last heard from, when
// known.
func (l *Link) offlineLocked() error {
	state := l.st.State
	if l.closed {
		state = StateOffline
	}
	return l.offlineLockedAs(state)
}

// offlineLockedAs is offlineLocked naming state.
func (l *Link) offlineLockedAs(state string) error {
	kv := []string{"server", l.opts.Server, "state", state}
	since := l.st.Since
	if since.IsZero() {
		since = l.st.LastContact
	}
	if !since.IsZero() {
		kv = append(kv, "since", stamp(since))
	}
	return workspace.NewCoded("remote.offline", fmt.Sprintf("remote: server %s is not connected (%s)", l.opts.Server, state), kv...)
}

// publish records s as the link's state, its LastContact carried over when
// s has none, and hands it to Publish.
func (l *Link) publish(s State) {
	l.pubMu.Lock()
	defer l.pubMu.Unlock()
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	if s.LastContact.IsZero() {
		s.LastContact = l.st.LastContact
	}
	l.st = s
	l.mu.Unlock()
	if l.opts.Publish != nil {
		l.opts.Publish(s)
	}
}

// dial runs one connect. The first one publishes every state Dial does;
// a reconnect's publishes only its connecting steps (a prompt must reach
// the person), the Link deciding what follows: connected once the streams
// are re-attached, or the next reconnecting.
func (l *Link) dial(first bool) (*Client, error) {
	ctx, cancel := context.WithCancel(l.ctx)
	l.mu.Lock()
	if l.stopped || l.closed {
		l.mu.Unlock()
		cancel()
		return nil, l.ctx.Err()
	}
	l.dialCancel = cancel
	opts := l.opts.ConnectOptions
	opts.Platform = l.platform
	opts.LastContact = l.st.LastContact
	opts.Upgrade = l.accepted
	l.mu.Unlock()
	opts.Publish = func(s State) {
		if first || s.State == StateConnecting {
			l.publish(s)
		}
	}
	cl, err := Dial(ctx, opts)
	l.mu.Lock()
	l.dialCancel = nil
	if cl != nil && cl.hello != nil && cl.hello.OS != "" && cl.hello.Arch != "" {
		l.platform = Platform{cl.hello.OS, cl.hello.Arch}
	}
	if cl != nil {
		l.accepted = nil // answered: a later mismatch asks again
	}
	l.mu.Unlock()
	if err != nil {
		cancel()
		return nil, err
	}
	context.AfterFunc(ctx, func() { _ = cl.Close() }) // Stop or Close during the re-attach
	go func() { <-cl.Done(); cancel() }()
	return cl, nil
}

// loop watches the connection and reconnects after it dies, until Close.
func (l *Link) loop(cl *Client) {
	defer close(l.done)
	for {
		select {
		case <-cl.Done():
		case <-l.ctx.Done():
			_ = cl.Close() // Close reports its own
			cl.wait()
			return
		}
		cl.wait() // its sinks have what it delivered: the offsets are final
		l.mu.Lock()
		if l.cl == cl {
			l.cl = nil
		}
		l.st.LastContact = l.clock.Now() // it was heard until it hung up
		l.mu.Unlock()
		if cl = l.reconnect(); cl == nil {
			return
		}
	}
}

// wakeup is why a reconnect wait ended.
type wakeup int

const (
	wakeDial wakeup = iota // the delay passed, or RetryNow
	wakeStop               // Stop
	wakeQuit               // Close
)

// reconnect dials with backoff until a connection is attached and its
// streams re-attached, which it returns, or until Close (nil).
func (l *Link) reconnect() *Client {
	attempt := 0
	for {
		attempt++
		why := l.backoff(attempt)
		if why == wakeStop {
			why = l.offline()
			attempt = 0 // RetryNow starts over
		}
		if why == wakeQuit {
			return nil
		}
		cl, err := l.dial(false)
		if err != nil {
			l.noteUpgrade(err) // the upgrade question stops the link until answered
			continue
		}
		if !l.reattach(cl) {
			_ = cl.Close() // the connection is going, or Stop or Close ended it
			cl.wait()
			continue
		}
		return cl
	}
}

// backoff publishes reconnecting{attempt, next} and waits for the delay, a
// RetryNow, a Stop or Close.
func (l *Link) backoff(attempt int) wakeup {
	if why, ok := l.flags(); ok {
		return why
	}
	d := Backoff(attempt, l.opts.Jitter())
	due := make(chan struct{}, 1) // this wait's own: a stale timer wakes nothing
	timer := l.clock.AfterFunc(d, func() { due <- struct{}{} })
	defer timer.Stop()
	l.publish(State{State: StateReconnecting, Attempt: attempt, Next: l.clock.Now().Add(d)})
	for {
		select {
		case <-due:
			return wakeDial
		case <-l.ctl:
			if why, ok := l.flags(); ok {
				return why
			}
		case <-l.ctx.Done():
			return wakeQuit
		}
	}
}

// flags reads what Stop, RetryNow and Close asked for, taking a RetryNow.
func (l *Link) flags() (wakeup, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case l.closed || l.ctx.Err() != nil:
		return wakeQuit, true
	case l.stopped:
		return wakeStop, true
	case l.retry:
		l.retry = false
		return wakeDial, true
	}
	return 0, false
}

// offline publishes StateOffline after a Stop and waits for RetryNow or
// Close; no timer runs meanwhile.
func (l *Link) offline() wakeup {
	l.mu.Lock()
	st, asking := l.askStateLocked()
	if !asking {
		st = State{State: StateOffline, Since: l.clock.Now(), Err: l.offlineLockedAs(StateOffline)}
	}
	l.mu.Unlock()
	l.publish(st)
	for {
		if why, ok := l.flags(); ok && why != wakeStop {
			return why
		}
		select {
		case <-l.ctl:
		case <-l.ctx.Done():
			return wakeQuit
		}
	}
}

// reattach re-attaches every stream the link had to cl, each from the
// offset after the last byte its sink was handed (FR-16), then makes cl the
// link's connection and publishes connected. A session that is gone from
// the server ends its stream with an exit chunk; when the daemon is not the
// one the link last had (a new boot id, pid or start time: FR-20) every
// stream ends so, saying the server or the daemon restarted. false when the
// connection went meanwhile, or Stop or Close came.
func (l *Link) reattach(cl *Client) bool {
	t := l.terms
	var gone []goneStream
	defer func() { // after t.mu is released: a sink may call the Link
		for _, g := range gone {
			g.a.ended(g.at, g.reason)
		}
	}()
	l.mu.Lock()
	restarted := restartReason(l.hello, cl.hello)
	attach := l.attachTerm
	l.mu.Unlock()
	if attach == nil {
		attach = func(ctx context.Context, cl *Client, id string, from int64, sink func(workspace.TermChunk)) (func(), error) {
			return cl.terms.Attach(ctx, id, from, sink)
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, a := range t.attached {
		from, ok := a.resumeFrom()
		if !ok {
			continue // detached or ended meanwhile
		}
		if restarted != "" {
			// Its session died with the daemon: session ids are never
			// reused, so there is nothing to re-attach to.
			delete(t.attached, a.id)
			gone = append(gone, goneStream{a, from, restarted})
			continue
		}
		ctx, cancel := context.WithTimeout(l.ctx, attachTimeout)
		detach, err := attach(ctx, cl, a.id, from, a.deliver)
		cancel()
		if err != nil {
			if !sessionEnded(err) {
				// Unanswered, the connection or the link going, or a
				// failure that says nothing about the session: the stream
				// stays, and the link tries the whole re-attach again.
				return false
			}
			// The server no longer holds the session: it ended while the
			// link was down and its output and exit went elsewhere or were
			// let go (the daemon keeps an ended session for its attach).
			// Its stream ends here.
			delete(t.attached, a.id)
			gone = append(gone, goneStream{a, from, "exited"})
			continue
		}
		a.setDetach(detach)
	}
	if !l.chats.reattach(l.ctx, cl, restarted != "") { // chats resume after their last ack
		return false
	}
	l.mu.Lock()
	if l.closed || l.stopped || cl.conn.Err() != nil {
		l.mu.Unlock()
		return false
	}
	l.cl = cl
	l.hello = cl.hello
	l.retry = false // a RetryNow during the re-attach is answered
	l.mu.Unlock()
	l.publish(State{State: StateConnected, LastContact: l.clock.Now()})
	return true
}

// goneStream is a stream whose session the server no longer has, the
// offset it had reached, and why it ended (a TermExit Reason).
type goneStream struct {
	a      *linkAttachment
	at     int64
	reason string
}

// unanswered reports whether a failed attach says nothing about the
// session: the call timed out or was cancelled, not answered.
func unanswered(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}

// sessionEnded reports whether a failed attach is the daemon saying it no
// longer holds the session (remote.session_ended), the only answer that ends
// a stream on a re-attach.
func sessionEnded(err error) bool {
	code, _ := workspace.CodeOf(err)
	return code == "remote.session_ended"
}

// Info is the server's host.info, or remote.offline.
func (l *Link) Info(ctx context.Context) (workspace.HostInfo, error) {
	cl, err := l.client()
	if err != nil {
		return workspace.HostInfo{}, err
	}
	return cl.Info(ctx)
}

// Client is the connection of the moment, or remote.offline while there is
// none: what the desktop's router calls for files, git and search, which the
// Link does not forward itself (a call in flight when the connection goes
// fails; the next one finds the new connection).
func (l *Link) Client() (*Client, error) { return l.client() }

func (l *Link) Files() workspace.Files   { return unfilled{"files"} }                 // F6.1
func (l *Link) Git() workspace.Git       { return unfilled{"git"} }                   // F6.1
func (l *Link) Search() workspace.Search { return unfilled{"search"} }                // F6.1
func (l *Link) Orch() workspace.Orch     { return linkOrch{unfilled{"orch"}, l} }     // F7.1.T2 HTTP
func (l *Link) Agents() workspace.Agents { return linkAgents{unfilled{"agents"}, l} } // F8.1.T1

// Terminals runs shells on the server; their attachments survive
// reconnects.
func (l *Link) Terminals() workspace.Terminals { return l.terms }

// linkTerminals is a Link's workspace.Terminals: each call goes to the
// connection of the moment, and the attachments are kept here to be
// re-attached on the next one.
type linkTerminals struct {
	l *Link

	// mu is held by Attach and by a re-attach, so a stream is never
	// attached twice on one connection, nor missed by a re-attach.
	mu       sync.Mutex
	attached map[string]*linkAttachment // by session id
}

// Open starts a session on the server, or returns remote.offline.
func (t *linkTerminals) Open(ctx context.Context, dir string, argv []string, size workspace.Size) (string, error) {
	cl, err := t.l.client()
	if err != nil {
		return "", err
	}
	return cl.terms.Open(ctx, dir, argv, size)
}

// Write sends input to the session. While the link is not connected it
// returns remote.offline and the bytes are dropped (FR-21): nothing is
// queued to be sent later.
func (t *linkTerminals) Write(ctx context.Context, id string, data []byte) error {
	cl, err := t.l.client()
	if err != nil {
		return err
	}
	return cl.terms.Write(ctx, id, data)
}

// Resize changes the session's grid, or returns remote.offline.
func (t *linkTerminals) Resize(ctx context.Context, id string, size workspace.Size) error {
	cl, err := t.l.client()
	if err != nil {
		return err
	}
	return cl.terms.Resize(ctx, id, size)
}

// Close hangs the session up, or returns remote.offline.
func (t *linkTerminals) Close(ctx context.Context, id string) error {
	cl, err := t.l.client()
	if err != nil {
		return err
	}
	return cl.terms.Close(ctx, id)
}

// Attach is the Client's Attach, kept across reconnects: when the link
// comes back the stream resumes from the offset after the last byte sink
// was handed, so no byte is repeated and none skipped but what the server
// no longer holds (a Gap). While the link is not connected it returns
// remote.offline. The returned detach stops the stream for good.
func (t *linkTerminals) Attach(ctx context.Context, id string, from int64, sink func(workspace.TermChunk)) (func(), error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	cl, err := t.l.client()
	if err != nil {
		return nil, err
	}
	a := &linkAttachment{t: t, id: id, sink: sink, next: max(from, 0)}
	old := t.attached[id]
	t.attached[id] = a
	if old != nil {
		old.stop()
	}
	detach, err := cl.terms.Attach(ctx, id, from, a.deliver)
	if err != nil {
		if t.attached[id] == a {
			delete(t.attached, id)
		}
		a.stop()
		return nil, err
	}
	a.setDetach(detach)
	return func() { t.detach(a) }, nil
}

// detach stops a for good and detaches it from the connection it is on.
func (t *linkTerminals) detach(a *linkAttachment) {
	if !a.stop() {
		return
	}
	t.forget(a)
	if d := a.takeDetach(); d != nil {
		d()
	}
}

// forget takes a out of the registry, if it is still the session's. It
// may wait for an Attach or a re-attach in progress, neither of which
// waits on a sink.
func (t *linkTerminals) forget(a *linkAttachment) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.attached[a.id] == a {
		delete(t.attached, a.id)
	}
}

// linkAttachment is one Attach through a Link: its sink and where its
// stream resumes.
type linkAttachment struct {
	t    *linkTerminals
	id   string
	sink func(workspace.TermChunk)

	mu      sync.Mutex
	next    int64  // the offset after the last byte handed to sink
	detach  func() // the connection's detach of it
	stopped bool   // detached, replaced, or ended
}

// deliver hands c to sink, unless the attachment stopped, and records where
// the stream resumes. The connection's attachment calls it from its own
// goroutine, one chunk at a time, and a Link waits for that goroutine to
// end before re-attaching, so chunks of two connections never interleave.
func (a *linkAttachment) deliver(c workspace.TermChunk) {
	a.mu.Lock()
	if a.stopped {
		a.mu.Unlock()
		return
	}
	a.next = max(a.next, c.Offset+int64(len(c.Data)))
	if c.Exit != nil {
		a.stopped = true
		a.detach = nil
	}
	a.mu.Unlock()
	a.sink(c)
	if c.Exit != nil {
		a.t.forget(a)
	}
}

// resumeFrom is where a re-attach resumes; false once a stopped.
func (a *linkAttachment) resumeFrom() (int64, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.next, !a.stopped
}

func (a *linkAttachment) setDetach(d func()) {
	a.mu.Lock()
	stopped := a.stopped
	if !stopped {
		a.detach = d
	}
	a.mu.Unlock()
	if stopped {
		d() // detached while attaching: undo it on the connection
	}
}

func (a *linkAttachment) takeDetach() func() {
	a.mu.Lock()
	defer a.mu.Unlock()
	d := a.detach
	a.detach = nil
	return d
}

// stop ends delivery to sink; false when it had stopped already.
func (a *linkAttachment) stop() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	first := !a.stopped
	a.stopped = true
	return first
}
