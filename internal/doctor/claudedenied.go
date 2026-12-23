package doctor

import (
	"regexp"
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
//   - a command line gives one `Bash(<program>:*)` per program it runs, read
//     the way the toolchain check reads the project's checks (every command
//     of a chain, pipes split, assignments and redirections dropped); shell
//     builtins such as cd are not programs and give none;
//   - a program that runs other commands (sudo, xargs, env, bash...) or a
//     word the shell expands gives none: its rule would allow anything;
//   - a bare `Bash`, with no command to read, gives none — the only rule
//     that would cover it is `Bash(*)`, which is never proposed;
//   - another tool gives its own name (WebFetch, mcp__github__create_issue).
//
// Each rule once, in the order first seen. The person confirms them before
// anything is written.
func DeniedCallRules(denied []string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(rule string) {
		if !seen[rule] && !IsBlanketRule(rule) {
			seen[rule] = true
			out = append(out, rule)
		}
	}
	for _, call := range denied {
		call = strings.TrimSpace(call)
		if line, ok := strings.CutPrefix(call, "Bash("); ok && strings.HasSuffix(line, ")") {
			for _, program := range commandPrograms(strings.TrimSuffix(line, ")")) {
				add("Bash(" + program + ":*)")
			}
			continue
		}
		if call != "Bash" && toolName.MatchString(call) {
			add(call)
		}
	}
	return out
}

// commandPrograms are the programs a shell line runs, in order, the ones a
// rule can name: not builtins, not runners, not words the shell expands.
func commandPrograms(line string) []string {
	var out []string
	for _, segment := range splitCommands(line) {
		words := commandWords(shellWords(segment))
		if len(words) == 0 {
			continue
		}
		p := words[0]
		if shellBuiltins[p] || commandRunners[p] || !programWord.MatchString(p) || !strings.ContainsFunc(p, isLetter) {
			continue
		}
		out = append(out, p)
	}
	return out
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
	return commandRunners[program]
}
