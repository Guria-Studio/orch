package doctor

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Guria-Studio/orch/internal/ci"
	"github.com/Guria-Studio/orch/internal/config"
)

// toolchainCommand is one simple command a check runs: Program its first
// word, Line the command from that word on, as claude's permission rules
// see it, without leading assignments, grouping or redirections. Line is ""
// when the command cannot be read (its program is a word the shell expands).
type toolchainCommand struct {
	Program, Line, Raw string
}

// toolchainCommands are the commands the project's checks run:
// verify.commands, or what verify detects when there are none, then
// verify.app.start/stop and verify.e2e. An agent whose Done-when is those
// checks passing needs to run them itself; a claude agent refused them writes
// the code, cannot check it, and blocks (#618).
//
// Every command of a chain counts (`cd app && pnpm build` runs pnpm); a
// separator inside quotes or `$(...)` does not split; shell builtins are not
// programs.
func toolchainCommands(root string, cfg config.Config) []toolchainCommand {
	commands := cfg.Verify.Commands
	if len(commands) == 0 {
		if st, err := ci.Detect(root); err == nil {
			for _, p := range st.Packages {
				commands = append(commands, p.Install, p.Lint, p.Typecheck, p.Test, p.Build)
			}
		}
	}
	commands = append(commands, cfg.Verify.App.Start, cfg.Verify.App.Stop)
	commands = append(commands, cfg.Verify.E2E...)

	var out []toolchainCommand
	for _, c := range commands {
		for _, segment := range splitCommands(c) {
			words := commandWords(shellWords(segment))
			if len(words) == 0 || shellBuiltins[words[0]] {
				continue
			}
			cmd := toolchainCommand{Program: words[0], Raw: segment}
			if programWord.MatchString(words[0]) && strings.ContainsFunc(words[0], isLetter) {
				cmd.Line = strings.Join(words, " ")
			}
			out = append(out, cmd)
		}
	}
	return out
}

// ToolchainPrograms are the programs of toolchainCommands that can be read,
// once each, in first-seen order.
func ToolchainPrograms(root string, cfg config.Config) []string {
	var out []string
	seen := map[string]bool{}
	for _, c := range toolchainCommands(root, cfg) {
		if c.Line != "" && !seen[c.Program] {
			seen[c.Program] = true
			out = append(out, c.Program)
		}
	}
	return out
}

// splitCommands splits a shell line into the simple commands it runs, at
// `&&`, `||`, `;`, pipes, `&` and newlines. The `&` of a redirection
// (`2>&1`, `&>`) is not a separator.
func splitCommands(line string) []string {
	return splitUnquoted(line, func(rs []rune, i int) bool {
		switch rs[i] {
		case '|', ';', '\n':
			return true
		case '&':
			redirect := (i > 0 && (rs[i-1] == '>' || rs[i-1] == '<')) || (i+1 < len(rs) && rs[i+1] == '>')
			return !redirect
		}
		return false
	})
}

// shellWords splits one simple command into its words, keeping the quotes
// in them.
func shellWords(command string) []string {
	return splitUnquoted(command, func(rs []rune, i int) bool { return rs[i] == ' ' || rs[i] == '\t' })
}

// splitUnquoted splits line at the runes sep picks, except where they are
// quoted, escaped, or inside `$(...)`, `$((...))` or backticks; the pieces
// are trimmed and the empty ones dropped.
func splitUnquoted(line string, sep func(rs []rune, i int) bool) []string {
	var out []string
	var cur strings.Builder
	flush := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			out = append(out, s)
		}
		cur.Reset()
	}
	rs := []rune(line)
	var quote rune
	depth := 0
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quote == '\'':
			if r == '\'' {
				quote = 0
			}
		case r == '\\' && i+1 < len(rs):
			cur.WriteRune(r)
			i++
			r = rs[i]
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"' || r == '`':
			quote = r
		case r == '$' && i+1 < len(rs) && rs[i+1] == '(':
			depth++
			cur.WriteRune(r)
			i++
			r = rs[i]
		case depth > 0:
			switch r {
			case '(':
				depth++
			case ')':
				depth--
			}
		case sep(rs, i):
			flush()
			continue
		}
		cur.WriteRune(r)
	}
	flush()
	return out
}

// commandWords drops what is not part of the command a permission rule
// matches: a subshell's or group's `(`/`)`/`{`/`}`, leading `VAR=value`
// assignments, and redirections with their targets.
func commandWords(words []string) []string {
	var out []string
	for i := 0; i < len(words); i++ {
		w := words[i]
		if len(out) == 0 {
			if w = strings.TrimLeft(w, "({"); w == "" {
				continue
			}
			if name, _, ok := strings.Cut(w, "="); ok && name != "" && !strings.ContainsAny(name, "/$\"'") {
				continue
			}
		}
		if redirectOnly.MatchString(w) {
			i++ // the target is the next word
			continue
		}
		if redirect.MatchString(w) || w == "}" || w == ")" {
			continue
		}
		out = append(out, w)
	}
	if n := len(out); n > 0 {
		last := out[n-1]
		for strings.HasSuffix(last, ")") && strings.Count(last, "(") < strings.Count(last, ")") {
			last = last[:len(last)-1]
		}
		if out[n-1] = last; last == "" {
			out = out[:n-1]
		}
	}
	return out
}

var (
	redirectOnly = regexp.MustCompile(`^[0-9]*(>>?|<|&>)$`)
	redirect     = regexp.MustCompile(`^[0-9]*(>>?|<|&>)`)
	// programWord is a program name or a path to one, not a word the shell
	// would expand; toolchainCommands also wants a letter in it.
	programWord = regexp.MustCompile(`^[A-Za-z0-9_./][A-Za-z0-9_.+/-]*$`)
)

func isLetter(r rune) bool { return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') }

// ToolchainCoverage is how the claude allow-list covers toolchainCommands.
type ToolchainCoverage struct {
	// Missing are the exact `Bash(<command>)` rules to allow, one per command
	// no rule allows.
	Missing []string
	// Refused are the commands a deny or an ask rule refuses, each with the
	// rule: an allow rule cannot fix them, and a headless agent cannot answer
	// an ask.
	Refused []string
	// Unread are the commands this check cannot match against the rules.
	Unread []string
}

// ToolchainGaps matches each of toolchainCommands, with its arguments,
// against the deny, ask and allow rules of the project's settings and the
// user's, in that order, as claude weighs them. A rule whose pattern this
// check does not read (a `*` that is not `:*` or a trailing ` *`) allows
// nothing and, as a deny or an ask, refuses every command its text before
// the `*` starts.
func ToolchainGaps(root string, cfg config.Config) ToolchainCoverage {
	files := claudePermissions(root)
	if f, ok := readClaudePermissions(userClaudeSettings()); ok {
		files = append(files, f)
	}
	var allow, ask, deny []string
	for _, f := range files {
		allow = append(allow, f.Allow...)
		ask = append(ask, f.Ask...)
		deny = append(deny, f.Deny...)
	}
	var out ToolchainCoverage
	seen := map[string]bool{}
	for _, c := range toolchainCommands(root, cfg) {
		if c.Line == "" {
			out.Unread = append(out.Unread, c.Raw)
			continue
		}
		if rule, ok := refusingRule(deny, c.Line); ok {
			out.Refused = append(out.Refused, "`"+c.Line+"` (deny "+rule+")")
			continue
		}
		if rule, ok := refusingRule(ask, c.Line); ok {
			out.Refused = append(out.Refused, "`"+c.Line+"` (ask "+rule+")")
			continue
		}
		if allowed(allow, c.Line) {
			continue
		}
		rule := "Bash(" + c.Line + ")"
		if strings.ContainsAny(c.Line, "*$`()\\") {
			out.Unread = append(out.Unread, c.Raw)
			continue
		}
		if !seen[rule] {
			seen[rule] = true
			out.Missing = append(out.Missing, rule)
		}
	}
	return out
}

// MissingToolchainRules is ToolchainGaps' Missing.
func MissingToolchainRules(root string, cfg config.Config) []string {
	return ToolchainGaps(root, cfg).Missing
}

func allowed(allow []string, line string) bool {
	for _, rule := range allow {
		if match, known := bashRuleMatches(rule, line); match && known {
			return true
		}
	}
	return false
}

// refusingRule is the first deny or ask rule of rules that covers line,
// reading a pattern it does not know as covering what starts with its text.
func refusingRule(rules []string, line string) (string, bool) {
	for _, rule := range rules {
		match, known := bashRuleMatches(rule, line)
		if known && match {
			return rule, true
		}
		if !known {
			literal, _, _ := strings.Cut(strings.TrimPrefix(rule, "Bash("), "*")
			if strings.HasPrefix(line, literal) {
				return rule, true
			}
		}
	}
	return "", false
}

// bashRuleMatches reports whether a claude permission rule covers the
// command line: `Bash` and `Bash(*)` every one, `Bash(<prefix>:*)` and
// `Bash(<prefix> *)` the prefix as whole words, `Bash(<command>)` that
// command exactly. known is false for a Bash rule whose pattern is none of
// those.
func bashRuleMatches(rule, line string) (match, known bool) {
	if rule == "Bash" || rule == "Bash(*)" {
		return true, true
	}
	inner, ok := strings.CutPrefix(rule, "Bash(")
	if !ok || !strings.HasSuffix(inner, ")") {
		return false, true
	}
	inner = strings.TrimSuffix(inner, ")")
	prefix, isPrefix := strings.CutSuffix(inner, ":*")
	if !isPrefix {
		prefix, isPrefix = strings.CutSuffix(inner, " *")
	}
	if strings.Contains(prefix, "*") {
		return false, false
	}
	if !isPrefix {
		return line == inner, true
	}
	return line == prefix || strings.HasPrefix(line, prefix+" "), true
}

// userClaudeSettings is claude's user settings file: it applies in every
// project, so its rules count here too.
func userClaudeSettings() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "settings.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "settings.json")
}

// CheckClaudeToolchain warns when a project whose tasks route to claude does
// not let claude run the commands its checks run (#618), and does not say ok
// for a command it could not match.
func CheckClaudeToolchain(root string, cfg config.Config, usesClaude bool) Check {
	const name = "claude.toolchain"
	if !usesClaude {
		return Check{Name: name, Status: StatusSkip, Detail: "no task routes to claude"}
	}
	if len(toolchainCommands(root, cfg)) == 0 {
		return Check{Name: name, Status: StatusSkip, Detail: "no verify.commands and no checks detected: nothing to compare with the claude allow-list"}
	}
	gaps := ToolchainGaps(root, cfg)
	var unread string
	if len(gaps.Unread) > 0 {
		unread = "could not read, so not checked: `" + strings.Join(gaps.Unread, "`, `") + "`"
	}
	if len(gaps.Missing) == 0 && len(gaps.Refused) == 0 {
		if unread != "" {
			return Check{Name: name, Status: StatusSkip, Detail: "the other commands the project's checks run are allowed; " + unread}
		}
		return Check{Name: name, Status: StatusOK, Detail: "claude settings allow the commands the project's checks run: " + strings.Join(ToolchainPrograms(root, cfg), ", ")}
	}
	var detail, fix []string
	if len(gaps.Missing) > 0 {
		detail = append(detail, "not allowed: "+strings.Join(gaps.Missing, ", "))
		fix = append(fix, "Run `"+ClaudePermissionsCommand+"` (it shows the rules and asks before writing), or add them to permissions.allow by hand.")
	}
	if len(gaps.Refused) > 0 {
		detail = append(detail, "refused: "+strings.Join(gaps.Refused, ", "))
		fix = append(fix, "Remove the deny or ask rule from .claude/settings.json (or ~/.claude/settings.json), or change the check that runs the command: a headless agent cannot answer an ask.")
	}
	if unread != "" {
		detail = append(detail, unread)
	}
	return Check{
		Name: name, Status: StatusWarn,
		Detail:      "claude agents will be refused commands the project's checks run, so they cannot check their own work and block — " + strings.Join(detail, "; "),
		Remediation: strings.Join(fix, " "),
	}
}
