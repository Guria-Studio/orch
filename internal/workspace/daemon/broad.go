package daemon

import (
	"path/filepath"
	"runtime"
	"strings"
)

// The server's own boundary (#815; PRD 002 NFR-5, FR-29, G5): whatever list
// a client sends with folders.sync, a folder that covers too much of the
// server is never registered, so no method that admits through the registry
// (files, search, git, terminals, agents, runs, uploads, the portfolio) can
// reach it. Too broad is:
//
//   - "/";
//   - the SSH user's home itself, and every ancestor of it ("/home",
//     "/Users"): a subfolder of home is the usual project and is fine;
//   - a system root (systemRoots): the top of a tree the OS owns, which holds
//     no project of its own. Only the root itself: /srv/app, /opt/tool or
//     /var/www/site are real project folders and stay admitted;
//   - anything under a pseudo filesystem (pseudoTrees): /proc/self/root is
//     "/", /dev and /sys are devices, never a project.
//
// Each test is made on the path as sent and again on what it resolves to
// (filepath.EvalSymlinks), so /tmp → /private/tmp, /etc → /private/etc on
// macOS, or a link pointing at "/" or at home, cannot get past it. macOS
// compares without case (its default volume is case-insensitive: /users is
// /Users there).

// systemRoots are folders refused exactly: Linux's FHS tops and macOS's own.
var systemRoots = []string{
	"/",
	// Linux (FHS) and both.
	"/bin", "/boot", "/dev", "/etc", "/home", "/lib", "/lib32", "/lib64", "/libx32",
	"/lost+found", "/media", "/mnt", "/opt", "/proc", "/root", "/run", "/sbin",
	"/snap", "/srv", "/sys", "/tmp", "/usr", "/usr/bin", "/usr/lib", "/usr/local",
	"/usr/sbin", "/usr/share", "/var", "/var/lib", "/var/log", "/var/tmp",
	// macOS.
	"/Applications", "/Library", "/System", "/Users", "/Volumes", "/cores",
	"/private", "/private/etc", "/private/tmp", "/private/var", "/opt/homebrew",
}

// pseudoTrees are refused with everything under them.
var pseudoTrees = []string{"/proc", "/sys", "/dev"}

// tooBroad is whether p, an absolute clean path, names a folder too broad to
// register for home: as written, or once its symlinks are resolved. A path
// that does not resolve (missing, unreadable) is judged as written; whether
// it exists is checkFolder's question.
func tooBroad(p, home string) bool {
	homes := []string{filepath.Clean(home)}
	if real, err := filepath.EvalSymlinks(home); err == nil && real != homes[0] {
		homes = append(homes, real)
	}
	if coversTooMuch(p, homes) {
		return true
	}
	real, err := filepath.EvalSymlinks(p)
	return err == nil && coversTooMuch(real, homes)
}

// coversTooMuch is the test of tooBroad on one spelling of a path.
func coversTooMuch(p string, homes []string) bool {
	for _, r := range systemRoots {
		if samePath(p, r) {
			return true
		}
	}
	for _, r := range pseudoTrees {
		if samePath(p, r) || under(p, r) {
			return true
		}
	}
	for _, h := range homes {
		if h == "" || h == "." {
			continue
		}
		if samePath(p, h) || under(h, p) {
			return true
		}
	}
	return false
}

// caseless is whether paths compare without case here (macOS).
var caseless = runtime.GOOS == "darwin"

func samePath(a, b string) bool {
	if caseless {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// under is whether p lies strictly inside dir.
func under(p, dir string) bool {
	if dir == "/" {
		return p != "/" && strings.HasPrefix(p, "/")
	}
	prefix := dir + string(filepath.Separator)
	if len(p) <= len(prefix) {
		return false
	}
	if caseless {
		return strings.EqualFold(p[:len(prefix)], prefix)
	}
	return strings.HasPrefix(p, prefix)
}
