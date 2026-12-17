package mcp

import (
	"encoding/json"

	"github.com/Guria-Studio/orch/internal/show"
)

// resolveOptions builds an Options component from the agent's question.
func (s *server) resolveOptions(_ json.RawMessage) (show.Shown, error) {
	return show.Shown{Source: show.SourceAgent, Data: json.RawMessage(`{}`)}, nil
}
