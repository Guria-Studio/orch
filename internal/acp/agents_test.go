package acp

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

// Entries shaped like the registry's (registry v1, 2026-12-01): codex-acp
// by npx, fast-agent by uvx, opencode as a binary.
const testRegistryJSON = `{"version":"1.0.0","agents":[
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
	if err := json.Unmarshal([]byte(testRegistryJSON), &reg); err != nil {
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

// orch ships the registry instead of fetching it at run time (no
// third-party URL as a runtime dependency): the snapshot must hold the agents
// orch documents and resolve them as the live registry does.
func TestEmbeddedRegistry(t *testing.T) {
	reg, err := EmbeddedRegistry()
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, a := range reg.Agents {
		ids[a.ID] = true
	}
	for _, id := range []string{"claude-acp", "codex-acp", "gemini", "opencode", "pi-acp", "goose"} {
		if !ids[id] {
			t.Errorf("the registry snapshot lacks %s", id)
		}
	}
	argv, err := Command("codex-acp", nil, reg, onPath("npx"))
	if err != nil || argv[0] != "npx" || !strings.HasPrefix(argv[2], "@agentclientprotocol/codex-acp@") {
		t.Errorf("codex-acp = %q, %v", argv, err)
	}
}

// ACP retired agoragentic-acp from its registry (agentclientprotocol/registry
// #875) and Agoragentic advises against its npm relay (#894): the snapshot
// must not launch it, while an operator's own acp.agents entry still does.
func TestEmbeddedRegistryDropsAgoragentic(t *testing.T) {
	reg, err := EmbeddedRegistry()
	if err != nil {
		t.Fatal(err)
	}
	argv, err := Command("agoragentic-acp", nil, reg, onPath("npx", "uvx"))
	if argv != nil || err == nil || !strings.Contains(err.Error(), `acp agent "agoragentic-acp" is not in acp.agents nor`) {
		t.Errorf("agoragentic-acp with no override = %q, %v; want no command and the unknown-agent error", argv, err)
	}
	own := map[string][]string{"agoragentic-acp": {"/opt/agoragentic", "--acp"}}
	argv, err = Command("agoragentic-acp", own, reg, onPath())
	if err != nil || !slices.Equal(argv, own["agoragentic-acp"]) {
		t.Errorf("agoragentic-acp with an acp.agents entry = %q, %v; want %q", argv, err, own["agoragentic-acp"])
	}
}

// A binary agent's command is this machine's entry, the same every time: an
// approval is of the command.
func TestCommandPicksThisPlatformsBinary(t *testing.T) {
	var reg Registry
	raw := `{"agents":[{"id":"bin","distribution":{"binary":{
		"` + platformKey() + `":{"cmd":"./mine","args":["acp"]},
		"aaaa-other":{"cmd":"./other"},"zzzz-other":{"cmd":"./another"}}}}]}`
	if err := json.Unmarshal([]byte(raw), &reg); err != nil {
		t.Fatal(err)
	}
	found := func(string) (string, error) { return "/x", nil }
	for range 40 {
		argv, err := Command("bin", nil, &reg, found)
		if err != nil || !slices.Equal(argv, []string{"mine", "acp"}) {
			t.Fatalf("%v %v", argv, err)
		}
	}
}
