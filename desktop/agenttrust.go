package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// Workspace trust for a folder's own agent commands. A project's config.yaml
// may set acp.agents.<id> to any argv, and a conversation with that agent
// runs it in the folder: opening a cloned repository and starting a chat
// would run whatever its author wrote. So the first start of such a command
// in a folder is refused with agent.untrusted_command {agent, command,
// folder}, and the window shows the exact command and asks; allowing it
// calls TrustAgentCommand, which keeps it in desktop.json (trustedAgents).
// A different command (the config changed) is asked about again. An agent
// from orch's registry (npx/uvx package or a CLI on PATH) is not the folder's
// command and is never asked about. Remote folders are not covered: their
// agents run on the server, from the server's copy of the config.
//
// Refusing, rather than falling back to the registry's command for the same
// id, keeps a start from silently running something other than what the
// folder asked for; an id the registry does not list has no fallback anyway.

// Trust is what desktop.json keeps of those answers.
type Trust struct {
	// TrustedAgents is, by folder, the acp.agents commands the person
	// allowed, by agent id, exactly as they were when allowed.
	TrustedAgents map[string]map[string][]string `json:"trustedAgents,omitempty"`
}

// agentCommandText is argv as the window shows it and TrustAgentCommand
// takes it back: the words, each single-quoted for a POSIX shell when it is
// not plain, so a space or a quote inside one word cannot pass for two.
func agentCommandText(argv []string) string {
	plain := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./=:,+@%~", r)
	}
	words := make([]string, len(argv))
	for i, a := range argv {
		if a != "" && strings.IndexFunc(a, func(r rune) bool { return !plain(r) }) < 0 {
			words[i] = a
			continue
		}
		words[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(words, " ")
}

func trustKey(dir string) string { return filepath.Clean(dir) }

// agentTrusted reports whether the person allowed exactly argv for agent in dir.
func (p *Projects) agentTrusted(dir, agent string, argv []string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	got, ok := p.settings.TrustedAgents[trustKey(dir)][agent]
	return ok && slices.Equal(got, argv)
}

// trustAgent keeps argv as allowed for agent in dir, and saves.
func (p *Projects) trustAgent(dir, agent string, argv []string) error {
	p.change.Lock()
	defer p.change.Unlock()
	p.mu.Lock()
	t := map[string]map[string][]string{}
	for k, v := range p.settings.TrustedAgents {
		t[k] = v
	}
	folder := map[string][]string{}
	for k, v := range t[trustKey(dir)] {
		folder[k] = v
	}
	folder[agent] = slices.Clone(argv)
	t[trustKey(dir)] = folder
	p.settings.TrustedAgents = t
	s := p.settings
	p.mu.Unlock()
	return saveSettings(p.path, s)
}

// approveAgent is local.ChatOptions.Approve: nil when the person allowed
// exactly argv for agent in dir, else agent.untrusted_command.
func (c *ChatService) approveAgent(dir, agent string, argv []string) error {
	if c.projects != nil && c.projects.agentTrusted(dir, agent, argv) {
		return nil
	}
	command := agentCommandText(argv)
	return codedErr("agent.untrusted_command",
		fmt.Sprintf("this folder's config runs %s as the agent %s: allow it before it starts", command, agent),
		"agent", agent, "command", command, "folder", dir)
}

// TrustAgentCommand is bound: allows agent's command from projectDir's
// acp.agents, given back as the window showed it (command, from
// agent.untrusted_command). Refused when the folder was not added, when its
// config does not set agent, or when the command there is no longer the one
// shown: the person never allows a command they did not see.
func (c *ChatService) TrustAgentCommand(projectDir, agent, command string) error {
	if err := c.admit(projectDir); err != nil {
		return err
	}
	configured, err := configuredAgents(projectDir)
	if err != nil {
		return err
	}
	argv, ok := configured[agent]
	if !ok || len(argv) == 0 {
		return fmt.Errorf("this folder's config does not set a command for the agent %s", agent)
	}
	if agentCommandText(argv) != command {
		return c.approveAgent(projectDir, agent, argv) // changed since it was shown: ask again
	}
	return c.projects.trustAgent(projectDir, agent, argv)
}
