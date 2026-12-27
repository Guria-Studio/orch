package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// InitializeResult is what the agent says about itself.
type InitializeResult struct {
	ProtocolVersion int `json:"protocolVersion"`
	AgentInfo       struct {
		Name    string `json:"name"`
		Title   string `json:"title"`
		Version string `json:"version"`
	} `json:"agentInfo"`
	AgentCapabilities struct {
		LoadSession        bool               `json:"loadSession"`
		PromptCapabilities PromptCapabilities `json:"promptCapabilities"`
		MCPCapabilities    struct {
			HTTP bool `json:"http"`
			SSE  bool `json:"sse"`
		} `json:"mcpCapabilities"`
	} `json:"agentCapabilities"`
}

// Initialize negotiates the protocol. clientName and clientVersion name the
// client to the agent.
func (c *Client) Initialize(ctx context.Context, clientName, clientVersion string) (InitializeResult, error) {
	var res InitializeResult
	err := c.Call(ctx, "initialize", map[string]any{
		"protocolVersion": ProtocolVersion,
		"clientCapabilities": map[string]any{
			"fs":       map[string]bool{"readTextFile": false, "writeTextFile": false},
			"terminal": false,
		},
		"clientInfo": map[string]string{"name": clientName, "version": clientVersion},
	}, &res)
	if err != nil {
		return res, fmt.Errorf("acp initialize: %w", err)
	}
	if res.ProtocolVersion != ProtocolVersion {
		return res, fmt.Errorf("acp: the agent speaks protocol version %d; orch speaks %d", res.ProtocolVersion, ProtocolVersion)
	}
	return res, nil
}

// MCPServer is a stdio MCP server the agent should connect to.
type MCPServer struct {
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Env     []EnvVar `json:"env"`
}

// MarshalJSON sends args and env as lists, empty when there is nothing to
// set: an agent that checks the shape refuses a null.
func (m MCPServer) MarshalJSON() ([]byte, error) {
	type plain MCPServer
	if m.Args == nil {
		m.Args = []string{}
	}
	if m.Env == nil {
		m.Env = []EnvVar{}
	}
	return json.Marshal(plain(m))
}

// EnvVar is one variable of an MCP server's environment.
type EnvVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// ConfigOption is one of the session's settings (model, reasoning effort,
// mode…) and its choices. Options is the agent's list as it sent it — flat
// {value, name, description} entries, or groups {group, name, options}
// (codex-acp's modes) — and goes to the window unchanged; Choices reads it.
type ConfigOption struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Description  string          `json:"description,omitempty"`
	Category     string          `json:"category"`
	Type         string          `json:"type"`
	CurrentValue any             `json:"currentValue"`
	Options      json.RawMessage `json:"options,omitempty"`
}

// Choice is one value an option offers; Group is the name of the group it
// came in, "" for a flat list.
type Choice struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Group       string `json:"group,omitempty"`
}

// Choices is the option's values, groups flattened in order.
func (o ConfigOption) Choices() []Choice {
	var entries []struct {
		Value       string          `json:"value"`
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Group       string          `json:"group"`
		Options     json.RawMessage `json:"options"`
	}
	if len(o.Options) == 0 || json.Unmarshal(o.Options, &entries) != nil {
		return nil
	}
	var out []Choice
	for _, e := range entries {
		if e.Group == "" && len(e.Options) == 0 {
			out = append(out, Choice{Value: e.Value, Name: e.Name, Description: e.Description})
			continue
		}
		label := e.Name
		if label == "" {
			label = e.Group
		}
		for _, c := range (ConfigOption{Options: e.Options}).Choices() {
			c.Group = label
			out = append(out, c)
		}
	}
	return out
}

// Modes is the session's mode list (session/new's modes), for an agent that
// advertises modes this way rather than (or as well as) as a mode option.
type Modes struct {
	CurrentModeID  string `json:"currentModeId"`
	AvailableModes []Mode `json:"availableModes"`
}

// Mode is one mode the agent offers.
type Mode struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Usage is a usage_update: the context window's tokens in use and its size,
// and the session's cost so far when the agent reports one.
type Usage struct {
	Used uint64 `json:"used"`
	Size uint64 `json:"size"`
	Cost *Cost  `json:"cost,omitempty"`
}

// Cost is an amount spent.
type Cost struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
}

// Session is an open conversation.
type Session struct {
	ID            string                     `json:"sessionId"`
	ConfigOptions []ConfigOption             `json:"configOptions"`
	Modes         *Modes                     `json:"modes,omitempty"`
	Meta          map[string]json.RawMessage `json:"_meta,omitempty"`
}

// MetaModel is the model a _meta names (claude-agent-acp's "_claude/model":
// an id, or an object with one), or "".
func MetaModel(meta map[string]json.RawMessage) string {
	raw, ok := meta["_claude/model"]
	if !ok {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var o struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Model string `json:"model"`
	}
	if json.Unmarshal(raw, &o) == nil {
		for _, v := range []string{o.Name, o.ID, o.Model} {
			if v != "" {
				return v
			}
		}
	}
	return ""
}

// NewSession opens a session in cwd with the given MCP servers.
func (c *Client) NewSession(ctx context.Context, cwd string, mcp []MCPServer) (Session, error) {
	if mcp == nil {
		mcp = []MCPServer{}
	}
	var s Session
	if err := c.Call(ctx, "session/new", map[string]any{"cwd": cwd, "mcpServers": mcp}, &s); err != nil {
		return s, fmt.Errorf("acp session/new: %w", err)
	}
	if s.ID == "" {
		return s, fmt.Errorf("acp session/new: the agent returned no session id")
	}
	return s, nil
}

// LoadSession resumes the session id in cwd with session/load, for an agent
// whose initialize said loadSession (the protocol forbids the call
// otherwise). The agent replays the whole conversation as session/update
// notifications before it answers, so they reach OnUpdate before LoadSession
// returns. The answer may carry the session's options and modes, or nothing.
func (c *Client) LoadSession(ctx context.Context, id, cwd string, mcp []MCPServer) (Session, error) {
	if mcp == nil {
		mcp = []MCPServer{}
	}
	var s Session
	if err := c.Call(ctx, "session/load", map[string]any{"sessionId": id, "cwd": cwd, "mcpServers": mcp}, &s); err != nil {
		return s, fmt.Errorf("acp session/load: %w", err)
	}
	s.ID = id
	return s, nil
}

// Option is the session's config option in category (model, thought_level…),
// or false.
func (s Session) Option(category string) (ConfigOption, bool) {
	for _, o := range s.ConfigOptions {
		if o.Category == category {
			return o, true
		}
	}
	return ConfigOption{}, false
}

// SetOption sets the session's option in category to value, checked against
// the choices the agent offered; the error lists them. It returns the
// session's options as the agent answered — the whole new list, which can
// differ beyond the one set (effort levels follow the model) — or nil when
// the answer carried none.
func (c *Client) SetOption(ctx context.Context, s Session, category, value string) ([]ConfigOption, error) {
	opt, ok := s.Option(category)
	if !ok {
		return nil, fmt.Errorf("acp: the agent offers no %s setting", category)
	}
	var values []string
	found := false
	for _, o := range opt.Choices() {
		values = append(values, o.Value)
		if o.Value == value {
			found = true
		}
	}
	if !found {
		return nil, fmt.Errorf("acp: %s %q is not one the agent offers; it offers %s", category, value, strings.Join(values, ", "))
	}
	var res struct {
		ConfigOptions *[]ConfigOption `json:"configOptions"`
	}
	if err := c.Call(ctx, "session/set_config_option", map[string]any{
		"sessionId": s.ID, "configId": opt.ID, "value": value,
	}, &res); err != nil {
		return nil, fmt.Errorf("acp session/set_config_option %s: %w", opt.ID, err)
	}
	if res.ConfigOptions == nil {
		return nil, nil
	}
	if *res.ConfigOptions == nil {
		return []ConfigOption{}, nil
	}
	return *res.ConfigOptions, nil
}

// SetMode switches the session to modeID with session/set_mode, for an
// agent that advertises modes (Session.Modes) rather than a mode option.
func (c *Client) SetMode(ctx context.Context, sessionID, modeID string) error {
	if err := c.Call(ctx, "session/set_mode", map[string]any{"sessionId": sessionID, "modeId": modeID}, nil); err != nil {
		return fmt.Errorf("acp session/set_mode %s: %w", modeID, err)
	}
	return nil
}

// StateUpdate is what a session/update changes in the session's state:
// the whole option list (config_option_update), the current mode
// (current_mode_update), the context window and cost (usage_update), and the
// model an update's _meta names.
type StateUpdate struct {
	Kind          string
	ConfigOptions []ConfigOption // config_option_update: never nil
	CurrentModeID string         // current_mode_update
	Usage         *Usage         // usage_update
	Model         string         // _meta["_claude/model"], any update
}

// ReadStateUpdate reads a session/update's params; ok is false when the
// update changes none of the session's state.
func ReadStateUpdate(params json.RawMessage) (StateUpdate, bool) {
	var p struct {
		Meta   map[string]json.RawMessage `json:"_meta"`
		Update struct {
			Kind          string                     `json:"sessionUpdate"`
			ConfigOptions []ConfigOption             `json:"configOptions"`
			CurrentModeID string                     `json:"currentModeId"`
			Used          uint64                     `json:"used"`
			Size          uint64                     `json:"size"`
			Cost          *Cost                      `json:"cost"`
			Meta          map[string]json.RawMessage `json:"_meta"`
		} `json:"update"`
	}
	if json.Unmarshal(params, &p) != nil {
		return StateUpdate{}, false
	}
	u := StateUpdate{Kind: p.Update.Kind, Model: MetaModel(p.Update.Meta)}
	if u.Model == "" {
		u.Model = MetaModel(p.Meta)
	}
	changed := u.Model != ""
	switch u.Kind {
	case "config_option_update":
		u.ConfigOptions = p.Update.ConfigOptions
		if u.ConfigOptions == nil {
			u.ConfigOptions = []ConfigOption{}
		}
		changed = true
	case "current_mode_update":
		u.CurrentModeID = p.Update.CurrentModeID
		changed = changed || u.CurrentModeID != ""
	case "usage_update":
		u.Usage = &Usage{Used: p.Update.Used, Size: p.Update.Size, Cost: p.Update.Cost}
		changed = true
	}
	if !changed {
		return StateUpdate{}, false
	}
	return u, true
}

// Prompt sends text as the user's turn and waits for the turn to end; the
// updates stream to OnUpdate meanwhile. It returns the stop reason: end_turn,
// max_tokens, max_turn_requests, refusal or cancelled.
func (c *Client) Prompt(ctx context.Context, sessionID, text string) (string, error) {
	return c.PromptBlocks(ctx, sessionID, []ContentBlock{TextBlock(text)})
}

// Cancel asks the agent to stop the session's turn.
func (c *Client) Cancel(sessionID string) error {
	return c.Notify("session/cancel", map[string]string{"sessionId": sessionID})
}

// Update is the part of a session/update orch reads.
type Update struct {
	SessionID string `json:"sessionId"`
	Update    struct {
		Kind    string          `json:"sessionUpdate"`
		Content json.RawMessage `json:"content"`
		Cost    *struct {
			Amount   float64 `json:"amount"`
			Currency string  `json:"currency"`
		} `json:"cost"`
		Used uint64 `json:"used"`
		Size uint64 `json:"size"`
	} `json:"update"`
}

// Text is an agent_message_chunk's text, or "".
func (u Update) Text() string {
	if u.Update.Kind != "agent_message_chunk" {
		return ""
	}
	var c struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(u.Update.Content, &c) == nil && c.Type == "text" {
		return c.Text
	}
	return ""
}
