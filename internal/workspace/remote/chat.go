package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/chat"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// Agents on a server (arch 002, C6 and C11): the conversation runs in the
// server's daemon, with the server's CLIs and logins; this side opens it
// (agents.open), sends to it (chat.send), ends it (chat.close) and reads its
// events off a DATA channel (chat.attach), one JSON line per ChatChunk.
// Coded refusals (files.not_added, ...) pass through untouched. The rest of
// a conversation (chat.sendBlocks, chat.setOption, chat.setMode, chat.cancel,
// chat.state) is one call each under the session id agents.open answered;
// agents.ids and agents.list answer agent ids (what Open's spec names), not
// session ids.
//
// The daemon keeps every event until it is acked (D17): the pump acks
// (chat.ack) each frame's last sequence once sink, which emits the desktop's
// "chat" event, returned. A Link's attachment is kept across reconnects and
// re-attached from the sequence after its last ack, so a conversation that
// went on while the link was down is shown whole, without repeats.

// agentOpenDeadline bounds agents.open: the daemon starts the agent and
// waits for its session (npx may download it), as the desktop does.
const agentOpenDeadline = 3 * time.Minute

// chatDeadline bounds the other chat calls.
const chatDeadline = 30 * time.Second

// agents is the Agents of a remote server over its Client's connection.
type agents struct {
	unfilled // only for Err: the "this part answers remote.protocol" check
	c        *Client
}

var _ workspace.Agents = agents{}

func newAgents(c *Client) agents { return agents{unfilled: unfilled{"agents"}, c: c} }

type agentsOpenParams struct {
	Dir    string `json:"dir"`
	Spec   string `json:"spec"`
	Resume string `json:"resume,omitempty"`
	// Trusted is the folder's own command the person allowed for this agent
	// (workspace.WithTrustedCommand on ctx); without it the server refuses
	// to start a folder's own command.
	Trusted []string `json:"trusted,omitempty"`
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

type chatAttachAnswer struct {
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

type agentsDirParams struct {
	Dir string `json:"dir"`
}

type chatSendBlocksParams struct {
	ID     string                  `json:"id"`
	Blocks []workspace.PromptBlock `json:"blocks"`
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

// Open is agents.open {dir, spec, resume, trusted}: dir is a server path,
// admitted there; trusted is the command ctx carries (WithTrustedCommand).
func (a agents) Open(ctx context.Context, dir, spec, resume string) (workspace.Opened, error) {
	var o workspace.Opened
	p := agentsOpenParams{Dir: dir, Spec: spec, Resume: resume, Trusted: workspace.TrustedCommand(ctx)}
	if err := a.c.callWithin(ctx, agentOpenDeadline, wire.MethodAgentsOpen, p, &o); err != nil {
		return workspace.Opened{}, err
	}
	return o, nil
}

// Send is chat.send {id, text}.
func (a agents) Send(ctx context.Context, id, text string) error {
	return a.c.callWithin(ctx, chatDeadline, wire.MethodChatSend, chatSendParams{ID: id, Text: text}, nil)
}

// Close is chat.close {id}: the agent ends on the server.
func (a agents) Close(ctx context.Context, id string) error {
	return a.c.callWithin(ctx, chatDeadline, wire.MethodChatClose, chatIDParams{ID: id}, nil)
}

// Ack is chat.ack {id, upTo}: the events up to upTo were shown; the server
// lets them go. The attachment's pump acks on its own.
func (a agents) Ack(ctx context.Context, id string, upTo int64) error {
	return a.c.callWithin(ctx, chatDeadline, wire.MethodChatAck, chatAckParams{ID: id, UpTo: upTo}, nil)
}

// Answer is chat.answer {id, permission, option}: the person's choice for a
// pending permission request.
func (a agents) Answer(ctx context.Context, id, permission, option string) error {
	return a.c.callWithin(ctx, chatDeadline, wire.MethodChatAnswer, chatAnswerParams{ID: id, Permission: permission, Option: option}, nil)
}

// Attach is chat.attach {id, from}: sink gets the conversation's events from
// sequence from (what the server still holds of them), then its state and
// pending permission requests (Seq 0), then live, in order, from the
// attachment's own goroutine; each frame is acked once sink has had it.
// detach closes the channel; the attachment also ends, quietly, with the
// conversation or the connection.
func (a agents) Attach(ctx context.Context, id string, from int64, sink func(workspace.ChatChunk)) (func(), error) {
	var r chatAttachAnswer
	if err := a.c.callWithin(ctx, chatDeadline, wire.MethodChatAttach, chatAttachParams{ID: id, From: from}, &r); err != nil {
		return nil, err
	}
	st, err := a.c.conn.AcceptStream(r.Channel)
	if err != nil {
		if cause := a.c.conn.Err(); cause != nil {
			return nil, cause
		}
		perr := errProtocol(fmt.Sprintf("a chat.attach answer with a channel it cannot be read on (%d)", r.Channel))
		a.c.fail(fmt.Errorf("%w: %w", perr, err))
		return nil, perr
	}
	stopCtx, stop := context.WithCancel(context.Background())
	a.c.terms.wg.Add(1)
	go a.c.pumpChat(stopCtx, st, id, sink)
	return func() {
		stop()
		_ = st.Close() // Stream.Close never fails; the daemon sees it and detaches
	}, nil
}

// pumpChat hands the channel's ChatChunks to sink until detach (ctx) or the
// channel ends, and acks each frame's last sequence once sink returned. A
// frame that is not JSON lines of chunks breaks the protocol: the connection
// is closed, so the loss is reported.
func (c *Client) pumpChat(ctx context.Context, st *wire.Stream, id string, sink func(workspace.ChatChunk)) {
	defer c.terms.wg.Done()
	defer func() { _ = st.Close() }() // Stream.Close never fails
	var acked int64
	var partial []byte // a line not yet ended
	for {
		ch, err := st.Recv(ctx)
		if err != nil {
			if ctx.Err() == nil && c.conn.Err() == nil && !errors.Is(err, wire.ErrStreamClosed) {
				c.fail(fmt.Errorf("remote: chat %s: events: %w", id, err))
			}
			return
		}
		if ctx.Err() != nil {
			return
		}
		// A batch reaches us in DATA frames of at most wire.MaxDataChunk, so
		// a line may span frames: the tail without its newline waits for
		// the next one.
		partial = append(partial, ch.Data...)
		upTo := acked
		for {
			i := bytes.IndexByte(partial, '\n')
			if i < 0 {
				break
			}
			line := partial[:i]
			partial = partial[i+1:]
			if len(line) == 0 {
				continue
			}
			var cc workspace.ChatChunk
			if err := json.Unmarshal(line, &cc); err != nil {
				c.fail(errProtocol(fmt.Sprintf("chat %s: an event that is not JSON: %v", id, err)))
				return
			}
			sink(cc)
			upTo = max(upTo, chunkEnd(cc))
		}
		if len(partial) > maxChatLine {
			c.fail(errProtocol(fmt.Sprintf("chat %s: an event line over %d bytes", id, maxChatLine)))
			return
		}
		partial = slices.Clone(partial) // let the consumed prefix go
		_ = st.Consumed(len(ch.Data))   // Recv's own count: it never fails
		if upTo > acked && ctx.Err() == nil {
			// Handed to sink: the server may let them go, though a window that
			// crashed shows none of them (its thread then says so). A failed
			// ack only keeps them there longer (the cap still bounds them).
			if err := c.callWithin(ctx, chatDeadline, wire.MethodChatAck, chatAckParams{ID: id, UpTo: upTo}, nil); err == nil {
				acked = upTo
			}
		}
	}
}

// maxChatLine bounds one event line: the server's log keeps nothing larger
// than its 10 MiB cap, so a longer line is a broken stream.
const maxChatLine = 16 << 20

// chunkEnd is the last sequence chunk c accounts for: its own, the last one
// a gap skipped, or 0 for an event that is not in the server's log.
func chunkEnd(c workspace.ChatChunk) int64 {
	if c.Gap > 0 {
		return c.Seq + c.Gap - 1
	}
	return c.Seq
}

// IDs is agents.ids {dir}: the agent ids a conversation in dir (a server
// path, admitted there) can start, its config.yaml's first.
func (a agents) IDs(ctx context.Context, dir string) ([]string, error) {
	var ids []string
	if err := a.c.callWithin(ctx, chatDeadline, wire.MethodAgentsIDs, agentsDirParams{Dir: dir}, &ids); err != nil {
		return nil, err
	}
	return ids, nil
}

// List is agents.list {dir}: the agents the new-chat picker offers for dir,
// those whose CLI or command is on the server.
func (a agents) List(ctx context.Context, dir string) ([]workspace.AgentInfo, error) {
	var list []workspace.AgentInfo
	if err := a.c.callWithin(ctx, chatDeadline, wire.MethodAgentsList, agentsDirParams{Dir: dir}, &list); err != nil {
		return nil, err
	}
	return list, nil
}

// SendBlocks is chat.sendBlocks {id, blocks}: chat.send with mentions and
// images; the server resolves the mentions inside the conversation's folder.
func (a agents) SendBlocks(ctx context.Context, id string, blocks []workspace.PromptBlock) error {
	return a.c.callWithin(ctx, chatDeadline, wire.MethodChatSendBlocks, chatSendBlocksParams{ID: id, Blocks: blocks}, nil)
}

// SetOption is chat.setOption {id, category, value}.
func (a agents) SetOption(ctx context.Context, id, category, value string) error {
	return a.c.callWithin(ctx, chatDeadline, wire.MethodChatSetOption, chatSetOptionParams{ID: id, Category: category, Value: value}, nil)
}

// SetMode is chat.setMode {id, mode}.
func (a agents) SetMode(ctx context.Context, id, mode string) error {
	return a.c.callWithin(ctx, chatDeadline, wire.MethodChatSetMode, chatSetModeParams{ID: id, Mode: mode}, nil)
}

// Cancel is chat.cancel {id}: the running turn stops; the conversation stays.
func (a agents) Cancel(ctx context.Context, id string) error {
	return a.c.callWithin(ctx, chatDeadline, wire.MethodChatCancel, chatIDParams{ID: id}, nil)
}

// State is chat.state {id}: the conversation's options, modes, usage and
// model as the agent last reported them.
func (a agents) State(ctx context.Context, id string) (chat.State, error) {
	var st chat.State
	if err := a.c.callWithin(ctx, chatDeadline, wire.MethodChatState, chatIDParams{ID: id}, &st); err != nil {
		return chat.State{}, err
	}
	return st, nil
}

// linkAgents is a Link's Agents: each call goes to the connection of the
// moment, or answers remote.offline while there is none.
type linkAgents struct {
	unfilled // only for Err, as agents
	l        *Link
}

var _ workspace.Agents = linkAgents{}

func (a linkAgents) on() (agents, error) {
	cl, err := a.l.client()
	if err != nil {
		return agents{}, err
	}
	return newAgents(cl), nil
}

func (a linkAgents) Open(ctx context.Context, dir, spec, resume string) (workspace.Opened, error) {
	r, err := a.on()
	if err != nil {
		return workspace.Opened{}, err
	}
	return r.Open(ctx, dir, spec, resume)
}

func (a linkAgents) Send(ctx context.Context, id, text string) error {
	r, err := a.on()
	if err != nil {
		return err
	}
	return r.Send(ctx, id, text)
}

func (a linkAgents) Close(ctx context.Context, id string) error {
	r, err := a.on()
	if err != nil {
		return err
	}
	return r.Close(ctx, id)
}

// Attach is the Client's Attach, kept across reconnects: when the link
// comes back the conversation is re-attached from the sequence after the
// last one sink was handed (and acked), so nothing shows twice and nothing
// is skipped but what the server no longer holds (a gap). While the link is
// not connected it returns remote.offline. detach stops it for good.
func (a linkAgents) Attach(ctx context.Context, id string, from int64, sink func(workspace.ChatChunk)) (func(), error) {
	return a.l.chats.attach(ctx, id, from, sink)
}

func (a linkAgents) Ack(ctx context.Context, id string, upTo int64) error {
	r, err := a.on()
	if err != nil {
		return err
	}
	return r.Ack(ctx, id, upTo)
}

func (a linkAgents) Answer(ctx context.Context, id, permission, option string) error {
	r, err := a.on()
	if err != nil {
		return err
	}
	return r.Answer(ctx, id, permission, option)
}

func (a linkAgents) IDs(ctx context.Context, dir string) ([]string, error) {
	r, err := a.on()
	if err != nil {
		return nil, err
	}
	return r.IDs(ctx, dir)
}

func (a linkAgents) List(ctx context.Context, dir string) ([]workspace.AgentInfo, error) {
	r, err := a.on()
	if err != nil {
		return nil, err
	}
	return r.List(ctx, dir)
}

func (a linkAgents) SendBlocks(ctx context.Context, id string, blocks []workspace.PromptBlock) error {
	r, err := a.on()
	if err != nil {
		return err
	}
	return r.SendBlocks(ctx, id, blocks)
}

func (a linkAgents) SetOption(ctx context.Context, id, category, value string) error {
	r, err := a.on()
	if err != nil {
		return err
	}
	return r.SetOption(ctx, id, category, value)
}

func (a linkAgents) SetMode(ctx context.Context, id, mode string) error {
	r, err := a.on()
	if err != nil {
		return err
	}
	return r.SetMode(ctx, id, mode)
}

func (a linkAgents) Cancel(ctx context.Context, id string) error {
	r, err := a.on()
	if err != nil {
		return err
	}
	return r.Cancel(ctx, id)
}

func (a linkAgents) State(ctx context.Context, id string) (chat.State, error) {
	r, err := a.on()
	if err != nil {
		return chat.State{}, err
	}
	return r.State(ctx, id)
}

// linkChats are a Link's chat attachments, kept to be re-attached on the
// next connection.
type linkChats struct {
	l *Link

	// mu is held by attach and by a re-attach, so an attachment is never
	// attached twice on one connection, nor missed by a re-attach.
	mu       sync.Mutex
	attached map[*linkChat]struct{}
}

// linkChat is one Attach through a Link: its sink and the last sequence
// sink was handed, which the pump acked and where it resumes.
type linkChat struct {
	id   string
	sink func(workspace.ChatChunk)

	mu      sync.Mutex // held across sink: one connection's pump at a time
	gen     int        // the connection it is on; an older pump is ignored
	last    int64
	detach  func()
	stopped bool
}

func (lc *linkChats) attach(ctx context.Context, id string, from int64, sink func(workspace.ChatChunk)) (func(), error) {
	lc.mu.Lock()
	defer lc.mu.Unlock()
	cl, err := lc.l.client()
	if err != nil {
		return nil, err
	}
	a := &linkChat{id: id, sink: sink, last: max(from, 1) - 1}
	if err := a.on(ctx, cl); err != nil {
		return nil, err
	}
	lc.attached[a] = struct{}{}
	return func() { lc.stop(a) }, nil
}

// on attaches a to cl from the sequence after its last one.
func (a *linkChat) on(ctx context.Context, cl *Client) error {
	a.mu.Lock()
	a.gen++
	gen, from, old := a.gen, a.last+1, a.detach
	a.detach = nil
	a.mu.Unlock()
	if old != nil {
		old() // the dead connection's channel
	}
	detach, err := newAgents(cl).Attach(ctx, a.id, from, func(c workspace.ChatChunk) { a.deliver(gen, c) })
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.detach = detach
	a.mu.Unlock()
	return nil
}

func (a *linkChat) deliver(gen int, c workspace.ChatChunk) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stopped || gen != a.gen {
		return
	}
	a.sink(c)
	a.last = max(a.last, chunkEnd(c))
}

// stop ends a for good.
func (lc *linkChats) stop(a *linkChat) {
	lc.mu.Lock()
	delete(lc.attached, a)
	lc.mu.Unlock()
	a.mu.Lock()
	a.stopped = true
	detach := a.detach
	a.detach = nil
	a.mu.Unlock()
	if detach != nil {
		detach()
	}
}

// reattach puts every attachment on cl. When the daemon restarted, or the
// server answers without the conversation, the attachment ends: its
// session is gone. false when cl failed meanwhile.
func (lc *linkChats) reattach(ctx context.Context, cl *Client, restarted bool) bool {
	lc.mu.Lock()
	defer lc.mu.Unlock()
	for a := range lc.attached {
		if restarted {
			delete(lc.attached, a)
			continue
		}
		actx, cancel := context.WithTimeout(ctx, attachTimeout)
		err := a.on(actx, cl)
		cancel()
		if err != nil {
			if cl.conn.Err() != nil || ctx.Err() != nil || unanswered(err) {
				return false
			}
			delete(lc.attached, a)
		}
	}
	return true
}
