package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/chat"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// ChatService holds the window's conversations (bound as a service). Each
// event goes to the window as a "chat" event: {session, event}. The agents
// of this Mac's folders run in local.Chats (F8.2): this service keys them by
// the id the page holds, saves their transcripts (chat_store.go) and routes
// a folder or id on a server to its client.
type ChatService struct {
	emit func(name string, data any)
	// ctx lives as long as the service: the calls it makes to an agent that
	// may never answer end with it.
	ctx  context.Context
	stop context.CancelFunc

	// local runs this Mac's conversations; shutdown ends them, those still
	// starting too.
	local *local.Chats

	mu       sync.Mutex
	closed   bool
	opening  sync.WaitGroup
	sessions map[string]*conversation
	// resuming holds, by id, what one Resume at a time waits on.
	resuming map[string]*sync.Mutex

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
	// opened or attached to, for Save and Live.
	attached map[string]func()
	remote   map[string]*remoteChat
	// asked is, by qualified folder and agent id, the folder's own command
	// its server last refused to start until allowed (untrustedOnServer):
	// the one TrustAgentCommand may allow there.
	asked map[[2]string][]string
}

// remoteChat is what Save keeps of a conversation that runs on a server, and
// what Live says of it without asking the server.
type remoteChat struct {
	dir   string // the qualified folder it runs in
	agent string // the agent id it was started with
	// opened is what the server answered when it was opened here; of one
	// attached from its saved file only how the agent named itself.
	opened Opened
	// As the messages sent from here and the events attached tell, guarded
	// by ChatService.mu: a turn is in progress; its agent ended on its own.
	running, ended bool
}

// conversation is a local conversation as the service knows it: the key it
// has here maps to the id local.Chats gave it.
type conversation struct {
	chats   *local.Chats
	id      string // the id on chats
	dir     string // the folder it runs in
	agent   string // the agent id it was started with
	name    string // how the agent named itself
	version string
	// replaced is set when Resume starts another agent under the same id:
	// what this one still has to say reaches nobody.
	replaced *atomic.Bool
}

// Agent is how the agent named itself and its version.
func (s *conversation) Agent() (name, version string) { return s.name, s.version }

// ID is the agent's ACP session, which a later start can resume.
func (s *conversation) ID() string {
	id, _ := s.chats.SessionID(s.id)
	return id
}

// openTimeout bounds an agent's start: launch, initialize, session/new and
// the model. npx may download the agent the first time.
var openTimeout = 2 * time.Minute

// optionTimeout bounds a running agent's answer to an option change: an
// agent that never answers must not hang the window's call.
var optionTimeout = 30 * time.Second

func newChatService() *ChatService {
	ctx, stop := context.WithCancel(context.Background())
	c := &ChatService{ctx: ctx, stop: stop, sessions: map[string]*conversation{}, dir: conversationsDir()}
	c.local = local.NewChats(local.ChatOptions{
		Admit: c.admitRoot, Version: version, Client: "orch-desktop", MCP: orchServer,
		OpenTimeout: openTimeout, OptionTimeout: optionTimeout,
		// A folder's own acp.agents command runs only once allowed (agenttrust.go).
		Approve: c.approveAgent,
	})
	return c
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
	return c.local.IDs(callCtx(), projectDir)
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

	// The agent runs in local.Chats, which bounds its start by openTimeout;
	// its events reach the window as they come, from the first one.
	agent, _ := acp.SplitSpec(spec)
	replaced := &atomic.Bool{}
	o, err := c.local.OpenAttached(c.ctx, projectDir, spec, resume, func(ch workspace.ChatChunk) {
		if c.emit != nil && !replaced.Load() {
			c.emit("chat", ChatEvent{Session: key, Event: ch.Event})
		}
	})
	if err != nil {
		return Opened{}, err
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		_ = c.local.Close(c.ctx, o.ID)
		return Opened{}, errors.New("orch is closing")
	}
	c.sessions[key] = &conversation{chats: c.local, id: o.ID, dir: projectDir, agent: agent, name: o.Agent, version: o.Version, replaced: replaced}
	c.mu.Unlock()
	o.ID = key
	return o, nil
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

// LiveChat is a conversation still running on this Mac, or on a server this
// process is attached to: what a page that was loaded again takes it back with.
type LiveChat struct {
	Chat    Opened `json:"chat"` // as it is now, under the desktop's id
	Folder  string `json:"folder"`
	AgentID string `json:"agentId"`
	Running bool   `json:"running"` // a turn is in progress
}

// Live is bound: the conversations still running, ordered by id: this Mac's,
// and those on servers with an attachment here (none at a new start). It asks
// no server: one of those is as this side last knew it, and the page calls
// Attach again for its state and the requests it waits on.
func (c *ChatService) Live() ([]LiveChat, error) {
	out := []LiveChat{}
	for key, s := range c.held() {
		o, err := s.chats.Opened(s.id)
		if err != nil {
			continue // its agent ended on its own
		}
		running, err := s.chats.Busy(s.id)
		if err != nil {
			continue
		}
		o.ID = key
		out = append(out, LiveChat{Chat: o, Folder: s.dir, AgentID: s.agent, Running: running})
	}
	c.mu.Lock()
	for id := range c.attached {
		if r := c.remote[id]; r != nil && !r.ended {
			o := r.opened
			o.ID, o.Resumed = id, true
			out = append(out, LiveChat{Chat: o, Folder: r.dir, AgentID: r.agent, Running: r.running})
		}
	}
	c.mu.Unlock()
	slices.SortFunc(out, func(a, b LiveChat) int { return strings.Compare(a.Chat.ID, b.Chat.ID) })
	return out, nil
}

// QuitChat names a conversation a quit would stop in the middle of a turn.
type QuitChat struct {
	Agent  string `json:"agent"`
	Folder string `json:"folder"`
}

// runningTurns are the local conversations in the middle of a turn, by id. It
// runs on the app's main thread while quitting: it only takes mutexes and
// reads flags, and never waits for an agent.
func (c *ChatService) runningTurns() []QuitChat {
	held := c.held()
	out := []QuitChat{}
	for _, key := range slices.Sorted(maps.Keys(held)) {
		s := held[key]
		if busy, err := s.chats.Busy(s.id); err != nil || !busy {
			continue
		}
		agent := s.name
		if agent == "" {
			agent = s.agent
		}
		out = append(out, QuitChat{Agent: agent, Folder: s.dir})
	}
	return out
}

// resumeLock makes the Resume calls of one conversation take turns, so two
// at once start one agent; it returns the unlock.
func (c *ChatService) resumeLock(id string) func() {
	c.mu.Lock()
	m := c.resuming[id]
	if m == nil {
		if c.resuming == nil {
			c.resuming = map[string]*sync.Mutex{}
		}
		m = &sync.Mutex{}
		c.resuming[id] = m
	}
	c.mu.Unlock()
	m.Lock()
	return m.Unlock
}

// held is a copy of the local conversations, by the id the page holds.
func (c *ChatService) held() map[string]*conversation {
	c.mu.Lock()
	defer c.mu.Unlock()
	return maps.Clone(c.sessions)
}

// Send starts a turn.
func (c *ChatService) Send(id, prompt string) error {
	if a, plain, remote, err := c.remoteOf(id); remote {
		if err != nil {
			return err
		}
		return c.sending(id, func() error { return a.Send(callCtx(), plain, prompt) })
	}
	s, err := c.session(id)
	if err != nil {
		return err
	}
	return s.chats.Send(callCtx(), s.id, prompt)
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
	return s.chats.Answer(callCtx(), s.id, request, option)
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
	return s.chats.SetOption(c.ctx, s.id, category, value)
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
	return s.chats.SetMode(c.ctx, s.id, modeID)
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
	return s.chats.State(callCtx(), s.id)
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
	return s.chats.Cancel(callCtx(), s.id)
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
	// Forgotten first, so a Resume waiting its turn finds nothing to start;
	// one already starting an agent is waited for, and closed once started.
	// Only this call waits: quitting does not come through here.
	c.forget(id)
	defer c.resumeLock(id)()
	c.mu.Lock()
	s := c.sessions[id]
	delete(c.sessions, id)
	c.mu.Unlock()
	c.forget(id)
	if s == nil {
		return nil
	}
	if err := s.chats.Close(callCtx(), s.id); err != nil && !errors.Is(err, local.ErrNoChat) {
		return err
	}
	return nil
}

// ServiceShutdown stops every agent the window started, those still
// starting included, and waits for them.
func (c *ChatService) ServiceShutdown() error {
	c.mu.Lock()
	c.closed = true
	c.sessions = map[string]*conversation{}
	c.mu.Unlock()
	c.stop()
	if c.local != nil {
		c.local.Shutdown()
	}
	c.opening.Wait()
	c.detachAll()
	return nil
}

// configuredAgents is projectDir's acp.agents (local.ConfiguredAgents).
func configuredAgents(projectDir string) (map[string][]string, error) {
	return local.ConfiguredAgents(projectDir)
}

// orchServer gives the agent orch's MCP tools from the app's orch (the
// bundled build, else PATH's: localorch.go); without one the conversation
// runs without them.
func orchServer(projectDir string) []acp.MCPServer {
	orch := appOrch().resolve().Path
	if orch == "" {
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
	r, err := c.admitRoot(c.ctx, dir)
	if err != nil {
		return err
	}
	return r.Close()
}

// admitRoot is admit with the folder's os.Root, which local.Chats takes as
// its Admit.
func (c *ChatService) admitRoot(_ context.Context, dir string) (*os.Root, error) {
	if c.projects == nil {
		return nil, local.ErrNotAdded(dir)
	}
	return (&Files{projects: c.projects}).open(dir)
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
	// The server starts the folder's own agent command only as allowed here
	// (agenttrust.go): send what the person allowed, ask on its refusal.
	agent, _ := acp.SplitSpec(spec)
	ctx := callCtx()
	if c.projects != nil {
		ctx = workspace.WithTrustedCommand(ctx, c.projects.trustedCommand(dir, agent))
	}
	o, err := h.Agents().Open(ctx, path, spec, resume)
	if err != nil {
		return Opened{}, c.untrustedOnServer(dir, agent, err)
	}
	session := o.ID
	o.ID = qualifyID(server, session)
	c.knowRemote(o.ID, &remoteChat{dir: dir, agent: agent, opened: o}, true)
	c.rememberTab(server, session, o.Agent)
	return o, nil
}

// knowRemote keeps r as remote conversation id. One known already is replaced
// when it was just opened, and kept when it is only attached to again.
func (c *ChatService) knowRemote(id string, r *remoteChat, opened bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.remote == nil {
		c.remote = map[string]*remoteChat{}
	}
	if opened || c.remote[id] == nil {
		c.remote[id] = r
	}
}

// sending runs send, which starts a turn of remote conversation id, and keeps
// for Live that the turn runs: until its end is heard, or not at all when the
// message is refused and none ran before.
func (c *ChatService) sending(id string, send func() error) error {
	c.mu.Lock()
	r := c.remote[id]
	if r == nil {
		c.mu.Unlock()
		return send()
	}
	was := r.running
	r.running = true
	c.mu.Unlock()
	err := send()
	if err != nil && !was {
		c.mu.Lock()
		r.running = false
		c.mu.Unlock()
	}
	return err
}

// heard keeps, for Live, what an event of remote conversation id ends.
func (c *ChatService) heard(id, kind string) {
	if kind != chat.KindTurnEnd && kind != chat.KindEnded {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if r := c.remote[id]; r != nil {
		r.running = false
		r.ended = r.ended || kind == chat.KindEnded
	}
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
// backlog the server holds, its state and what it waits on, then live) as
// "chat" events. Attaching again replaces the earlier attachment. The server
// lets an event go once it was sent to the window, whether or not a page was
// there to show it. A local conversation already sends its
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
	// One not opened here was woken from its saved file.
	if path, err := c.savedPath(id); err == nil {
		if sv, err := readSaved(path); err == nil {
			c.knowRemote(id, &remoteChat{dir: sv.Folder, agent: sv.Agent, opened: Opened{Agent: sv.AgentName}}, false)
		}
	}
	detach, err := a.Attach(callCtx(), plain, from, func(ch workspace.ChatChunk) {
		c.heard(id, ch.Event.Kind)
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
