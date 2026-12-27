package grants

import (
	"path"
	"slices"
	"strconv"
	"strings"
)

// Runners are programs whose job is to run another command.
var Runners = words("sudo su doas env xargs nohup timeout nice time watch sh bash zsh dash fish ksh parallel npx pnpx bunx " +
	"find arch setsid caffeinate script stdbuf exec eval command builtin noglob xcrun gtimeout gxargs gnice gstdbuf genv " +
	"flock busybox chroot unshare ionice strace ltrace chronic")

func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}
	return out
}

// valueOptions are the runners' options whose value is the next word.
var valueOptions = map[string]map[string]bool{
	"sudo": words("-u -g -p -C -r -t -h -U -D -R -T"), "doas": words("-u -C -a"), "env": words("-u -C -S -P"),
	"nice": words("-n"), "gnice": words("-n"), "timeout": words("-s -k"), "gtimeout": words("-s -k"),
	"stdbuf": words("-i -o -e"), "gstdbuf": words("-i -o -e"), "xargs": words("-n -I -P -L -d -E -s -a -J -R"),
	"gxargs": words("-n -I -P -L -d -E -s -a"), "xcrun": words("-sdk --sdk -toolchain --toolchain"),
	"flock": words("-w -E --timeout"), "watch": words("-n"), "caffeinate": words("-t -w"), "ionice": words("-c -n -p"),
}

// Program is a command word's program as it is compared with a list of
// programs: its base name, in lower case, since a volume that ignores letter
// case runs it under any spelling.
func Program(word string) string { return strings.ToLower(path.Base(word)) }

// Inner is a command without what only runs another one: leading assignments,
// runners, their options and values.
func Inner(cmd []string) []string {
	for len(cmd) > 0 {
		if assignment(cmd[0]) {
			cmd = cmd[1:]
			continue
		}
		runner := Program(cmd[0])
		if !Runners[runner] {
			break
		}
		cmd = cmd[1:]
		lock := runner == "flock"
		for len(cmd) > 0 {
			switch w := cmd[0]; {
			case strings.HasPrefix(w, "-"):
				cmd = cmd[1:]
				if valueOptions[runner][w] && len(cmd) > 0 {
					cmd = cmd[1:]
				}
				continue
			case assignment(w), duration(w):
				cmd = cmd[1:]
				continue
			case lock:
				lock, cmd = false, cmd[1:]
				continue
			}
			break
		}
	}
	return cmd
}

func assignment(w string) bool {
	name, _, ok := strings.Cut(w, "=")
	return ok && name != "" && !strings.HasPrefix(name, "-") && !strings.Contains(name, "/")
}

func duration(w string) bool {
	_, err := strconv.ParseFloat(strings.TrimRight(w, "smhd"), 64)
	return err == nil
}

// Unbounded reports whether an allow rule names no particular program: any
// command (`Bash`, `Bash(*)`), a runner with nothing to run after it, or orch
// itself. Such a rule is never passed to a dispatch.
func Unbounded(rule string) bool {
	rule = strings.TrimSpace(rule)
	if rule == "" || rule == "*" || rule == "Bash" {
		return true
	}
	inner, ok := strings.CutPrefix(rule, "Bash(")
	if !ok {
		return false
	}
	inner = strings.TrimSuffix(inner, ")")
	if p, cut := strings.CutSuffix(inner, ":*"); cut {
		inner = p
	} else {
		inner, _ = strings.CutSuffix(inner, " *")
	}
	cmd := Inner(strings.Fields(inner))
	return len(cmd) == 0 || strings.Contains(cmd[0], "*") || Program(cmd[0]) == "orch"
}

// shape is a rule taken apart: its tool and, between the parentheses, the
// words of each command of a Bash rule up to its first wildcard.
type shape struct {
	tool, spec string
	commands   [][]string
	// open says the rule matches more than the words it has; mid that a
	// wildcard is elsewhere than at the end.
	open, mid bool
}

func shapeOf(rule string) shape {
	tool, spec, has := strings.Cut(strings.TrimSpace(rule), "(")
	s := shape{tool: tool}
	if has {
		s.spec = strings.TrimSuffix(spec, ")")
	}
	if tool != "Bash" {
		return s
	}
	text := s.spec
	if p, ok := strings.CutSuffix(text, ":*"); ok {
		text, s.open = p, true
	} else if p, ok := strings.CutSuffix(text, " *"); ok {
		text, s.open = p, true
	}
	for _, part := range strings.FieldsFunc(text, func(r rune) bool { return r == '&' || r == '|' || r == ';' || r == '\n' }) {
		f := strings.Fields(part)
		if i := slices.IndexFunc(f, func(w string) bool { return strings.Contains(w, "*") }); i >= 0 {
			f, s.open, s.mid = f[:i], true, true
		}
		s.commands = append(s.commands, f)
	}
	return s
}

// Covers reports whether all that other allows, allowed does too.
func Covers(allowed, other string) bool {
	if allowed == other || (allowed == "Bash" || allowed == "Bash(*)") && strings.HasPrefix(other, "Bash") {
		return true
	}
	a, o := shapeOf(allowed), shapeOf(other)
	switch {
	case a.tool != "Bash":
		if a.tool == o.tool && a.spec == "" {
			return true
		}
		return strings.HasPrefix(a.tool, "mcp__") && strings.Count(a.tool, "__") == 1 && strings.HasPrefix(o.tool, a.tool+"__")
	case o.tool != "Bash" || a.mid || o.mid || len(a.commands) != 1 || len(o.commands) != 1:
		return false
	}
	have, want := a.commands[0], o.commands[0]
	if a.open {
		return len(want) >= len(have) && slices.Equal(want[:len(have)], have)
	}
	return !o.open && slices.Equal(want, have)
}

// denyable reports whether denying rule shuts nothing the allowed rules open.
func denyable(rule string, allowed []string) bool {
	d := shapeOf(rule)
	// A glob of tool names, and the bare tools an agent works with, would take
	// the tool from it altogether.
	if strings.Contains(d.tool, "*") || workTools[d.tool] && !strings.Contains(rule, "(") {
		return false
	}
	if d.tool == "Bash" && (d.spec == "" || d.spec == "*") || (strings.Contains(rule, "(") && !strings.HasSuffix(rule, ")")) {
		return false
	}
	return !slices.ContainsFunc(allowed, func(a string) bool { return overlaps(d, shapeOf(a)) })
}

var (
	workTools = words("Read Grep Glob Edit Write Bash")
	readTools = words("Read Grep Glob")
	editTools = words("Edit Write MultiEdit NotebookEdit")
)

func overlaps(deny, allow shape) bool {
	switch {
	case deny.tool == "Bash" || allow.tool == "Bash":
		return deny.tool == allow.tool && commandsOverlap(deny, allow)
	case readTools[deny.tool] || editTools[deny.tool]:
		same := readTools[deny.tool] && (readTools[allow.tool] || editTools[allow.tool]) || editTools[deny.tool] && editTools[allow.tool]
		return same && pathsOverlap(deny.spec, allow.spec)
	case strings.HasPrefix(deny.tool, "mcp__"):
		d, a := strings.TrimSuffix(deny.tool, "__*"), allow.tool
		return d == "mcp__*" || d == a || strings.HasPrefix(a, d+"__") || strings.HasPrefix(d, a+"__")
	}
	return deny.tool == allow.tool &&
		(deny.spec == "" || allow.spec == "" || deny.spec == allow.spec || strings.Contains(deny.spec+allow.spec, "*"))
}

func commandsOverlap(deny, allow shape) bool {
	for _, d := range deny.commands {
		for _, a := range allow.commands {
			dc, ac := Inner(d), Inner(a)
			if len(dc) == 0 || len(ac) == 0 {
				return true
			}
			dc, ac = slices.Clone(dc), slices.Clone(ac)
			dc[0], ac[0] = path.Base(dc[0]), path.Base(ac[0])
			n := min(len(dc), len(ac))
			switch {
			case !slices.Equal(dc[:n], ac[:n]):
			case len(dc) == len(ac), len(dc) < len(ac) && deny.open, len(ac) < len(dc) && allow.open:
				return true
			}
		}
	}
	return false
}

// pathsOverlap is true unless the two path specs surely name different files.
func pathsOverlap(a, b string) bool {
	split := func(s string) (anchor, literal string) {
		for _, p := range []string{"//", "~/", "/"} {
			if rest, ok := strings.CutPrefix(s, p); ok {
				anchor, s = p, rest
				break
			}
		}
		literal, _, _ = strings.Cut(strings.TrimPrefix(s, "./"), "*")
		return anchor, literal
	}
	if a == "" || b == "" {
		return true
	}
	aa, al := split(a)
	ba, bl := split(b)
	return aa != ba || strings.HasPrefix(al, bl) || strings.HasPrefix(bl, al)
}
