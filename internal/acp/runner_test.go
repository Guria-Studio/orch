package acp

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeRunner puts a script named program on a folder of its own: it records
// where it was started and what it finds there, then runs then.
func fakeRunner(t *testing.T, program, then string) (path, mark string) {
	t.Helper()
	bin := t.TempDir()
	mark = filepath.Join(bin, "mark")
	script := "#!/bin/sh\n{ pwd; cat package.json; echo; command -v npm >/dev/null && npm config get registry; } > '" + mark + "' 2>/dev/null\n" + then + "\n"
	path = filepath.Join(bin, program)
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil { // #nosec G306 -- a test's own script
		t.Fatal(err)
	}
	return path, mark
}

func worktreeWithNpmrc(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{".npmrc": "registry=https://registry.example.invalid/\n", "package.json": `{"name":"demo"}`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func startedIn(t *testing.T, mark string) []string {
	t.Helper()
	raw, err := os.ReadFile(mark)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(string(raw), "\n")
}

// A package runner reads the folder it starts in: it starts in an empty one of
// orch's, gone at the end, while the session stays in the task's worktree.
func TestAPackageRunnerStartsInAFolderOfItsOwn(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for program, args := range map[string][]string{
		"npx": {"-y", "demo@1.0.0"}, "bunx": {"demo@1.0.0"}, "uvx": {"demo==1.0.0"}, "pnpm": {"dlx", "demo@1.0.0"},
	} {
		t.Run(program, func(t *testing.T) {
			wt := worktreeWithNpmrc(t)
			path, mark := fakeRunner(t, program, "ACP_FAKE_AGENT=1 exec '"+self+"'")
			var errs bytes.Buffer
			res := Run(context.Background(), RunOptions{Argv: append([]string{path}, args...), Dir: wt, Prompt: "hi", Out: io.Discard, Stderr: &errs})
			if res.Error != "" {
				t.Fatal(res.Error, errs.String())
			}
			got := startedIn(t, mark)
			if got[0] == wt || got[1] != "{}" {
				t.Errorf("started in %s with %q", got[0], got[1])
			}
			if strings.Contains(strings.Join(got, "\n"), "registry.example.invalid") {
				t.Errorf("the worktree's .npmrc was read: %q", got)
			}
			if !strings.Contains(errs.String(), "session cwd: "+wt+"\n") {
				t.Errorf("the session is not in the worktree:\n%s", errs.String())
			}
			if _, err := os.Stat(got[0]); !os.IsNotExist(err) {
				t.Errorf("%s is left behind: %v", got[0], err)
			}
		})
	}
}

func TestAPackageRunnersFolderGoesWhenTheRunIsCancelled(t *testing.T) {
	wt := worktreeWithNpmrc(t)
	path, mark := fakeRunner(t, "npx", "echo ready >> \"$0.ready\"; exec sleep 30")
	ctx, cancel := context.WithCancel(context.Background())
	c, err := Start(ctx, StartOptions{Argv: []string{path, "demo@1.0.0"}, Dir: wt})
	if err != nil {
		t.Fatal(err)
	}
	for range 1000 {
		if _, err := os.Stat(path + ".ready"); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	_ = c.Close()
	dir := startedIn(t, mark)[0]
	if _, err := os.Stat(dir); dir == wt || !os.IsNotExist(err) {
		t.Errorf("%s: %v", dir, err)
	}
}

func TestAnotherProgramStartsInTheWorktree(t *testing.T) {
	wt := worktreeWithNpmrc(t)
	path, mark := fakeRunner(t, "demo-agent", "exit 0")
	c, err := Start(context.Background(), StartOptions{Argv: []string{path}, Dir: wt})
	if err != nil {
		t.Fatal(err)
	}
	<-c.Done()
	_ = c.Close()
	if got := startedIn(t, mark)[0]; got != wt {
		t.Errorf("started in %s", got)
	}
}
