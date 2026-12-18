package sshx

import (
	"os"
	"path/filepath"
	"strings"
)

// InstalledKey is the install key of the orch binary at exe when it is one
// InstallScript put in place, home's ~/.orch/bin/<key>/orch: exe, with its
// links resolved, is a file named orch whose directory is a valid key (not
// current, not an install's .install.* directory) right under home's
// ~/.orch/bin. Anything else, a binary built by hand or installed another
// way, is "": its build is unknown.
//
// This is how `orch workspace serve` learns its build, the key the desktop
// compares with its own in the HELLO (arch 002, C3 *Handshake*, C8): the
// desktop runs ~/.orch/bin/<key>/orch (ProbeAttachScript), and the attach
// starts the daemon from that same executable. A daemon that reported ""
// there would never match, and replacing it would start one that reports ""
// again.
//
// exe is os.Executable's answer. When it no longer exists (a binary deleted
// while it runs) it is read as given; ~/.orch/bin is compared as a
// directory, so a home reached through a link still matches.
func InstalledKey(home, exe string) string {
	if home == "" || exe == "" || !filepath.IsAbs(exe) {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	exe = filepath.Clean(exe)
	if filepath.Base(exe) != "orch" {
		return ""
	}
	keyDir := filepath.Dir(exe)
	key := filepath.Base(keyDir)
	if key == "current" || strings.HasPrefix(key, ".") || ValidInstallKey(key) != nil {
		return ""
	}
	want, err := os.Stat(filepath.Join(home, ".orch", "bin"))
	if err != nil {
		return ""
	}
	got, err := os.Stat(filepath.Dir(keyDir))
	if err != nil || !os.SameFile(want, got) {
		return ""
	}
	return key
}
