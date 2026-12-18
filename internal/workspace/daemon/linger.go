package daemon

import (
	"context"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// logind kills a user's processes at logout on some servers
// (KillUserProcesses=yes) unless lingering is on for that user; the daemon
// would die with the last ssh session and take every terminal with it (arch
// 002, Risks / logind). host.info reports it as remote.linger_needed {user},
// and the page tells the person to run `loginctl enable-linger` once. The
// daemon only reads: it never changes the server's configuration.

// codeLingerNeeded is the notice's code.
const codeLingerNeeded = "remote.linger_needed"

// logindConfDirs are where logind.conf and its drop-in directories live, the
// lowest precedence first: a drop-in of the same name in a later directory
// masks an earlier one (systemd.unit(5), "Configuration Directories").
var logindConfDirs = []string{"/usr/lib/systemd", "/run/systemd", "/etc/systemd"}

// lingerSource reads what logind says about the daemon's user; each read is a
// seam, so tests feed it captured outputs.
type lingerSource struct {
	goos string
	// user is the OS user the daemon runs as.
	user func() (string, error)
	// run is the output of a command (loginctl); exec.ErrNotFound when the
	// command is not installed.
	run func(ctx context.Context, name string, args ...string) ([]byte, error)
	// readFile and glob read logind.conf and its drop-ins.
	readFile func(name string) ([]byte, error)
	glob     func(pattern string) ([]string, error)
}

// systemLinger reads this machine's logind.
var systemLinger = lingerSource{
	goos: runtime.GOOS,
	user: func() (string, error) {
		u, err := user.Current()
		if err != nil {
			return "", err
		}
		return u.Username, nil
	},
	run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, name, args...).Output() // #nosec G204 -- fixed argv, user name from the OS
	},
	readFile: os.ReadFile,
	glob:     filepath.Glob,
}

// notice is the remote.linger_needed notice when lingering is off for the
// user and logind kills user processes at logout; nil when it is not, and when
// it cannot be told (no loginctl on macOS or Alpine, an unreadable answer): a
// notice is raised only on evidence.
func (s lingerSource) notice(ctx context.Context) *workspace.Notice {
	if s.goos != "linux" {
		return nil
	}
	name, err := s.user()
	if err != nil || name == "" {
		return nil
	}
	out, err := s.run(ctx, "loginctl", "show-user", name, "-p", "Linger")
	if err != nil { // exec.ErrNotFound included: no loginctl, no notice
		return nil
	}
	linger, ok := parseLinger(out)
	if !ok || linger {
		return nil
	}
	if !s.killUserProcesses() {
		return nil
	}
	return &workspace.Notice{Code: codeLingerNeeded, Params: map[string]string{"user": name}}
}

// parseLinger is `loginctl show-user -p Linger`'s answer ("Linger=no").
func parseLinger(out []byte) (linger, ok bool) {
	for _, line := range strings.Split(string(out), "\n") {
		k, v, found := strings.Cut(strings.TrimSpace(line), "=")
		if !found || k != "Linger" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "yes":
			return true, true
		case "no":
			return false, true
		}
	}
	return false, false
}

// killUserProcesses is whether logind.conf and its drop-ins set
// KillUserProcesses=yes; the last assignment wins. Unset is "no": the default
// is the distribution's compile-time choice, which a read cannot tell, and a
// notice without evidence would nag people whose servers are fine.
func (s lingerSource) killUserProcesses() bool {
	kill := false
	for _, path := range s.confFiles() {
		b, err := s.readFile(path)
		if err != nil {
			continue
		}
		if v, ok := parseKillUserProcesses(b); ok {
			kill = v
		}
	}
	return kill
}

// confFiles is logind.conf, then its drop-ins in the order systemd applies
// them: by file name, a name found in a later directory masking the same name
// in an earlier one.
func (s lingerSource) confFiles() []string {
	var files []string
	for _, dir := range logindConfDirs {
		files = append(files, filepath.Join(dir, "logind.conf"))
	}
	byName := map[string]string{}
	for _, dir := range logindConfDirs {
		matches, err := s.glob(filepath.Join(dir, "logind.conf.d", "*.conf"))
		if err != nil {
			continue
		}
		for _, m := range matches {
			byName[filepath.Base(m)] = m
		}
	}
	names := make([]string, 0, len(byName))
	for n := range byName {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		files = append(files, byName[n])
	}
	return files
}

// parseKillUserProcesses is the value the [Login] section gives
// KillUserProcesses in one file; ok is false when it gives none.
func parseKillUserProcesses(b []byte) (kill, ok bool) {
	inLogin := false
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' {
			inLogin = line == "[Login]"
			continue
		}
		if !inLogin {
			continue
		}
		k, v, found := strings.Cut(line, "=")
		if !found || strings.TrimSpace(k) != "KillUserProcesses" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "yes", "true", "1", "on":
			kill, ok = true, true
		case "no", "false", "0", "off":
			kill, ok = false, true
		}
	}
	return kill, ok
}

// addLingerNotice appends the notice to info when logind needs lingering.
func (d *Daemon) addLingerNotice(ctx context.Context, info *workspace.HostInfo) {
	src := d.linger
	if src.run == nil { // a Daemon not made by New
		src = systemLinger
	}
	if n := src.notice(ctx); n != nil {
		info.Notices = append(info.Notices, *n)
	}
}
