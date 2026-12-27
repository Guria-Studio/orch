package acp

import (
	"encoding/json"
	"testing"
)

// ACP's stdio MCP server has args and env as arrays: an agent that checks
// the shape (qwen-code) refuses session/new for a null.
func TestAnMCPServerWithNothingToSetSendsEmptyLists(t *testing.T) {
	raw, err := json.Marshal([]MCPServer{{Name: "orch", Command: "orch"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `[{"name":"orch","command":"orch","args":[],"env":[]}]`; string(raw) != want {
		t.Errorf("sent %s, want %s", raw, want)
	}
}
