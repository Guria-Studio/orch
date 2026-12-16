package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Guria-Studio/orch/internal/acp"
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
// not plain, so a space or a quote inside one word cannot pass for two. A word
// with anything that does not print (a control character, a newline, a
// zero-width or bidi formatting character such as U+202E, a space other than
// U+0020, a byte that is not UTF-8) is written $'...' with each such character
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

// printable: valid UTF-8 whose every character prints, U+0020 the only space.
func printable(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	return strings.IndexFunc(s, func(r rune) bool { return r != ' ' && !unicode.IsPrint(r) }) < 0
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
		case r == ' ' || unicode.IsPrint(r):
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

// folderFiles is the files in dir that argv runs or reads as a word of its
// own: a program given by a path (./scripts/acp.sh, scripts/acp.sh: a bare
// name is looked up on PATH, not in the folder) and any later word that names
// a regular file there (node agent.js, bash x.sh, env node ./agent.js). The
// agent runs with dir as its working directory, so a relative word is
// relative to dir; an absolute one counts only inside dir. Words that start
// with "-" are not read. Allowing the command trusts these files as they are
// whenever it starts, and a git pull can change them without a new question.
func folderFiles(dir string, argv []string) []string {
	var files []string
	for i, a := range argv {
		if a == "" || strings.HasPrefix(a, "-") {
			continue
		}
		if i == 0 && !filepath.IsAbs(a) && !strings.ContainsRune(a, '/') && !strings.ContainsRune(a, filepath.Separator) {
			continue
		}
		p := filepath.Clean(a)
		if filepath.IsAbs(p) {
			rel, err := filepath.Rel(dir, p)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				continue
			}
		} else {
			p = filepath.Join(dir, p)
		}
		if fi, err := os.Stat(p); err != nil || !fi.Mode().IsRegular() || slices.Contains(files, p) {
			continue
		}
		files = append(files, p)
	}
	return files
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
	kv := []string{"agent", agent, "command", command, "folder", dir}
	text := fmt.Sprintf("this folder's config runs %s as the agent %s: allow it before it starts", command, agent)
	if files := folderFiles(dir, argv); len(files) > 0 {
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
