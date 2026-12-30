package doctor

import (
	"regexp"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/grants"
	"github.com/Guria-Studio/orch/internal/guard"
)

// What a refused command is known to reach of the files which may hold secrets
// or settings. A rule from it is not recommended: claude judges the rule, not
// the file, so the person decides.
const (
	// SecretsNamed is a command that names such a file.
	SecretsNamed = "named"
	// SecretsUnknown is one whose files cannot be told from its words.
	SecretsUnknown = "unknown"
)

// The notes of a rule from such a command.
const (
	NoteSecretsNamed   = "a refused command behind this rule names a file which may hold secrets or settings"
	NoteSecretsUnknown = "a refused command behind this rule may read a file which may hold secrets or settings"
)

// reachedSecrets is, per rule, what the refused commands behind it reach and
// the first of them that does.
type reachedSecrets map[string]struct{ secrets, call string }

// secretRules reads the refused Bash calls for the rules they ask for. orch's
// own rules are left out: they run orch's scripts, which read no file.
func secretRules(protected, denied []string) reachedSecrets {
	out := reachedSecrets{}
	for _, call := range denied {
		line, ok := strings.CutPrefix(strings.TrimSpace(call), "Bash(")
		if !ok || !strings.HasSuffix(line, ")") {
			continue
		}
		secrets := lineReaches(strings.TrimSuffix(line, ")"), protected, 0)
		if secrets == "" {
			continue
		}
		for _, rule := range callRules(call) {
			if slices.Contains(OrchToolRules, rule) {
				continue
			}
			if had, ok := out[rule]; !ok || had.secrets == SecretsUnknown && secrets == SecretsNamed {
				out[rule] = struct{ secrets, call string }{secrets, call}
			}
		}
	}
	return out
}

// mark files r as what it is when a refused command behind it, or behind a
// narrower rule it covers, reaches such a file.
func (s reachedSecrets) mark(r *PermissionRule) {
	var secrets, call string
	for rule, got := range s {
		if rule != r.Rule && !grants.Covers(r.Rule, rule) {
			continue
		}
		// Named before unknown, then the same one whatever the map's order.
		if secrets == "" || got.secrets == SecretsNamed && secrets != SecretsNamed || got.secrets == secrets && got.call < call {
			secrets, call = got.secrets, got.call
		}
	}
	if secrets == "" {
		return
	}
	r.Secrets, r.Note = secrets, NoteSecretsUnknown
	switch {
	case secrets == SecretsNamed:
		r.Note = NoteSecretsNamed
		if r.Risk != RiskRisky {
			r.Group, r.Risk = "secret", RiskRisky
		}
	case r.Risk == RiskRecommended || r.Group == "contents":
		r.Group, r.Risk = "unread", RiskDecide
	}
	// The command that made it so comes first, so that it is seen.
	examples := append([]string{call}, slices.DeleteFunc(slices.Clone(r.Examples), func(e string) bool { return e == call })...)
	r.Examples = examples[:min(len(examples), maxExamples)]
}

// lineReaches reads a command line's words, redirections and substitutions
// included, for the files it may reach.
func lineReaches(line string, protected []string, depth int) string {
	kept := dropHeredocs(line)
	text, inner := scanShell(kept)
	out := ""
	worst := func(s string) {
		if out == "" || s == SecretsNamed {
			out = s
		}
	}
	// A heredoc whose body runs commands of its own, and nesting too deep.
	if kept != line && strings.ContainsAny(strings.TrimPrefix(line, kept), "`$") || len(inner) > 0 && depth >= 4 {
		worst(SecretsUnknown)
	} else {
		for _, s := range inner {
			worst(lineReaches(s, protected, depth+1))
		}
	}
	for _, segment := range splitCommands(text) {
		words := shellWords(segment)
		for _, w := range words {
			plain, expands := unquote(w)
			if namesSecret(plain, protected) {
				worst(SecretsNamed)
			}
			if expands && w != "[" && w != "[[" && w != "]" && w != "]]" {
				worst(SecretsUnknown)
			}
		}
		if readsTrees(programAndArgs(words, map[string]bool{})) {
			worst(SecretsUnknown)
		}
	}
	return out
}

// unquote is a word as the program gets it, and whether the shell would expand
// it into something else: a variable, a substitution or a pattern.
func unquote(w string) (plain string, expands bool) {
	var b strings.Builder
	rs := []rune(w)
	var quote rune
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quote == '\'':
			if r == quote {
				quote = 0
				continue
			}
		case r == '\\' && i+1 < len(rs):
			// Between double quotes it escapes only these.
			if quote == 0 || strings.ContainsRune("$`\"\\", rs[i+1]) {
				i++
				r = rs[i]
			}
		case r == '"':
			if quote == 0 {
				quote = r
			} else {
				quote = 0
			}
			continue
		case r == '\'' && quote == 0:
			quote = r
			continue
		case r == '$' || r == '`':
			expands = true
		case quote == 0 && (r == '*' || r == '?' || r == '['):
			expands = true
		case quote == 0 && r == '{':
			rest := string(rs[i:])
			expands = expands || braces.MatchString(rest)
		}
		b.WriteRune(r)
	}
	return b.String(), expands
}

var braces = regexp.MustCompile(`^\{[^{}]*(,|\.\.)[^{}]*\}`)

// namesSecret looks at every path a word may carry: alone, after a
// redirection, `--file=`, `-f` or `HEAD:`, or in a command line of its own.
func namesSecret(word string, protected []string) bool {
	paths := strings.FieldsFunc(word, func(r rune) bool { return strings.ContainsRune(" \t\n<>=:,;|&()\"'@`", r) })
	for _, p := range paths {
		// A flag with its value stuck to it: `-f.env`, `-nf/x/.env`.
		if len(p) > 2 && p[0] == '-' && p[1] != '-' {
			paths = append(paths, p[2:])
			if i := strings.IndexAny(p, "./~"); i > 2 {
				paths = append(paths, p[i:])
			}
		}
	}
	return slices.ContainsFunc(paths, func(p string) bool {
		if strings.HasPrefix(p, "-") {
			return false
		}
		parts := strings.Split(p, "/")
		// A part that starts with a dot; `.`, `..` and `./...` are only dots.
		if slices.ContainsFunc(parts, func(s string) bool { return strings.HasPrefix(s, ".") && strings.Trim(s, ".") != "" }) ||
			guard.SecretFile(p) {
			return true
		}
		// A protected path may be written from anywhere above the project.
		for i := range parts {
			rest := strings.Join(parts[i:], "/")
			if slices.ContainsFunc(protected, func(g string) bool { return guard.MatchPath(g, rest) }) {
				return true
			}
		}
		return false
	})
}

var recursiveFlag = regexp.MustCompile(`^(-[A-Za-z]*[rR][A-Za-z]*|--recursive|--dereference-recursive|--directories=recurse|recurse)$`)

// readsTrees reports a command that reads files it does not name.
func readsTrees(words []string) bool {
	if len(words) == 0 {
		return false
	}
	has := func(flag func(string) bool) bool { return slices.ContainsFunc(words[1:], flag) }
	switch grants.Program(words[0]) {
	case "rg", "ag", "ack", "find", "fd", "tar", "zip", "rsync":
		return true
	case "grep", "egrep", "fgrep", "diff", "cp", "scp":
		return has(recursiveFlag.MatchString)
	case "git":
		rest := words[1:]
		for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
			// These take their value as the next word.
			if (rest[0] == "-C" || rest[0] == "-c") && len(rest) > 1 {
				rest = rest[1:]
			}
			rest = rest[1:]
		}
		if len(rest) == 0 {
			return false
		}
		sub, args := rest[0], rest[1:]
		names := slices.ContainsFunc(args, func(a string) bool {
			return a == "--stat" || a == "--name-only" || a == "--name-status"
		})
		patch := slices.ContainsFunc(args, func(a string) bool {
			return a == "-p" || a == "-u" || a == "--patch" || strings.HasPrefix(a, "-L")
		})
		switch sub {
		case "grep", "stash", "cat-file":
			return true
		case "diff":
			return !names || patch
		case "show":
			// `rev:path` is that one file.
			one := slices.ContainsFunc(args, func(a string) bool {
				_, path, ok := strings.Cut(a, ":")
				return ok && path != "" && !strings.HasPrefix(a, "-")
			})
			return !one && !names || patch
		case "log":
			return patch
		}
	}
	return false
}
