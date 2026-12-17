package mcp

import (
	"context"
	"encoding/json"

	"github.com/Guria-Studio/orch/internal/show"
)

// resolveSpend reads the project's spend per day and backend for a Spend
// component (F10.3.T1).
func (s *server) resolveSpend(_ context.Context, _ json.RawMessage) (show.Shown, error) {
	return show.Shown{}, errNotImplemented
}
