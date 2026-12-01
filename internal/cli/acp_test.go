package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Review of #642: a config.yaml that exists but does not load must not fall
// back to the registry (which runs npx/uvx packages); no config at all is a
// project without acp.agents.
func TestACPConfiguredAgents(t *testing.T) {
	root := t.TempDir()
	cfgDir := filepath.Join(root, ".orchestrator")
	if err := os.MkdirAll(cfgDir, 0o750); err != nil {
		t.Fatal(err)
	}
	flags := &projectFlags{root: root}

	if got, err := acpConfiguredAgents(flags); err != nil || got != nil {
		t.Errorf("no config: %v, %v; want nil, nil", got, err)
	}

	cfg := filepath.Join(cfgDir, "config.yaml")
	if err := os.WriteFile(cfg, []byte("acp:\n  agents:\n    opencode: [opencode, acp]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := acpConfiguredAgents(flags)
	if err != nil || len(got["opencode"]) != 2 {
		t.Errorf("valid config: %v, %v", got, err)
	}

	if err := os.WriteFile(cfg, []byte("acp:\n  agents: [this is: not a map\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := acpCommand(flags, "codex-acp"); err == nil || !strings.Contains(err.Error(), "config.yaml") {
		t.Errorf("invalid config: err = %v, want it named, not the registry's npx command", err)
	}
}
