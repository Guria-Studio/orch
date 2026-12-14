package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"sort"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/chat"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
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

	// projects admits a local folder (Files.open: an added folder or one of
	// its task worktrees); nil admits nothing. servers routes a qualified
	// folder or id to its server (nil: everything is this Mac's).
	projects *Projects
	servers  *Servers

	// attached holds the detach of each remote conversation with a live
	// attachment; remote is what the Go side knows of the remote ones it
	// opened, for Save.
	attached map[string]func()
	remote   map[string]remoteChat
}

// remoteChat is what Save keeps of a conversation that runs on a server.
type remoteChat struct {
	dir   string // the qualified folder it runs in
	agent string // the agent id it was started with
	name  string // how the agent named itself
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
	// Seq numbers a remote conversation's events from 1 and Gap counts the
	// events its server could not deliver before this one; both are 0 for a
	// local conversation.
	Seq int64 `json:"seq,omitempty"`
	Gap int64 `json:"gap,omitempty"`
}

// Registered so `wails3 generate bindings` types the page's listener.
func init() { application.RegisterEvent[ChatEvent]("chat") }

// Opened describes a new conversation (moved to the workspace seam, F8.1).
type Opened = workspace.Opened

// Agents lists the agent ids a conversation in projectDir can use: the
// project's acp.agents first, then orch's ACP registry snapshot.
func (c *ChatService) Agents(projectDir string) ([]string, error) {
	h, path, remote, err := c.folder(projectDir)
	if err != nil {
		return nil, err
	}
	if remote {
		return h.Agents().IDs(callCtx(), path)
	}
	if err := c.admit(projectDir); err != nil {
		return nil, err
	}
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
	h, path, remote, err := c.folder(projectDir)
	if err != nil {
		return Opened{}, err
	}
	if remote {
		return c.openRemote(h, projectDir, path, spec, resume)
	}
	if err := c.admit(projectDir); err != nil {
		return Opened{}, err
	}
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
	if a, plain, remote, err := c.remoteOf(id); remote {
		if err != nil {
			return err
		}
		return a.Send(callCtx(), plain, prompt)
	}
	s, err := c.session(id)
	if err != nil {
		return err
	}
	return s.Send(prompt)
}

// Answer answers a permission request.
func (c *ChatService) Answer(id, request, option string) error {
	if a, plain, remote, err := c.remoteOf(id); remote {
		if err != nil {
			return err
		}
		return a.Answer(callCtx(), plain, request, option)
	}
	s, err := c.session(id)
	if err != nil {
		return err
	}
	return s.Answer(request, option)
}

// SetOption sets a session option (model, thought_level…).
func (c *ChatService) SetOption(id, category, value string) error {
	if a, plain, remote, err := c.remoteOf(id); remote {
		if err != nil {
			return err
		}
		return a.SetOption(callCtx(), plain, category, value)
	}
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
	if a, plain, remote, err := c.remoteOf(id); remote {
		if err != nil {
			return err
		}
		return a.SetMode(callCtx(), plain, modeID)
	}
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
	if a, plain, remote, err := c.remoteOf(id); remote {
		if err != nil {
			return chat.State{}, err
		}
		return a.State(callCtx(), plain)
	}
	s, err := c.session(id)
	if err != nil {
		return chat.State{}, err
	}
	return s.State(), nil
}

// Cancel stops the running turn.
func (c *ChatService) Cancel(id string) error {
	if a, plain, remote, err := c.remoteOf(id); remote {
		if err != nil {
			return err
		}
		return a.Cancel(callCtx(), plain)
	}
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
	if a, plain, remote, err := c.remoteOf(id); remote {
		if err != nil {
			return err
		}
		return c.closeRemote(a, id, plain)
	}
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
	c.detachAll()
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

// folder is where a conversation in dir goes: remote false for a local folder
// (admit checks it); for a qualified one, the server's client and the path on
// it, refused with files.not_added before anything is sent when it is no
// folder added on that server (the server checks again).
func (c *ChatService) folder(dir string) (h workspace.Host, path string, remote bool, err error) {
	return newRouter(nil, c.servers).folder(dir)
}

// admit lets a local folder in as Files.open does: one the person added, or a
// task worktree of one. Anything else, or a service with no projects, gets the
// coded refusal (files.not_added, files.not_a_worktree, files.worktree_gone).
func (c *ChatService) admit(dir string) error {
	if c.projects == nil {
		return local.ErrNotAdded(dir)
	}
	r, err := (&Files{projects: c.projects}).open(dir)
	if err != nil {
		return err
	}
	return r.Close()
}

// remoteOf is the Agents that own a conversation id and the id on them;
// remote is true for a <server>:<id> id. Any other id is this Mac's.
func (c *ChatService) remoteOf(id string) (a workspace.Agents, plain string, remote bool, err error) {
	if _, _, ok := splitID(id); !ok {
		return nil, "", false, nil
	}
	if c.servers == nil {
		return nil, "", true, badTarget(id)
	}
	h, plain, err := newRouter(nil, c.servers).parseID(id)
	if err != nil {
		return nil, "", true, err
	}
	return h.Agents(), plain, true, nil
}

// openRemote starts the agent on the server that serves dir (path on it) and
// records the conversation as a remote tab, to reopen on launch (D21). The id
// the page holds is <server>:<session>.
func (c *ChatService) openRemote(h workspace.Host, dir, path, spec, resume string) (Opened, error) {
	server, _, _, err := workspace.ParseRoot(dir)
	if err != nil {
		return Opened{}, err
	}
	o, err := h.Agents().Open(callCtx(), path, spec, resume)
	if err != nil {
		return Opened{}, err
	}
	session := o.ID
	o.ID = qualifyID(server, session)
	agent, _ := acp.SplitSpec(spec)
	c.mu.Lock()
	if c.remote == nil {
		c.remote = map[string]remoteChat{}
	}
	c.remote[o.ID] = remoteChat{dir: dir, agent: agent, name: o.Agent}
	c.mu.Unlock()
	c.rememberTab(server, session, o.Agent)
	return o, nil
}

// closeRemote ends the conversation on its server and forgets it here.
func (c *ChatService) closeRemote(a workspace.Agents, id, plain string) error {
	_ = c.Detach(id)
	err := a.Close(callCtx(), plain)
	c.mu.Lock()
	delete(c.remote, id)
	c.mu.Unlock()
	c.forgetTab(id)
	c.forget(id)
	return err
}

// rememberTab records remote conversation session of server in desktop.json,
// to reopen on launch; a failed write is logged: the chat runs, only its
// reopening is lost. title "" keeps the one the tab has.
func (c *ChatService) rememberTab(server, session, title string) {
	if c.projects == nil {
		return
	}
	if title == "" {
		if tab, ok := c.tabOf(server, session); ok {
			title = tab.Title
		}
	}
	if err := c.projects.addRemoteTab(RemoteTab{Server: server, Kind: "chat", Session: session, Title: title}); err != nil {
		log.Printf("orch-desktop: remembering the chat %s:%s: %v", server, session, err)
	}
}

// forgetTab drops the remote tab of the qualified conversation id.
func (c *ChatService) forgetTab(id string) {
	server, session, remote := splitID(id)
	if !remote || c.projects == nil {
		return
	}
	if err := c.projects.removeRemoteTab(server, session); err != nil {
		log.Printf("orch-desktop: forgetting the chat %s: %v", id, err)
	}
}

// tabOf is the saved remote chat tab of session on server.
func (c *ChatService) tabOf(server, session string) (RemoteTab, bool) {
	if c.projects == nil {
		return RemoteTab{}, false
	}
	for _, tab := range c.projects.remoteTabs() {
		if tab.Server == server && tab.Session == session && tab.Kind == "chat" {
			return tab, true
		}
	}
	return RemoteTab{}, false
}

// Attach is bound: sends conversation id's events from sequence from (the
// backlog the server holds, then live) as "chat" events. Attaching again
// replaces the earlier attachment. A local conversation already sends its
// events as it runs: attaching it only checks it is open.
func (c *ChatService) Attach(id string, from int64) error {
	a, plain, remote, err := c.remoteOf(id)
	if !remote {
		_, err := c.session(id)
		return err
	}
	if err != nil {
		return err
	}
	detach, err := a.Attach(callCtx(), plain, from, func(ch workspace.ChatChunk) {
		if c.emit != nil {
			c.emit("chat", ChatEvent{Session: id, Event: ch.Event, Seq: ch.Seq, Gap: ch.Gap})
		}
	})
	if err != nil {
		return err
	}
	c.mu.Lock()
	if c.attached == nil {
		c.attached = map[string]func(){}
	}
	prev := c.attached[id]
	c.attached[id] = detach
	c.mu.Unlock()
	if prev != nil {
		prev()
	}
	server, session, _ := splitID(id)
	c.rememberTab(server, session, "")
	return nil
}

// Detach is bound: stops the events of conversation id without ending it (a
// tab unmounting).
func (c *ChatService) Detach(id string) error {
	if _, _, remote, err := c.remoteOf(id); remote && err != nil {
		return err
	}
	c.mu.Lock()
	detach := c.attached[id]
	delete(c.attached, id)
	c.mu.Unlock()
	if detach != nil {
		detach()
	}
	return nil
}

// detachAll stops every remote attachment.
func (c *ChatService) detachAll() {
	c.mu.Lock()
	all := c.attached
	c.attached = nil
	c.mu.Unlock()
	for _, detach := range all {
		detach()
	}
}
