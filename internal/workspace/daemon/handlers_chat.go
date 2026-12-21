package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/chat"
	"github.com/Guria-Studio/orch/internal/show"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/stream"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// Agents on the server (arch 002, C11; F8.1). agents.open starts an agent
// through the local host's Agents, which admits the folder over the folder
// registry first (files.not_added, and nothing starts, for one no client
// synced, D20) and runs it with the login environment (hostOptions). The
// conversation is a registry session of kind "chat": sessions.list shows it,
// and it lives until chat.close, sessions.end or the daemon's end, whoever is
// attached, or until its agent ends on its own (#819). Then, as a terminal
// whose command exited, it is no longer live (sessions.list leaves it out,
// the idle exit does not count it): its log ends with an "ended" event and
// its attachments close after delivering it, and it stays attachable until
// chat.close or sessions.end lets it go (chatEnded). Ids on the wire are the
// registry's, never the local host's own.
//
// Every event of a conversation goes into its stream.Log (D17, F8.2.T3),
// attached or not: a detach or a dropped link never ends a chat, and a
// permission request waits in Session.ask until someone answers it with
// chat.answer; nothing is answered on the person's behalf. chat.attach
// {id, from} answers a Bulk DATA channel carrying, one JSON-encoded
// workspace.ChatChunk per line: the log from sequence from (a gap event first
// when the cap dropped some of it), then the session's state and its pending
// permission requests (Seq 0: they are not in the log, so never acked), then
// the live events, batched 50 ms or 64 KiB (stream.AgentBatch) on the
// daemon's chatClock. A batch holds whole lines, but the wire cuts it into
// DATA frames of wire.MaxDataChunk, so the client joins a line that spans
// frames. chat.ack {id, upTo}
// frees the log up to upTo: the client has shown those events. The client
// ends an attachment by closing the channel (or its connection); the
// conversation's end closes every channel on it.

type agentsOpenParams struct {
	Dir    string `json:"dir"`
	Spec   string `json:"spec"`
	Resume string `json:"resume,omitempty"`
	// Trusted is the folder's own command the person allowed for this agent
	// on the Mac; the folder's command starts only when it is exactly this
	// (local.RequireTrusted), else agent.untrusted_command.
	Trusted []string `json:"trusted,omitempty"`
}

type agentsDirParams struct {
	Dir string `json:"dir"`
}

type chatSendBlocksParams struct {
	ID     string                  `json:"id"`
	Blocks []workspace.PromptBlock `json:"blocks"`
}

type chatIDParams struct {
	ID string `json:"id"`
}

type chatSendParams struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type chatAttachParams struct {
	ID   string `json:"id"`
	From int64  `json:"from"`
}

type chatAttachResult struct {
	Channel uint32 `json:"channel"`
}

type chatAckParams struct {
	ID   string `json:"id"`
	UpTo int64  `json:"upTo"`
}

type chatAnswerParams struct {
	ID         string `json:"id"`
	Permission string `json:"permission"`
	Option     string `json:"option"`
}

type chatSetOptionParams struct {
	ID       string `json:"id"`
	Category string `json:"category"`
	Value    string `json:"value"`
}

type chatSetModeParams struct {
	ID   string `json:"id"`
	Mode string `json:"mode"`
}

func (c *conn) chatHandlers() map[string]wire.Handler {
	return map[string]wire.Handler{
		wire.MethodAgentsIDs:      c.agentsIDs,
		wire.MethodAgentsList:     c.agentsList,
		wire.MethodAgentsOpen:     c.agentsOpen,
		wire.MethodChatSend:       c.chatSend,
		wire.MethodChatSendBlocks: c.chatSendBlocks,
		wire.MethodChatClose:      c.chatClose,
		wire.MethodChatAttach:     c.chatAttach,
		wire.MethodChatAck:        c.chatAck,
		wire.MethodChatAnswer:     c.chatAnswer,
		wire.MethodChatSetOption:  c.chatSetOption,
		wire.MethodChatSetMode:    c.chatSetMode,
		wire.MethodChatCancel:     c.chatCancel,
		wire.MethodChatState:      c.chatState,
	}
}

func (c *conn) agents() workspace.Agents { return c.d.host.Agents() }

func errNoChat(id string) error {
	return &wire.Error{Code: wire.CodeInvalidParams, Message: "no chat session " + id}
}

// chatOf is the local Agents id behind chat session id.
func (d *Daemon) chatOf(id string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	local, ok := d.chats[id]
	if !ok {
		return "", errNoChat(id)
	}
	return local, nil
}

// agentsOpen is agents.open {dir, spec, resume, trusted} → Opened, whose ID is the
// new session's. The agent starts outside d.mu (it may take minutes); a
// Close that came meanwhile ends it again.
func (c *conn) agentsOpen(ctx context.Context, params json.RawMessage) (any, error) {
	var p agentsOpenParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	d := c.d
	d.mu.Lock()
	closing := d.closing
	d.mu.Unlock()
	if closing {
		return nil, errShuttingDown
	}
	cl := newChatLog()
	// A folder's own agent command starts only as the Mac allowed it
	// (local.RequireTrusted, the host's Approve).
	ctx = workspace.WithTrustedCommand(ctx, p.Trusted)
	d.mu.Lock()
	d.chatsOpening++
	d.mu.Unlock()
	opened, err := c.openLogged(ctx, p, cl)
	if err == nil && d.beforeChatRegister != nil {
		d.beforeChatRegister(opened.ID)
	}
	title, _ := acp.SplitSpec(p.Spec)
	d.mu.Lock()
	defer d.mu.Unlock()
	// An agent that ended before its session is registered below was told
	// to chatEnded, which found no session for it (#819).
	_, endedEarly := d.endedEarly[opened.ID]
	d.chatsOpening--
	if d.chatsOpening == 0 {
		clear(d.endedEarly)
	} else {
		delete(d.endedEarly, opened.ID)
	}
	if err != nil {
		return nil, err
	}
	if d.closing {
		_ = c.agents().Close(context.WithoutCancel(ctx), opened.ID)
		return nil, errShuttingDown
	}
	id, err := d.sessions.Register(Entry{Session: workspace.Session{
		Kind:    "chat",
		Title:   title,
		Dir:     p.Dir,
		Started: time.Now().UTC().Format(time.RFC3339),
	}})
	if err != nil {
		if cerr := c.agents().Close(context.WithoutCancel(ctx), opened.ID); cerr != nil {
			err = errors.Join(err, fmt.Errorf("daemon: the unregistered chat did not close: %w", cerr))
		}
		return nil, err
	}
	d.chats[id] = opened.ID
	d.chatLogs[id] = cl
	if endedEarly {
		d.markChatEnded(id)
	}
	opened.ID = id
	return opened, nil
}

// chatEnded is the local host's word that the agent behind local
// conversation lid ended on its own (#819; local.Options.OnChatEnd), after
// the conversation's last event, "ended", went into its log. As termExited
// for a terminal: the session is no longer live, and stays in the registry
// with its log until chat.close or sessions.end lets it go.
func (d *Daemon) chatEnded(lid string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for id, l := range d.chats {
		if l == lid {
			d.markChatEnded(id)
			return
		}
	}
	if d.chatsOpening > 0 { // its agents.open has not registered it yet
		d.endedEarly[lid] = struct{}{}
	}
}

// markChatEnded ends chat session id whose agent is gone: sessions.list
// leaves it out and the idle exit no longer counts it, chat.send and the
// other calls are refused (the local host no longer holds it), and every
// attachment delivers the log to its end, "ended" last, then closes; a late
// chat.attach still gets the log. Called with d.mu held.
func (d *Daemon) markChatEnded(id string) {
	if cl := d.chatLogs[id]; cl != nil {
		cl.end()
	}
	d.sessions.Ended(id)
}

// attachedOpener is an Agents that attaches a sink before the agent starts
// (local.Chats.OpenAttached), so the log gets the events of the start too.
type attachedOpener interface {
	OpenAttached(ctx context.Context, dir, spec, resume string, sink func(workspace.ChatChunk)) (workspace.Opened, error)
}

// openLogged starts the agent with every event of its conversation going
// into cl, from its start when the host can (attachedOpener), else from
// right after it.
func (c *conn) openLogged(ctx context.Context, p agentsOpenParams, cl *chatLog) (workspace.Opened, error) {
	sink := func(ch workspace.ChatChunk) { cl.add(ch.Event, c.d.logf) }
	agents := c.agents()
	if ao, ok := agents.(attachedOpener); ok {
		return ao.OpenAttached(ctx, p.Dir, p.Spec, p.Resume, sink)
	}
	opened, err := agents.Open(ctx, p.Dir, p.Spec, p.Resume)
	if err != nil {
		return workspace.Opened{}, err
	}
	// The attachment ends with the conversation.
	if _, err := agents.Attach(ctx, opened.ID, 0, sink); err != nil {
		if cerr := agents.Close(context.WithoutCancel(ctx), opened.ID); cerr != nil {
			err = errors.Join(err, cerr)
		}
		return workspace.Opened{}, err
	}
	return opened, nil
}

// chatSend is chat.send {id, text}: a turn starts; its events come on the
// attachments.
func (c *conn) chatSend(ctx context.Context, params json.RawMessage) (any, error) {
	var p chatSendParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	lid, err := c.d.chatOf(p.ID)
	if err != nil {
		return nil, err
	}
	if err := c.agents().Send(ctx, lid, p.Text); err != nil {
		if errors.Is(err, local.ErrNoChat) {
			return nil, errNoChat(p.ID)
		}
		return nil, err
	}
	return nil, nil
}

// agentsIDs is agents.ids {dir} → the agent ids dir can start, its
// config.yaml's first. The local host admits dir before reading anything
// (D20): files.not_added for a folder no client synced.
func (c *conn) agentsIDs(ctx context.Context, params json.RawMessage) (any, error) {
	var p agentsDirParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	return c.agents().IDs(ctx, p.Dir)
}

// agentsList is agents.list {dir} → AgentInfo[], admitted like agents.ids.
func (c *conn) agentsList(ctx context.Context, params json.RawMessage) (any, error) {
	var p agentsDirParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	return c.agents().List(ctx, p.Dir)
}

// chatSendBlocks is chat.sendBlocks {id, blocks}: chat.send with mentions
// and images. Mentions resolve here, inside the conversation's folder; one
// leaving it is refused and nothing reaches the agent.
func (c *conn) chatSendBlocks(ctx context.Context, params json.RawMessage) (any, error) {
	var p chatSendBlocksParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	lid, err := c.d.chatOf(p.ID)
	if err != nil {
		return nil, err
	}
	if err := c.agents().SendBlocks(ctx, lid, p.Blocks); err != nil {
		if errors.Is(err, local.ErrNoChat) {
			return nil, errNoChat(p.ID)
		}
		return nil, err
	}
	return nil, nil
}

// chatClose is chat.close {id}: the agent is stopped (it answers once the
// process has ended) and the session leaves the registry.
func (c *conn) chatClose(ctx context.Context, params json.RawMessage) (any, error) {
	var p chatIDParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	return nil, c.d.endChat(ctx, p.ID)
}

// endChat stops chat session id's agent, closes the channels attached to
// it and takes it out of the registry. The agent's exit error, if any, is
// returned; the session goes either way, since its process is gone.
func (d *Daemon) endChat(ctx context.Context, id string) error {
	lid, err := d.chatOf(id)
	if err != nil {
		return err
	}
	cerr := d.host.Agents().Close(ctx, lid)
	if errors.Is(cerr, local.ErrNoChat) {
		cerr = nil
	}
	d.mu.Lock()
	delete(d.chats, id)
	delete(d.chatLogs, id)
	streams := d.chatStreams[id]
	delete(d.chatStreams, id)
	onForget := d.onForget
	d.mu.Unlock()
	for st := range streams {
		_ = st.Close() // Stream.Close never fails; its reader detaches
	}
	if _, ok := d.sessions.End(id); ok && onForget != nil {
		onForget(id)
	}
	return cerr
}

// chatAttach is chat.attach {id, from} → {channel}: the log from from, the
// state and the pending permissions, then the live events (see the top of
// the file).
func (c *conn) chatAttach(ctx context.Context, params json.RawMessage) (any, error) {
	var p chatAttachParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	d := c.d
	lid, cl, err := d.chatLogOf(p.ID)
	if err != nil {
		return nil, err
	}
	st, err := c.w.OpenStream()
	if err != nil {
		return nil, err
	}
	st.SetPriority(wire.Bulk)
	d.mu.Lock()
	if _, live := d.chats[p.ID]; !live { // ended meanwhile
		d.mu.Unlock()
		_ = st.Close() // Stream.Close never fails
		return nil, errNoChat(p.ID)
	}
	if d.chatStreams[p.ID] == nil {
		d.chatStreams[p.ID] = map[*wire.Stream]struct{}{}
	}
	d.chatStreams[p.ID][st] = struct{}{}
	clock := d.chatClock
	d.mu.Unlock()
	if clock == nil {
		clock = stream.RealClock{}
	}
	wake, unsubscribe := cl.subscribe()
	done := make(chan struct{})
	agents := c.agents()
	state := func() (chat.State, error) { return agents.State(context.Background(), lid) }
	go func() { // #nosec G118 -- the stream outlives the request that opened it
		for { // the client sends nothing on it: Recv fails once it is closed or the connection is gone
			if _, err := st.Recv(context.Background()); err != nil {
				break
			}
		}
		close(done)
		_ = st.Close() // a Send blocked on credit returns
		unsubscribe()
		d.mu.Lock()
		if m := d.chatStreams[p.ID]; m != nil {
			delete(m, st)
		}
		d.mu.Unlock()
	}()
	go func() {
		if err := deliverChat(st, cl, p.From, state, wake, done, clock); err != nil && !errors.Is(err, wire.ErrStreamClosed) {
			d.logf("chat %s: attachment ended: %v", p.ID, err)
		}
		_ = st.Close()
	}()
	return chatAttachResult{Channel: st.ID()}, nil
}

// chatLogOf is the local Agents id behind chat session id and its log.
func (d *Daemon) chatLogOf(id string) (string, *chatLog, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	lid, ok := d.chats[id]
	cl := d.chatLogs[id]
	if !ok || cl == nil {
		return "", nil, errNoChat(id)
	}
	return lid, cl, nil
}

// chatAck is chat.ack {id, upTo}: the client has shown the events up to
// upTo, so the log lets them go. An ack beyond the last event is refused.
func (c *conn) chatAck(_ context.Context, params json.RawMessage) (any, error) {
	var p chatAckParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	_, cl, err := c.d.chatLogOf(p.ID)
	if err != nil {
		return nil, err
	}
	if err := cl.ack(p.UpTo); err != nil {
		return nil, &wire.Error{Code: wire.CodeInvalidParams, Message: err.Error()}
	}
	return nil, nil
}

// chatAnswer is chat.answer {id, permission, option}: the person's answer to
// a pending permission request, from whichever client is attached.
func (c *conn) chatAnswer(ctx context.Context, params json.RawMessage) (any, error) {
	var p chatAnswerParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	lid, err := c.d.chatOf(p.ID)
	if err != nil {
		return nil, err
	}
	if err := c.agents().Answer(ctx, lid, p.Permission, p.Option); err != nil {
		if errors.Is(err, local.ErrNoChat) {
			return nil, errNoChat(p.ID)
		}
		return nil, &wire.Error{Code: wire.CodeInvalidParams, Message: err.Error()}
	}
	return nil, nil
}

// onChat runs fn on chat session id's local Agents id: no chat session id
// when the registry, or the local host, no longer has it.
func (c *conn) onChat(id string, fn func(lid string) error) error {
	lid, err := c.d.chatOf(id)
	if err != nil {
		return err
	}
	if err := fn(lid); err != nil {
		if errors.Is(err, local.ErrNoChat) {
			return errNoChat(id)
		}
		return err
	}
	return nil
}

// chatSetOption is chat.setOption {id, category, value}: a session option
// (model, thought_level…) the agent offers.
func (c *conn) chatSetOption(ctx context.Context, params json.RawMessage) (any, error) {
	var p chatSetOptionParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	return nil, c.onChat(p.ID, func(lid string) error { return c.agents().SetOption(ctx, lid, p.Category, p.Value) })
}

// chatSetMode is chat.setMode {id, mode}: the conversation's mode.
func (c *conn) chatSetMode(ctx context.Context, params json.RawMessage) (any, error) {
	var p chatSetModeParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	return nil, c.onChat(p.ID, func(lid string) error { return c.agents().SetMode(ctx, lid, p.Mode) })
}

// chatCancel is chat.cancel {id}: the running turn stops; the conversation
// stays.
func (c *conn) chatCancel(ctx context.Context, params json.RawMessage) (any, error) {
	var p chatIDParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	return nil, c.onChat(p.ID, func(lid string) error { return c.agents().Cancel(ctx, lid) })
}

// chatState is chat.state {id} → chat.State: the options, modes, usage and
// model as the agent last reported them.
func (c *conn) chatState(ctx context.Context, params json.RawMessage) (any, error) {
	var p chatIDParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	var st chat.State
	err := c.onChat(p.ID, func(lid string) (err error) {
		st, err = c.agents().State(ctx, lid)
		return err
	})
	if err != nil {
		return nil, err
	}
	return st, nil
}

// chatLog is one conversation's events, kept until acked (stream.Log, capped
// at stream.AgentLogSize), the permission requests and the shows (orch_show
// Options) still waiting for an answer, and the attachments to wake when
// any changes.
type chatLog struct {
	log *stream.Log

	mu      sync.Mutex
	pending []chat.Permission // in the order they were asked
	shows   []show.Shown      // waiting shows, in the order they came
	subs    map[chan struct{}]struct{}
	ended   bool // the agent ended on its own: nothing more is added (end)
}

// end marks the conversation over once its last event is in the log:
// attachments deliver what is logged and close.
func (l *chatLog) end() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ended = true
	l.wakeLocked()
}

func (l *chatLog) isEnded() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.ended
}

func newChatLog() *chatLog {
	return &chatLog{log: stream.NewLog(), subs: map[chan struct{}]struct{}{}}
}

// add appends e, called in order from the conversation's one sink goroutine.
func (l *chatLog) add(e chat.Event, logf func(string, ...any)) {
	data, err := json.Marshal(e)
	if err != nil { // chat.Event is plain data: cannot happen
		logf("chat event not encoded: %v", err)
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, err := l.log.Append(data); err != nil {
		logf("chat event not logged: %v", err)
		return
	}
	switch {
	case e.Kind == chat.KindPermission && e.Permission != nil:
		l.pending = append(l.pending, *e.Permission)
	case e.Kind == chat.KindPermissionDone && e.Permission != nil:
		l.pending = slices.DeleteFunc(l.pending, func(p chat.Permission) bool { return p.ID == e.Permission.ID })
	case e.Kind == chat.KindShow && e.Show != nil && e.Show.Wait:
		l.shows = append(l.shows, *e.Show)
	case e.Kind == chat.KindShowDone && e.Show != nil:
		l.shows = slices.DeleteFunc(l.shows, func(s show.Shown) bool { return s.ID == e.Show.ID })
	}
	l.wakeLocked()
}

// ack frees the log up to upTo.
func (l *chatLog) ack(upTo int64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.log.Ack(upTo); err != nil {
		return err
	}
	l.wakeLocked()
	return nil
}

// snapshot is the last logged sequence and the permissions and waiting
// shows pending right after it.
func (l *chatLog) snapshot() (int64, []chat.Permission, []show.Shown) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.log.Last(), slices.Clone(l.pending), slices.Clone(l.shows)
}

// subscribe returns a channel poked after every change; cancel stops it.
func (l *chatLog) subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	l.mu.Lock()
	l.subs[ch] = struct{}{}
	l.mu.Unlock()
	return ch, func() {
		l.mu.Lock()
		delete(l.subs, ch)
		l.mu.Unlock()
	}
}

func (l *chatLog) wakeLocked() {
	for ch := range l.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// chatLine is one line of a chat channel: workspace.ChatChunk with the
// event as the log holds it.
type chatLine struct {
	Seq   int64           `json:"seq"`
	Event json.RawMessage `json:"event,omitempty"`
	Gap   int64           `json:"gap,omitempty"`
}

// chatFrames packs lines into DATA frames of whole lines, each at most
// stream.AgentBatchBytes unless one line alone is larger.
type chatFrames struct {
	st    *wire.Stream
	buf   []byte
	seq   int64 // the frame's offset: its first line's sequence
	sent  int   // frames sent so far
	limit int
}

func (w *chatFrames) add(seq int64, l chatLine) error {
	line, err := json.Marshal(l)
	if err != nil { // plain data: cannot happen
		return err
	}
	line = append(line, '\n')
	if len(w.buf) > 0 && len(w.buf)+len(line) > w.limit {
		if err := w.flush(); err != nil {
			return err
		}
	}
	if len(w.buf) == 0 {
		w.seq = seq
	}
	w.buf = append(w.buf, line...)
	if len(w.buf) >= w.limit {
		return w.flush()
	}
	return nil
}

func (w *chatFrames) flush() error {
	if len(w.buf) == 0 {
		return nil
	}
	frame := w.buf
	w.buf = nil
	w.sent++
	return w.st.Send(uint64(max(w.seq, 0)), frame) // #nosec G115 -- clamped
}

// events adds the log events evs up to sequence upTo and returns the
// sequence after the last one added (next when none is).
func (w *chatFrames) events(evs []stream.Event, next, upTo int64) (int64, error) {
	for _, e := range evs {
		if e.Seq > upTo {
			break
		}
		if e.IsGap() {
			n := min(e.Gap, upTo-e.Seq+1)
			if err := w.add(e.Seq, chatLine{Seq: e.Seq, Gap: n}); err != nil {
				return next, err
			}
			next = e.Seq + n
			continue
		}
		if err := w.add(e.Seq, chatLine{Seq: e.Seq, Event: e.Data}); err != nil {
			return next, err
		}
		next = e.Seq + 1
	}
	return next, nil
}

// deliverChat writes one attachment: the log from from up to now, the state,
// the pending permissions and the waiting shows at that point, then the live
// events, held up
// to stream.AgentBatchDelay on clock unless a frame fills first. It returns
// when done is closed, a Send fails, or the log ended (the agent ended on its
// own) and all of it was sent.
func deliverChat(st *wire.Stream, cl *chatLog, from int64, state func() (chat.State, error), wake <-chan struct{}, done <-chan struct{}, clock stream.Clock) error {
	w := &chatFrames{st: st, limit: stream.AgentBatchBytes}
	next := max(from, 1)
	last, pending, shows := cl.snapshot()
	next, err := w.events(cl.log.ReadFrom(next), next, last)
	if err != nil {
		return err
	}
	if s, err := state(); err == nil {
		ev, _ := json.Marshal(chat.Event{Kind: chat.KindState, State: &s}) // plain data
		if err := w.add(last, chatLine{Event: ev}); err != nil {
			return err
		}
	}
	for i := range pending {
		ev, _ := json.Marshal(chat.Event{Kind: chat.KindPermission, Permission: &pending[i]}) // plain data
		if err := w.add(last, chatLine{Event: ev}); err != nil {
			return err
		}
	}
	for i := range shows {
		ev, _ := json.Marshal(chat.Event{Kind: chat.KindShow, Show: &shows[i]}) // plain data
		if err := w.add(last, chatLine{Event: ev}); err != nil {
			return err
		}
	}
	if err := w.flush(); err != nil {
		return err
	}
	next = max(next, last+1)

	// Live: a batch is armed when its first line lands and flushed when the
	// clock fires, unless it filled first. gen tells a stale timer's tick.
	tick := make(chan struct{}, 1)
	var fired atomic.Uint64
	var gen uint64
	var timer stream.Timer
	armedAt := 0
	for {
		// Read before the events: once it is set nothing more is added, so
		// what is read after it is the whole log.
		ended := cl.isEnded()
		if next, err = w.events(cl.log.ReadFrom(next), next, math.MaxInt64); err != nil {
			return err
		}
		if ended { // the agent ended on its own: its last event, then the channel closes
			if timer != nil {
				timer.Stop()
			}
			return w.flush()
		}
		if timer != nil && (len(w.buf) == 0 || w.sent != armedAt) { // its batch left by size
			timer.Stop()
			timer = nil
			gen++
		}
		if len(w.buf) > 0 && timer == nil {
			gen++
			g := gen
			armedAt = w.sent
			timer = clock.AfterFunc(stream.AgentBatchDelay, func() {
				fired.Store(g)
				select {
				case tick <- struct{}{}:
				default:
				}
			})
		}
		select {
		case <-done:
			if timer != nil {
				timer.Stop()
			}
			return nil
		case <-wake:
		case <-tick:
			if timer != nil && fired.Load() == gen {
				timer = nil
				gen++
				if err := w.flush(); err != nil {
					return err
				}
			}
		}
	}
}

// isNoChat is the no-chat-session error: the session ended meanwhile.
func isNoChat(err error) bool {
	var we *wire.Error
	return errors.As(err, &we) && we.Code == wire.CodeInvalidParams
}
