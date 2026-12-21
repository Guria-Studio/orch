package daemon

import (
	"context"
	"encoding/json"

	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// overviewHandlers registers files.Overview: the daemon host's local.Files
// Overview, whose Roots is the folder registry, so each root is admitted
// against what the clients registered. A root outside it is that entry's
// files.not_added; more than local.MaxOverviewRoots is remote.protocol.
func (c *conn) overviewHandlers() map[string]wire.Handler {
	return map[string]wire.Handler{
		wire.MethodFilesOverview: func(ctx context.Context, params json.RawMessage) (any, error) {
			var p struct {
				Roots []string `json:"roots"`
			}
			if err := decode(params, &p); err != nil {
				return nil, err
			}
			return c.d.host.Files().Overview(ctx, p.Roots)
		},
	}
}
