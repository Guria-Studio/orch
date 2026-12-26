package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/testenv"
	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// startHome is HOME as the test binary started, read at package init, before
// TestMain runs: the person's real home when `go test` runs on their machine.
var startHome = os.Getenv("HOME")

// under reports whether path is dir or inside it.
func under(path, dir string) bool {
	if dir == "" {
		return false
	}
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// A test that saves Projects without its own HOME wrote the real
// desktop.json (TestLocalImportIsUnchanged added its temp dir to the
// maintainer's sidebar). No test may resolve the settings file, the home or
// the config dir of the person running the suite.
func TestTheSuiteNeverSeesTheRealHome(t *testing.T) {
	if startHome == "" {
		t.Skip("HOME unset: nothing to compare against")
	}
	if p := settingsPath(); under(p, startHome) {
		t.Errorf("settingsPath() = %s, inside the real home %s", p, startHome)
	}
	if h, err := os.UserHomeDir(); err == nil && under(h, startHome) {
		t.Errorf("os.UserHomeDir() = %s, the real home", h)
	}
	if c, err := os.UserConfigDir(); err == nil && under(c, startHome) {
		t.Errorf("os.UserConfigDir() = %s, inside the real home", c)
	}
}

// A test must never start the person's own AI CLI: TestOpenAgentOnARemoteFolder
// ran the real claude, which the daemon's login shell found before the test's
// fake. Nothing the window or a daemon looks CLIs up with finds one.
func TestTheSuiteNeverFindsARealCLI(t *testing.T) {
	serversEnv(t)
	home := os.Getenv("HOME")
	for _, kv := range local.ProbeEnv(local.ProbeOptions{Home: home}) {
		if path, ok := strings.CutPrefix(kv, "PATH="); ok {
			t.Setenv("PATH", path) // what a daemon's terminals and chats search
		}
	}
	for _, bin := range testenv.CLIs {
		if path, kind := findCLI(home, bin); kind != "" {
			t.Errorf("%s is found at %s (%s)", bin, path, kind)
		}
	}
	reg, err := acp.EmbeddedRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if got := connectedAgents(home, nil, reg); len(got) != 0 {
		t.Errorf("the picker offers %+v on a machine with nothing installed", got)
	}
}

// runHermetic runs the tests with HOME and the per-user directories in a
// temporary home, so nothing a test resolves (settingsPath, ~/.orch, the
// agents' skills folders, the root module's own lookups) is the real one,
// and makes userHomeDir/userConfigDir/userCacheDir panic, naming the caller,
// if a test points them back at the real directories. The AI CLIs installed on
// the machine are off PATH and out of the install dirs (#826).
func runHermetic(m *testing.M) int {
	realHome, _ := os.UserHomeDir()
	realConfig, _ := os.UserConfigDir()
	realCache, _ := os.UserCacheDir()
	home, err := os.MkdirTemp("", "orch-desktop-test-home-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "hermetic: no temporary home:", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(home) }()

	pinGoEnv()
	env := map[string]string{
		"HOME":            home,
		"USERPROFILE":     home,
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"XDG_CACHE_HOME":  filepath.Join(home, ".cache"),
		"XDG_DATA_HOME":   filepath.Join(home, ".local", "share"),
		"XDG_STATE_HOME":  filepath.Join(home, ".local", "state"),
		"APPDATA":         filepath.Join(home, "AppData", "Roaming"),
		"LOCALAPPDATA":    filepath.Join(home, "AppData", "Local"),
		// The skills read it before HOME.
		"CODEX_HOME": filepath.Join(home, ".codex"),
	}
	for k, v := range env {
		if err := os.Setenv(k, v); err != nil {
			fmt.Fprintln(os.Stderr, "hermetic:", err)
			return 1
		}
	}

	reals := []string{realHome, realConfig, realCache}
	userHomeDir = refuseReal("os.UserHomeDir", os.UserHomeDir, home, reals)
	userConfigDir = refuseReal("os.UserConfigDir", os.UserConfigDir, home, reals)
	userCacheDir = refuseReal("os.UserCacheDir", os.UserCacheDir, home, reals)
	local.SystemInstallDirs = nil // usage_test.go's init does it for installDirs
	return testenv.Run(m)
}

// refuseReal wraps lookup so a result inside one of the real directories,
// and not inside the tests' own home, panics: the test that asked fails with
// a stack that names it, before it can write the person's files.
func refuseReal(name string, lookup func() (string, error), home string, reals []string) func() (string, error) {
	return func() (string, error) {
		dir, err := lookup()
		if err != nil || under(dir, home) {
			return dir, err
		}
		for _, r := range reals {
			if under(dir, r) {
				panic(fmt.Sprintf("hermetic: %s = %s, the real directory of the person running the tests (%s); give the test its own HOME", name, dir, r))
			}
		}
		return dir, err
	}
}

// pinGoEnv keeps the Go caches where they are before HOME moves: a test that
// runs `go build` (servers_test.go) would otherwise start from an empty build
// cache and download every module again into the temporary home.
func pinGoEnv() {
	vars := []string{"GOCACHE", "GOMODCACHE", "GOPATH"}
	out, err := exec.Command("go", append([]string{"env"}, vars...)...).Output() // #nosec G204 -- fixed arguments
	if err != nil {
		return // no go on PATH: no test can run it either
	}
	for i, v := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		if i < len(vars) && v != "" && os.Getenv(vars[i]) == "" {
			_ = os.Setenv(vars[i], v)
		}
	}
}

// The guard itself: a test that puts HOME back to the real one is stopped
// at the first lookup. XDG_CONFIG_HOME (Linux) and APPDATA (Windows) are
// emptied too: os.UserConfigDir reads them before HOME, and runHermetic
// pointed them at the temporary home.
func TestTheRealHomeIsRefused(t *testing.T) {
	if startHome == "" {
		t.Skip("HOME unset")
	}
	t.Setenv("HOME", startHome)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("APPDATA", "")
	defer func() {
		if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), "hermetic:") {
			t.Errorf("settingsPath() with the real HOME did not panic (recovered %v)", r)
		}
	}()
	_ = settingsPath()
}

// The codex home is the tests' own too: a CODEX_HOME in the person's
// environment would win over the temporary HOME.
func TestCodexHomeIsTheTests(t *testing.T) {
	if got, want := os.Getenv("CODEX_HOME"), filepath.Join(os.Getenv("HOME"), ".codex"); got != want {
		t.Errorf("CODEX_HOME = %q, want %q", got, want)
	}
}
