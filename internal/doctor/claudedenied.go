package doctor

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// commandRunners are programs whose job is to run another command. A
// `Bash(<runner>:*)` rule would allow whatever follows it, which is a blanket
// allow by another name, so none is ever proposed.
var commandRunners = map[string]bool{
	"sudo": true, "su": true, "doas": true, "env": true, "xargs": true, "nohup": true, "timeout": true,
	"nice": true, "time": true, "watch": true, "sh": true, "bash": true, "zsh": true, "dash": true,
	"fish": true, "ksh": true, "parallel": true, "npx": true, "pnpx": true, "bunx": true,
}

// toolName is a claude tool's name as a permission rule names it: a built-in
// (WebFetch) or an MCP tool (mcp__server__tool).
var toolName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

// DeniedCallRules proposes the claude allow rules that would have let the
// calls a run recorded as denied through (the outcome event's
// permission_denials, as providers.claudeDenials writes them: a Bash call as
// `Bash(<command line>)`, any other tool by its name). It is conservative:
//
//   - a command line gives one rule per program it runs, claude matching each
//     subcommand on its own (deniedCommands); git gives one per subcommand;
//   - a program that runs other commands (sudo, xargs, env, bash, orch...) or
//     a word the shell expands gives none: its rule would allow anything;
//   - a bare `Bash`, with no command to read, gives none — the only rule
//     that would cover it is `Bash(*)`, which is never proposed;
//   - another tool gives its own name (WebFetch, mcp__github__create_issue).
//
// Each rule once, in the order first seen. The person confirms them before
// anything is written.
func DeniedCallRules(denied []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, call := range denied {
		for _, rule := range callRules(call) {
			if !seen[rule] {
				seen[rule] = true
				out = append(out, rule)
			}
		}
	}
	return out
}

// callRules are the rules one denied call asks for, each once.
func callRules(call string) []string {
	call = strings.TrimSpace(call)
	var out []string
	add := func(rule string) {
		if !slices.Contains(out, rule) && !IsBlanketRule(rule) {
			out = append(out, rule)
		}
	}
	if line, ok := strings.CutPrefix(call, "Bash("); ok && strings.HasSuffix(line, ")") {
		for _, words := range deniedCommands(strings.TrimSuffix(line, ")")) {
			add(ruleFor(words))
		}
		return out
	}
	if call != "Bash" && toolName.MatchString(call) {
		add(call)
	}
	return out
}

var subcommand = regexp.MustCompile(`^[a-z][a-z-]*$`)

// ruleFor is the rule that allows one command: its program, and for git its
// subcommand too, since `git` alone takes in push and discarding changes.
func ruleFor(words []string) string {
	if words[0] == "git" && len(words) > 1 && subcommand.MatchString(words[1]) {
		return "Bash(git " + words[1] + ":*)"
	}
	return "Bash(" + words[0] + ":*)"
}

// IsBlanketRule reports whether an allow rule would let an agent run more
// than one named program or tool: empty, `*`, `Bash`, `Bash(*)`, a Bash
// prefix that is empty or a command runner, or any other wildcard than a
// Bash rule's trailing `:*` or ` *`. The desktop's Allow refuses these
// whatever the window sends.
func IsBlanketRule(rule string) bool {
	rule = strings.TrimSpace(rule)
	if rule == "" || rule == "Bash" {
		return true
	}
	inner, isBash := strings.CutPrefix(rule, "Bash(")
	if !isBash {
		return strings.Contains(rule, "*") || !toolName.MatchString(rule)
	}
	if !strings.HasSuffix(inner, ")") {
		return true
	}
	inner = strings.TrimSuffix(inner, ")")
	prefix, ok := strings.CutSuffix(inner, ":*")
	if !ok {
		prefix, _ = strings.CutSuffix(inner, " *")
	}
	prefix = strings.TrimSpace(prefix)
	if prefix == "" || strings.Contains(prefix, "*") {
		return true
	}
	program, _, _ := strings.Cut(prefix, " ")
	// An agent that may run orch may grant itself rules with it.
	return commandRunners[program] || path.Base(program) == "orch"
}
