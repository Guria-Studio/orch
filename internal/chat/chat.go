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
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/acp"
)

// Event kinds.
const (
	KindUpdate         = "update"          // Update: a session/update's params, raw
	KindPermission     = "permission"      // Permission: a request waiting for Answer
	KindPermissionDone = "permission_done" // Permission, Choice ("" = cancelled)
	KindTurnEnd        = "turn_end"        // StopReason, or Error
)

// Event is one thing the view shows.
type Event struct {
	Kind       string          `json:"kind"`
	Update     json.RawMessage `json:"update,omitempty"`
	Permission *Permission     `json:"permission,omitempty"`
	Choice     string          `json:"choice,omitempty"`
	StopReason string          `json:"stopReason,omitempty"`
	Error      string          `json:"error,omitempty"`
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
}

// Capabilities are what the agent said it accepts, at initialize: content
// kinds in a prompt beyond text and resource links, and session/load.
type Capabilities struct {
	Image           bool `json:"image"`
	Audio           bool `json:"audio"`
	EmbeddedContext bool `json:"embeddedContext"`
	LoadSession     bool `json:"loadSession"`
}

type pending struct {
	p      Permission
	answer chan string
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
	c.OnUpdate(func(raw json.RawMessage) {
		if cmds, ok := acp.CommandsUpdate(raw); ok {
			s.mu.Lock()
			s.commands = cmds
			s.mu.Unlock()
		}
		s.emit(Event{Kind: KindUpdate, Update: raw})
	})
	c.OnPermission(s.ask)
	fail := func(err error) (*Session, error) {
		_ = c.Close()
		stop()
		return nil, err
	}
	if s.info, err = c.Initialize(ctx, o.Client, o.Version); err != nil {
		return fail(err)
	}
	if s.s, err = c.NewSession(ctx, o.Dir, o.MCP); err != nil {
		return fail(err)
	}
	return s, nil
}

// Agent is the agent's name and version, as it reported them.
func (s *Session) Agent() (name, version string) {
	return s.info.AgentInfo.Name, s.info.AgentInfo.Version
}

// ConfigOptions are the session's settings (model, thought_level…) and the
// values the agent offers for each.
func (s *Session) ConfigOptions() []acp.ConfigOption { return s.s.ConfigOptions }

// SetOption sets the option in category to one of the values it offers.
func (s *Session) SetOption(ctx context.Context, category, value string) error {
	return s.c.SetOption(ctx, s.s, category, value)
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

// Answer picks optionID for the pending request id.
func (s *Session) Answer(id, optionID string) error {
	s.mu.Lock()
	p := s.pending[id]
	s.mu.Unlock()
	if p == nil {
		return fmt.Errorf("chat: no pending permission request %q", id)
	}
	if !slices.ContainsFunc(p.p.Options, func(o acp.PermissionOption) bool { return o.OptionID == optionID }) {
		return fmt.Errorf("chat: request %q offers no option %q", id, optionID)
	}
	s.release(id, optionID)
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
		answer: make(chan string, 1),
	}
	s.pending[p.p.ID] = p
	s.mu.Unlock()
	s.emit(Event{Kind: KindPermission, Permission: &p.p})
	return <-p.answer
}

// release answers request id with choice ("" cancels) and tells the view.
func (s *Session) release(id, choice string) {
	s.mu.Lock()
	p := s.pending[id]
	delete(s.pending, id)
	s.mu.Unlock()
	if p == nil {
		return // answered meanwhile
	}
	s.emit(Event{Kind: KindPermissionDone, Permission: &p.p, Choice: choice})
	p.answer <- choice
}

func (s *Session) releaseAll() {
	s.mu.Lock()
	ids := make([]string, 0, len(s.pending))
	for id := range s.pending {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		s.release(id, "")
	}
}
