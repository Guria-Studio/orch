package sshx

// The ssh dialer (docs/arch/002-remote-workspace.md, C7, D7): the system ssh
// run with Argv's arguments and SSHEnv (no locale variable, the askpass
// environment); its stdin and stdout are the stream, its stderr is kept (the
// last MaxStderr bytes), watched for a Tailscale check-mode approval URL while
// it runs, and classified when it exits. Nothing here reads or writes ~/.ssh: ssh reads
// the user's config, agent and known_hosts itself, and the argv keeps it
// from writing them (NFR-3, NFR-4).

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// DefaultSSH is the ssh run when none is found on PATH (D7: the system ssh,
// unless PATH puts another first).
const DefaultSSH = "/usr/bin/ssh"

// StepApproving is the step of a dial waiting for the person to approve the
// connection in a browser (Tailscale SSH check mode): connecting{step:
// approving, url} in the remote state (C6, C12).
const StepApproving = "approving"

// Step is a stage of a dial the person is shown while ssh runs.
type Step struct {
	Step string `json:"step"`          // StepApproving
	URL  string `json:"url,omitempty"` // the approval URL: https only, not a secret
}

// SSHOptions configure an SSHDialer.
type SSHOptions struct {
	// Command is the remote command (ProbeAttachCommand). Required.
	Command Command
	// CacheDir is where the ControlMaster sockets go (ControlPath); "" is
	// os.UserCacheDir().
	CacheDir string
	// Askpass is ssh's askpass helper, the desktop's own executable (D8):
	// set, ssh runs with AskpassEnv(Askpass); "" adds nothing, and a prompt
	// goes wherever ssh sends it without one.
	Askpass string
	// OnStep is told of each step while ssh runs (an approval URL, once per
	// URL). It runs on the goroutine copying ssh's stderr, so it must not
	// block; nil drops the steps.
	OnStep func(Step)
}

// SSHDialer reaches a server's daemon through the system ssh.
type SSHDialer struct {
	opts SSHOptions
}

// NewSSHDialer is an ssh dialer for opts.
func NewSSHDialer(opts SSHOptions) *SSHDialer { return &SSHDialer{opts: opts} }

var _ Dialer = (*SSHDialer)(nil)

// SSHPath is the ssh the dialer runs: the first on PATH, else DefaultSSH.
func SSHPath() string {
	if p, err := exec.LookPath("ssh"); err == nil {
		return p
	}
	return DefaultSSH
}

// Dial runs ssh to target with the remote command and returns its stdin and
// stdout as the stream once ssh has written a first byte to stdout (the
// daemon's HELLO, or a probe line). An ssh that fails before that is reaped
// and its stderr classified: ssh.host_key_unknown, ssh.auth_refused, … with
// {host} (Classify), ssh.failed {detail} otherwise. An ssh that fails later
// gives that error at the end of the stream's reads. The process is killed
// when ctx ends or the stream is closed. A target ParseTarget refuses is
// remote.bad_target {target}, and nothing runs.
func (d *SSHDialer) Dial(ctx context.Context, target string) (io.ReadWriteCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cacheDir := d.opts.CacheDir
	if cacheDir == "" {
		cacheDir, _ = os.UserCacheDir() // "" falls back to /tmp/orch-<uid> (ControlPath)
	}
	uid := os.Getuid()
	args, err := Argv(target, d.opts.Command, ArgvOptions{CacheDir: cacheDir, UID: uid})
	if err != nil {
		return nil, err
	}
	dir, _ := ControlPath(cacheDir, uid)
	if err := privateDir(dir, uid); err != nil {
		return nil, workspace.NewCoded("ssh.failed", "ssh: "+err.Error(), "detail", err.Error())
	}
	t, _ := ParseTarget(target) // Argv accepted it
	host := t.Destination
	if at := strings.LastIndexByte(host, '@'); at >= 0 {
		host = host[at+1:]
	}

	env := SSHEnv(os.Environ(), d.opts.Askpass)
	var onLine func(string)
	if d.opts.OnStep != nil {
		seen := ""
		onLine = func(line string) {
			if u := ApprovalURL(line); u != "" && u != seen {
				seen = u
				d.opts.OnStep(Step{Step: StepApproving, URL: u})
			}
		}
	}
	p, err := startProc(ctx, procSpec{
		path:   SSHPath(),
		args:   append([]string{"ssh"}, args...),
		env:    env,
		onLine: onLine,
		ended: func(status int, stderr []byte) error {
			_, err := Classify(status, stderr, host)
			return err
		},
		silent: func(status int, stderr []byte) error {
			detail := lastLine(stderr)
			if detail == "" {
				detail = fmt.Sprintf("ssh exited with status %d before the server answered", status)
			}
			return workspace.NewCoded("ssh.failed", "ssh failed: "+detail, "detail", detail)
		},
	})
	if err != nil {
		return nil, err
	}
	return p, nil
}

// SSHEnv is the environment of an ssh orch runs: environ without LANG,
// LANGUAGE or any LC_*, then AskpassEnv(askpass) when askpass is set (#817).
//
// Nothing about the locale is set either: stock configurations forward it
// (macOS's ssh_config has SendEnv LANG LC_*, Debian's sshd_config AcceptEnv
// LANG LC_*), so whatever ssh holds reaches the server, its daemon and every
// terminal and agent the daemon starts, and the Mac's environment stays on
// the Mac (NFR-3). Classify does not need it: OpenSSH's messages are fixed
// English text, it sets only LC_CTYPE itself (msetlocale), and a process with
// no locale variable runs in the C locale, so the strerror and resolver words
// the rules match are the C ones.
func SSHEnv(environ []string, askpass string) []string {
	env := make([]string, 0, len(environ)+3)
	for _, kv := range environ {
		if k, _, _ := strings.Cut(kv, "="); !isLocaleVar(k) {
			env = append(env, kv)
		}
	}
	if askpass != "" {
		env = append(env, AskpassEnv(askpass)...)
	}
	return env
}

// isLocaleVar reports whether key is a locale variable: LANG, LANGUAGE or
// any LC_*.
func isLocaleVar(key string) bool {
	return key == "LANG" || key == "LANGUAGE" || strings.HasPrefix(key, "LC_")
}

// privateDir makes dir (0700) when it is missing and refuses one that is
// not a real directory of uid: the ControlMaster sockets in it carry the
// user's authenticated connections, and /tmp/orch-<uid> sits in a directory
// every user can write. A directory of uid open to others is narrowed to
// 0700.
func privateDir(dir string, uid int) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("the ControlMaster directory: %w", err)
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("the ControlMaster directory: %w", err)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !fi.IsDir() || !ok || int(st.Uid) != uid {
		return fmt.Errorf("the ControlMaster directory %s is not a directory of this user", dir)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(dir, 0o700); err != nil { // #nosec G302 -- a directory needs its x bit; 0700 is owner-only
			return fmt.Errorf("the ControlMaster directory: %w", err)
		}
	}
	return nil
}
