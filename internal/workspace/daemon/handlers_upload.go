package daemon

import (
	"context"
	"encoding/json"

	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// upload.begin / upload.commit / upload.cancel (F6.1 skeleton): answers
// remote.protocol {detail: "not implemented"} until F6.3 fills them.

func (c *conn) uploadHandlers() map[string]wire.Handler {
	return map[string]wire.Handler{
		wire.MethodUploadBegin: func(context.Context, json.RawMessage) (any, error) {
			return nil, local.ErrNotImplemented()
		},
	}
}
