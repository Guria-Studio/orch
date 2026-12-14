package daemon

import (
	"context"
	"encoding/json"

	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// run.start, run.stop and run.attach (arch 002, C10): declared here with
// their params, answering remote.protocol {detail: "not implemented"} until
// F7.2 starts detached runs, stops them through the run lock and tails their
// logs.

type runParams struct {
	Root string `json:"root"`
	Now  bool   `json:"now,omitempty"`  // run.stop
	From int64  `json:"from,omitempty"` // run.attach
}

func (c *conn) runHandlers() map[string]wire.Handler {
	stub := func(_ context.Context, params json.RawMessage) (any, error) {
		var p runParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return nil, local.ErrNotImplemented()
	}
	return map[string]wire.Handler{
		wire.MethodRunStart:  stub,
		wire.MethodRunStop:   stub,
		wire.MethodRunAttach: stub,
	}
}
