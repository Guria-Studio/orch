package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// stampVersion runs the packaging step's scripts/stamp-version.sh on a copy
// of build/darwin/Info.plist and returns the stamped file and what it printed.
func stampVersion(t *testing.T, describe string) (plist, printed string, err error) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the packaging scripts are POSIX sh")
	}
	src, rerr := os.ReadFile(filepath.Join("build", "darwin", "Info.plist"))
	if rerr != nil {
		t.Fatal(rerr)
	}
	path := filepath.Join(t.TempDir(), "Info.plist")
	if werr := os.WriteFile(path, src, 0o600); werr != nil {
		t.Fatal(werr)
	}
	out, err := exec.Command("sh", filepath.Join("scripts", "stamp-version.sh"), path, describe).Output() // #nosec G204 -- the repo's own script
	b, rerr := os.ReadFile(path)                                                                          // #nosec G304 -- the test's own file
	if rerr != nil {
		t.Fatal(rerr)
	}
	return string(b), strings.TrimSpace(string(out)), err
}

func plistString(plist, key string) string {
	m := regexp.MustCompile(`<key>` + key + `</key>\s*<string>([^<]*)</string>`).FindStringSubmatch(plist)
	if m == nil {
		return "<missing>"
	}
	return m[1]
}

// The packaged app's Info.plist carries the release it was built from (the
// tag, as `git describe` names it), in the numeric form macOS reads: not the
// 0.0.0 the template holds.
func TestStampVersionPutsTheTagInTheBundle(t *testing.T) {
	cases := []struct{ describe, want string }{
		{"v0.31.0", "0.31.0"},
		{"v0.31.0-3-gabc1234", "0.31.0"},
		{"v0.31.0-3-gabc1234-dirty", "0.31.0"},
		{"v1.2.10-rc1", "1.2.10"},
		{"abc1234", "0.0.0"}, // no tag reachable: --always gives a sha
		{"dev", "0.0.0"},
		{"1234567", "0.0.0"},
	}
	for _, c := range cases {
		plist, printed, err := stampVersion(t, c.describe)
		if err != nil {
			t.Fatalf("%s: %v", c.describe, err)
		}
		if printed != c.want {
			t.Errorf("%s: printed %q, want %q", c.describe, printed, c.want)
		}
		for _, key := range []string{"CFBundleShortVersionString", "CFBundleVersion"} {
			if got := plistString(plist, key); got != c.want {
				t.Errorf("%s: %s = %q, want %q", c.describe, key, got, c.want)
			}
		}
		if got := plistString(plist, "LSMinimumSystemVersion"); got != "12.0.0" {
			t.Errorf("%s: LSMinimumSystemVersion = %q: only the two version keys may change", c.describe, got)
		}
	}
}

// A plist without both keys is refused rather than shipped unstamped.
func TestStampVersionRefusesAPlistWithoutTheKeys(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the packaging scripts are POSIX sh")
	}
	path := filepath.Join(t.TempDir(), "Info.plist")
	if err := os.WriteFile(path, []byte("<plist><dict><key>CFBundleName</key><string>orch</string></dict></plist>\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("sh", filepath.Join("scripts", "stamp-version.sh"), path, "v1.0.0").Run(); err == nil { // #nosec G204 -- the repo's own script
		t.Error("stamped a plist that has no version keys")
	}
}
