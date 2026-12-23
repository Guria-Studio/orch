package testenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
)

func tool(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil { // #nosec G306 -- a fake CLI must be executable
		t.Fatal(err)
	}
}

// The CLIs are gone from PATH, what shares their directory still runs, a
// directory without any is left as it was, and restore undoes it all.
func TestHideCLIsKeepsTheirNeighbours(t *testing.T) {
	brew, plain := t.TempDir(), t.TempDir()
	for _, c := range CLIs {
		tool(t, brew, c, "echo the real one")
	}
	tool(t, brew, "neighbour", "echo here")
	tool(t, plain, "other", "")
	before := brew + string(os.PathListSeparator) + plain
	t.Setenv("PATH", before)

	restore, err := HideCLIs()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range CLIs {
		if p, err := exec.LookPath(c); err == nil {
			t.Errorf("%s is still found, at %s", c, p)
		}
	}
	if out, err := exec.Command("neighbour").Output(); err != nil || string(out) != "here\n" {
		t.Errorf("neighbour = %q, %v; want it to run", out, err)
	}
	dirs := filepath.SplitList(os.Getenv("PATH"))
	if len(dirs) != 2 || dirs[1] != plain {
		t.Errorf("PATH = %v, want the directory without CLIs untouched", dirs)
	}

	restore()
	if got := os.Getenv("PATH"); got != before {
		t.Errorf("PATH after restore = %q, want %q", got, before)
	}
	if _, err := os.Stat(dirs[0]); !os.IsNotExist(err) {
		t.Errorf("the links in %s were left behind (%v)", dirs[0], err)
	}
}

// A backend added to orch is hidden too.
func TestCLIsCoverEveryBackend(t *testing.T) {
	for _, b := range model.Backends {
		if b != model.BackendACP && !slices.Contains(CLIs, string(b)) {
			t.Errorf("backend %s is not in CLIs", b)
		}
	}
}

// The shell answers what a login shell is asked with the PATH it was given.
func TestShellReadsNoProfile(t *testing.T) {
	t.Setenv("PATH", "/nowhere-826:/usr/bin:/bin")
	out, err := exec.Command(Shell(t), "-i", "-l", "-c", `printf %s "$PATH"`).Output() // #nosec G204 -- the test's own shell
	if err != nil || strings.TrimSpace(string(out)) != "/nowhere-826:/usr/bin:/bin" {
		t.Errorf("PATH = %q, %v; want it unchanged", out, err)
	}
}
