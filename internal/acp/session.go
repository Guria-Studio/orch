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
		LoadSession     bool `json:"loadSession"`
		MCPCapabilities struct {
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

// EnvVar is one variable of an MCP server's environment.
type EnvVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// ConfigOption is one of the session's settings (model, reasoning effort,
// mode…) and its choices.
type ConfigOption struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Category     string `json:"category"`
	Type         string `json:"type"`
	CurrentValue any    `json:"currentValue"`
	Options      []struct {
		Value string `json:"value"`
		Name  string `json:"name"`
	} `json:"options"`
}

// Session is an open conversation.
type Session struct {
	ID            string         `json:"sessionId"`
	ConfigOptions []ConfigOption `json:"configOptions"`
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
// the choices the agent offered; the error lists them.
func (c *Client) SetOption(ctx context.Context, s Session, category, value string) error {
	opt, ok := s.Option(category)
	if !ok {
		return fmt.Errorf("acp: the agent offers no %s setting", category)
	}
	var values []string
	found := false
	for _, o := range opt.Options {
		values = append(values, o.Value)
		if o.Value == value {
			found = true
		}
	}
	if !found {
		return fmt.Errorf("acp: %s %q is not one the agent offers; it offers %s", category, value, strings.Join(values, ", "))
	}
	if err := c.Call(ctx, "session/set_config_option", map[string]any{
		"sessionId": s.ID, "configId": opt.ID, "value": value,
	}, nil); err != nil {
		return fmt.Errorf("acp session/set_config_option %s: %w", opt.ID, err)
	}
	return nil
}

// Prompt sends text as the user's turn and waits for the turn to end; the
// updates stream to OnUpdate meanwhile. It returns the stop reason: end_turn,
// max_tokens, max_turn_requests, refusal or cancelled.
func (c *Client) Prompt(ctx context.Context, sessionID, text string) (string, error) {
	var res struct {
		StopReason string `json:"stopReason"`
	}
	err := c.Call(ctx, "session/prompt", map[string]any{
		"sessionId": sessionID,
		"prompt":    []map[string]string{{"type": "text", "text": text}},
	}, &res)
	if err != nil {
		return "", fmt.Errorf("acp session/prompt: %w", err)
	}
	return res.StopReason, nil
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
