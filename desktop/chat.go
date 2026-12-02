package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/chat"
	"github.com/Guria-Studio/orch/internal/config"
)

// ChatService holds the window's conversations (bound as a service). Each
// event goes to the window as a "chat" event: {session, event}.
type ChatService struct {
	emit func(name string, data any)
	// ctx lives as long as the service: every agent runs under it, so
	// shutdown stops the ones still starting too.
	ctx  context.Context
	stop context.CancelFunc

	mu       sync.Mutex
	closed   bool
	opening  sync.WaitGroup
	sessions map[string]*conversation

	// dir is where conversations are kept between launches (chat_store.go);
	// saving guards its files.
	dir    string
	saving sync.Mutex
}

type conversation struct {
	*chat.Session
	stop  context.CancelFunc
	dir   string // the folder it runs in: @-mentions must stay inside
	agent string // the agent id it was started with
}

// openTimeout bounds an agent's start: launch, initialize, session/new and
// the model. npx may download the agent the first time.
var openTimeout = 2 * time.Minute

// optionTimeout bounds a running agent's answer to an option change: an
// agent that never answers must not hang the window's call.
var optionTimeout = 30 * time.Second

func newChatService() *ChatService {
	ctx, stop := context.WithCancel(context.Background())
	return &ChatService{ctx: ctx, stop: stop, sessions: map[string]*conversation{}, dir: conversationsDir()}
}

// ChatEvent is what the window receives.
type ChatEvent struct {
	Session string     `json:"session"`
	Event   chat.Event `json:"event"`
}

// Registered so `wails3 generate bindings` types the page's listener.
func init() { application.RegisterEvent[ChatEvent]("chat") }

// Opened describes a new conversation.
type Opened struct {
	ID      string             `json:"id"`
	Agent   string             `json:"agent"`
	Version string             `json:"version"`
	Options []acp.ConfigOption `json:"options"`
	// What the agent accepts in a message, and its slash commands so far
	// (more may follow as "update" events, or Commands).
	Capabilities chat.Capabilities      `json:"capabilities"`
	Commands     []acp.AvailableCommand `json:"commands"`
	// The modes the agent advertised (beside a mode option, or instead of
	// one) and the model a _meta named; State has them as they change.
	Modes *acp.Modes `json:"modes,omitempty"`
	Model string     `json:"model,omitempty"`
	// Resumed is true when Resume continued the agent's earlier session;
	// false there means the agent starts without the earlier context.
	Resumed bool `json:"resumed"`
}

// Agents lists the agent ids a conversation in projectDir can use: the
// project's acp.agents first, then orch's ACP registry snapshot.
func (c *ChatService) Agents(projectDir string) ([]string, error) {
	configured, err := configuredAgents(projectDir)
	if err != nil {
		return nil, err
	}
	var ids []string
	for id := range configured {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	reg, err := acp.EmbeddedRegistry()
	if err != nil {
		return ids, nil
	}
	for _, a := range reg.Agents {
		if _, dup := configured[a.ID]; !dup {
			ids = append(ids, a.ID)
		}
	}
	return ids, nil
}

// Open starts the agent named by spec, "<id>[/<model>]", in projectDir.
func (c *ChatService) Open(projectDir, spec string) (Opened, error) {
	return c.open(projectDir, spec, newConversationID(), "")
}

// open starts the agent as conversation key; resume is the ACP session to
// continue, "" for a new one.
func (c *ChatService) open(projectDir, spec, key, resume string) (Opened, error) {
	id, model := acp.SplitSpec(spec)
	if id == "" {
		return Opened{}, errors.New("choose an agent")
	}
	configured, err := configuredAgents(projectDir)
	if err != nil {
		return Opened{}, err
	}
	reg, _ := acp.EmbeddedRegistry()
	argv, err := acp.Command(id, configured, reg, acp.LookPath)
	if err != nil {
		return Opened{}, err
	}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return Opened{}, errors.New("orch is closing")
	}
	if c.sessions[key] != nil {
		c.mu.Unlock()
		return Opened{}, fmt.Errorf("conversation %q is already open", key)
	}
	c.opening.Add(1)
	defer c.opening.Done()
	c.mu.Unlock()

	// The agent lives under ctx; a start that takes longer than
	// openTimeout cancels it, which stops the agent.
	ctx, stop := context.WithCancel(c.ctx)
	timer := time.AfterFunc(openTimeout, stop)
	s, err := chat.Open(ctx, chat.Options{
		Argv: argv, Dir: projectDir, MCP: orchServer(projectDir),
		Client: "orch-desktop", Version: version, Resume: resume,
		Emit: func(e chat.Event) {
			if c.emit != nil {
				c.emit("chat", ChatEvent{Session: key, Event: e})
			}
		},
	})
	if err == nil && model != "" {
		if err = s.SetOption(ctx, "model", model); err != nil {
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
		err = fmt.Errorf("%s did not start within %s: %w", id, openTimeout, err)
	}
	if err != nil {
		stop()
		return Opened{}, err
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		_ = s.Close()
		stop()
		return Opened{}, errors.New("orch is closing")
	}
	c.sessions[key] = &conversation{Session: s, stop: stop, dir: projectDir, agent: id}
	c.mu.Unlock()
	name, ver := s.Agent()
	st := s.State()
	return Opened{ID: key, Agent: name, Version: ver, Options: st.Options, Capabilities: s.Capabilities(), Commands: s.Commands(), Modes: st.Modes, Model: st.Model, Resumed: s.Resumed()}, nil
}

func (c *ChatService) session(id string) (*conversation, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.sessions[id]
	if s == nil {
		return nil, fmt.Errorf("no conversation %q; open one first", id)
	}
	return s, nil
}

// Send starts a turn.
func (c *ChatService) Send(id, prompt string) error {
	s, err := c.session(id)
	if err != nil {
		return err
	}
	return s.Send(prompt)
}

// Answer answers a permission request.
func (c *ChatService) Answer(id, request, option string) error {
	s, err := c.session(id)
	if err != nil {
		return err
	}
	return s.Answer(request, option)
}

// SetOption sets a session option (model, thought_level…).
func (c *ChatService) SetOption(id, category, value string) error {
	s, err := c.session(id)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.ctx, optionTimeout)
	defer cancel()
	return s.SetOption(ctx, category, value)
}

// SetMode switches the conversation's mode (its mode option, else
// session/set_mode) to one the agent offers.
func (c *ChatService) SetMode(id, modeID string) error {
	s, err := c.session(id)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.ctx, optionTimeout)
	defer cancel()
	return s.SetMode(ctx, modeID)
}

// State is the conversation's options, modes, usage and model as the agent
// last reported them: what the composer shows after a change it asked for
// (set_config_option's answer is no event).
func (c *ChatService) State(id string) (chat.State, error) {
	s, err := c.session(id)
	if err != nil {
		return chat.State{}, err
	}
	return s.State(), nil
}

// Cancel stops the running turn.
func (c *ChatService) Cancel(id string) error {
	s, err := c.session(id)
	if err != nil {
		return err
	}
	return s.Cancel()
}

// Close ends a conversation and its agent, and forgets its saved
// transcript: the person closed it. (Quitting the app keeps it:
// ServiceShutdown does not come through here.)
func (c *ChatService) Close(id string) error {
	c.mu.Lock()
	s := c.sessions[id]
	delete(c.sessions, id)
	c.mu.Unlock()
	c.forget(id)
	if s == nil {
		return nil
	}
	err := s.Close()
	s.stop()
	return err
}

// ServiceShutdown stops every agent the window started, those still
// starting included, and waits for them.
func (c *ChatService) ServiceShutdown() error {
	c.mu.Lock()
	c.closed = true
	all := c.sessions
	c.sessions = map[string]*conversation{}
	c.mu.Unlock()
	c.stop()
	c.opening.Wait()
	for _, s := range all {
		_ = s.Close()
	}
	return nil
}

// configuredAgents is projectDir's acp.agents. No config.yaml is none; one
// that does not load is an error, never a quiet fall back to the registry.
func configuredAgents(projectDir string) (map[string][]string, error) {
	paths, err := config.ResolvePaths(projectDir, "", "")
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(paths.ConfigYAML); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	// config.Load reads a file it cannot open as empty, which would mean
	// the registry's package: an unreadable file is an error first.
	f, err := os.Open(paths.ConfigYAML) // #nosec G304 -- the project's own config path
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

// orchServer gives the agent orch's MCP tools when an orch binary is on
// PATH; without one the conversation runs without them.
func orchServer(projectDir string) []acp.MCPServer {
	orch, err := exec.LookPath("orch")
	if err != nil {
		return nil
	}
	return []acp.MCPServer{{Name: "orch", Command: orch, Args: []string{"mcp"},
		Env: []acp.EnvVar{{Name: "ORCH_PROJECT_ROOT", Value: projectDir}}}}
}
