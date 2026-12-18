package acp

import (
	"context"
	"encoding/json"
	"fmt"
)

// PromptCapabilities are the content kinds an agent accepts in a prompt
// beyond the baseline every agent must take: text and resource links.
type PromptCapabilities struct {
	Image           bool `json:"image"`
	Audio           bool `json:"audio"`
	EmbeddedContext bool `json:"embeddedContext"`
}

// ContentBlock is one block of a session/prompt: text, a resource link (a
// file the agent can read itself, by URI) or an image (base64 data). Only the
// fields of its Type go on the wire.
type ContentBlock struct {
	Type     string // text, resource_link, image
	Text     string // text
	URI      string // resource_link
	Name     string // resource_link
	MimeType string // resource_link (optional), image
	Data     string // image, base64
}

// TextBlock is a text block.
func TextBlock(text string) ContentBlock { return ContentBlock{Type: "text", Text: text} }

// ResourceLinkBlock links a resource by uri; mimeType may be "".
func ResourceLinkBlock(uri, name, mimeType string) ContentBlock {
	return ContentBlock{Type: "resource_link", URI: uri, Name: name, MimeType: mimeType}
}

// ImageBlock is an image, its data base64.
func ImageBlock(mimeType, data string) ContentBlock {
	return ContentBlock{Type: "image", MimeType: mimeType, Data: data}
}

// MarshalJSON writes the block in its kind's shape.
func (b ContentBlock) MarshalJSON() ([]byte, error) {
	switch b.Type {
	case "text":
		return json.Marshal(struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}{b.Type, b.Text})
	case "resource_link":
		return json.Marshal(struct {
			Type     string `json:"type"`
			URI      string `json:"uri"`
			Name     string `json:"name"`
			MimeType string `json:"mimeType,omitempty"`
		}{b.Type, b.URI, b.Name, b.MimeType})
	case "image":
		return json.Marshal(struct {
			Type     string `json:"type"`
			MimeType string `json:"mimeType"`
			Data     string `json:"data"`
		}{b.Type, b.MimeType, b.Data})
	}
	return nil, fmt.Errorf("acp: no content block of type %q", b.Type)
}

// PromptBlocks sends blocks as the user's turn and waits for it to end, as
// Prompt does for text alone.
func (c *Client) PromptBlocks(ctx context.Context, sessionID string, blocks []ContentBlock) (string, error) {
	var res struct {
		StopReason string `json:"stopReason"`
	}
	err := c.Call(ctx, "session/prompt", map[string]any{"sessionId": sessionID, "prompt": blocks}, &res)
	if err != nil {
		return "", fmt.Errorf("acp session/prompt: %w", err)
	}
	return res.StopReason, nil
}

// AvailableCommand is one of the session's slash commands. A person runs it
// by sending a prompt whose text starts with "/name".
type AvailableCommand struct {
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Input       *CommandInput `json:"input,omitempty"` // nil: it takes no input
}

// CommandInput says what a command expects after its name.
type CommandInput struct {
	Hint string `json:"hint"`
}

// CommandsUpdate is the command list of an available_commands_update (a
// session/update's params), never nil when ok; ok is false for any other
// update.
func CommandsUpdate(params json.RawMessage) ([]AvailableCommand, bool) {
	var u struct {
		Update struct {
			Kind     string             `json:"sessionUpdate"`
			Commands []AvailableCommand `json:"availableCommands"`
		} `json:"update"`
	}
	if json.Unmarshal(params, &u) != nil || u.Update.Kind != "available_commands_update" {
		return nil, false
	}
	if u.Update.Commands == nil {
		u.Update.Commands = []AvailableCommand{}
	}
	return u.Update.Commands, true
}
