package acpgate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/acp"
)

// Each cause of a problem has a stable name and what it is about, for a window
// that says it in the person's language.
func TestEveryProblemHasItsCode(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "locked")
	if err := os.WriteFile(outside, nil, 0o000); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		config, agent, code, param, value string
	}{
		{"", "no-such-agent", "unknown_agent", "", ""},
		{"acp:\n  agents:\n    \"a b\": [mine]\n", "a b", "invalid_agent", "", ""},
		{"acp:\n  agents:\n    mine: []\n", "mine", "command_empty", "", ""},
		{"acp:\n  agents:\n    mine: [./demo]\n", "mine", "project_file", "path", "./demo"},
		{"acp:\n  agents:\n    mine: [mine, \"--config=" + outside + "\"]\n", "mine", "file_unreadable", "path", outside},
		{"acp: [\n", "mine", "config_unreadable", "path", "config.yaml"},
	} {
		t.Setenv("HOME", t.TempDir())
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, ".orchestrator"), 0o700); err != nil {
			t.Fatal(err)
		}
		if c.config != "" {
			if err := os.WriteFile(filepath.Join(root, ".orchestrator", "config.yaml"), []byte(c.config), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		a := Agents(context.Background(), root, "", []Use{{Task: "A-1", Agent: c.agent}})[0]
		got := a.ProblemParams[c.param]
		if c.param == "path" && c.code == "config_unreadable" {
			got = filepath.Base(got)
		}
		if a.Problem == "" || a.ProblemCode != c.code || got != c.value {
			t.Errorf("%s: code %q params %v problem %q", c.code, a.ProblemCode, a.ProblemParams, a.Problem)
		}
	}
	// A registry agent whose runner is not installed.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	reg, err := registryAgentNeeding("npx")
	if err != nil {
		t.Fatal(err)
	}
	a := Agents(context.Background(), t.TempDir(), "", []Use{{Agent: reg}})[0]
	if a.ProblemCode != "program_not_found" || a.ProblemParams["program"] != "npx" {
		t.Errorf("code %q params %v problem %q", a.ProblemCode, a.ProblemParams, a.Problem)
	}
}
func registryAgentNeeding(runner string) (string, error) {
	reg, err := acp.EmbeddedRegistry()
	if err != nil {
		return "", err
	}
	for _, a := range reg.Agents {
		if runner == "npx" && a.Distribution.Npx != nil {
			return a.ID, nil
		}
	}
	return "", errors.New("no registry agent runs with " + runner)
}
