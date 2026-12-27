package daemon

import (
	"context"
	"encoding/json"
	"path/filepath"

	"github.com/Guria-Studio/orch/internal/grants"
	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// claude.grant, claude.remove and claude.leave: the app's window deciding a folder's claude
// allow rules. The folder is admitted as for every file write, and the one
// file written outside it, the record in this user's ~/.orch, is chosen here.

type claudeParams struct {
	Root  string   `json:"root"`
	Rules []string `json:"rules"`
}

type claudeResult struct {
	Rules []string `json:"rules"`
}

func (c *conn) claudeHandlers() map[string]wire.Handler {
	call := func(decide func(record, root string, rules []string) ([]string, error)) wire.Handler {
		return func(ctx context.Context, params json.RawMessage) (any, error) {
			var p claudeParams
			if err := decode(params, &p); err != nil {
				return nil, err
			}
			if err := c.d.checkRegistered(p.Root); err != nil {
				return nil, err
			}
			dir, err := local.Admit(ctx, c.d.folders.roots, p.Root)
			if err != nil {
				return nil, err
			}
			_ = dir.Close() // opened to be admitted
			rules, err := decide(filepath.Join(c.d.home, ".orch", grants.Name), p.Root, p.Rules)
			if err != nil {
				return nil, err
			}
			return claudeResult{rules}, nil
		}
	}
	return map[string]wire.Handler{
		wire.MethodClaudeGrant:  call(local.GrantClaude),
		wire.MethodClaudeRemove: call(local.RemoveClaude),
		wire.MethodClaudeLeave:  call(local.LeaveClaude),
	}
}
