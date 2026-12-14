package remote

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Guria-Studio/orch/internal/chat"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// Agents on a server (arch 002, C6 and C11): the conversation runs in the
// server's daemon, with the server's CLIs and logins; this side opens it
// (agents.open), sends to it (chat.send), ends it (chat.close) and reads its
// events off a DATA channel (chat.attach), one JSON line per ChatChunk.
// Coded refusals (files.not_added, ...) pass through untouched. The methods
// F8.2 fills answer remote.protocol from the embedded unfilled.

// agentOpenDeadline bounds agents.open: the daemon starts the agent and
// waits for its session (npx may download it), as the desktop does.
const agentOpenDeadline = 3 * time.Minute

// chatDeadline bounds the other chat calls.
const chatDeadline = 30 * time.Second

// agents is the Agents of a remote server over its Client's connection.
type agents struct {
	unfilled
	c *Client
}

var _ workspace.Agents = agents{}

func newAgents(c *Client) agents { return agents{unfilled: unfilled{"agents"}, c: c} }

type agentsOpenParams struct {
	Dir    string `json:"dir"`
	Spec   string `json:"spec"`
	Resume string `json:"resume,omitempty"`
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

// Open is agents.open {dir, spec, resume}: dir is a server path, admitted
// there.
func (a agents) Open(ctx context.Context, dir, spec, resume string) (workspace.Opened, error) {
	var o workspace.Opened
	if err := a.c.callWithin(ctx, agentOpenDeadline, wire.MethodAgentsOpen, agentsOpenParams{Dir: dir, Spec: spec, Resume: resume}, &o); err != nil {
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

// Attach is chat.attach {id, from}: sink gets the conversation's events, in
// order, from the attachment's own goroutine. detach closes the channel; the
// attachment also ends, quietly, with the conversation or the connection.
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
// channel ends. A frame that is not JSON lines of chunks breaks the protocol:
// the connection is closed, so the loss is reported.
func (c *Client) pumpChat(ctx context.Context, st *wire.Stream, id string, sink func(workspace.ChatChunk)) {
	defer c.terms.wg.Done()
	defer func() { _ = st.Close() }() // Stream.Close never fails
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
		sc := bufio.NewScanner(bytes.NewReader(ch.Data))
		sc.Buffer(make([]byte, 0, 64<<10), len(ch.Data)+1)
		for sc.Scan() {
			if len(sc.Bytes()) == 0 {
				continue
			}
			var cc workspace.ChatChunk
			if err := json.Unmarshal(sc.Bytes(), &cc); err != nil {
				c.fail(errProtocol(fmt.Sprintf("chat %s: an event that is not JSON: %v", id, err)))
				return
			}
			sink(cc)
		}
		_ = st.Consumed(len(ch.Data)) // Recv's own count: it never fails
	}
}

// The methods F8.2 fills: remote.protocol naming "agents".

func (a agents) IDs(context.Context, string) ([]string, error) { return nil, a.Err() }
func (a agents) List(context.Context, string) ([]workspace.AgentInfo, error) {
	return nil, a.Err()
}
func (a agents) Ack(context.Context, string, int64) error { return a.Err() }
func (a agents) SendBlocks(context.Context, string, []workspace.PromptBlock) error {
	return a.Err()
}
func (a agents) Answer(context.Context, string, string, string) error    { return a.Err() }
func (a agents) SetOption(context.Context, string, string, string) error { return a.Err() }
func (a agents) SetMode(context.Context, string, string) error           { return a.Err() }
func (a agents) Cancel(context.Context, string) error                    { return a.Err() }
func (a agents) State(context.Context, string) (chat.State, error)       { return chat.State{}, a.Err() }

// linkAgents is a Link's Agents: each call goes to the connection of the
// moment, or answers remote.offline while there is none.
type linkAgents struct {
	unfilled
	l *Link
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

func (a linkAgents) Attach(ctx context.Context, id string, from int64, sink func(workspace.ChatChunk)) (func(), error) {
	r, err := a.on()
	if err != nil {
		return nil, err
	}
	return r.Attach(ctx, id, from, sink)
}

func (a linkAgents) IDs(context.Context, string) ([]string, error) { return nil, a.Err() }
func (a linkAgents) List(context.Context, string) ([]workspace.AgentInfo, error) {
	return nil, a.Err()
}
func (a linkAgents) Ack(context.Context, string, int64) error { return a.Err() }
func (a linkAgents) SendBlocks(context.Context, string, []workspace.PromptBlock) error {
	return a.Err()
}
func (a linkAgents) Answer(context.Context, string, string, string) error    { return a.Err() }
func (a linkAgents) SetOption(context.Context, string, string, string) error { return a.Err() }
func (a linkAgents) SetMode(context.Context, string, string) error           { return a.Err() }
func (a linkAgents) Cancel(context.Context, string) error                    { return a.Err() }
func (a linkAgents) State(context.Context, string) (chat.State, error) {
	return chat.State{}, a.Err()
}
