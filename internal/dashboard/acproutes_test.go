package dashboard

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestClaudePermissionsListsACPAgents(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	s, _ := newSteerServer(t, ProfileOperator, "")
	read := func() map[string]any {
		t.Helper()
		var got map[string]any
		if err := json.Unmarshal(permGet(t, s, local).Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if list, ok := read()["acp"].([]any); !ok || len(list) != 0 {
		t.Fatalf("with no acp route: %v", list)
	}

	if err := os.MkdirAll(filepath.Join(s.paths.Root, ".orchestrator"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.paths.ConfigYAML, []byte("acp:\n  agents:\n    fake: [fake-agent]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.paths.RouterYAML(), []byte("claude/sonnet:\n  backend: acp\n  cli_model: fake/m\n  tier: standard\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	list, _ := read()["acp"].([]any)
	if len(list) != 1 {
		t.Fatalf("acp = %v", list)
	}
	a := list[0].(map[string]any)
	if a["agent"] != "fake" || a["command"] != "fake-agent" || a["approved"] != false ||
		a["approve_command"] != "orch approve acp fake" {
		t.Errorf("acp[0] = %v", a)
	}
}
