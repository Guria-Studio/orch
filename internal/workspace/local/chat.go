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
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/chat"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// Agents on this machine (arch 002, C11): one internal/chat session per
// conversation, in a folder Admit lets in (D20), started by argv with the
// host's environment (on a server the login environment, D22) and, when this
// host has an installed orch under ~/.orch/bin/current, orch's MCP tools
// from there with ORCH_PROJECT_ROOT (FR-51).
//
// F8.1 served Open, Attach (live events: what happens while nobody is
// attached is not kept until F8.3's log), Send and Close; F8.2 moved the
// desktop's bodies here: Answer, SetOption, SetMode, Cancel, State, SendBlocks
// (prompt.go), Commands, Capabilities and IDs (agents.go). List and Ack answer
// remote.protocol "not implemented" until F8.4 and F8.3.

// chatOpenTimeout bounds an agent's start: launch, initialize, session/new
// and the model. npx may download the agent the first time.
var chatOpenTimeout = 2 * time.Minute

// chatOptionTimeout bounds a running agent's answer to an option or mode
// change: an agent that never answers must not hang the caller.
var chatOptionTimeout = 30 * time.Second

// Chats is the local Agents.
type Chats struct {
	admit   func(ctx context.Context, dir string) (*os.Root, error)
	env     []string
	home    string
	version string
	client  string
	mcp     func(dir string) []acp.MCPServer
	approve func(ctx context.Context, dir, agent string, argv []string) error
	onEnd   func(id string)

	openTimeout, optionTimeout time.Duration

	// ctx lives as long as the Chats: every agent runs under it.
	ctx  context.Context
	stop context.CancelFunc

	mu       sync.Mutex
	closed   bool // Shutdown ran: nothing opens
	opening  sync.WaitGroup
	ending   sync.WaitGroup // watch letting go of a conversation whose agent ended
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
	// Client is clientInfo's name; "" is "orch".
	Client string
	// MCP, when set, gives the agent its orch tools in place of the installed
	// orch under Home (the desktop's is the orch on its PATH).
	MCP func(dir string) []acp.MCPServer
	// OpenTimeout and OptionTimeout bound an agent's start and its answer to
	// an option or mode change; 0 is the package's default.
	OpenTimeout, OptionTimeout time.Duration
	// Approve, when set, is asked before an agent whose command is the
	// folder's own (its config.yaml's acp.agents) starts, with the start's
	// context and that command exactly as configured; an error refuses the
	// start and nothing runs. A cloned repository's config names any program
	// it likes, so the desktop asks the person once per folder and command
	// (desktop/agenttrust.go), and a host (the daemon's) takes only the
	// command the Mac sent as allowed (RequireTrusted). nil asks nothing.
	Approve func(ctx context.Context, dir, agent string, argv []string) error
	// OnEnd, when set, is called once for every conversation whose agent's
	// process ended on its own (it crashed or quit; not Close, not
	// Shutdown), after the conversation was let go and every attached sink
	// had its last event, "ended" (#819). It runs with no lock of the Chats
	// held. The daemon's registry follows it, as it follows a terminal's
	// OnExit.
	OnEnd func(id string)
}

// NewChats is the local Agents over o.
func NewChats(o ChatOptions) *Chats {
	ctx, stop := context.WithCancel(context.Background())
	if o.Client == "" {
		o.Client = "orch"
	}
	if o.OpenTimeout <= 0 {
		o.OpenTimeout = chatOpenTimeout
	}
	if o.OptionTimeout <= 0 {
		o.OptionTimeout = chatOptionTimeout
	}
	return &Chats{admit: o.Admit, env: o.Env, home: o.Home, version: o.Version, client: o.Client, mcp: o.MCP, approve: o.Approve, onEnd: o.OnEnd,
		openTimeout: o.OpenTimeout, optionTimeout: o.OptionTimeout, ctx: ctx, stop: stop, sessions: map[string]*chatSession{}}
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

// attach adds sink to cs; the returned detach stops it. ok is false when cs
// is closed.
func (cs *chatSession) attach(sink func(workspace.ChatChunk)) (detach func(), ok bool) {
	cs.mu.Lock()
	if cs.closed {
		cs.mu.Unlock()
		return nil, false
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
	}, true
}

func newChatID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("chat id: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// admitDir lets dir in through Admit, files.not_added when there is none.
func (c *Chats) admitDir(ctx context.Context, dir string) error {
	if c.admit == nil {
		return workspace.NewCoded("files.not_added", "this folder is not added", "path", dir)
	}
	r, err := c.admit(ctx, dir)
	if err != nil {
		return err
	}
	return r.Close() // admitted: the agent works in dir itself
}

// Open starts the agent named by spec, "<id>[/<model>]", in dir, which Admit
// must let in (files.not_added otherwise, and nothing starts); resume is the
// ACP session to continue, "" for a new one.
func (c *Chats) Open(ctx context.Context, dir, spec, resume string) (workspace.Opened, error) {
	return c.open(ctx, dir, spec, resume, nil)
}

// OpenAttached is Open with sink attached before the agent starts, so it
// gets every event of the conversation, the ones of its start included, in
// order and from a goroutine of its own. The sink ends with the conversation.
func (c *Chats) OpenAttached(ctx context.Context, dir, spec, resume string, sink func(workspace.ChatChunk)) (workspace.Opened, error) {
	return c.open(ctx, dir, spec, resume, sink)
}

func (c *Chats) open(ctx context.Context, dir, spec, resume string, sink func(workspace.ChatChunk)) (workspace.Opened, error) {
	if err := c.admitDir(ctx, dir); err != nil {
		return workspace.Opened{}, err
	}
	agent, model := acp.SplitSpec(spec)
	if agent == "" {
		return workspace.Opened{}, errors.New("choose an agent")
	}
	configured, err := ConfiguredAgents(dir)
	if err != nil {
		return workspace.Opened{}, err
	}
	reg, _ := acp.EmbeddedRegistry()
	argv, err := acp.Command(agent, configured, reg, c.lookPath)
	if err != nil {
		if _, own := configured[agent]; !own && registryHas(reg, agent) {
			return workspace.Opened{}, notInstalled(agent) // its npx, uvx or binary is not on this host
		}
		return workspace.Opened{}, err
	}
	if _, own := configured[agent]; own && c.approve != nil {
		if err := c.approve(ctx, dir, agent, slices.Clone(argv)); err != nil {
			return workspace.Opened{}, err
		}
	}
	if p, err := c.lookPath(argv[0]); err == nil {
		argv = append([]string{p}, argv[1:]...)
	} else if errors.Is(err, exec.ErrNotFound) {
		return workspace.Opened{}, notInstalled(agent)
	}
	key, err := newChatID()
	if err != nil {
		return workspace.Opened{}, err
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return workspace.Opened{}, errors.New("orch is closing")
	}
	c.opening.Add(1)
	defer c.opening.Done()
	c.mu.Unlock()

	cs := &chatSession{dir: dir, sinks: map[int]*chatSink{}}
	if sink != nil {
		cs.attach(sink)
	}
	actx, stop := context.WithCancel(c.ctx)
	timer := time.AfterFunc(c.openTimeout, stop)
	s, err := chat.Open(actx, chat.Options{
		Argv: argv, Dir: dir, Env: c.env, MCP: c.mcpServers(dir),
		Client: c.client, Version: c.version, Resume: resume,
		Emit: cs.emit, Show: true, // the show bridge, for orch_show (arch 004, C5)
	})
	if err == nil && model != "" {
		if err = s.SetOption(actx, "model", model); err != nil {
			_ = s.Close()
		}
	}
	if !timer.Stop() {
		// The timeout fired, so the agent's context is cancelled even if
		// the start just succeeded.
		if err == nil {
			_ = s.Close()
			err = context.Canceled
		}
		err = fmt.Errorf("%s did not start within %s: %w", agent, c.openTimeout, err)
	}
	if err != nil {
		stop()
		cs.end()
		return workspace.Opened{}, startError(agent, err)
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		_ = s.Close()
		stop()
		cs.end()
		return workspace.Opened{}, errors.New("orch is closing")
	}
	cs.s, cs.stop = s, stop
	c.sessions[key] = cs
	c.mu.Unlock()
	go c.watch(key, cs) // an agent that died already is seen at once
	return opened(key, s, s.Resumed()), nil
}

// opened describes conversation id as its session is now.
func opened(id string, s *chat.Session, resumed bool) workspace.Opened {
	name, ver := s.Agent()
	st := s.State()
	return workspace.Opened{ID: id, Agent: name, Version: ver, Options: st.Options, Capabilities: s.Capabilities(),
		Commands: s.Commands(), Modes: st.Modes, Model: st.Model, Resumed: resumed}
}

// Opened is what opening conversation id answered, as it is now: what a
// window that lost its page takes it back with. Resumed is true.
func (c *Chats) Opened(id string) (workspace.Opened, error) {
	cs, err := c.session(id)
	if err != nil {
		return workspace.Opened{}, err
	}
	return opened(id, cs.s, true), nil
}

// Busy reports whether conversation id is in the middle of a turn. It only
// takes mutexes: it never waits for the agent.
func (c *Chats) Busy(id string) (bool, error) {
	cs, err := c.session(id)
	if err != nil {
		return false, err
	}
	return cs.s.Busy(), nil
}

// end marks cs closed and ends its sinks after what is queued; it returns
// them, so a caller can wait until they delivered it.
func (cs *chatSession) end() []*chatSink {
	cs.mu.Lock()
	cs.closed = true
	sinks := cs.sinks
	cs.sinks = map[int]*chatSink{}
	cs.mu.Unlock()
	out := make([]*chatSink, 0, len(sinks))
	for _, k := range sinks {
		k.finish()
		out = append(out, k)
	}
	return out
}

// watch ends conversation id when its agent's process ends on its own
// (#819): an ACP agent has no exit hook of its own, unlike a terminal's
// command, so the end of its output stands for it. The conversation is let
// go as Close would let it go (the process reaped, the running turn's end
// and the cancelled requests emitted), then "ended" with the exit is its
// last event, and OnEnd hears of it once every sink delivered that. A Close
// or Shutdown that came first owns the end: watch then does nothing, so the
// process is stopped and reaped once.
func (c *Chats) watch(id string, cs *chatSession) {
	<-cs.s.Done()
	c.mu.Lock()
	if c.closed || c.sessions[id] != cs {
		c.mu.Unlock()
		return
	}
	delete(c.sessions, id)
	c.ending.Add(1) // under c.mu while not closed: Shutdown's Wait sees it
	defer c.ending.Done()
	c.mu.Unlock()
	_ = cs.s.Close() // the process is gone: Close reaps it and answers no error for its exit
	cs.stop()
	how := "exit status 0"
	if err := cs.s.Exit(); err != nil {
		how = err.Error()
	}
	cs.emit(chat.Event{Kind: chat.KindEnded, Error: how})
	for _, k := range cs.end() {
		<-k.ended
	}
	if c.onEnd != nil {
		c.onEnd(id)
	}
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
	detach, ok := cs.attach(sink)
	if !ok {
		return nil, ErrNoChat
	}
	return detach, nil
}

// Send starts a turn.
func (c *Chats) Send(_ context.Context, id, text string) error {
	cs, err := c.session(id)
	if err != nil {
		return err
	}
	return cs.s.Send(text)
}

// Answer answers permission request permission with option.
func (c *Chats) Answer(_ context.Context, id, permission, option string) error {
	cs, err := c.session(id)
	if err != nil {
		return err
	}
	return cs.s.Answer(permission, option)
}

// SetOption sets a session option (model, thought_level…); an agent that
// does not answer within the option timeout is an error.
func (c *Chats) SetOption(ctx context.Context, id, category, value string) error {
	cs, err := c.session(id)
	if err != nil {
		return err
	}
	ctx, cancel := c.optionCtx(ctx)
	defer cancel()
	return cs.s.SetOption(ctx, category, value)
}

// SetMode switches the conversation's mode (its mode option, else
// session/set_mode) to one the agent offers.
func (c *Chats) SetMode(ctx context.Context, id, mode string) error {
	cs, err := c.session(id)
	if err != nil {
		return err
	}
	ctx, cancel := c.optionCtx(ctx)
	defer cancel()
	return cs.s.SetMode(ctx, mode)
}

// optionCtx is ctx bounded by the option timeout and by the Chats' own life.
func (c *Chats) optionCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(ctx, c.optionTimeout)
	stop := context.AfterFunc(c.ctx, cancel)
	return ctx, func() { stop(); cancel() }
}

// Cancel stops the running turn.
func (c *Chats) Cancel(_ context.Context, id string) error {
	cs, err := c.session(id)
	if err != nil {
		return err
	}
	return cs.s.Cancel()
}

// State is the conversation's options, modes, usage and model as the agent
// last reported them: what the composer shows after a change it asked for
// (set_config_option's answer is no event).
func (c *Chats) State(_ context.Context, id string) (chat.State, error) {
	cs, err := c.session(id)
	if err != nil {
		return chat.State{}, err
	}
	return cs.s.State(), nil
}

// Commands is the agent's latest slash-command list: empty when it sent
// none. A command runs as a message starting with "/name".
func (c *Chats) Commands(_ context.Context, id string) ([]acp.AvailableCommand, error) {
	cs, err := c.session(id)
	if err != nil {
		return nil, err
	}
	return cs.s.Commands(), nil
}

// Capabilities is what the agent accepts in a message (images…).
func (c *Chats) Capabilities(_ context.Context, id string) (chat.Capabilities, error) {
	cs, err := c.session(id)
	if err != nil {
		return chat.Capabilities{}, err
	}
	return cs.s.Capabilities(), nil
}

// SessionID is the ACP session of conversation id, which a later Open can
// resume (the desktop keeps it with the saved transcript).
func (c *Chats) SessionID(id string) (string, error) {
	cs, err := c.session(id)
	if err != nil {
		return "", err
	}
	return cs.s.ID(), nil
}

// Close ends conversation id and its agent; its attachments end after the
// last event the agent sent. A conversation whose agent ended on its own is
// no longer held (watch let it go): ErrNoChat.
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
	cs.end()
	return err
}

// Shutdown closes every conversation (the process is ending), stops the
// agents still starting and waits for them, and for the conversations whose
// agent ended on its own being let go.
func (c *Chats) Shutdown() {
	c.mu.Lock()
	c.closed = true
	ids := make([]string, 0, len(c.sessions))
	for id := range c.sessions {
		ids = append(ids, id)
	}
	c.mu.Unlock()
	c.stop()
	c.opening.Wait()
	for _, id := range ids {
		_ = c.Close(context.Background(), id)
	}
	c.ending.Wait()
}

// Ack is the method F8.3 fills; List is in agents.go.
func (c *Chats) Ack(context.Context, string, int64) error { return ErrNotImplemented() }

// lookPath finds name on the PATH of the agents' environment (the login
// one on a server), not this process's: exec resolves a bare name against
// its own PATH otherwise.
func (c *Chats) lookPath(name string) (string, error) { return lookPathIn(c.env, name) }

// lookPathIn finds name on the PATH of env, a host's environment (the probed
// login one on a server); a nil env is this process's own, and a name with a
// slash is exec's to resolve. Chats and terminals both start agents with it.
func lookPathIn(env []string, name string) (string, error) {
	if env == nil || strings.Contains(name, "/") {
		return exec.LookPath(name)
	}
	for _, d := range filepath.SplitList(envPATH(env)) {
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

// envPATH is the PATH of env (its last PATH= entry); a nil env is this
// process's own.
func envPATH(env []string) string {
	if env == nil {
		return os.Getenv("PATH")
	}
	path := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			path = v
		}
	}
	return path
}
