package daemon

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// tooBroad on paths that need no disk: the root, home and what holds it,
// system roots exactly, pseudo filesystems with everything under them, and
// the project folders that sit under a system root and must stay admitted.
func TestTooBroadNamesTheRootHomeSystemRootsAndPseudoFilesystems(t *testing.T) {
	home := "/home/me"
	for _, tc := range []struct {
		path string
		want bool
	}{
		{"/", true},
		{"/home/me", true},
		{"/home", true},
		{"/etc", true},
		{"/usr", true},
		{"/usr/local", true},
		{"/var", true},
		{"/opt", true},
		{"/srv", true},
		{"/root", true},
		{"/System", true},
		{"/Library", true},
		{"/private", true},
		{"/private/tmp", true},
		{"/proc/self/root", true},
		{"/proc/1/cwd", true},
		{"/sys/kernel", true},
		{"/dev/shm", true},
		{"/home/me/code/app", false},
		{"/home/other", false},
		{"/srv/app", false},
		{"/opt/tool", false},
		{"/var/www/site", false},
		{"/etc/nginx", false},
		{"/process", false}, // shares a prefix with /proc, is not under it
		{"/homework", false},
	} {
		if got := tooBroad(tc.path, home); got != tc.want {
			t.Errorf("tooBroad(%s) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestTooBroadComparesWithoutCaseOnMacOS(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("case-insensitive paths are macOS's")
	}
	for _, p := range []string{"/USERS", "/system", "/Users/ME", "/PRIVATE/TMP"} {
		if !tooBroad(p, "/Users/me") {
			t.Errorf("tooBroad(%s) = false on macOS, want true", p)
		}
	}
}

// A home given through a link is matched by what it resolves to as well.
func TestTooBroadResolvesHome(t *testing.T) {
	real := realTemp(t)
	link := filepath.Join(realTemp(t), "home")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if !tooBroad(real, link) {
		t.Errorf("tooBroad(%s) with home %s (a link to it) = false, want true", real, link)
	}
	if !tooBroad(filepath.Dir(real), link) {
		t.Errorf("tooBroad(%s), the folder holding the resolved home, = false, want true", filepath.Dir(real))
	}
}
