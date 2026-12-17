package mcp

import (
	"context"
	"encoding/json"

	"github.com/Guria-Studio/orch/internal/show"
)

// resolveTasks reads the tasks a Tasks component selects.
func (s *server) resolveTasks(_ context.Context, _ json.RawMessage) (show.Shown, error) {
	return show.Shown{Data: json.RawMessage(`{"filter":{},"total":0,"rows":[]}`)}, nil
}
