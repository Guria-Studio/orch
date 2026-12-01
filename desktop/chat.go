package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"sync"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/chat"
	"github.com/Guria-Studio/orch/internal/config"
)

// ChatService holds the window's conversations (bound as a service). Each
// event goes to the window as a "chat" event: {session, event}.
type ChatService struct {
	emit func(name string, data any)

	mu       sync.Mutex
	next     int
	sessions map[string]*chat.Session
}

func newChatService() *ChatService {
	return &ChatService{sessions: map[string]*chat.Session{}}
}

// ChatEvent is what the window receives.
type ChatEvent struct {
	Session string     `json:"session"`
	Event   chat.Event `json:"event"`
}

// Opened describes a new conversation.
type Opened struct {
	ID      string             `json:"id"`
	Agent   string             `json:"agent"`
	Version string             `json:"version"`
	Options []acp.ConfigOption `json:"options"`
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
	c.next++
	key := strconv.Itoa(c.next)
	c.mu.Unlock()
	s, err := chat.Open(context.Background(), chat.Options{
		Argv: argv, Dir: projectDir, MCP: orchServer(projectDir),
		Client: "orch-desktop", Version: version,
		Emit: func(e chat.Event) {
			if c.emit != nil {
				c.emit("chat", ChatEvent{Session: key, Event: e})
			}
		},
	})
	if err != nil {
		return Opened{}, err
	}
	if model != "" {
		if err := s.SetOption(context.Background(), "model", model); err != nil {
			_ = s.Close()
			return Opened{}, err
		}
	}
	c.mu.Lock()
	c.sessions[key] = s
	c.mu.Unlock()
	name, ver := s.Agent()
	return Opened{ID: key, Agent: name, Version: ver, Options: s.ConfigOptions()}, nil
}

func (c *ChatService) session(id string) (*chat.Session, error) {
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
	return s.SetOption(context.Background(), category, value)
}

// Cancel stops the running turn.
func (c *ChatService) Cancel(id string) error {
	s, err := c.session(id)
	if err != nil {
		return err
	}
	return s.Cancel()
}

// Close ends a conversation and its agent.
func (c *ChatService) Close(id string) error {
	c.mu.Lock()
	s := c.sessions[id]
	delete(c.sessions, id)
	c.mu.Unlock()
	if s == nil {
		return nil
	}
	return s.Close()
}

// ServiceShutdown stops every agent the window started.
func (c *ChatService) ServiceShutdown() error {
	c.mu.Lock()
	all := c.sessions
	c.sessions = map[string]*chat.Session{}
	c.mu.Unlock()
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
