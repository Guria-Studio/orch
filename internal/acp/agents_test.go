package acp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Entries shaped like the registry's (registry v1, 2026-12-01): codex-acp
// by npx, fast-agent by uvx, opencode as a binary.
const registryJSON = `{"version":"1.0.0","agents":[
 {"id":"codex-acp","name":"Codex","version":"2.12.1","distribution":{"npx":{"package":"@agentclientprotocol/codex-acp@2.12.1"}}},
 {"id":"gemini","name":"Gemini CLI","version":"0.71.1","distribution":{"npx":{"package":"@google/gemini-cli@0.71.1","args":["--acp"]}}},
 {"id":"fast-agent","name":"fast-agent","version":"0.10.66","distribution":{"uvx":{"package":"fast-agent-acp==0.10.66"}}},
 {"id":"opencode","name":"OpenCode","version":"2.4.3","distribution":{"binary":{"linux-x86_64":{"archive":"x","cmd":"./opencode","args":["acp"]}}}}
]}`

func onPath(names ...string) func(string) (string, error) {
	return func(n string) (string, error) {
		if slices.Contains(names, n) {
			return "/usr/bin/" + n, nil
		}
		return "", errors.New("not found")
	}
}

func TestCommand(t *testing.T) {
	var reg Registry
	if err := json.Unmarshal([]byte(registryJSON), &reg); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		agent      string
		configured map[string][]string
		path       []string
		want       []string
		errHas     string
	}{
		{agent: "codex-acp", path: []string{"npx"}, want: []string{"npx", "-y", "@agentclientprotocol/codex-acp@2.12.1"}},
		{agent: "gemini", path: []string{"npx"}, want: []string{"npx", "-y", "@google/gemini-cli@0.71.1", "--acp"}},
		{agent: "fast-agent", path: []string{"uvx"}, want: []string{"uvx", "fast-agent-acp==0.10.66"}},
		{agent: "opencode", path: []string{"opencode"}, want: []string{"opencode", "acp"}},
		// The operator's own command wins over the registry.
		{agent: "opencode", configured: map[string][]string{"opencode": {"/opt/oc", "acp", "--port", "0"}}, want: []string{"/opt/oc", "acp", "--port", "0"}},
		{agent: "codex-acp", errHas: "npx, which is not on PATH"},
		{agent: "opencode", errHas: "opencode, which is not on PATH"},
		{agent: "nope", path: []string{"npx"}, errHas: "codex-acp, fast-agent, gemini, opencode"},
	}
	for _, c := range cases {
		got, err := Command(c.agent, c.configured, &reg, onPath(c.path...))
		if c.errHas != "" {
			if err == nil || !strings.Contains(err.Error(), c.errHas) {
				t.Errorf("%s: err = %v, want it to say %q", c.agent, err, c.errHas)
			}
			continue
		}
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, %v; want %q", c.agent, got, err, c.want)
		}
	}
	if _, err := Command("x", nil, nil, onPath()); err == nil || !strings.Contains(err.Error(), "acp.agents") {
		t.Errorf("no registry: err = %v, want it to point at acp.agents", err)
	}
}

func TestSplitSpec(t *testing.T) {
	for spec, want := range map[string][2]string{
		"codex-acp":                    {"codex-acp", ""},
		"codex-acp/gpt-5.6-luna":       {"codex-acp", "gpt-5.6-luna"},
		"opencode/opencode/big-pickle": {"opencode", "opencode/big-pickle"},
	} {
		if a, m := SplitSpec(spec); a != want[0] || m != want[1] {
			t.Errorf("SplitSpec(%q) = %q, %q", spec, a, m)
		}
	}
}

// A fresh cache is used without fetching.
func TestLoadRegistryUsesAFreshCache(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "acp-registry.json"), []byte(registryJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	reg, err := LoadRegistry(context.Background(), dir)
	if err != nil || len(reg.Agents) != 4 {
		t.Fatalf("LoadRegistry = %v, %v", reg, err)
	}
}
