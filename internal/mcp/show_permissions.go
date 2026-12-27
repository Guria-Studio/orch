package mcp

import (
	"encoding/json"
	"fmt"

	"github.com/Guria-Studio/orch/internal/show"
)

// resolvePermissions keeps only the task the agent named: the rules are read
// by the window from orch, so nothing an agent writes can be granted.
func resolvePermissions(in json.RawMessage) (show.Shown, error) {
	var req show.PermissionsIn
	if err := json.Unmarshal(in, &req); err != nil {
		return show.Shown{}, err
	}
	raw, err := json.Marshal(show.PermissionsData{Task: req.Task})
	if err != nil {
		return show.Shown{}, fmt.Errorf("encode the permissions: %w", err)
	}
	return show.Shown{Component: show.Permissions, Source: show.SourceOrch, Data: raw}, nil
}
