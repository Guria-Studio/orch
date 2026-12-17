package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// The new-chat picker's agents: only those really on the machine that serves
// the folder. Discovery moved to internal/workspace/local/agents.go (F8.3.T2),
// so a remote folder lists the server's CLIs and logins; this file keeps the
// local route and the terminal's lookup (findCLI is the usage panel's).

// AgentInfo is one agent the picker offers (moved to the workspace seam, F8.1).
type AgentInfo = workspace.AgentInfo

// ConnectedAgents is bound: the agents a conversation in projectDir can pick,
// only those whose CLI (or configured command) is on the host that serves it.
func (c *ChatService) ConnectedAgents(projectDir string) ([]AgentInfo, error) {
	h, path, remote, err := c.folder(projectDir)
	if err != nil {
		return nil, err
	}
	if remote {
		return h.Agents().List(callCtx(), path)
	}
	if err := c.admit(projectDir); err != nil {
		return nil, err
	}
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

// connectedAgents is local.ConnectedAgents (desktop/agents_test.go drives it).
func connectedAgents(home string, configured map[string][]string, reg *acp.Registry) []AgentInfo {
	return local.ConnectedAgents(home, configured, reg)
}

// InstalledAgent is one row of Settings → Agents: an agent on this machine
// and the two ways orch can use it.
type InstalledAgent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	CLI  string `json:"cli"`
	// Via says how it was found ("PATH", "install dir", "config", a "+" of two).
	Via string `json:"via"`
	// Command is the CLI a terminal tab runs, by name (e.g. "claude").
	Command string `json:"command"`
	// Terminal: that binary was found, so a terminal tab can run it.
	Terminal bool `json:"terminal"`
	// Chat: a conversation (ACP) can start it; ChatCommand is what it runs,
	// ChatError why it cannot.
	Chat        bool   `json:"chat"`
	ChatCommand string `json:"chatCommand"`
	ChatError   string `json:"chatError"`
}

// InstalledAgents is bound: the agents on this machine, whatever the folder
// (a folder's own acp.agents are listed by Agents). Nothing is run: PATH
// lookups and stats only.
func (c *ChatService) InstalledAgents() ([]InstalledAgent, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	reg, _ := acp.EmbeddedRegistry()
	return installedAgents(home, reg), nil
}

func installedAgents(home string, reg *acp.Registry) []InstalledAgent {
	out := []InstalledAgent{}
	for _, a := range connectedAgents(home, nil, reg) {
		bin, _ := local.AgentCLIBin(a.ID)
		row := InstalledAgent{ID: a.ID, Name: a.Name, CLI: a.CLI, Via: a.Via, Command: bin, Terminal: a.Terminal, ChatError: a.ChatError}
		if a.ChatError == "" {
			if argv, err := acp.Command(a.ID, nil, reg, exec.LookPath); err == nil {
				row.Chat, row.ChatCommand = true, strings.Join(argv, " ")
			} else {
				row.ChatError = err.Error()
			}
		}
		out = append(out, row)
	}
	return out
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
	for _, m := range local.ACPCLIs {
		if m.ACP == agent {
			cli = m.CLI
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
