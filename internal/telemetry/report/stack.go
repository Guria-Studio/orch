package report

import (
	"bytes"
	"errors"
	"io/fs"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

const maxFrames = 50

// Stack is where in orch a failure happened, innermost first. Only Callers,
// ParseCrash and WindowStack make one, so it cannot carry a caller's words.
type Stack struct{ frames []frame }

type frame struct {
	function  string // "" in the window
	file      string // a base name; the asset's path in the window
	line, col int
}

var (
	// reFunction is a function of orch's, or of the app's or the CLI's main
	// package, as the runtime names it once type parameters are gone.
	reFunction = regexp.MustCompile(`^(?:main|github\.com/Guria-Studio/orch(?:/[A-Za-z0-9_-]+)+)\.` +
		`(?:\(\*?[A-Za-z_]\w*\)|[A-Za-z_]\w*)(?:[.-](?:\(\*?[A-Za-z_]\w*\)|\w*))*$`)
	reGoFile    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}\.go$`)
	reAsset     = regexp.MustCompile(`^assets/[A-Za-z0-9_.-]{1,80}\.js$`)
	reGoroutine = regexp.MustCompile(`^goroutine \d+ [^\[]*\[.*\]:$`)
	reFileLine  = regexp.MustCompile(`^\t(.+):(\d{1,7})(?:[ \t].*)?$`)
)

// add keeps the frame when it is orch's own. Only the file's base name is read:
// the directory comes from the package, so no path of the machine that built or
// ran orch gets in.
func (s *Stack) add(function, file string, line int) {
	function = withoutTypes(function)
	file = file[strings.LastIndexAny(file, `/\`)+1:]
	if len(s.frames) < maxFrames && len(function) <= 200 && reFunction.MatchString(function) && reGoFile.MatchString(file) {
		s.frames = append(s.frames, frame{function: function, file: file, line: line})
	}
}

// withoutTypes drops every [...] : a type parameter may be a struct whose
// fields and tags are anybody's words.
func withoutTypes(name string) string {
	var b strings.Builder
	depth := 0
	for _, c := range name {
		switch {
		case c == '[':
			depth++
		case c == ']':
			depth--
		case depth == 0:
			b.WriteRune(c)
		}
	}
	return b.String()
}

// Callers is the calling goroutine's stack. In a deferred recover it starts
// where the panic did.
func Callers() Stack {
	pcs := make([]uintptr, 256)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs)])
	var s Stack
	for {
		f, more := frames.Next()
		if f.Function == "runtime.gopanic" {
			s.frames = s.frames[:0]
		}
		s.add(f.Function, f.File, f.Line)
		if !more {
			return s
		}
	}
}

// ParseCrash reads what the runtime writes when a program dies (or
// runtime/debug.Stack): the kind of failure and the first goroutine's frames.
// The panic's message is read only to choose a Kind. The runtime indents the
// lines of a message, so it cannot pass for a frame.
func ParseCrash(out []byte) (Kind, Stack) {
	var (
		kind     Kind
		s        Stack
		running  bool
		function string
	)
	for rest := string(out); rest != ""; {
		var line string
		line, rest, _ = strings.Cut(rest, "\n")
		line = strings.TrimSuffix(line, "\r")
		if len(line) > 4096 {
			function = ""
			continue
		}
		switch {
		case !running:
			if kind == OtherKind {
				kind = crashKind(line)
			}
			running = reGoroutine.MatchString(line)
		case line == "":
			return kind, s
		case line[0] == '\t':
			if m := reFileLine.FindStringSubmatch(line); m != nil && function != "" {
				n, _ := strconv.Atoi(m[2])
				s.add(function, m[1], n)
			}
			function = ""
		default:
			function = withoutArgs(line)
		}
	}
	return kind, s
}

// withoutArgs is the function named by a trace's line.
func withoutArgs(line string) string {
	if name, ok := strings.CutPrefix(line, "created by "); ok {
		name, _, _ = strings.Cut(name, " in goroutine ")
		return name
	}
	if !strings.HasSuffix(line, ")") {
		return ""
	}
	depth := 0
	for i := len(line) - 1; i >= 0; i-- {
		switch line[i] {
		case ')':
			depth++
		case '(':
			if depth--; depth == 0 {
				return line[:i]
			}
		}
	}
	return ""
}

func crashKind(line string) Kind {
	if msg, ok := strings.CutPrefix(line, "fatal error: "); ok {
		switch {
		case strings.HasPrefix(msg, "concurrent map"):
			return ConcurrentMapAccess
		case msg == "stack overflow":
			return StackOverflow
		case strings.Contains(msg, "out of memory"):
			return OutOfMemory
		case strings.HasPrefix(msg, "all goroutines are asleep"):
			return Deadlock
		case strings.HasPrefix(msg, "unexpected"), strings.HasPrefix(msg, "fault"):
			return UnexpectedSignal
		}
		return OtherKind
	}
	msg, ok := strings.CutPrefix(line, "panic: ")
	if !ok {
		return OtherKind
	}
	if strings.HasPrefix(msg, "interface conversion: ") {
		return TypeAssertion
	}
	// A nil map write is the runtime's too, and it prints it without saying so.
	msg, ok = strings.CutPrefix(msg, "runtime error: ")
	if ok || strings.HasPrefix(msg, "assignment to entry in nil map") {
		return runtimeKind(msg)
	}
	return Panic
}

func runtimeKind(msg string) Kind {
	for prefix, kind := range map[string]Kind{
		"invalid memory address or nil pointer": NilDereference,
		"index out of range":                    IndexOutOfRange,
		"slice bounds out of range":             SliceOutOfRange,
		"assignment to entry in nil map":        NilMapWrite,
		"integer divide by zero":                DivideByZero,
	} {
		if strings.HasPrefix(msg, prefix) {
			return kind
		}
	}
	return Panic
}

// PanicKind chooses the Kind of a recovered value. Nothing else of it is kept.
func PanicKind(v any) Kind {
	err, ok := v.(runtime.Error)
	if !ok {
		return Panic
	}
	var assertion *runtime.TypeAssertionError
	if errors.As(err, &assertion) {
		return TypeAssertion
	}
	return runtimeKind(strings.TrimPrefix(err.Error(), "runtime error: "))
}

// Empty reports a stack with no frame of orch's.
func (s Stack) Empty() bool { return len(s.frames) == 0 }

// Position is a place in the app window's code, as the window says it.
type Position struct {
	File      string
	Line, Col int
}

// WindowStack keeps the positions that are in a script of the app's own build:
// assets is that build, so a File it does not hold is somebody else's words,
// and a line or column it does not have is somebody else's number. Both count
// from 1; a column may be just past its line, and is counted in bytes, which
// are never fewer than the browser's units.
func WindowStack(assets fs.FS, at []Position) Stack {
	var s Stack
	scripts := map[string][][]byte{}
	for _, p := range at {
		if len(s.frames) == maxFrames {
			break
		}
		if !reAsset.MatchString(p.File) || p.Line < 1 || p.Col < 0 {
			continue
		}
		lines, read := scripts[p.File]
		if !read {
			if data, err := fs.ReadFile(assets, p.File); err == nil {
				lines = bytes.Split(data, []byte("\n"))
			}
			scripts[p.File] = lines
		}
		if p.Line <= len(lines) && p.Col <= len(lines[p.Line-1])+1 {
			s.frames = append(s.frames, frame{file: p.File, line: p.Line, col: p.Col})
		}
	}
	return s
}
