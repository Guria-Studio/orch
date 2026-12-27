package doctor

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// deniedCommands are the commands a shell line runs, each as its words from
// the program on: what claude matches a permission rule against, one
// subcommand at a time, including those inside a subshell, a substitution or
// the body of a loop, an if, a case or a function. Builtins, reserved words
// and what is not a command (comments, heredoc bodies, `[[ ]]`, arithmetic)
// give none.
func deniedCommands(line string) [][]string {
	// A line that cannot be read for sure names nothing: never a part of it.
	if unsure(line) {
		return nil
	}
	var out [][]string
	functions := map[string]bool{}
	var walk func(line string, depth int)
	walk = func(line string, depth int) {
		text, inner := scanShell(dropHeredocs(line))
		text = doubleBracket.ReplaceAllString(text, "true")
		if strings.Contains(text, "case") {
			// `a|b)` would otherwise read as a pipe into a program.
			text = casePattern.ReplaceAllString(text, "$1 ")
		}
		if depth < 4 {
			for _, s := range inner {
				walk(s, depth+1)
			}
		}
		for _, segment := range splitCommands(text) {
			if strings.HasPrefix(segment, "((") {
				continue
			}
			if words := programAndArgs(shellWords(segment), functions); len(words) > 0 {
				out = append(out, words)
			}
		}
	}
	walk(line, 0)
	return out
}

var (
	doubleBracket = regexp.MustCompile(`\[\[\s.*?\s\]\]`)
	heredocStart  = regexp.MustCompile(`(?:^|[^<])<<-?\s*['"\\]?([A-Za-z_][A-Za-z0-9_]*)`)
	functionName  = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_-]*)\(\)\{?$`)
	casePattern   = regexp.MustCompile(`(\sin\s|;;)\s*\(?[^()\s;|]+(?:\s*\|\s*[^()\s;|]+)*\)`)
	duration      = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?[smhd]?$`)
)

// unsure reports a line whose quoting this reader does not follow for sure: a
// quote or a heredoc that is never closed, or `<<`, `[[` or `]]` where they
// are text rather than the shell's own.
func unsure(line string) bool {
	var (
		until []string
		// quote is the open quote; outer are those a `$(` set aside.
		quote rune
		outer []rune
		arith int
	)
	for _, l := range strings.Split(line, "\n") {
		if len(until) > 0 {
			if strings.TrimSpace(l) == until[0] {
				until = until[1:]
			}
			continue
		}
		rs := []rune(l)
		at := func(i int) rune {
			if i >= 0 && i < len(rs) {
				return rs[i]
			}
			return 0
		}
		for i := 0; i < len(rs); i++ {
			r := rs[i]
			pair := string([]rune{r, at(i + 1)})
			switch {
			case r == '\\' && quote != '\'':
				i++
			case quote != '\'' && pair == "$(" && at(i+2) != '(':
				outer = append(outer, quote)
				quote = 0
				i++
			case quote != 0:
				if pair == "<<" || pair == "[[" || pair == "]]" {
					return true
				}
				if r == quote {
					quote = 0
				}
			case r == '\'' || r == '"':
				quote = r
			case r == '#' && (i == 0 || strings.ContainsRune(" \t;&|(", at(i-1))):
				i = len(rs)
			case pair == "((":
				arith++
				i++
			case pair == "))" && arith > 0:
				arith--
				i++
			case r == ')' && arith == 0 && len(outer) > 0:
				quote, outer = outer[len(outer)-1], outer[:len(outer)-1]
			case pair == "<<" && at(i+2) == '<':
				i += 2
			case pair == "<<":
				m := heredocStart.FindStringSubmatch(string(rs[i:]))
				if arith > 0 || m == nil {
					return true
				}
				until = append(until, m[1])
				i++
			}
		}
	}
	return quote != 0 || len(until) > 0
}

// dropHeredocs removes the bodies of the line's heredocs: they are data, not
// commands.
func dropHeredocs(line string) string {
	var out, until []string
	for _, l := range strings.Split(line, "\n") {
		if len(until) > 0 {
			if strings.TrimSpace(l) == until[0] {
				until = until[1:]
			}
			continue
		}
		out = append(out, l)
		for _, m := range heredocStart.FindAllStringSubmatch(l, -1) {
			until = append(until, m[1])
		}
	}
	return strings.Join(out, "\n")
}

// scanShell is line without its comments, and the command lines its
// substitutions (`$(...)`, backticks, `<(...)`) run.
func scanShell(line string) (text string, inner []string) {
	rs := []rune(line)
	var b strings.Builder
	single, double := false, false
	// closing is the index of the `)` that closes the `(` before from.
	closing := func(from int) int {
		depth, q := 1, rune(0)
		for i := from; i < len(rs); i++ {
			switch r := rs[i]; {
			case r == '\\' && q != '\'':
				i++
			case q != 0:
				if r == q {
					q = 0
				}
			case r == '\'' || r == '"':
				q = r
			case r == '(':
				depth++
			case r == ')':
				if depth--; depth == 0 {
					return i
				}
			}
		}
		return len(rs)
	}
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case single:
			single = r != '\''
		case r == '\\' && i+1 < len(rs):
			b.WriteRune(r)
			i++
			r = rs[i]
		case r == '\'' && !double:
			single = true
		case r == '"':
			double = !double
		case r == '#' && !double && (i == 0 || strings.ContainsRune(" \t\n;&|(", rs[i-1])):
			for i+1 < len(rs) && rs[i+1] != '\n' {
				i++
			}
			continue
		case r == '`':
			end := i + 1
			for end < len(rs) && rs[end] != '`' {
				end++
			}
			inner = append(inner, string(rs[i+1:end]))
			b.WriteString(string(rs[i:min(end+1, len(rs))]))
			i = end
			continue
		case i+1 < len(rs) && rs[i+1] == '(' && (r == '$' || (!double && (r == '<' || r == '>'))):
			if i+2 < len(rs) && rs[i+2] == '(' {
				break // arithmetic
			}
			end := closing(i + 2)
			inner = append(inner, string(rs[i+2:end]))
			b.WriteString(string(rs[i:min(end+1, len(rs))]))
			i = end
			continue
		}
		b.WriteRune(r)
	}
	return b.String(), inner
}

// programAndArgs is one simple command's words from its program on; nil when
// it runs none that a rule can name.
func programAndArgs(words []string, functions map[string]bool) []string {
	for len(words) > 0 {
		w := strings.TrimLeft(words[0], "(")
		switch {
		case w == "" || w == "{" || w == "!" || w == "if" || w == "then" || w == "elif" || w == "else" ||
			w == "do" || w == "while" || w == "until" || w == "coproc":
		case w == "for" || w == "select":
			return nil // a header: its body follows `do`
		case w == "case":
			// `case x in` with the first pattern already taken out.
			i := slices.Index(words, "in")
			if i < 0 {
				return nil
			}
			words = words[i+1:]
			continue
		case strings.HasSuffix(w, ")") && !strings.Contains(w, "(") && !strings.Contains(w, "="):
			// a case arm's pattern
		case w == "function" && len(words) > 1:
			functions[strings.TrimSuffix(words[1], "()")] = true
			words = words[1:]
		case functionName.MatchString(w):
			functions[functionName.FindStringSubmatch(w)[1]] = true
		case len(words) > 1 && words[1] == "()":
			functions[w] = true
			words = words[1:]
		case isAssignment(w):
			// `a=(x y)` is one assignment over several words.
			if _, v, _ := strings.Cut(w, "="); strings.HasPrefix(v, "(") && !strings.HasSuffix(v, ")") {
				for len(words) > 1 && !strings.HasSuffix(words[0], ")") {
					words = words[1:]
				}
			}
		case w == "time" || w == "nohup" || w == "nice" || w == "stdbuf" || w == "timeout" ||
			w == "command" || w == "builtin" || w == "noglob":
			// claude matches a rule past these.
			words = skipWrapper(words)
			continue
		default:
			out := commandWords(append([]string{w}, words[1:]...))
			if len(out) == 0 {
				return nil
			}
			p := out[0]
			if p == "done" || p == "fi" || p == "esac" || shellBuiltins[p] || functions[p] ||
				!programWord.MatchString(p) || !strings.ContainsFunc(p, unicode.IsLetter) {
				return nil
			}
			return out
		}
		words = words[1:]
	}
	return nil
}

func isAssignment(w string) bool {
	name, _, ok := strings.Cut(w, "=")
	name = strings.TrimSuffix(name, "+")
	return ok && name != "" && !strings.ContainsAny(name, "/$\"'-(")
}

// skipWrapper drops a wrapper, its flags and their values, and timeout's
// duration. `command -v x` looks x up and runs nothing.
func skipWrapper(words []string) []string {
	wrapper, rest := words[0], words[1:]
	for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
		flag := rest[0]
		rest = rest[1:]
		if wrapper == "command" && (flag == "-v" || flag == "-V") {
			return nil
		}
		takesValue := (wrapper == "nice" && flag == "-n") || (wrapper == "timeout" && (flag == "-k" || flag == "-s")) ||
			(wrapper == "stdbuf" && len(flag) == 2)
		if takesValue && len(rest) > 0 {
			rest = rest[1:]
		}
	}
	if wrapper == "timeout" && len(rest) > 0 && duration.MatchString(rest[0]) {
		rest = rest[1:]
	}
	return rest
}
