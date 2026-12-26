package main

import (
	"context"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/chat"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// maxMentions is how many matches FindMentions returns.
const maxMentions = local.MaxMentions

// PromptBlock is one part of a message the window sends (moved to the
// workspace seam, F8.1): Kind "text", "resource_link" (an @-mention, a path
// relative to the conversation's folder) or "image".
type PromptBlock = workspace.PromptBlock

// SendBlocks starts a turn with blocks: text, @-mentions and images (see
// PromptBlock). Send is the same with one text block. The blocks are checked
// and the mentions made links by local.Chats (F8.2), the server's for a
// remote conversation.
func (c *ChatService) SendBlocks(id string, blocks []PromptBlock) error {
	if a, plain, remote, err := c.remoteOf(id); remote {
		if err != nil {
			return err
		}
		return c.sending(id, func() error { return a.SendBlocks(callCtx(), plain, blocks) })
	}
	s, err := c.session(id)
	if err != nil {
		return err
	}
	return s.chats.SendBlocks(callCtx(), s.id, blocks)
}

// Commands is the agent's latest slash-command list: empty when it sent
// none. A command runs as a message starting with "/name".
func (c *ChatService) Commands(id string) ([]acp.AvailableCommand, error) {
	s, err := c.session(id)
	if err != nil {
		return nil, err
	}
	return s.chats.Commands(callCtx(), s.id)
}

// Capabilities is what the agent accepts in a message (images…).
func (c *ChatService) Capabilities(id string) (chat.Capabilities, error) {
	s, err := c.session(id)
	if err != nil {
		return chat.Capabilities{}, err
	}
	return s.chats.Capabilities(callCtx(), s.id)
}

// FindMentions is bound: the files and folders below root to @-mention for
// query, in walk order, up to 50 (local.Files.FindMentions): those whose name
// contains it, ignoring case, or, for a query with a slash, whose path does.
// .git and node_modules are skipped, as Find skips them.
func (f *Files) FindMentions(root, query string) ([]Entry, error) {
	return f.localFiles("").FindMentions(context.Background(), root, query)
}
