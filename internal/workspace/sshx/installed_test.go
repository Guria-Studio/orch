package sshx

import (
	"os"
	"path/filepath"
	"testing"
)

// layout makes home/.orch/bin/<key>/orch for each key and returns home.
func layout(t *testing.T, keys ...string) string {
	t.Helper()
	home := t.TempDir()
	for _, key := range keys {
		dir := filepath.Join(home, ".orch", "bin", key)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "orch"), []byte("#!/bin/sh\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func TestInstalledKey(t *testing.T) {
	const key = "v0.31.0-0123456789ab"
	home := layout(t, key, "current", ".install.x1Y2z3", "bad key")
	bin := filepath.Join(home, ".orch", "bin")
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "orch"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// ~/.orch/bin/latest -> <key>: an installed binary reached through a link.
	if err := os.Symlink(key, filepath.Join(bin, "latest")); err != nil {
		t.Fatal(err)
	}
	// ~/.local/bin/orch -> ~/.orch/bin/<key>/orch, as a user might link it.
	local := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(local, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(bin, key, "orch"), filepath.Join(local, "orch")); err != nil {
		t.Fatal(err)
	}
	// ~/elsewhere/orch -> a binary outside ~/.orch/bin.
	if err := os.Symlink(filepath.Join(other, "orch"), filepath.Join(home, "elsewhere")); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, home, exe, want string
	}{
		{"the installed layout", home, filepath.Join(bin, key, "orch"), key},
		{"an unclean path to it", home, filepath.Join(bin, key, ".", "orch"), key},
		{"through a link to its directory", home, filepath.Join(bin, "latest", "orch"), key},
		{"through a link to the binary", home, filepath.Join(local, "orch"), key},
		{"a binary outside ~/.orch/bin", home, filepath.Join(other, "orch"), ""},
		{"a link out of ~/.orch/bin", home, filepath.Join(home, "elsewhere"), ""},
		{"another user's install", t.TempDir(), filepath.Join(bin, key, "orch"), ""},
		{"not named orch", home, filepath.Join(bin, key, "orch.test"), ""},
		{"directly in ~/.orch/bin", home, filepath.Join(bin, "orch"), ""},
		{"two levels below a key", home, filepath.Join(bin, key, "sub", "orch"), ""},
		{"current as a real directory", home, filepath.Join(bin, "current", "orch"), ""},
		{"an install's temporary directory", home, filepath.Join(bin, ".install.x1Y2z3", "orch"), ""},
		{"an invalid key", home, filepath.Join(bin, "bad key", "orch"), ""},
		{"a relative path", home, filepath.Join(".orch", "bin", key, "orch"), ""},
		{"no executable", home, "", ""},
		{"no home", "", filepath.Join(bin, key, "orch"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := InstalledKey(tc.home, tc.exe); got != tc.want {
				t.Errorf("InstalledKey(%q, %q) = %q, want %q", tc.home, tc.exe, got, tc.want)
			}
		})
	}
}

// A home reached through a link (macOS's /var -> /private/var, a /home on
// another volume) still finds the key: both sides are resolved.
func TestInstalledKeyThroughALinkedHome(t *testing.T) {
	const key = "dev-f306ca9e35ff"
	real := layout(t, key)
	linked := filepath.Join(t.TempDir(), "home")
	if err := os.Symlink(real, linked); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ home, exe string }{
		{linked, filepath.Join(real, ".orch", "bin", key, "orch")},
		{real, filepath.Join(linked, ".orch", "bin", key, "orch")},
		{linked, filepath.Join(linked, ".orch", "bin", key, "orch")},
	} {
		if got := InstalledKey(tc.home, tc.exe); got != key {
			t.Errorf("InstalledKey(%q, %q) = %q, want %q", tc.home, tc.exe, got, key)
		}
	}
}

// A binary deleted since it started (Linux's /proc/self/exe then names a
// path that is gone) is still the install it was started from.
func TestInstalledKeyOfADeletedBinary(t *testing.T) {
	const key = "v0.31.0-0123456789ab"
	home := layout(t)
	exe := filepath.Join(home, ".orch", "bin", key, "orch")
	if err := os.MkdirAll(filepath.Join(home, ".orch", "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := InstalledKey(home, exe); got != key {
		t.Errorf("InstalledKey of a deleted install = %q, want %q", got, key)
	}
}
