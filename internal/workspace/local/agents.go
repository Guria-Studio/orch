package local

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// The new-chat picker's agents (moved from desktop/agents.go, F8.3.T2): only
// those really on this host, so a remote folder lists the server's CLIs and
// logins, never the Mac's.
//
// An ACP agent counts as connected when the CLI it drives is detected (its
// binary on PATH or in an install dir, or its config under HOME), or, for the
// project's own acp.agents, when the command it names is found. Nothing is
// run to find out: every check is a PATH lookup or a stat.

// ACPCLIs pairs an ACP registry id with the CLI (an agentCLIs id) it needs, in
// the order the picker lists them.
var ACPCLIs = []struct{ ACP, CLI string }{
	{"claude-acp", "claude"},
	{"codex-acp", "codex"},
	{"antigravity-acp", "agy"},
	{"opencode", "opencode"},
	{"gemini", "gemini"},
	{"muse-code", "muse"},
	{"pi-acp", "pi"},
}

// cliSpec is one CLI an agent can drive. desktop/usage.go's knownCLIs is the
// usage panel's copy of this table (it adds the quota notes).
type cliSpec struct {
	id, name, bin string
	// markers are files or folders under HOME that say it is set up.
	markers []string
	// login is the command a person runs in a terminal to sign in.
	login string
}

// agentCLIs is the CLI table and, beside ACPCLIs, the login command of each.
var agentCLIs = []cliSpec{
	{"claude", "Claude", "claude", []string{".claude"}, "claude login"},
	{"codex", "Codex", "codex", []string{".codex"}, "codex login"},
	{"agy", "Antigravity", "agy", []string{".gemini/antigravity-cli"}, "agy login"},
	{"opencode", "OpenCode", "opencode", []string{".local/share/opencode/auth.json", ".config/opencode"}, "opencode auth login"},
	{"gemini", "Gemini", "gemini", []string{".gemini/oauth_creds.json", ".gemini/settings.json"}, "gemini"},
	{"muse", "Muse", "muse", []string{".config/muse/auth.json"}, "muse login"},
	{"pi", "Pi", "pi", []string{".pi/agent"}, "pi login"},
}

func cliByID(id string) (cliSpec, bool) {
	for _, c := range agentCLIs {
		if c.id == id {
			return c, true
		}
	}
	return cliSpec{}, false
}

// LoginCommand is what a person runs to sign in to agent (an ACP id or a CLI
// id); "" when orch knows none (an agent of the project's acp.agents).
func LoginCommand(agent string) string {
	cli := agent
	for _, m := range ACPCLIs {
		if m.ACP == agent {
			cli = m.CLI
		}
	}
	spec, _ := cliByID(cli)
	return spec.login
}

// installDirs are where the CLIs usually land under HOME: with
// SystemInstallDirs, the fallback when PATH does not have them.
var installDirs = []string{
	".local/bin", ".bun/bin", ".cargo/bin", ".npm-global/bin", ".volta/bin", ".deno/bin", "go/bin", ".opencode/bin",
}

// SystemInstallDirs are the machine's own, looked in after HOME's. A variable
// so the tests, here and in desktop/, never find the CLIs of the machine they
// run on (#826); nothing else sets it.
var SystemInstallDirs = []string{"/opt/homebrew/bin", "/usr/local/bin"}

// findCLI is where a CLI's binary is on this process's PATH (kind "PATH"),
// else in one of the install dirs (kind "install dir"); "", "" when neither.
func findCLI(home, bin string) (path, kind string) { return findCLIWith(exec.LookPath, home, bin) }

// findCLIWith is findCLI with another PATH: lookPath is the agents' own.
func findCLIWith(lookPath func(string) (string, error), home, bin string) (path, kind string) {
	if p, err := lookPath(bin); err == nil {
		return p, "PATH"
	}
	if p := inInstallDirs(home, bin); p != "" {
		return p, "install dir"
	}
	return "", ""
}

func inInstallDirs(home, bin string) string {
	var dirs []string
	for _, d := range installDirs {
		dirs = append(dirs, filepath.Join(home, filepath.FromSlash(d)))
	}
	for _, d := range append(dirs, SystemInstallDirs...) {
		p := filepath.Join(d, bin)
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// detectVia says how a CLI was found: "" when it was not.
func detectVia(lookPath func(string) (string, error), home string, c cliSpec) string {
	var found []string
	if _, kind := findCLIWith(lookPath, home, c.bin); kind != "" {
		found = append(found, kind)
	}
	for _, m := range c.markers {
		if _, err := os.Stat(filepath.Join(home, filepath.FromSlash(m))); err == nil {
			found = append(found, "config")
			break
		}
	}
	return strings.Join(found, " + ")
}

// ConnectedAgents is the agents a conversation can pick on the machine whose
// home is home, found with this process's PATH.
func ConnectedAgents(home string, configured map[string][]string, reg *acp.Registry) []workspace.AgentInfo {
	return connectedAgentsWith(exec.LookPath, home, configured, reg)
}

func connectedAgents(home string, configured map[string][]string, reg *acp.Registry) []workspace.AgentInfo {
	return ConnectedAgents(home, configured, reg)
}

func connectedAgentsWith(lookPath func(string) (string, error), home string, configured map[string][]string, reg *acp.Registry) []workspace.AgentInfo {
	out := []workspace.AgentInfo{}
	known := map[string]bool{}
	for _, m := range ACPCLIs {
		known[m.ACP] = true
		spec, ok := cliByID(m.CLI)
		if !ok {
			continue
		}
		via := detectVia(lookPath, home, spec)
		argv, isConfigured := configured[m.ACP]
		if isConfigured && len(argv) > 0 && commandFound(lookPath, home, argv[0]) {
			via = joinVia(via, "acp.agents")
		}
		if via == "" {
			continue
		}
		path, _ := findCLIWith(lookPath, home, spec.bin)
		out = append(out, withLaunch(lookPath, workspace.AgentInfo{ID: m.ACP, Name: spec.name, CLI: m.CLI, Via: via, Terminal: path != ""}, configured, reg))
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
		if len(argv) == 0 || !commandFound(lookPath, home, argv[0]) {
			continue
		}
		out = append(out, withLaunch(lookPath, workspace.AgentInfo{ID: id, Name: id, Via: "acp.agents"}, configured, reg))
	}
	return out
}

// withLaunch fills how a chat starts a, or why it cannot, from acp.Command:
// the same resolution Chats.Open uses, PATH lookups only.
func withLaunch(lookPath func(string) (string, error), a workspace.AgentInfo, configured map[string][]string, reg *acp.Registry) workspace.AgentInfo {
	if _, ok := configured[a.ID]; ok {
		a.Launch = "acp.agents"
	}
	argv, err := acp.Command(a.ID, configured, reg, lookPath)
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

// registryHas reports whether orch's ACP registry lists id.
func registryHas(reg *acp.Registry, id string) bool {
	if reg == nil {
		return false
	}
	for _, a := range reg.Agents {
		if a.ID == id {
			return true
		}
	}
	return false
}

// commandFound reports whether a configured command's program exists: a path
// that is an executable file, else a name on PATH or in an install dir.
func commandFound(lookPath func(string) (string, error), home, name string) bool {
	if strings.ContainsRune(name, filepath.Separator) {
		info, err := os.Stat(expandTilde(home, name))
		return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
	}
	path, _ := findCLIWith(lookPath, home, name)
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

// List is the agents on this host a conversation in dir can pick: the CLIs and
// logins of this machine, found with the agents' environment (on a server the
// login one, current first). dir must be one Admit lets in.
func (c *Chats) List(ctx context.Context, dir string) ([]workspace.AgentInfo, error) {
	if err := c.admitDir(ctx, dir); err != nil {
		return nil, err
	}
	configured, err := ConfiguredAgents(dir)
	if err != nil {
		return nil, err
	}
	home := c.home
	if home == "" {
		if home, err = os.UserHomeDir(); err != nil {
			return nil, err
		}
	}
	reg, _ := acp.EmbeddedRegistry()
	return connectedAgentsWith(c.lookPath, home, configured, reg), nil
}

// notInstalled is agent.not_installed {agent}.
func notInstalled(agent string) error {
	return workspace.NewCoded("agent.not_installed", agent+" is not installed on this machine", "agent", agent)
}

// startError maps why an agent did not start to a coded answer: a session/new
// authentication failure is agent.not_logged_in {agent, command}; a CLI that
// is not found is agent.not_installed {agent}. Anything else is err as is.
func startError(agent string, err error) error {
	switch {
	case errors.Is(err, acp.ErrAuthRequired):
		return workspace.NewCoded("agent.not_logged_in", agent+" is not logged in on this machine",
			"agent", agent, "command", LoginCommand(agent))
	case errors.Is(err, exec.ErrNotFound), errors.Is(err, os.ErrNotExist):
		return notInstalled(agent)
	}
	return err
}

// IDs lists the agent ids a conversation in dir can use: the project's
// acp.agents first, then orch's ACP registry snapshot. dir must be one Admit
// lets in.
func (c *Chats) IDs(ctx context.Context, dir string) ([]string, error) {
	if err := c.admitDir(ctx, dir); err != nil {
		return nil, err
	}
	configured, err := ConfiguredAgents(dir)
	if err != nil {
		return nil, err
	}
	var ids []string
	for id := range configured {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	reg, err := acp.EmbeddedRegistry()
	if err != nil {
		return ids, nil
	}
	for _, a := range reg.Agents {
		if _, dup := configured[a.ID]; !dup {
			ids = append(ids, a.ID)
		}
	}
	return ids, nil
}

// ConfiguredAgents is dir's acp.agents. No config.yaml is none; one that
// does not load is an error, never a quiet fall back to the registry.
func ConfiguredAgents(dir string) (map[string][]string, error) {
	paths, err := config.ResolvePaths(dir, "", "")
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(paths.ConfigYAML); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	// config.Load reads a file it cannot open as empty, which would mean
	// the registry's package: an unreadable file is an error first.
	f, err := os.Open(paths.ConfigYAML) // #nosec G304 -- the admitted project's own config path
	if err != nil {
		return nil, fmt.Errorf("reading acp.agents: %w", err)
	}
	_ = f.Close()
	res, err := config.Load(paths.ConfigYAML, paths.Root)
	if err != nil {
		return nil, fmt.Errorf("reading acp.agents from %s: %w", paths.ConfigYAML, err)
	}
	return res.Config.ACP.Agents, nil
}
