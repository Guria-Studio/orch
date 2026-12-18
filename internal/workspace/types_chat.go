package workspace

import (
	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/chat"
)

// The agents' and chats' types, moved from the desktop (agents.go, chat.go,
// prompt.go) with aliases left there; their JSON is what the page has always
// read (arch 002, *Interfaces*, F8.1).

// AgentInfo is one agent the picker offers.
type AgentInfo struct {
	// ID is what ChatService.Open takes (before any "/<model>").
	ID   string `json:"id"`
	Name string `json:"name"`
	// CLI is the knownCLIs id it drives ("claude", "agy"…), "" for an agent
	// of the project's acp.agents that orch does not know.
	CLI string `json:"cli"`
	// Via says how it was found: "PATH", "install dir", "config" (or a "+" of
	// two), or "acp.agents".
	Via string `json:"via"`
	// Launch is how a chat starts it: "npx", "uvx", "binary" or "acp.agents".
	Launch string `json:"launch"`
	// ChatError is why a chat cannot start it on this machine; "" when it can.
	ChatError string `json:"chatError"`
	// Terminal: its CLI's binary was found, so a terminal tab can run it.
	Terminal bool `json:"terminal"`
}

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

// PromptBlock is one part of a message the window sends: Kind "text" (Text),
// "resource_link" (Path: a file or folder relative to the conversation's
// folder, an @-mention) or "image" (MimeType, Data in base64). The window
// never names an absolute path or a URI: the serving side makes the file://
// link.
type PromptBlock struct {
	Kind     string `json:"kind"`
	Text     string `json:"text,omitempty"`
	Path     string `json:"path,omitempty"`
	Name     string `json:"name,omitempty"`     // ignored: a mention is named by its path
	MimeType string `json:"mimeType,omitempty"` // an image's; a mention's, optional
	Data     string `json:"data,omitempty"`
}
