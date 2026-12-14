package main

import (
	"fmt"
	"os"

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
