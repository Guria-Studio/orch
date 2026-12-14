package local

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/chat"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// Agents on this machine (arch 002, C11): one internal/chat session per
// conversation, in a folder Admit lets in (D20), started by argv with the
// host's environment (on a server the login environment, D22) and, when this
// host has an installed orch under ~/.orch/bin/current, orch's MCP tools
// from there with ORCH_PROJECT_ROOT (FR-51).
//
// F8.1 serves Open, Attach (live events: what happens while nobody is
// attached is not kept until F8.3's log), Send and Close; the other methods
// answer remote.protocol "not implemented" until F8.2 moves the desktop's
// body here.

// chatOpenTimeout bounds an agent's start: launch, initialize, session/new
// and the model. npx may download the agent the first time.
var chatOpenTimeout = 2 * time.Minute

// Chats is the local Agents.
type Chats struct {
	admit   func(ctx context.Context, dir string) (*os.Root, error)
	env     []string
	home    string
	version string

	// ctx lives as long as the Chats: every agent runs under it.
	ctx  context.Context
	stop context.CancelFunc

	mu       sync.Mutex
	sessions map[string]*chatSession
}

var _ workspace.Agents = (*Chats)(nil)

// ChatOptions build a Chats.
type ChatOptions struct {
	// Admit lets a conversation's folder in; nil admits nothing.
	Admit   func(ctx context.Context, dir string) (*os.Root, error)
	Env     []string // the agents' environment; nil inherits
	Home    string   // where ~/.orch/bin/current is looked for
	Version string   // clientInfo's version
}

// NewChats is the local Agents over o.
func NewChats(o ChatOptions) *Chats {
	ctx, stop := context.WithCancel(context.Background())
	return &Chats{admit: o.Admit, env: o.Env, home: o.Home, version: o.Version, ctx: ctx, stop: stop, sessions: map[string]*chatSession{}}
}

// chatSession is one conversation and the sinks attached to it.
type chatSession struct {
	s    *chat.Session
	stop context.CancelFunc
	dir  string

	mu     sync.Mutex
	seq    int64 // the last event's sequence
	sinks  map[int]*chatSink
	nextID int
	closed bool
}

// chatSink delivers one attachment's events in order from its own
// goroutine, so a slow sink holds neither the agent nor the other sinks.
type chatSink struct {
	sink func(workspace.ChatChunk)

	mu       sync.Mutex
	queue    []workspace.ChatChunk
	wake     chan struct{}
	done     chan struct{} // detached: deliver nothing more
	last     chan struct{} // the session closed: deliver what is queued, then end
	once     sync.Once
	lastOnce sync.Once
	ended    chan struct{} // closed when the goroutine returned
}

func newChatSink(sink func(workspace.ChatChunk)) *chatSink {
	k := &chatSink{sink: sink, wake: make(chan struct{}, 1), done: make(chan struct{}), last: make(chan struct{}), ended: make(chan struct{})}
	go k.pump()
	return k
}

func (k *chatSink) push(c workspace.ChatChunk) {
	k.mu.Lock()
	k.queue = append(k.queue, c)
	k.mu.Unlock()
	select {
	case k.wake <- struct{}{}:
	default:
	}
}

func (k *chatSink) pump() {
	defer close(k.ended)
	for {
		k.mu.Lock()
		q := k.queue
		k.queue = nil
		k.mu.Unlock()
		for _, c := range q {
			select {
			case <-k.done:
				return
			default:
			}
			k.sink(c)
		}
		select {
		case <-k.done:
			return
		case <-k.wake:
		case <-k.last:
			k.mu.Lock()
			empty := len(k.queue) == 0
			k.mu.Unlock()
			if empty {
				return
			}
		}
	}
}

// finish ends the sink once what is queued has been delivered.
func (k *chatSink) finish() { k.lastOnce.Do(func() { close(k.last) }) }

// stop ends the sink: no call to it starts after stop returns, unless stop
// runs on the sink's own goroutine (a sink that detaches itself).
func (k *chatSink) stop(wait bool) {
	k.once.Do(func() { close(k.done) })
	if wait {
		<-k.ended
	}
}

func (cs *chatSession) emit(e chat.Event) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.seq++
	c := workspace.ChatChunk{Seq: cs.seq, Event: e}
	for _, k := range cs.sinks {
		k.push(c)
	}
}

func newChatID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("chat id: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// Open starts the agent named by spec, "<id>[/<model>]", in dir, which Admit
// must let in (files.not_added otherwise, and nothing starts); resume is the
// ACP session to continue, "" for a new one.
func (c *Chats) Open(ctx context.Context, dir, spec, resume string) (workspace.Opened, error) {
	if c.admit == nil {
		return workspace.Opened{}, workspace.NewCoded("files.not_added", "this folder is not added", "path", dir)
	}
	r, err := c.admit(ctx, dir)
	if err != nil {
		return workspace.Opened{}, err
	}
	_ = r.Close() // admitted: the agent works in dir itself
	agent, model := acp.SplitSpec(spec)
	if agent == "" {
		return workspace.Opened{}, errors.New("choose an agent")
	}
	configured, err := configuredAgents(dir)
	if err != nil {
		return workspace.Opened{}, err
	}
	reg, _ := acp.EmbeddedRegistry()
	argv, err := acp.Command(agent, configured, reg, c.lookPath)
	if err != nil {
		return workspace.Opened{}, err
	}
	if p, err := c.lookPath(argv[0]); err == nil {
		argv = append([]string{p}, argv[1:]...)
	}
	key, err := newChatID()
	if err != nil {
		return workspace.Opened{}, err
	}
	if c.ctx.Err() != nil {
		return workspace.Opened{}, errors.New("orch is closing")
	}

	cs := &chatSession{dir: dir, sinks: map[int]*chatSink{}}
	actx, stop := context.WithCancel(c.ctx)
	timer := time.AfterFunc(chatOpenTimeout, stop)
	s, err := chat.Open(actx, chat.Options{
		Argv: argv, Dir: dir, Env: c.env, MCP: c.orchServer(dir),
		Client: "orch", Version: c.version, Resume: resume,
		Emit: cs.emit,
	})
	if err == nil && model != "" {
		if err = s.SetOption(actx, "model", model); err != nil {
			_ = s.Close()
		}
	}
	if !timer.Stop() {
		if err == nil {
			_ = s.Close()
			err = context.Canceled
		}
		err = fmt.Errorf("%s did not start within %s: %w", agent, chatOpenTimeout, err)
	}
	if err != nil {
		stop()
		return workspace.Opened{}, err
	}
	cs.s, cs.stop = s, stop
	c.mu.Lock()
	c.sessions[key] = cs
	c.mu.Unlock()
	name, ver := s.Agent()
	st := s.State()
	return workspace.Opened{ID: key, Agent: name, Version: ver, Options: st.Options, Capabilities: s.Capabilities(),
		Commands: s.Commands(), Modes: st.Modes, Model: st.Model, Resumed: s.Resumed()}, nil
}

func (c *Chats) session(id string) (*chatSession, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cs := c.sessions[id]
	if cs == nil {
		return nil, ErrNoChat
	}
	return cs, nil
}

// ErrNoChat is a call on a conversation this host does not hold.
var ErrNoChat = errors.New("no such conversation; open one first")

// Attach hands sink every event of conversation id from now on, in order,
// from a goroutine of its own. from is ignored until F8.3's log: what
// happened before the attach is not replayed. detach stops it; once detach
// returns, sink is not called again.
func (c *Chats) Attach(_ context.Context, id string, _ int64, sink func(workspace.ChatChunk)) (func(), error) {
	cs, err := c.session(id)
	if err != nil {
		return nil, err
	}
	cs.mu.Lock()
	if cs.closed {
		cs.mu.Unlock()
		return nil, ErrNoChat
	}
	n := cs.nextID
	cs.nextID++
	k := newChatSink(sink)
	cs.sinks[n] = k
	cs.mu.Unlock()
	return func() {
		cs.mu.Lock()
		delete(cs.sinks, n)
		cs.mu.Unlock()
		k.stop(true)
	}, nil
}

// Send starts a turn.
func (c *Chats) Send(_ context.Context, id, text string) error {
	cs, err := c.session(id)
	if err != nil {
		return err
	}
	return cs.s.Send(text)
}

// Close ends conversation id and its agent; its attachments end after the
// last event the agent sent.
func (c *Chats) Close(_ context.Context, id string) error {
	c.mu.Lock()
	cs := c.sessions[id]
	delete(c.sessions, id)
	c.mu.Unlock()
	if cs == nil {
		return ErrNoChat
	}
	err := cs.s.Close() // no event follows Close
	cs.stop()
	cs.mu.Lock()
	cs.closed = true
	sinks := cs.sinks
	cs.sinks = map[int]*chatSink{}
	cs.mu.Unlock()
	for _, k := range sinks {
		k.finish()
	}
	return err
}

// Shutdown closes every conversation (the process is ending).
func (c *Chats) Shutdown() {
	c.mu.Lock()
	ids := make([]string, 0, len(c.sessions))
	for id := range c.sessions {
		ids = append(ids, id)
	}
	c.mu.Unlock()
	for _, id := range ids {
		_ = c.Close(context.Background(), id)
	}
	c.stop()
}

// The methods F8.2 fills.

func (c *Chats) IDs(context.Context, string) ([]string, error) { return nil, ErrNotImplemented() }
func (c *Chats) List(context.Context, string) ([]workspace.AgentInfo, error) {
	return nil, ErrNotImplemented()
}
func (c *Chats) Ack(context.Context, string, int64) error { return ErrNotImplemented() }
func (c *Chats) SendBlocks(context.Context, string, []workspace.PromptBlock) error {
	return ErrNotImplemented()
}
func (c *Chats) Answer(context.Context, string, string, string) error { return ErrNotImplemented() }
func (c *Chats) SetOption(context.Context, string, string, string) error {
	return ErrNotImplemented()
}
func (c *Chats) SetMode(context.Context, string, string) error { return ErrNotImplemented() }
func (c *Chats) Cancel(context.Context, string) error          { return ErrNotImplemented() }
func (c *Chats) State(context.Context, string) (chat.State, error) {
	return chat.State{}, ErrNotImplemented()
}

// lookPath finds name on the PATH of the agents' environment (the login
// one on a server), not this process's: exec resolves a bare name against
// its own PATH otherwise.
func (c *Chats) lookPath(name string) (string, error) {
	if c.env == nil || strings.Contains(name, "/") {
		return exec.LookPath(name)
	}
	path := ""
	for _, kv := range c.env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			path = v
		}
	}
	for _, d := range filepath.SplitList(path) {
		if d == "" {
			continue
		}
		p := filepath.Join(d, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", fmt.Errorf("%s: %w", name, exec.ErrNotFound)
}

// orchServer gives the agent orch's MCP tools from the installed orch,
// ~/.orch/bin/current/orch, with ORCH_PROJECT_ROOT naming dir (FR-51);
// without one the conversation runs without them.
func (c *Chats) orchServer(dir string) []acp.MCPServer {
	if c.home == "" {
		return nil
	}
	orch := filepath.Join(CurrentDir(c.home), "orch")
	if fi, err := os.Stat(orch); err != nil || fi.IsDir() {
		return nil
	}
	return []acp.MCPServer{{Name: "orch", Command: orch, Args: []string{"mcp"},
		Env: []acp.EnvVar{{Name: "ORCH_PROJECT_ROOT", Value: dir}}}}
}

// configuredAgents is dir's acp.agents. No config.yaml is none; one that
// does not load is an error, never a quiet fall back to the registry.
func configuredAgents(dir string) (map[string][]string, error) {
	paths, err := config.ResolvePaths(dir, "", "")
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(paths.ConfigYAML); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	f, err := os.Open(paths.ConfigYAML) // #nosec G304 -- the admitted project's own config path
	if err != nil {
		return nil, fmt.Errorf("reading acp.agents: %w", err)
	}
	_ = f.Close()
	res, err := config.Load(paths.ConfigYAML, paths.Root)
	if err != nil {
		return nil, fmt.Errorf("reading acp.agents from %s: %w", paths.ConfigYAML, err)
	}
	return res.Config.ACP.Agents, nil
}
