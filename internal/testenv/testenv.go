// Package testenv keeps the tests off the machine they run on: the AI CLIs a
// developer has installed are theirs, signed in and billed, so no test may
// find one, let alone start it (#826). Only tests import this package.
package testenv

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// CLIs are the commands a test must never find on the real PATH: every
// backend's CLI, and the two launchers that download and run an ACP agent.
var CLIs = []string{"claude", "codex", "opencode", "gemini", "agy", "muse", "pi", "npx", "uvx"}

// Run is m.Run with CLIs taken off PATH and pi's agent folder moved away, for a
// TestMain. A test that wants one of the CLIs puts its own fake on PATH.
func Run(m interface{ Run() int }) int {
	restore, err := HideCLIs()
	if err != nil {
		fmt.Fprintln(os.Stderr, "testenv: hiding the installed AI CLIs:", err)
		return 1
	}
	defer restore()
	restorePi, err := hidePiAgentDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "testenv: hiding pi's agent folder:", err)
		return 1
	}
	defer restorePi()
	return m.Run()
}

// hidePiAgentDir points PI_CODING_AGENT_DIR at an empty folder, so that no
// test reads the models.json of this machine's pi, which holds keys (F29).
func hidePiAgentDir() (restore func(), err error) {
	old, had := os.LookupEnv("PI_CODING_AGENT_DIR")
	dir, err := os.MkdirTemp("", "orch-test-pi-")
	if err != nil {
		return nil, err
	}
	if err := os.Setenv("PI_CODING_AGENT_DIR", dir); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	return func() {
		if had {
			_ = os.Setenv("PI_CODING_AGENT_DIR", old)
		} else {
			_ = os.Unsetenv("PI_CODING_AGENT_DIR")
		}
		_ = os.RemoveAll(dir)
	}, nil
}

// HideCLIs replaces every PATH directory that holds one of CLIs with a
// directory of links to everything else in it: git, make or node often live
// next to them (/opt/homebrew/bin), so the directory cannot just be dropped.
// restore puts PATH back and removes the links.
func HideCLIs() (restore func(), err error) {
	old := os.Getenv("PATH")
	links, err := os.MkdirTemp("", "orch-test-path-")
	if err != nil {
		return nil, err
	}
	var path []string
	for i, dir := range filepath.SplitList(old) {
		if dir, err = without(dir, filepath.Join(links, strconv.Itoa(i))); err != nil {
			break
		}
		path = append(path, dir)
	}
	if err == nil {
		err = os.Setenv("PATH", strings.Join(path, string(os.PathListSeparator)))
	}
	if err != nil {
		_ = os.RemoveAll(links)
		return nil, err
	}
	return func() {
		_ = os.Setenv("PATH", old)
		_ = os.RemoveAll(links)
	}, nil
}

// without is dir, or, when dir holds one of CLIs, links filled with links to
// the rest of it. A directory that cannot be read has nothing to find.
func without(dir, links string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil || !slices.ContainsFunc(entries, isCLI) {
		return dir, nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err := os.Mkdir(links, 0o700); err != nil {
		return "", err
	}
	for _, e := range entries {
		if isCLI(e) {
			continue
		}
		if err := os.Symlink(filepath.Join(abs, e.Name()), filepath.Join(links, e.Name())); err != nil {
			return "", err
		}
	}
	return links, nil
}

func isCLI(e os.DirEntry) bool { return slices.Contains(CLIs, e.Name()) }

// Shell is a $SHELL that reads no profile: /bin/sh with -i and -l dropped. A
// daemon asks the login shell for its PATH, and macOS's /etc/profile and
// /etc/zprofile (path_helper) put /usr/local/bin before what the test set, so
// a real CLI there wins over the test's fake.
func Shell(t testing.TB) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sh")
	const script = "#!/bin/sh\nwhile [ \"$1\" = -i ] || [ \"$1\" = -l ]; do shift; done\nexec /bin/sh \"$@\"\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil { // #nosec G306 -- a shell must be executable
		t.Fatal(err)
	}
	return path
}
