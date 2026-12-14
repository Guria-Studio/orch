package daemon

import (
	"context"
	"encoding/json"

	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// search.<method> (F6.1 skeleton): answers remote.protocol {detail: "not
// implemented"} until F6.5 fills search.paths, search.start and search.cancel.

func (c *conn) searchHandlers() map[string]wire.Handler {
	return map[string]wire.Handler{
		wire.MethodSearchPaths: func(context.Context, json.RawMessage) (any, error) {
			return nil, local.ErrNotImplemented()
		},
	}
}
