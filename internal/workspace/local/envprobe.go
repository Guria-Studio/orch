package local

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// PathMarker precedes the PATH a probed login shell prints: its profile may
// print anything before it.
const PathMarker = "__ORCH_PATH__"

// ProbeTimeout is how long a login shell gets to print its PATH. A profile
// that waits for input or a network gets cut off and the inherited
// environment stands (FR-43).
const ProbeTimeout = 5 * time.Second

// EnvMarker follows the PATH a probed login shell prints, and precedes its
// whole environment (one KEY=VALUE a line), where ProbeEnv takes the locale.
const EnvMarker = "__ORCH_ENV__"

// probeCommand is what the login shell runs. printenv prints the exported,
// colon-joined PATH, which fish's own $PATH (a list) is not, and then the
// whole environment the profile left. The command is a constant: argv, never
// a string with user data.
const probeCommand = "printf '" + PathMarker + "'; /usr/bin/printenv PATH; printf '\\n" + EnvMarker + "\\n'; /usr/bin/printenv"

// LoginShellPath asks shell, as a login shell, for its PATH; "" when it
// fails or does not answer within timeout. Nothing is written to any shell
// startup file (NFR-12): the shell only reads them.
func LoginShellPath(shell string, timeout time.Duration) string {
	out, ok := loginShell(shell, nil, timeout)
	if !ok {
		return ""
	}
	return ParseShellPath(out)
}

// loginShell runs probeCommand in shell, as a login shell, with env (nil is
// os.Environ()); ok is false when it fails or does not answer within
// timeout.
func loginShell(shell string, env []string, timeout time.Duration) (out string, ok bool) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	// -i as well as -l: zsh reads .zshrc only when interactive, and that is
	// where nvm, pnpm or ~/.local/bin usually join PATH (editors ask the same
	// way).
	cmd := exec.CommandContext(ctx, shell, "-i", "-l", "-c", probeCommand) // #nosec G204 G702 -- $SHELL, the user's own login shell, exec'd without another shell
	cmd.Env = env
	cmd.WaitDelay = time.Second // a child that keeps the pipe open does not outlive the deadline
	b, err := cmd.Output()
	if err != nil {
		return "", false
	}
	return string(b), true
}

// ParseShellPath takes the PATH after the marker (and before EnvMarker).
func ParseShellPath(out string) string {
	i := strings.LastIndex(out, PathMarker)
	if i < 0 {
		return ""
	}
	path, _, _ := strings.Cut(out[i+len(PathMarker):], EnvMarker)
	return strings.TrimSpace(path)
}

// parseShellLocale is the locale variables (isLocaleVar) of the environment
// after the markers; ok is false when out has none (a profile that exits
// early, a shell that printed only its PATH).
func parseShellLocale(out string) (locale []string, ok bool) {
	i := strings.LastIndex(out, PathMarker)
	if i < 0 {
		return nil, false
	}
	_, dump, ok := strings.Cut(out[i:], EnvMarker+"\n")
	if !ok {
		return nil, false
	}
	for _, line := range strings.Split(dump, "\n") {
		if k, _, found := strings.Cut(line, "="); found && isLocaleVar(k) {
			locale = append(locale, line)
		}
	}
	return locale, true
}

// isLocaleVar reports whether key is a locale variable: LANG, LANGUAGE or
// any LC_*.
func isLocaleVar(key string) bool {
	return key == "LANG" || key == "LANGUAGE" || strings.HasPrefix(key, "LC_")
}

// MergePath is first's entries, then second's that first lacks.
func MergePath(first, second string) string {
	seen := map[string]bool{}
	var out []string
	for _, p := range append(strings.Split(first, ":"), strings.Split(second, ":")...) {
		if p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return strings.Join(out, ":")
}

// ProbeOptions is what ProbeEnv needs; the zero Timeout is ProbeTimeout.
type ProbeOptions struct {
	Home    string   // the server's home: ~/.orch/bin/current lives under it
	Shell   string   // the login shell; "" is $SHELL of Environ, else zsh
	Environ []string // the inherited environment (KEY=VALUE); nil is os.Environ()
	Timeout time.Duration
}

// CurrentDir is where the newest installed orch is: first on PATH of what
// the daemon starts (D22).
func CurrentDir(home string) string { return filepath.Join(home, ".orch", "bin", "current") }

// ProbeEnv is the environment of a server terminal: the inherited one, with
// the login shell's PATH merged after ~/.orch/bin/current, which is first,
// and ORCH_BIN naming the orch there (a profile that rewrites PATH cannot
// take the binary away from a command that asks for $ORCH_BIN). When the
// shell fails or times out, PATH is the inherited one, still with current
// first.
//
// The locale (LANG, LANGUAGE, LC_*) is the login shell's, not the inherited
// one (#817): the daemon inherits the environment of the ssh session that
// started it, and stock configurations forward the client's locale there
// (SendEnv/AcceptEnv LANG LC_*), an LC_ALL=C included. The shell is probed
// without the inherited LC_ALL, which no system sets for a login and which
// would hide whatever its profile chooses; the rest of the inherited locale
// reaches it, since that is where PAM puts the system's LANG
// (/etc/default/locale), and comes back unless the profile changes it. A
// shell that fails or prints no environment leaves the inherited locale
// without LC_ALL.
func ProbeEnv(o ProbeOptions) []string {
	env := o.Environ
	if env == nil {
		env = os.Environ()
	}
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = ProbeTimeout
	}
	shell := o.Shell
	if shell == "" {
		shell = envValue(env, "SHELL")
	}
	if shell == "" {
		shell = "/bin/zsh"
	}
	probeEnv := make([]string, 0, len(env))
	for _, kv := range env {
		if !strings.HasPrefix(kv, "LC_ALL=") {
			probeEnv = append(probeEnv, kv)
		}
	}
	path := envValue(env, "PATH")
	var locale []string
	out, ok := loginShell(shell, probeEnv, timeout)
	if ok {
		if p := ParseShellPath(out); p != "" {
			path = MergePath(p, path)
		}
		locale, ok = parseShellLocale(out)
	}
	cur := CurrentDir(o.Home)
	res := make([]string, 0, len(env)+len(locale)+2)
	for _, kv := range probeEnv {
		k, _, _ := strings.Cut(kv, "=")
		if k == "PATH" || k == "ORCH_BIN" || (ok && isLocaleVar(k)) {
			continue
		}
		res = append(res, kv)
	}
	res = append(res, locale...)
	return append(res, "PATH="+MergePath(cur, path), "ORCH_BIN="+filepath.Join(cur, "orch"))
}

func envValue(env []string, key string) string {
	v := ""
	for _, kv := range env {
		if s, ok := strings.CutPrefix(kv, key+"="); ok {
			v = s // the last one wins, as in exec
		}
	}
	return v
}

// AdoptLoginShell gives this process what an app opened from the Finder lacks
// and a terminal has: the login shell's PATH, and its DO_NOT_TRACK when that
// opts out. Nothing else of the shell's environment is taken, and a shell that
// fails or is too slow leaves everything as it was.
func AdoptLoginShell(shell string, timeout time.Duration) {
	out, ok := loginShell(shell, nil, timeout)
	if !ok {
		return
	}
	if p := ParseShellPath(out); p != "" {
		_ = os.Setenv("PATH", MergePath(p, os.Getenv("PATH")))
	}
	// "0" opts in (telemetry.DoNotTrack): it never replaces what is set here.
	if v, ok := parseShellVar(out, "DO_NOT_TRACK"); ok && v != "0" {
		_ = os.Setenv("DO_NOT_TRACK", v)
	}
}

// parseShellVar is key in the environment a probed shell printed after the
// markers.
func parseShellVar(out, key string) (string, bool) {
	i := strings.LastIndex(out, PathMarker)
	if i < 0 {
		return "", false
	}
	_, dump, ok := strings.Cut(out[i:], EnvMarker+"\n")
	if !ok {
		return "", false
	}
	for line := range strings.SplitSeq(dump, "\n") {
		if v, found := strings.CutPrefix(line, key+"="); found {
			return v, true
		}
	}
	return "", false
}
