package daemon

import (
	"context"
	"encoding/json"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// overviewHandlers registers files.Overview. F12.5 fills it with the daemon
// host's local.Files over the folder registry; until then it answers
// remote.protocol "not implemented".
func (c *conn) overviewHandlers() map[string]wire.Handler {
	return map[string]wire.Handler{
		wire.MethodFilesOverview: func(context.Context, json.RawMessage) (any, error) {
			return nil, workspace.NewCoded("remote.protocol", "not implemented", "detail", "not implemented")
		},
	}
}
