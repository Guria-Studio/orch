package main

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
)

// A terminal is a login shell in one of the added folders: what it prints
// comes back as events, what is typed goes in; any other folder is refused.
func TestTerminal(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(os.Getenv("HOME"), ".config"))
	t.Setenv("SHELL", "/bin/sh")
	dir := t.TempDir()
	p := newProjects(Settings{})
	defer func() { _ = p.ServiceShutdown() }()
	if err := p.Add(dir); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var out strings.Builder
	exited := make(chan struct{}, 1)
	terms := &Terminals{projects: p, emit: func(_ string, data any) {
		e := data.(TerminalEvent)
		if e.Exit {
			exited <- struct{}{}
			return
		}
		b, _ := base64.StdEncoding.DecodeString(e.Data)
		mu.Lock()
		out.Write(b)
		mu.Unlock()
	}}
	defer func() { _ = terms.ServiceShutdown() }()

	if _, err := terms.Open(t.TempDir(), 80, 24); err == nil {
		t.Error("Open in a folder that was not added was accepted")
	}

	id, err := terms.Open(dir, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if err := terms.Resize(id, 100, 30); err != nil {
		t.Errorf("Resize: %v", err)
	}
	if err := terms.Write(id, "echo in-$(basename \"$PWD\")-$((40+2))\n"); err != nil {
		t.Fatal(err)
	}
	want := "in-" + filepath.Base(dir) + "-42"
	deadline := time.Now().Add(10 * time.Second)
	for {
		mu.Lock()
		got := out.String()
		mu.Unlock()
		if strings.Contains(got, want) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("output never had %q; got %q", want, got)
		}
		time.Sleep(20 * time.Millisecond)
	}

	if err := terms.Write(id, "exit\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	case <-time.After(10 * time.Second):
		t.Fatal("no exit event after exit")
	}
	if err := terms.Write(id, "x"); err == nil {
		t.Error("Write to a closed terminal was accepted")
	}
}

// recordStarts wraps startPTY for the test and returns the folder of every
// command a terminal started, in order.
func recordStarts(t *testing.T) func() []string {
	t.Helper()
	var mu sync.Mutex
	var dirs []string
	old := startPTY
	startPTY = func(cmd *exec.Cmd, ws *pty.Winsize) (*os.File, error) {
		mu.Lock()
		dirs = append(dirs, cmd.Dir)
		mu.Unlock()
		return old(cmd, ws)
	}
	t.Cleanup(func() { startPTY = old })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(dirs)
	}
}

// FR-29: a terminal opens in a task worktree that passes every C1 check, and
// in an added folder as before; the shell starts in that folder.
func TestTerminalOpensInTaskWorktree(t *testing.T) {
	p, proj, wt := worktreeFixture(t)
	t.Setenv("SHELL", "/bin/sh")
	starts := recordStarts(t)
	terms := &Terminals{projects: p}
	defer func() { _ = terms.ServiceShutdown() }()

	if _, err := terms.Open(wt, 80, 24); err != nil {
		t.Fatalf("Open(worktree) = %v", err)
	}
	if _, err := terms.Open(proj, 80, 24); err != nil {
		t.Fatalf("Open(added folder) = %v", err)
	}
	if got, want := starts(), []string{wt, proj}; !reflect.DeepEqual(got, want) {
		t.Errorf("started in %v; want %v", got, want)
	}
}

// FR-4 / NFR-1: Open and OpenAgent refuse every folder Files.open refuses,
// with its coded error, start nothing, and leave the folder list alone.
func TestTerminalRefusesWhatFilesRefuses(t *testing.T) {
	sep := string(filepath.Separator)
	cases := []struct {
		name  string
		setup func(t *testing.T, proj, wt string) string
	}{
		{"a worktree of a project that is not added", func(t *testing.T, proj, _ string) string {
			other := filepath.Join(filepath.Dir(proj), "other")
			otherRepo(t, other)
			root := filepath.Join(filepath.Dir(proj), "other.worktrees", "T1")
			gitIn(t, other, "worktree", "add", "-q", root, "-b", "orch/T1")
			return root
		}},
		{"a symlinked task id", func(t *testing.T, _, wt string) string {
			root := filepath.Join(filepath.Dir(wt), "T9")
			if err := os.Symlink(wt, root); err != nil {
				t.Fatal(err)
			}
			return root
		}},
		{"the .worktrees folder itself", func(_ *testing.T, _, wt string) string {
			return filepath.Dir(wt)
		}},
		{"a path with ..", func(_ *testing.T, _, wt string) string {
			return wt + sep + ".." + sep + "T1"
		}},
		{"a plain folder under .worktrees", func(t *testing.T, _, wt string) string {
			root := filepath.Join(filepath.Dir(wt), "T5")
			if err := os.Mkdir(root, 0o750); err != nil {
				t.Fatal(err)
			}
			return root
		}},
		{"a plain folder that was not added", func(t *testing.T, _, _ string) string {
			return t.TempDir()
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, proj, wt := worktreeFixture(t)
			t.Setenv("SHELL", "/bin/sh")
			root := tc.setup(t, proj, wt)
			before := p.Status().Paths
			starts := recordStarts(t)
			terms := &Terminals{projects: p}
			defer func() { _ = terms.ServiceShutdown() }()

			coded := func(what string, err error) {
				t.Helper()
				code, _ := codeOf(err)
				if code != "files.not_added" && code != "files.not_a_worktree" && code != "files.worktree_gone" {
					t.Errorf("%s(%s) = %v (code %q); want a coded refusal", what, root, err, code)
				}
			}
			id, err := terms.Open(root, 80, 24)
			if id != "" {
				t.Errorf("Open(%s) returned terminal %q", root, id)
			}
			coded("Open", err)
			id, err = terms.OpenAgent(root, "claude", 80, 24)
			if id != "" {
				t.Errorf("OpenAgent(%s) returned terminal %q", root, id)
			}
			coded("OpenAgent", err)

			if got := starts(); len(got) != 0 {
				t.Errorf("refused folders started processes in %v", got)
			}
			if after := p.Status().Paths; !reflect.DeepEqual(before, after) {
				t.Errorf("folder list changed: %v -> %v", before, after)
			}
		})
	}
}
