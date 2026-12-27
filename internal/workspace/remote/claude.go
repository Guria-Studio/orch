package remote

import (
	"context"
	"errors"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// GrantClaude is local.GrantClaude by the server's part (claude.grant).
func (c *Client) GrantClaude(ctx context.Context, root string, rules []string) ([]string, error) {
	return c.claude(ctx, wire.MethodClaudeGrant, root, rules)
}

// RemoveClaude is local.RemoveClaude by the server's part (claude.remove).
func (c *Client) RemoveClaude(ctx context.Context, root string, rules []string) ([]string, error) {
	return c.claude(ctx, wire.MethodClaudeRemove, root, rules)
}

// LeaveClaude is local.LeaveClaude by the server's part (claude.leave).
func (c *Client) LeaveClaude(ctx context.Context, root string, ids []string) ([]string, error) {
	return c.claude(ctx, wire.MethodClaudeLeave, root, ids)
}

// claude sends one decision. A server's part from before the request writes
// nothing and is claude.server_unsupported.
func (c *Client) claude(ctx context.Context, method, root string, rules []string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, fileDeadline)
	defer cancel()
	params := struct {
		Root  string   `json:"root"`
		Rules []string `json:"rules"`
	}{root, rules}
	var got struct {
		Rules []string `json:"rules"`
	}
	if err := c.conn.Call(ctx, method, params, &got); err != nil {
		var rerr *wire.Error
		if errors.As(err, &rerr) && rerr.Code == wire.CodeMethodNotFound {
			return nil, workspace.NewCoded("claude.server_unsupported", "the orch of this server is too old to record permissions: update it; nothing was written")
		}
		return nil, err
	}
	return got.Rules, nil
}
