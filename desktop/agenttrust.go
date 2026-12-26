package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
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
// command and is never asked about.
//
// A folder on a server asks the same question: its agent runs there, from the
// server's copy of the config, and the daemon starts the folder's command
// only when agents.open carries it as trusted (local.RequireTrusted). The Mac
// sends what desktop.json allowed for that qualified folder; the server's
// refusal names the command it would run, which openRemote keeps as the one
// TrustAgentCommand may allow and shows in the same agent.untrusted_command.
//
// Refusing, rather than falling back to the registry's command for the same
// id, keeps a start from silently running something other than what the
// folder asked for; an id the registry does not list has no fallback anyway.

// Trust is what desktop.json keeps of those answers.
type Trust struct {
	// TrustedAgents is, by folder, the acp.agents commands the person
	// allowed, by agent id, exactly as they were when allowed.
	TrustedAgents map[string]map[string][]string `json:"trustedAgents,omitempty"`
	// TrustedRuns is, by folder, the hash of the commands the person allowed
	// a run of the project there to execute (runtrust.go).
	TrustedRuns map[string]string `json:"trustedRuns,omitempty"`
}

// agentCommandText is argv as the window shows it and TrustAgentCommand
// takes it back: the words, each single-quoted for a POSIX shell when it is
// not plain, so a space or a quote inside one word cannot pass for two. A word
// with anything that does not print (a control character, a newline, a
// zero-width or bidi formatting character such as U+202E, a variation selector
// or another character that draws nothing, a space other than U+0020, a byte
// that is not UTF-8) is written $'...' with each such character
// as an escape (\n, \x1b, \u202e): what is shown is what runs, character
// for character, and no two commands read the same.
func agentCommandText(argv []string) string {
	words := make([]string, len(argv))
	for i, a := range argv {
		switch {
		case a != "" && strings.IndexFunc(a, func(r rune) bool { return !plainRune(r) }) < 0:
			words[i] = a
		case printable(a):
			words[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		default:
			words[i] = escapedWord(a)
		}
	}
	return strings.Join(words, " ")
}

func plainRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./=:,+@%~", r)
}

// printable: valid UTF-8 whose every character prints.
func printable(s string) bool {
	return utf8.ValidString(s) && strings.IndexFunc(s, func(r rune) bool { return !prints(r) }) < 0
}

// prints: r is seen when it is written, U+0020 the only space. unicode.IsPrint
// alone counts as letters, marks and symbols some that draw nothing: Unicode's
// Default_Ignorable_Code_Point (its two tables here, the rest of it being
// formatting characters, which do not print) and U+2800, the empty Braille
// pattern. The page's visible() (frontend/src/agentTrust.ts) has the same rule.
func prints(r rune) bool {
	return r == ' ' || unicode.IsPrint(r) && r != 0x2800 &&
		!unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

// escapedWord is s in ANSI-C quoting ($'...', bash, zsh and POSIX 2024),
// every character that does not print as an escape.
func escapedWord(s string) string {
	var b strings.Builder
	b.WriteString("$'")
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && n == 1:
			fmt.Fprintf(&b, `\x%02x`, s[i])
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\'':
			b.WriteString(`\'`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\r':
			b.WriteString(`\r`)
		case prints(r):
			b.WriteRune(r)
		case r < 0x80:
			fmt.Fprintf(&b, `\x%02x`, r)
		case r <= 0xffff:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			fmt.Fprintf(&b, `\U%08x`, r)
		}
		i += n
	}
	b.WriteString("'")
	return b.String()
}

// shadowedAgent is the name of orch's registry agent with id agent, which a
// folder's acp.agents entry of that id replaces; "" when the registry has none.
func shadowedAgent(agent string, reg *acp.Registry) string {
	if reg == nil {
		return ""
	}
	for _, a := range reg.Agents {
		if a.ID == agent {
			if a.Name != "" {
				return a.Name
			}
			return a.ID
		}
	}
	return ""
}

// trustKey is the folder an answer is kept under: dir with its symlinks
// resolved, or, when dir is a linked worktree of a repository (git worktree
// add, as a task's worktree is), that repository's main worktree. So the
// command a project's folder allowed is not asked about again in each of its
// task worktrees, and one allowed in a worktree is the repository's. The
// command must still be the same, word for word.
func trustKey(dir string) string {
	if _, _, remote, err := workspace.ParseRoot(dir); err == nil && remote {
		return dir // a server's folder, as the router names it: nothing here to resolve
	}
	dir = canonical(dir)
	if main, ok := mainWorktree(dir); ok {
		return main
	}
	return dir
}

// canonical is path cleaned, with its symlinks resolved when it exists.
func canonical(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return filepath.Clean(path)
}

// mainWorktree is the main worktree of the repository dir is a linked
// worktree of. It reads git's files rather than running git in a folder that
// may not be trusted yet, and it believes dir's .git file only when the
// repository agrees: dir/.git names <repo>/.git/worktrees/<name>, and that
// entry's own gitdir names dir/.git back. A folder cannot write into another
// repository's .git, so a .git file copied into a folder (a downloaded
// archive can carry one) does not borrow that repository's trust. A bare
// repository has no main worktree, and its worktrees keep their own trust.
func mainWorktree(dir string) (string, bool) {
	dotgit := filepath.Join(dir, ".git")
	if fi, err := os.Lstat(dotgit); err != nil || !fi.Mode().IsRegular() || fi.Size() > 4096 {
		return "", false
	}
	gitdir, ok := gitPointer(dotgit, dir, "gitdir: ")
	if !ok {
		return "", false
	}
	back, ok := gitPointer(filepath.Join(gitdir, "gitdir"), gitdir, "")
	if !ok || back != dotgit {
		return "", false
	}
	common, ok := gitPointer(filepath.Join(gitdir, "commondir"), gitdir, "")
	if !ok || filepath.Base(common) != ".git" || filepath.Dir(gitdir) != filepath.Join(common, "worktrees") {
		return "", false
	}
	main := filepath.Dir(common)
	if fi, err := os.Lstat(common); err != nil || !fi.IsDir() || main == dir {
		return "", false
	}
	return main, true
}

// gitPointer reads a one-line git pointer file (.git's "gitdir: …", a
// worktree entry's gitdir or commondir): the path after prefix, relative to
// base when it is not absolute, canonical.
func gitPointer(file, base, prefix string) (string, bool) {
	if fi, err := os.Lstat(file); err != nil || !fi.Mode().IsRegular() || fi.Size() > 4096 {
		return "", false
	}
	b, err := os.ReadFile(file) // #nosec G304 -- a git pointer file, size-checked, only compared
	if err != nil {
		return "", false
	}
	line, ok := strings.CutPrefix(strings.TrimRight(string(b), "\r\n"), prefix)
	if !ok || line == "" || strings.ContainsAny(line, "\r\n\x00") {
		return "", false
	}
	if !filepath.IsAbs(line) {
		line = filepath.Join(base, line)
	}
	return canonical(line), true
}

// agentTrusted reports whether the person allowed exactly argv for agent in dir.
func (p *Projects) agentTrusted(dir, agent string, argv []string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	got, ok := p.settings.TrustedAgents[trustKey(dir)][agent]
	return ok && slices.Equal(got, argv)
}

// trustedCommand is the command the person allowed for agent in dir, nil if none.
func (p *Projects) trustedCommand(dir, agent string) []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return slices.Clone(p.settings.TrustedAgents[trustKey(dir)][agent])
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
func (c *ChatService) approveAgent(_ context.Context, dir, agent string, argv []string) error {
	if c.projects != nil && c.projects.agentTrusted(dir, agent, argv) {
		return nil
	}
	return untrusted(dir, agent, argv, local.FolderFiles(dir, argv))
}

// untrusted is agent.untrusted_command {agent, command, folder, files,
// shadows} for argv, agent's command in dir, which runs files from it.
func untrusted(dir, agent string, argv, files []string) error {
	command := agentCommandText(argv)
	kv := []string{"agent", agent, "command", command, "folder", dir}
	text := fmt.Sprintf("this folder's config runs %s as the agent %s: allow it before it starts", command, agent)
	if len(files) > 0 {
		shown := make([]string, len(files))
		for i, f := range files {
			shown[i] = agentCommandText([]string{f}) // escaped, so one per line
		}
		kv = append(kv, "files", strings.Join(shown, "\n"))
		text += "; it runs " + strings.Join(shown, ", ") + " from the folder"
	}
	reg, _ := acp.EmbeddedRegistry()
	if name := shadowedAgent(agent, reg); name != "" {
		kv = append(kv, "shadows", name)
		text += "; it replaces orch's own " + name + " agent"
	}
	return codedErr("agent.untrusted_command", text, kv...)
}

// untrustedOnServer is the window's agent.untrusted_command for a server's
// refusal err (local.RequireTrusted) of agent in dir, a qualified folder: the
// command the server would run, which TrustAgentCommand may then allow for
// dir. Any other error is err.
func (c *ChatService) untrustedOnServer(dir, agent string, err error) error {
	code, params := codeOf(err)
	if code != "agent.untrusted_command" {
		return err
	}
	var argv, files []string
	if json.Unmarshal([]byte(params["argv"]), &argv) != nil || len(argv) == 0 {
		return err
	}
	if f := params["files"]; f != "" && json.Unmarshal([]byte(f), &files) != nil {
		files = nil
	}
	c.mu.Lock()
	if c.asked == nil {
		c.asked = map[[2]string][]string{}
	}
	c.asked[[2]string{dir, agent}] = argv
	c.mu.Unlock()
	return untrusted(dir, agent, argv, files)
}

// TrustAgentCommand is bound: allows agent's command from projectDir's
// acp.agents, given back as the window showed it (command, from
// agent.untrusted_command). Refused when the folder was not added, when its
// config does not set agent, or when the command there is no longer the one
// shown: the person never allows a command they did not see. For a folder on
// a server, the command is the one its server last refused to start
// (untrustedOnServer); the server checks it again at the next start.
func (c *ChatService) TrustAgentCommand(projectDir, agent, command string) error {
	if _, _, remote, err := workspace.ParseRoot(projectDir); err == nil && remote {
		return c.trustOnServer(projectDir, agent, command)
	}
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
		return c.approveAgent(c.ctx, projectDir, agent, argv) // changed since it was shown: ask again
	}
	return c.projects.trustAgent(projectDir, agent, argv)
}

// trustOnServer is TrustAgentCommand for dir, a server's folder.
func (c *ChatService) trustOnServer(dir, agent, command string) error {
	if _, _, _, err := c.folder(dir); err != nil {
		return err
	}
	if c.projects == nil {
		return local.ErrNotAdded(dir)
	}
	c.mu.Lock()
	argv := c.asked[[2]string{dir, agent}]
	c.mu.Unlock()
	if len(argv) == 0 || agentCommandText(argv) != command {
		return fmt.Errorf("start the agent %s again to see the command this folder's config runs", agent)
	}
	return c.projects.trustAgent(dir, agent, argv)
}
