package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Guria-Studio/orch/internal/acp"
)

// The new-chat picker's agents: only those really on this machine.
//
// An ACP agent counts as connected when the CLI it drives is detected the way
// the usage panel detects it (detectVia: its binary on PATH or in an install
// dir, or its config under HOME), or, for the project's own acp.agents, when
// the command it names is found. Nothing is run to find out: every check is a
// PATH lookup or a stat.

// acpCLIs pairs an ACP registry id with the CLI (a knownCLIs id) it needs, in
// the order the picker lists them.
var acpCLIs = []struct{ acp, cli string }{
	{"claude-acp", "claude"},
	{"codex-acp", "codex"},
	{"antigravity-acp", "agy"},
	{"opencode", "opencode"},
	{"gemini", "gemini"},
	{"muse-code", "muse"},
	{"pi-acp", "pi"},
}

// AgentInfo is one agent the picker offers.
type AgentInfo struct {
	// ID is what ChatService.Open takes (before any "/<model>").
	ID   string `json:"id"`
	Name string `json:"name"`
	// CLI is the knownCLIs id it drives ("claude", "agy"…), "" for an agent
	// of the project's acp.agents that orch does not know.
	CLI string `json:"cli"`
	// Via says how it was found: "PATH", "install dir", "config" (or a "+" of
	// two), or "acp.agents".
	Via string `json:"via"`
	// Launch is how a chat starts it: "npx", "uvx", "binary" or "acp.agents".
	Launch string `json:"launch"`
	// ChatError is why a chat cannot start it on this machine; "" when it can.
	ChatError string `json:"chatError"`
	// Terminal: its CLI's binary was found, so a terminal tab can run it.
	Terminal bool `json:"terminal"`
}

// ConnectedAgents is bound: the agents a conversation in projectDir can pick,
// only those whose CLI (or configured command) is on this machine.
func (c *ChatService) ConnectedAgents(projectDir string) ([]AgentInfo, error) {
	configured, err := configuredAgents(projectDir)
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	reg, _ := acp.EmbeddedRegistry()
	return connectedAgents(home, configured, reg), nil
}

func connectedAgents(home string, configured map[string][]string, reg *acp.Registry) []AgentInfo {
	out := []AgentInfo{}
	known := map[string]bool{}
	for _, m := range acpCLIs {
		known[m.acp] = true
		spec, ok := cliByID(m.cli)
		if !ok {
			continue
		}
		via := detectVia(home, spec)
		argv, isConfigured := configured[m.acp]
		if isConfigured && len(argv) > 0 && commandFound(home, argv[0]) {
			via = joinVia(via, "acp.agents")
		}
		if via == "" {
			continue
		}
		path, _ := findCLI(home, spec.bin)
		out = append(out, withLaunch(AgentInfo{ID: m.acp, Name: spec.name, CLI: m.cli, Via: via, Terminal: path != ""}, configured, reg))
	}
	var extra []string
	for id := range configured {
		if !known[id] {
			extra = append(extra, id)
		}
	}
	sort.Strings(extra)
	for _, id := range extra {
		argv := configured[id]
		if len(argv) == 0 || !commandFound(home, argv[0]) {
			continue
		}
		out = append(out, withLaunch(AgentInfo{ID: id, Name: id, Via: "acp.agents"}, configured, reg))
	}
	return out
}

// withLaunch fills how a chat starts a, or why it cannot, from acp.Command:
// the same resolution ChatService.Open uses, PATH lookups only.
func withLaunch(a AgentInfo, configured map[string][]string, reg *acp.Registry) AgentInfo {
	if _, ok := configured[a.ID]; ok {
		a.Launch = "acp.agents"
	}
	argv, err := acp.Command(a.ID, configured, reg, acp.LookPath)
	if err != nil {
		a.ChatError = err.Error()
		if a.Launch == "" {
			a.Launch = registryLaunch(a.ID, reg)
		}
		return a
	}
	if a.Launch == "" {
		switch argv[0] {
		case "npx", "uvx":
			a.Launch = argv[0]
		default:
			a.Launch = "binary"
		}
	}
	return a
}

// registryLaunch is how the registry distributes id when acp.Command could
// not resolve it ("" when the registry does not list it).
func registryLaunch(id string, reg *acp.Registry) string {
	if reg == nil {
		return ""
	}
	for _, a := range reg.Agents {
		if a.ID != id {
			continue
		}
		switch d := a.Distribution; {
		case d.Npx != nil && d.Npx.Package != "":
			return "npx"
		case d.Uvx != nil && d.Uvx.Package != "":
			return "uvx"
		case len(d.Binary) > 0:
			return "binary"
		}
	}
	return ""
}

// commandFound reports whether a configured command's program exists: a path
// that is an executable file, else a name on PATH or in an install dir.
func commandFound(home, name string) bool {
	if strings.ContainsRune(name, filepath.Separator) {
		info, err := os.Stat(expandTilde(home, name))
		return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
	}
	path, _ := findCLI(home, name)
	return path != ""
}

func expandTilde(home, p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		return filepath.Join(home, rest)
	}
	return p
}

func joinVia(a, b string) string {
	if a == "" {
		return b
	}
	return a + " + " + b
}

func cliByID(id string) (cliSpec, bool) {
	for _, c := range knownCLIs {
		if c.id == id {
			return c, true
		}
	}
	return cliSpec{}, false
}

// agentTerminalArgv is what a terminal tab runs for agent (an ACP id the
// picker lists, or a CLI id): the CLI's binary by its full path, with no
// arguments. An unknown agent, or one whose binary is not found, is an error.
func agentTerminalArgv(home, agent string) ([]string, error) {
	cli := agent
	for _, m := range acpCLIs {
		if m.acp == agent {
			cli = m.cli
		}
	}
	spec, ok := cliByID(cli)
	if !ok {
		return nil, fmt.Errorf("orch does not know a terminal CLI for agent %q", agent)
	}
	path, _ := findCLI(home, spec.bin)
	if path == "" {
		return nil, fmt.Errorf("%s (%s) is not installed: it is neither on PATH nor in a usual install folder", spec.name, spec.bin)
	}
	return []string{path}, nil
}
