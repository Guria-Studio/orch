package sshx

// The argv of the system ssh (docs/arch/002-remote-workspace.md, C7 *Argv*,
// D7, D12). Everything here is pure: it builds a []string for
// exec.Command("ssh", args...) and never a shell string, and it creates
// nothing on disk (the dialer makes the ControlPath's directory, 0700).
//
// What the person typed reaches ssh as one argument after "--", only once
// ParseTarget accepted it. The remote command holds no user data: it is a
// fixed Script with the install key, checked by ValidInstallKey, put in it.

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// fixedOptions come before anything else on the command line. Command-line
// options win over ~/.ssh/config for the same keyword, so forwarding stays
// off, known_hosts is never written and an unknown host is refused, whatever
// the user's config says (NFR-3, NFR-4). ControlPath is added by Argv.
var fixedOptions = []string{
	"-T", "-x", "-a",
	"-o", "StrictHostKeyChecking=yes",
	"-o", "UpdateHostKeys=no",
	"-o", "ForwardAgent=no",
	"-o", "ClearAllForwardings=yes",
	"-o", "PermitLocalCommand=no",
	"-o", "ServerAliveInterval=5",
	"-o", "ServerAliveCountMax=3",
	"-o", "ConnectTimeout=10",
	"-o", "ControlMaster=auto",
	"-o", "ControlPersist=60",
}

// MaxControlPath is the longest ControlPath, with %C expanded, kept under the
// user cache dir; past it the socket goes under /tmp/orch-<uid>/. A unix
// socket's path is at most 104 bytes on macOS (108 on Linux), and ssh adds a
// temporary suffix while it creates the master's socket.
const MaxControlPath = 100

// controlHashLen is the length of what ssh puts for %C: a SHA-1 in hex.
const controlHashLen = 40

// ControlPath is the directory for the ControlMaster sockets and the
// ControlPath value under it (D12): <cacheDir>/orch/ssh/%C, or
// /tmp/orch-<uid>/%C when that would be longer than MaxControlPath once %C
// is expanded, when cacheDir is not absolute, or when it holds anything ssh
// would read as more than a plain path (a space, a quote, a % token, a ~) or
// a .ssh component: nothing is ever created under ~/.ssh (NFR-3).
func ControlPath(cacheDir string, uid int) (dir, path string) {
	if cacheDir != "" && filepath.IsAbs(cacheDir) && plainPath(cacheDir) {
		dir = filepath.Join(filepath.Clean(cacheDir), "orch", "ssh")
		if len(dir)+1+controlHashLen <= MaxControlPath {
			return dir, dir + "/%C"
		}
	}
	dir = "/tmp/orch-" + strconv.Itoa(uid)
	return dir, dir + "/%C"
}

// plainPath reports whether p is made only of bytes an ssh option value
// takes literally and has no .ssh component.
func plainPath(p string) bool {
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '/', c == '.', c == '_', c == '-', c == '+':
		default:
			return false
		}
	}
	for _, part := range strings.Split(p, "/") {
		if part == ".ssh" {
			return false
		}
	}
	return true
}

// Target is a destination ParseTarget accepted: what goes after "--", and
// the port for -p ("" leaves it to ssh and the user's config).
type Target struct {
	Destination string // host, alias or user@host
	Port        string // 1-65535 in decimal, or ""
}

// badTarget is remote.bad_target {target}, the refusal of anything that is
// not a server ParseTarget takes.
func badTarget(target string) error {
	return workspace.NewCoded("remote.bad_target", "not a valid server: "+target, "target", target)
}

// ParseTarget checks what the person typed for a server and splits
// user@host:port into user@host and the port. It takes an ssh alias or host,
// optionally user@ before it and :port (1-65535) after it; an IPv6 address
// is written in brackets when it has a port ([::1]:2222) and may be bare
// without one. Every byte must be a letter, a digit or one of ._+-@:[] — so
// no whitespace, control character, quote, backslash, ;, $ or backtick,
// nor anything a ProxyCommand's %h would hand a shell — and neither the
// whole, the user nor the host may start with '-'. Anything else is
// remote.bad_target {target}.
func ParseTarget(target string) (Target, error) {
	bad := badTarget(target)
	if target == "" || len(target) > 255 || target[0] == '-' {
		return Target{}, bad
	}
	for i := 0; i < len(target); i++ {
		c := target[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.IndexByte("._+-@:[]", c) >= 0:
		default:
			return Target{}, bad
		}
	}
	user, host, hasUser := "", target, false
	if at := strings.LastIndexByte(target, '@'); at >= 0 {
		user, host, hasUser = target[:at], target[at+1:], true
		if user == "" || user[0] == '-' || strings.ContainsAny(user, ":[]") {
			return Target{}, bad
		}
	}
	host, port, ok := splitPort(host)
	if !ok || host == "" || host[0] == '-' || strings.ContainsAny(host, "@[]") {
		return Target{}, bad
	}
	dest := host
	if hasUser {
		dest = user + "@" + host
	}
	return Target{Destination: dest, Port: port}, nil
}

// splitPort splits host[:port], [addr][:port] or a bare IPv6 address (two
// colons or more, no brackets, no port). ok is false for a malformed port.
func splitPort(s string) (host, port string, ok bool) {
	if strings.HasPrefix(s, "[") {
		end := strings.IndexByte(s, ']')
		if end < 0 {
			return "", "", false
		}
		host, rest := s[1:end], s[end+1:]
		if rest == "" {
			return host, "", true
		}
		if rest[0] != ':' {
			return "", "", false
		}
		port, ok := validPort(rest[1:])
		return host, port, ok
	}
	switch strings.Count(s, ":") {
	case 0:
		return s, "", true
	case 1:
		i := strings.IndexByte(s, ':')
		port, ok := validPort(s[i+1:])
		return s[:i], port, ok
	default: // a bare IPv6 address
		return s, "", true
	}
}

// validPort is p when it is 1-65535 written in decimal with no sign and no
// leading zero.
func validPort(p string) (string, bool) {
	if p == "" || len(p) > 5 || p[0] == '0' {
		return "", false
	}
	for i := 0; i < len(p); i++ {
		if p[i] < '0' || p[i] > '9' {
			return "", false
		}
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 1 || n > 65535 {
		return "", false
	}
	return p, true
}

// MaxInstallKey is the longest install key.
const MaxInstallKey = 80

// ValidInstallKey refuses an install key that is not 1 to MaxInstallKey
// bytes of [A-Za-z0-9._+-], or that is "." or "..": the key names a
// directory under ~/.orch/bin on the server and is put in a remote command
// a shell reads, so it can hold neither a separator nor a metacharacter.
func ValidInstallKey(key string) error {
	if key == "" || len(key) > MaxInstallKey || key == "." || key == ".." {
		return fmt.Errorf("sshx: not a valid install key: %q", key)
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '.', c == '_', c == '+', c == '-':
		default:
			return fmt.Errorf("sshx: not a valid install key: %q", key)
		}
	}
	return nil
}

// Script is the fixed text of a remote command, with KeyPlaceholder where
// the install key goes. Pass a constant: an untyped string constant converts
// to a Script by itself, while a string variable needs a conversion that
// shows in review. User data never goes in a Script.
type Script string

// KeyPlaceholder is where Command puts the install key in a Script.
const KeyPlaceholder = "{key}"

// Command is a remote command for Argv. Its only maker is NewCommand, so
// every Command is a Script with a valid install key.
type Command struct{ text string }

// String is the command as ssh sends it to the server's shell.
func (c Command) String() string { return c.text }

// NewCommand puts key in place of every KeyPlaceholder in s. It refuses an
// invalid key (ValidInstallKey) and an empty Script.
func NewCommand(s Script, key string) (Command, error) {
	if s == "" {
		return Command{}, errors.New("sshx: an empty remote command")
	}
	if err := ValidInstallKey(key); err != nil {
		return Command{}, err
	}
	return Command{text: strings.ReplaceAll(string(s), KeyPlaceholder, key)}, nil
}

// ArgvOptions are what the argv takes from the machine it runs on.
type ArgvOptions struct {
	CacheDir string // os.UserCacheDir()
	UID      int    // os.Getuid(), for the /tmp fallback
}

// Argv is ssh's arguments (without the program name) to run cmd on target:
// the fixed options, ControlPath (ControlPath), LogLevel=ERROR, -p when
// target has a port, then "--", the destination and the command as one
// argument. A target ParseTarget refuses is remote.bad_target {target}.
func Argv(target string, cmd Command, opts ArgvOptions) ([]string, error) {
	t, err := ParseTarget(target)
	if err != nil {
		return nil, err
	}
	if cmd.text == "" {
		return nil, errors.New("sshx: no remote command (use NewCommand)")
	}
	_, cp := ControlPath(opts.CacheDir, opts.UID)
	args := make([]string, 0, len(fixedOptions)+10)
	args = append(args, fixedOptions...)
	args = append(args, "-o", "ControlPath="+cp, "-o", "LogLevel=ERROR")
	if t.Port != "" {
		args = append(args, "-p", t.Port)
	}
	return append(args, "--", t.Destination, cmd.text), nil
}
