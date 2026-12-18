package sshx

// Probe + attach (docs/arch/002-remote-workspace.md, C7 *Probe + attach*,
// FR-11, FR-12). One ssh session runs ProbeAttachScript: when the install key
// is on the server it execs that orch's `workspace attach --stdio` and the
// session becomes the attach; when it is not, it prints one ORCH-PROBE line
// and exits ProbeExit. The desktop parses that line (ParseProbe) and checks
// the platform (Probe.Platform) before it writes anything to the server.

import (
	"bytes"
	"strings"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// ProbeAttachScript is the remote command of the probe+attach session. It
// holds no user data: KeyPlaceholder is the only thing NewCommand fills in,
// with a key ValidInstallKey accepted ([A-Za-z0-9._+-], so nothing a shell
// would read as more than a word).
//
// It is wrapped in `exec /bin/sh -c '…'` because ssh hands the command to
// the user's login shell, which need not be a POSIX shell (fish, tcsh): every
// shell runs `exec /bin/sh -c` with one single-quoted word the same way, and
// the script inside is plain sh (/bin/sh exists on every Linux and macOS
// server, whatever PATH holds). The script holds no single quote and no `!`,
// so the outer quoting is literal in all of them. `exec` keeps one process
// from the login shell down to orch, so the attach owns ssh's stdio.
//
// An installed key that ~/.orch/bin/current does not point at gets it
// before the attach, as InstallScript's last step would have (the same
// rename of a temporary link over it): the orch a server terminal or run
// finds first on PATH (local.CurrentDir, ORCH_BIN) is then the app's version,
// not whichever install came last, and the version GC keeps current's
// target. It is best effort and silent (stderr only, never stdout, which
// carries the HELLO): a server that cannot move the link still attaches.
//
// The probe line's fields are `uname -s`, `uname -m`, "gz" when gunzip is on
// PATH (empty otherwise) and the path of sha256sum or else shasum (empty when
// neither is there); an empty field still keeps its separating space.
const ProbeAttachScript Script = `exec /bin/sh -c '` +
	`B="$HOME/.orch/bin"; b="$B/{key}/orch"; ` +
	`if [ -x "$b" ]; then ` +
	`if [ "$(readlink "$B/current" 2>/dev/null)" = "{key}" ]; then :; else ` +
	`l="$B/.current.$$"; ` +
	`if ln -s "{key}" "$l" 2>/dev/null; then ` +
	`mv -T "$l" "$B/current" 2>/dev/null || mv -h "$l" "$B/current" 2>/dev/null || ln -sfn "{key}" "$B/current" 2>/dev/null; ` +
	`rm -f "$l" 2>/dev/null; fi; fi; ` +
	`exec "$b" workspace attach --stdio; fi; ` +
	`printf "ORCH-PROBE %s %s %s %s\n" "$(uname -s)" "$(uname -m)" ` +
	`"$(command -v gunzip >/dev/null && echo gz)" ` +
	`"$(command -v sha256sum || command -v shasum)"; ` +
	`exit 3'`

// ProbeExit is the exit status of a probe+attach session that found no
// installed key and printed the probe line instead.
const ProbeExit = 3

// probePrefix starts the probe line.
const probePrefix = "ORCH-PROBE "

// maxProbeField caps what of a probe field reaches an error's params: the
// server's uname output is not ours, so it is cut and cleaned before it is
// shown.
const maxProbeField = 64

// ProbeAttachCommand is ProbeAttachScript with key in it (NewCommand).
func ProbeAttachCommand(key string) (Command, error) {
	return NewCommand(ProbeAttachScript, key)
}

// Probe is what the probe line says about the server.
type Probe struct {
	OS      string // uname -s, as printed (Linux, Darwin, …)
	Arch    string // uname -m, as printed (x86_64, arm64, …)
	Gzip    bool   // gunzip is on the server's PATH
	ShaTool string // path of sha256sum or shasum; "" when neither is there
}

// ParseProbe finds the probe line in a session's stdout (the last line that
// starts with "ORCH-PROBE ", so a login banner or a noisy shell rc before it
// is skipped) and splits it into its four fields. Output with no probe line,
// or a probe line without four fields or with an empty OS or arch, is
// remote.protocol.
func ParseProbe(stdout []byte) (Probe, error) {
	var line string
	found := false
	for _, l := range bytes.Split(stdout, []byte("\n")) {
		l = bytes.TrimSuffix(l, []byte("\r"))
		if bytes.HasPrefix(l, []byte(probePrefix)) {
			line, found = string(l[len(probePrefix):]), true
		}
	}
	if !found {
		return Probe{}, workspace.NewCoded("remote.protocol",
			"sshx: the server's answer to the probe has no ORCH-PROBE line")
	}
	f := strings.SplitN(line, " ", 4)
	if len(f) != 4 || f[0] == "" || f[1] == "" || (f[2] != "" && f[2] != "gz") {
		return Probe{}, workspace.NewCoded("remote.protocol",
			"sshx: a malformed ORCH-PROBE line: "+clean(line))
	}
	return Probe{OS: f[0], Arch: f[1], Gzip: f[2] == "gz", ShaTool: f[3]}, nil
}

// Platform maps the probed uname pair onto the GOOS/GOARCH of a server
// binary. Only Linux and Darwin on x86_64/amd64 or aarch64/arm64 are
// supported (FR-11, the project's targets); anything else is
// remote.unsupported_platform {os, arch} with the values the server printed,
// cleaned. The caller checks this before it sends or writes anything.
func (p Probe) Platform() (goos, goarch string, err error) {
	switch p.OS {
	case "Linux":
		goos = "linux"
	case "Darwin":
		goos = "darwin"
	}
	switch p.Arch {
	case "x86_64", "amd64":
		goarch = "amd64"
	case "aarch64", "arm64":
		goarch = "arm64"
	}
	if goos == "" || goarch == "" {
		osName, arch := clean(p.OS), clean(p.Arch)
		return "", "", workspace.NewCoded("remote.unsupported_platform",
			"sshx: the server runs "+osName+"/"+arch+", which orch does not support",
			"os", osName, "arch", arch)
	}
	return goos, goarch, nil
}

// clean keeps printable ASCII of s, at most maxProbeField bytes of it.
func clean(s string) string {
	var b strings.Builder
	for i := 0; i < len(s) && b.Len() < maxProbeField; i++ {
		if c := s[i]; c >= 0x20 && c < 0x7f {
			b.WriteByte(c)
		}
	}
	return b.String()
}
