package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// Agents on the server (arch 002, C11; F8.1). agents.open starts an agent
// through the local host's Agents, which admits the folder over the folder
// registry first (files.not_added, and nothing starts, for one no client
// synced, D20) and runs it with the login environment (hostOptions). The
// conversation is a registry session of kind "chat": sessions.list shows it,
// and it lives until chat.close, sessions.end or the daemon's end, whoever is
// attached. Ids on the wire are the registry's, never the local host's own.
//
// chat.attach answers a Bulk DATA channel carrying the conversation's events
// from now on, one JSON-encoded workspace.ChatChunk per line, each frame at
// its chunk's Seq. There is no log yet (F8.3): an event nobody is attached
// to is not kept. The client ends an attachment by closing the channel (or
// its connection); the conversation's end closes every channel on it.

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

type chatAttachResult struct {
	Channel uint32 `json:"channel"`
}

func (c *conn) chatHandlers() map[string]wire.Handler {
	return map[string]wire.Handler{
		wire.MethodAgentsOpen: c.agentsOpen,
		wire.MethodChatSend:   c.chatSend,
		wire.MethodChatClose:  c.chatClose,
		wire.MethodChatAttach: c.chatAttach,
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

// agentsOpen is agents.open {dir, spec, resume} → Opened, whose ID is the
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
	opened, err := c.agents().Open(ctx, p.Dir, p.Spec, p.Resume)
	if err != nil {
		return nil, err
	}
	title, _ := acp.SplitSpec(p.Spec)
	d.mu.Lock()
	defer d.mu.Unlock()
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
	opened.ID = id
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

// chatAttach is chat.attach {id, from} → {channel}.
func (c *conn) chatAttach(ctx context.Context, params json.RawMessage) (any, error) {
	var p chatAttachParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	d := c.d
	lid, err := d.chatOf(p.ID)
	if err != nil {
		return nil, err
	}
	st, err := c.w.OpenStream()
	if err != nil {
		return nil, err
	}
	st.SetPriority(wire.Bulk)
	detach, err := c.agents().Attach(ctx, lid, p.From, func(ch workspace.ChatChunk) {
		line, err := json.Marshal(ch)
		if err != nil { // chat.Event is plain data: cannot happen
			d.logf("chat %s: event %d not encoded: %v", p.ID, ch.Seq, err)
			return
		}
		_ = st.Send(uint64(max(ch.Seq, 0)), append(line, '\n')) // #nosec G115 -- clamped; a closed channel ends the attachment below
	})
	if err != nil {
		_ = st.Close() // Stream.Close never fails
		if errors.Is(err, local.ErrNoChat) {
			return nil, errNoChat(p.ID)
		}
		return nil, err
	}
	d.mu.Lock()
	if _, live := d.chats[p.ID]; !live { // ended meanwhile
		d.mu.Unlock()
		_ = st.Close()
		detach()
		return nil, errNoChat(p.ID)
	}
	if d.chatStreams[p.ID] == nil {
		d.chatStreams[p.ID] = map[*wire.Stream]struct{}{}
	}
	d.chatStreams[p.ID][st] = struct{}{}
	d.mu.Unlock()
	go func() {
		for { // the client sends nothing on it: Recv fails once it is closed or the connection is gone
			if _, err := st.Recv(context.Background()); err != nil {
				break
			}
		}
		_ = st.Close() // first, so a Send blocked on credit lets detach finish
		detach()
		d.mu.Lock()
		if m := d.chatStreams[p.ID]; m != nil {
			delete(m, st)
		}
		d.mu.Unlock()
	}()
	return chatAttachResult{Channel: st.ID()}, nil
}

// isNoChat is the no-chat-session error: the session ended meanwhile.
func isNoChat(err error) bool {
	var we *wire.Error
	return errors.As(err, &we) && we.Code == wire.CodeInvalidParams
}
