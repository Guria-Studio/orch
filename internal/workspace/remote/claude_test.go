package remote

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// A grant is one request to the server's part, with the folder and the rules
// and nothing else.
func TestClaudeGrantOverTheWire(t *testing.T) {
	c, daemon := wireClient(t)
	var sent map[string]any
	daemon.Handle(wire.MethodClaudeGrant, func(_ context.Context, p json.RawMessage) (any, error) {
		if err := json.Unmarshal(p, &sent); err != nil {
			return nil, err
		}
		return map[string]any{"rules": []string{"Bash(ls:*)"}}, nil
	})
	daemon.Handle(wire.MethodClaudeRemove, func(context.Context, json.RawMessage) (any, error) {
		return nil, workspace.NewCoded("claude.settings_readonly", "read-only", "file", "f")
	})
	added, err := c.GrantClaude(ctxT(t), "/srv/app", []string{"Bash(ls:*)"})
	if err != nil || !slices.Equal(added, []string{"Bash(ls:*)"}) || len(sent) != 2 || sent["root"] != "/srv/app" {
		t.Errorf("added %q, %v, sent %v", added, err, sent)
	}
	_, err = c.RemoveClaude(ctxT(t), "/srv/app", []string{"Bash(ls:*)"})
	if code, params := workspace.CodeOf(err); code != "claude.settings_readonly" || params["file"] != "f" {
		t.Errorf("remove: %v", err)
	}
}

// An older server's part has neither request.
func TestClaudeGrantOfAnOlderServer(t *testing.T) {
	c, _ := wireClient(t)
	for name, call := range map[string]func(context.Context, string, []string) ([]string, error){"grant": c.GrantClaude, "remove": c.RemoveClaude, "leave": c.LeaveClaude} {
		_, err := call(ctxT(t), "/srv/app", []string{"Bash(ls:*)"})
		if code, params := workspace.CodeOf(err); code != "claude.server_unsupported" || len(params) != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
}
