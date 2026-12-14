package local

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// ForeignOrchCode is the notice's code: an orch on the server's own PATH,
// installed outside ~/.orch/bin, that is not the daemon's version (D9).
const ForeignOrchCode = "remote.foreign_orch"

// ForeignOrchTimeout bounds the lookup and the version call, each.
const ForeignOrchTimeout = 5 * time.Second

// ExecFunc runs argv with env (nil inherits) and returns its stdout. It is
// the seam of the probe: tests replace it, and nothing it runs may change the
// server.
type ExecFunc func(ctx context.Context, env []string, argv ...string) (string, error)

// ForeignOrchOptions is what ForeignOrch needs; zero values take defaults.
type ForeignOrchOptions struct {
	Home    string   // the server's home: ~/.orch/bin lives under it
	Version string   // the daemon's version
	Shell   string   // the login shell; "" is $SHELL of Environ, else /bin/sh
	Environ []string // the inherited environment; nil is the process's own
	Timeout time.Duration
	Exec    ExecFunc // nil runs the command for real
}

// ForeignOrch resolves `command -v orch` in the login environment, without
// ~/.orch/bin/current in front, and returns the notice when that orch is not
// under ~/.orch/bin and reports a version other than o.Version. It returns
// nil when there is none, when it is ours, when it is the same version, and
// when the lookup or the version call fails or times out: a probe that
// cannot answer says nothing. It writes nothing on the server.
func ForeignOrch(ctx context.Context, o ForeignOrchOptions) *workspace.Notice {
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = ForeignOrchTimeout
	}
	run := o.Exec
	if run == nil {
		run = execArgv
	}
	env := o.Environ
	if env == nil {
		env = os.Environ()
	}
	shell := o.Shell
	if shell == "" {
		shell = envValue(env, "SHELL")
	}
	if shell == "" {
		shell = "/bin/sh"
	}
	// The daemon itself may have been started with current first; the
	// question is what the server's own login environment finds.
	env = withoutDir(env, CurrentDir(o.Home))

	lctx, cancel := context.WithTimeout(ctx, timeout)
	out, err := run(lctx, env, shell, "-i", "-l", "-c", "printf '"+PathMarker+"'; command -v orch")
	cancel()
	if err != nil {
		return nil
	}
	path := lookupResult(out)
	if path == "" || !filepath.IsAbs(path) {
		return nil
	}
	if under(path, filepath.Join(o.Home, ".orch", "bin")) {
		return nil
	}
	vctx, cancel := context.WithTimeout(ctx, timeout)
	out, err = run(vctx, env, path, "--version")
	cancel()
	if err != nil {
		return nil
	}
	got := versionToken(out)
	if got == "" || sameVersion(got, o.Version) {
		return nil
	}
	return &workspace.Notice{Code: ForeignOrchCode, Params: map[string]string{"path": path, "version": got}}
}

func execArgv(ctx context.Context, env []string, argv ...string) (string, error) {
	if len(argv) == 0 {
		return "", errors.New("empty argv")
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) // #nosec G204 -- argv, never a shell string; the shell is the user's own login shell
	cmd.Env = env
	cmd.WaitDelay = time.Second // a child holding the pipe does not outlive the deadline
	b, err := cmd.Output()
	return string(b), err
}

// lookupResult is what follows the marker (a profile may print anything
// before it).
func lookupResult(out string) string {
	i := strings.LastIndex(out, PathMarker)
	if i < 0 {
		return ""
	}
	return strings.TrimSpace(out[i+len(PathMarker):])
}

// versionToken is the last word of the first line: "orch version v0.30.0"
// and "v0.30.0" both give "v0.30.0".
func versionToken(out string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	f := strings.Fields(line)
	if len(f) == 0 {
		return ""
	}
	return f[len(f)-1]
}

func sameVersion(a, b string) bool {
	return strings.TrimPrefix(a, "v") == strings.TrimPrefix(b, "v")
}

func under(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// withoutDir is env with dir dropped from PATH.
func withoutDir(env []string, dir string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if p, ok := strings.CutPrefix(kv, "PATH="); ok {
			var keep []string
			for _, e := range strings.Split(p, ":") {
				if e != dir {
					keep = append(keep, e)
				}
			}
			kv = "PATH=" + strings.Join(keep, ":")
		}
		out = append(out, kv)
	}
	return out
}
