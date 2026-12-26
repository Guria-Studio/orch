// Package chat is an interactive conversation with an Agent Client Protocol
// agent: what the desktop app's Conversation view drives. Unlike the
// unattended bridge (`orch acp run`), a person answers each permission
// request, may send turn after turn in one session, and may cancel one.
// It knows nothing of the window: events go to Options.Emit.
package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/show"
)

// Event kinds.
const (
	KindUpdate         = "update"          // Update: a session/update's params, raw
	KindPermission     = "permission"      // Permission: a request waiting for Answer
	KindPermissionDone = "permission_done" // Permission, Choice ("" = cancelled)
	KindTurnEnd        = "turn_end"        // StopReason, or Error
	KindState          = "state"           // State: the session's state after a change the window asked for
	KindShow           = "show"            // Show: a component to draw; Show.Wait: an Options waiting for Answer
	KindShowDone       = "show_done"       // Show (its id), Choice, Outcome: a waiting Options ended
	// KindEnded is the conversation's last event when its agent's process
	// ended on its own (it crashed or quit, nobody closed it), with Error
	// saying how ("exit status 3", "signal: killed"). Session never emits it:
	// the holder of the session that watches Done does (workspace/local's
	// Chats), after Close; a session closed on purpose ends with no event.
	KindEnded = "ended"
)

// Event is one thing the view shows.
type Event struct {
	Kind       string          `json:"kind"`
	Update     json.RawMessage `json:"update,omitempty"`
	Permission *Permission     `json:"permission,omitempty"`
	Choice     string          `json:"choice,omitempty"`
	StopReason string          `json:"stopReason,omitempty"`
	Error      string          `json:"error,omitempty"`
	State      *State          `json:"state,omitempty"`
	Show       *show.Shown     `json:"show,omitempty"`
	Outcome    string          `json:"outcome,omitempty"` // show_done: chosen | dismissed | cancelled | timed_out
}

// Permission is a request the agent made, for a person to answer.
type Permission struct {
	ID       string                 `json:"id"`
	ToolCall json.RawMessage        `json:"toolCall"`
	Options  []acp.PermissionOption `json:"options"`
}

// Options opens a session.
type Options struct {
	Argv    []string // the agent's command (acp.Command)
	Dir     string   // the project the agent works in
	Env     []string // nil inherits
	MCP     []acp.MCPServer
	Client  string // clientInfo name and version
	Version string
	Stderr  io.Writer
	Emit    func(Event) // required; called from the session's goroutines
	// Resume is the id of an earlier ACP session to continue with
	// session/load, "" for a new one. An agent that cannot load sessions, or
	// that fails to load this one, gets a new session instead: Resumed tells
	// which happened.
	Resume string
	// Show opens the session's show bridge and hands it to the MCP server
	// named "orch" in MCP, and to no other: that server then lists
	// orch_show, whose components arrive as show events (show.go).
	Show bool
}

// closeGrace is how long Close waits for the agent to stop on SIGTERM
// before it kills it.
var closeGrace = 5 * time.Second

// ErrBusy is Send while a turn runs.
var ErrBusy = errors.New("chat: a turn is running; wait for it to end or cancel it")

// Session is one agent process and its ACP session.
type Session struct {
	c     *acp.Client
	s     acp.Session
	info  acp.InitializeResult
	emit  func(Event)
	ctx   context.Context
	stop  context.CancelFunc
	turns sync.WaitGroup

	mu        sync.Mutex
	busy      bool
	closed    bool
	cancelled bool // this turn was cancelled: answer late requests cancelled
	nextID    int
	pending   map[string]*pending
	commands  []acp.AvailableCommand // the agent's latest available_commands_update

	// The session's state as the agent last told it: session/new's answer,
	// then set_config_option answers and the session/updates that change
	// it. Each slice is replaced, never written in place, so a copy handed
	// out stays as it was.
	opts      []acp.ConfigOption
	modes     *acp.Modes
	usage     *acp.Usage
	model     string // the model a _meta named
	optsSeen  bool   // a config_option_update came before session/new's answer was stored
	modeSeen  string // likewise a current_mode_update
	sessionUp bool   // session/new's answer is stored

	loading bool // session/load is replaying the history: its updates are not events
	resumed bool // the session is the one Options.Resume named

	bridge *show.Bridge   // Options.Show's, nil without it
	shows  sync.WaitGroup // requests from the bridge not yet answered on it
}

// State is the session's settings and usage as the agent last reported
// them: the options (model, thought_level, mode…), the modes it advertised,
// the context window's use and the cost, and the model a _meta named.
type State struct {
	Options []acp.ConfigOption `json:"options"`
	Modes   *acp.Modes         `json:"modes,omitempty"`
	Usage   *acp.Usage         `json:"usage,omitempty"`
	Model   string             `json:"model,omitempty"`
}

// Capabilities are what the agent said it accepts, at initialize: content
// kinds in a prompt beyond text and resource links, and session/load.
type Capabilities struct {
	Image           bool `json:"image"`
	Audio           bool `json:"audio"`
	EmbeddedContext bool `json:"embeddedContext"`
	LoadSession     bool `json:"loadSession"`
}

// pending is a request waiting for the person: a permission request, or
// a show waiting for a choice (shown set).
type pending struct {
	p      Permission
	shown  *show.Shown
	answer chan answer
}

// answer releases a pending request: the option (a permission's, or a
// show's choice id), and for a show its outcome.
type answer struct {
	choice, outcome string
}

// Open starts the agent in o.Dir and opens a session there with o.MCP.
func Open(ctx context.Context, o Options) (*Session, error) {
	if o.Emit == nil {
		return nil, errors.New("chat: Options.Emit is required")
	}
	ctx, stop := context.WithCancel(ctx)
	c, err := acp.Start(ctx, acp.StartOptions{Argv: o.Argv, Dir: o.Dir, Env: o.Env, Stderr: o.Stderr})
	if err != nil {
		stop()
		return nil, err
	}
	s := &Session{c: c, emit: o.Emit, ctx: ctx, stop: stop, pending: map[string]*pending{}}
	if o.Show {
		if o.MCP, err = s.openBridge(o.MCP); err != nil {
			_ = c.Close()
			stop()
			return nil, err
		}
	}
	c.OnUpdate(func(raw json.RawMessage) {
		if cmds, ok := acp.CommandsUpdate(raw); ok {
			s.mu.Lock()
			s.commands = cmds
			s.mu.Unlock()
		}
		if u, ok := acp.ReadStateUpdate(raw); ok {
			s.mu.Lock()
			s.apply(u)
			s.mu.Unlock()
		}
		s.mu.Lock()
		loading := s.loading
		s.mu.Unlock()
		if loading {
			// session/load replays the conversation the window already
			// shows from its saved transcript; only the state it carries
			// (options, mode, usage, commands) is kept.
			return
		}
		// The state is updated first: a window that reads State on this
		// event sees it.
		s.emit(Event{Kind: KindUpdate, Update: raw})
	})
	c.OnPermission(s.ask)
	fail := func(err error) (*Session, error) {
		_ = c.Close()
		stop()
		s.closeBridge()
		return nil, err
	}
	if s.info, err = c.Initialize(ctx, o.Client, o.Version); err != nil {
		return fail(err)
	}
	if o.Resume != "" && s.info.AgentCapabilities.LoadSession {
		s.load(ctx, o)
	}
	if !s.resumed {
		if s.s, err = c.NewSession(ctx, o.Dir, o.MCP); err != nil {
			return fail(err)
		}
		s.mu.Lock()
		s.start(s.s)
		s.mu.Unlock()
	}
	return s, nil
}

// load continues the session o.Resume with session/load. The client hands
// over each update before the answer that follows it on the wire, so the
// whole replay is past when the call returns. A load the agent refuses
// leaves the session as it was before it: Open then starts a new one.
func (s *Session) load(ctx context.Context, o Options) {
	s.mu.Lock()
	s.loading = true
	s.mu.Unlock()
	sess, err := s.c.LoadSession(ctx, o.Resume, o.Dir, o.MCP)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loading = false
	if err != nil {
		// What a half-done replay said belongs to no session.
		s.opts, s.modes, s.usage, s.model, s.commands = nil, nil, nil, "", nil
		s.optsSeen, s.modeSeen = false, ""
		return
	}
	// The answer is the session as it is now; the replay's updates are
	// its past, and win only where the answer says nothing.
	if sess.ConfigOptions != nil {
		s.optsSeen = false
	}
	if sess.Modes != nil {
		s.modeSeen = ""
	}
	s.s, s.resumed = sess, true
	s.start(sess)
}

// Resumed reports whether the session continues the one Options.Resume
// named, rather than being a new one.
func (s *Session) Resumed() bool { return s.resumed }

// ID is the agent's id for the session: what Options.Resume takes later.
func (s *Session) ID() string { return s.s.ID }

// start stores session/new's answer, under s.mu. An update that arrived
// before it was stored came after the answer on the wire (the agent knows
// no session before it answers), so it wins.
func (s *Session) start(sess acp.Session) {
	s.sessionUp = true
	if !s.optsSeen {
		s.opts = sess.ConfigOptions
	}
	if sess.Modes != nil {
		m := *sess.Modes
		m.AvailableModes = slices.Clone(m.AvailableModes)
		s.modes = &m
	}
	if s.model == "" {
		s.model = acp.MetaModel(sess.Meta)
	}
	if s.modeSeen != "" {
		s.setMode(s.modeSeen)
	}
}

// apply folds a state update in, under s.mu.
func (s *Session) apply(u acp.StateUpdate) {
	if u.Model != "" {
		s.model = u.Model
	}
	switch u.Kind {
	case "config_option_update":
		s.opts = u.ConfigOptions
		if !s.sessionUp {
			s.optsSeen = true
		}
	case "current_mode_update":
		if !s.sessionUp {
			s.modeSeen = u.CurrentModeID
		}
		s.setMode(u.CurrentModeID)
	case "usage_update":
		s.usage = u.Usage
	}
}

// setMode makes id the current mode, in the modes and on the mode option
// alike, under s.mu.
func (s *Session) setMode(id string) {
	if s.modes != nil {
		m := *s.modes
		m.CurrentModeID = id
		s.modes = &m
	}
	s.opts = withCurrent(s.opts, "mode", id)
}

// withCurrent is a copy of opts with category's current value set to value.
func withCurrent(opts []acp.ConfigOption, category string, value string) []acp.ConfigOption {
	i := slices.IndexFunc(opts, func(o acp.ConfigOption) bool { return o.Category == category })
	if i < 0 {
		return opts
	}
	out := slices.Clone(opts)
	out[i].CurrentValue = value
	return out
}

// Agent is the agent's name and version, as it reported them.
func (s *Session) Agent() (name, version string) {
	return s.info.AgentInfo.Name, s.info.AgentInfo.Version
}

// ConfigOptions are the session's settings (model, thought_level…) and the
// values the agent offers for each, as it last said.
func (s *Session) ConfigOptions() []acp.ConfigOption { return s.State().Options }

// State is a copy of the session's state.
func (s *Session) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := State{Options: slices.Clone(s.opts), Model: s.model}
	if st.Options == nil {
		st.Options = []acp.ConfigOption{}
	}
	if s.modes != nil {
		m := *s.modes
		m.AvailableModes = slices.Clone(m.AvailableModes)
		st.Modes = &m
	}
	if s.usage != nil {
		u := *s.usage
		if u.Cost != nil {
			c := *u.Cost
			u.Cost = &c
		}
		st.Usage = &u
	}
	return st
}

// SetOption sets the option in category to one of the values it offers
// now. The agent's answer is the session's new option list (an effort's
// levels follow the model); one that carries none keeps the list, with the
// value set.
func (s *Session) SetOption(ctx context.Context, category, value string) error {
	s.mu.Lock()
	sess := acp.Session{ID: s.s.ID, ConfigOptions: s.opts}
	s.mu.Unlock()
	opts, err := s.c.SetOption(ctx, sess, category, value)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if opts != nil {
		s.opts = opts
	} else {
		s.opts = withCurrent(s.opts, category, value)
	}
	if category == "mode" && s.modes != nil && slices.ContainsFunc(s.modes.AvailableModes, func(m acp.Mode) bool { return m.ID == value }) {
		m := *s.modes
		m.CurrentModeID = value
		s.modes = &m
	}
	s.mu.Unlock()
	s.emitState()
	return nil
}

// emitState tells the window the session's state, as a change it asked for
// left it: set_config_option's answer reaches it no other way. Nothing
// follows Close.
func (s *Session) emitState() {
	st := s.State()
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if !closed {
		s.emit(Event{Kind: KindState, State: &st})
	}
}

// SetMode switches the session's mode: through its mode option when it has
// one, else with session/set_mode when it advertised modes; the mode must be
// one it offers.
func (s *Session) SetMode(ctx context.Context, modeID string) error {
	s.mu.Lock()
	hasOption := slices.ContainsFunc(s.opts, func(o acp.ConfigOption) bool { return o.Category == "mode" })
	var ids []string
	if s.modes != nil {
		for _, m := range s.modes.AvailableModes {
			ids = append(ids, m.ID)
		}
	}
	advertised := s.modes != nil
	s.mu.Unlock()
	switch {
	case hasOption:
		return s.SetOption(ctx, "mode", modeID)
	case !advertised:
		return errors.New("chat: the agent offers no modes")
	case !slices.Contains(ids, modeID):
		return fmt.Errorf("chat: mode %q is not one the agent offers; it offers %s", modeID, strings.Join(ids, ", "))
	}
	if err := s.c.SetMode(ctx, s.s.ID, modeID); err != nil {
		return err
	}
	s.mu.Lock()
	s.setMode(modeID)
	s.mu.Unlock()
	s.emitState()
	return nil
}

// Capabilities is what the agent accepts, as it said at initialize.
func (s *Session) Capabilities() Capabilities {
	a := s.info.AgentCapabilities
	return Capabilities{
		Image:           a.PromptCapabilities.Image,
		Audio:           a.PromptCapabilities.Audio,
		EmbeddedContext: a.PromptCapabilities.EmbeddedContext,
		LoadSession:     a.LoadSession,
	}
}

// Commands is a copy of the agent's latest slash-command list: empty until
// it sends one, and none are made up. A command runs as a prompt whose text
// starts with "/name".
func (s *Session) Commands() []acp.AvailableCommand {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]acp.AvailableCommand{}, s.commands...)
}

// Send starts a turn with prompt and returns; its updates, permission
// requests and end arrive as events.
func (s *Session) Send(prompt string) error {
	return s.SendBlocks([]acp.ContentBlock{acp.TextBlock(prompt)})
}

// SendBlocks starts a turn with blocks, as Send does with text. An image
// goes only to an agent that said it takes images; a refused prompt starts
// no turn.
func (s *Session) SendBlocks(blocks []acp.ContentBlock) error {
	if len(blocks) == 0 {
		return errors.New("chat: an empty prompt")
	}
	caps := s.Capabilities()
	for _, b := range blocks {
		switch b.Type {
		case "text", "resource_link":
		case "image":
			if !caps.Image {
				return errors.New("chat: this agent does not accept images")
			}
		default:
			return fmt.Errorf("chat: no prompt content of type %q", b.Type)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.closed:
		return errors.New("chat: the session is closed")
	case s.busy:
		return ErrBusy
	}
	s.busy = true
	s.cancelled = false
	s.turns.Add(1)
	go func() {
		defer s.turns.Done()
		stop, err := s.c.PromptBlocks(s.ctx, s.s.ID, blocks)
		s.mu.Lock()
		s.busy = false
		s.mu.Unlock()
		e := Event{Kind: KindTurnEnd, StopReason: stop}
		if err != nil {
			e.Error = err.Error()
		}
		s.emit(e)
	}()
	return nil
}

// Busy reports whether a turn is running.
func (s *Session) Busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.busy
}

// Answer picks optionID for the pending request id.
func (s *Session) Answer(id, optionID string) error {
	s.mu.Lock()
	p := s.pending[id]
	s.mu.Unlock()
	if p == nil {
		return fmt.Errorf("chat: no pending permission request %q", id)
	}
	if p.shown != nil {
		return s.answerShow(p, optionID)
	}
	if !slices.ContainsFunc(p.p.Options, func(o acp.PermissionOption) bool { return o.OptionID == optionID }) {
		return fmt.Errorf("chat: request %q offers no option %q", id, optionID)
	}
	s.release(id, answer{choice: optionID})
	return nil
}

// Cancel stops the running turn: it tells the agent, and answers every
// permission request with cancelled, as the protocol asks of a client that
// cancels — the pending ones, and any the agent sends until the next turn.
func (s *Session) Cancel() error {
	s.mu.Lock()
	s.cancelled = true
	s.mu.Unlock()
	err := s.c.Cancel(s.s.ID)
	s.releaseAll()
	return err
}

// Done is closed once the agent's output has ended: its process exited (or
// closed its stdout), on its own or by Close. A session whose Done closed
// before Close was called is dead: Close it to reap the process.
func (s *Session) Done() <-chan struct{} { return s.c.Done() }

// Exit is how the agent's process ended, once Close returned: nil for a
// clean exit, else what its wait reported ("exit status 3", "signal:
// killed").
func (s *Session) Exit() error { return s.c.Exit() }

// Close cancels what is pending, stops the agent and waits for the running
// turn to end: no event follows Close.
func (s *Session) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	s.releaseAll()
	// The bridge answers what it released before it goes.
	s.shows.Wait()
	s.closeBridge()
	// The client's Close sends SIGTERM and waits for the agent's output to
	// end; an agent that ignores it is killed after closeGrace, by
	// cancelling the context it was started under.
	done := make(chan error, 1)
	go func() { done <- s.c.Close() }()
	var err error
	select {
	case err = <-done:
	case <-time.After(closeGrace):
		s.stop()
		err = <-done
	}
	s.stop()
	s.turns.Wait()
	return err
}

// ask is the client's permission handler: it shows the request and waits
// for Answer, Cancel or Close.
func (s *Session) ask(req acp.PermissionRequest) string {
	s.mu.Lock()
	if s.closed || s.cancelled {
		s.mu.Unlock()
		return ""
	}
	s.nextID++
	p := &pending{
		p:      Permission{ID: strconv.Itoa(s.nextID), ToolCall: req.ToolCall, Options: req.Options},
		answer: make(chan answer, 1),
	}
	s.pending[p.p.ID] = p
	s.mu.Unlock()
	s.emit(Event{Kind: KindPermission, Permission: &p.p})
	return (<-p.answer).choice
}

// release answers request id (a zero answer cancels) and tells the view.
func (s *Session) release(id string, a answer) {
	s.mu.Lock()
	p := s.pending[id]
	delete(s.pending, id)
	s.mu.Unlock()
	if p == nil {
		return // answered meanwhile
	}
	if p.shown != nil {
		if a.outcome == "" {
			a.outcome = show.OutcomeCancelled
		}
		s.emit(Event{Kind: KindShowDone, Show: p.shown, Choice: a.choice, Outcome: a.outcome})
	} else {
		s.emit(Event{Kind: KindPermissionDone, Permission: &p.p, Choice: a.choice})
	}
	p.answer <- a
}

func (s *Session) releaseAll() {
	s.mu.Lock()
	ids := make([]string, 0, len(s.pending))
	for id := range s.pending {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		s.release(id, answer{})
	}
}
