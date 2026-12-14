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

// LoginShellPath asks shell, as a login shell, for its PATH; "" when it
// fails or does not answer within timeout. Nothing is written to any shell
// startup file (NFR-12): the shell only reads them.
func LoginShellPath(shell string, timeout time.Duration) string {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	// -i as well as -l: zsh reads .zshrc only when interactive, and that is
	// where nvm, pnpm or ~/.local/bin usually join PATH (editors ask the same
	// way). printenv prints the exported, colon-joined PATH, which fish's own
	// $PATH (a list) is not. The command is a constant: argv, never a string
	// with user data.
	cmd := exec.CommandContext(ctx, shell, "-i", "-l", "-c", "printf '"+PathMarker+"'; /usr/bin/printenv PATH") // #nosec G204 G702 -- $SHELL, the user's own login shell, exec'd without another shell
	cmd.WaitDelay = time.Second                                                                                  // a child that keeps the pipe open does not outlive the deadline
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return ParseShellPath(string(out))
}

// ParseShellPath takes the PATH after the marker.
func ParseShellPath(out string) string {
	i := strings.LastIndex(out, PathMarker)
	if i < 0 {
		return ""
	}
	return strings.TrimSpace(out[i+len(PathMarker):])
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
	path := envValue(env, "PATH")
	if p := LoginShellPath(shell, timeout); p != "" {
		path = MergePath(p, path)
	}
	cur := CurrentDir(o.Home)
	out := make([]string, 0, len(env)+2)
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") || strings.HasPrefix(kv, "ORCH_BIN=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "PATH="+MergePath(cur, path), "ORCH_BIN="+filepath.Join(cur, "orch"))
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
