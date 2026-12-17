package mcp

import (
	"context"
	"encoding/json"

	"github.com/Guria-Studio/orch/internal/show"
)

// resolveEstimate reads what the next run would cost for an Estimate
// component's selector (F10.2.T1).
func (s *server) resolveEstimate(_ context.Context, _ json.RawMessage) (show.Shown, error) {
	return show.Shown{}, errNotImplemented
}
