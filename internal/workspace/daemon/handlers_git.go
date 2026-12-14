package daemon

import (
	"context"
	"encoding/json"

	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// git.<Method> (F6.1 skeleton): every method answers remote.protocol
// {detail: "not implemented"} until F6.4 fills it; git.Status stands for them.

func (c *conn) gitHandlers() map[string]wire.Handler {
	return map[string]wire.Handler{
		wire.MethodGitStatus: func(context.Context, json.RawMessage) (any, error) {
			return nil, local.ErrNotImplemented()
		},
	}
}
