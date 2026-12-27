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
// where it was started, what is there and what a runner would find in the
// folders above, then runs then. No test here reaches the network.
func fakeRunner(t *testing.T, program, then string) (path, mark string) {
	t.Helper()
	bin := t.TempDir()
	mark = filepath.Join(bin, "mark")
	script := "#!/bin/sh\n{ pwd; ls -A | tr '\\n' ' '; echo; cat package.json; echo\n" +
		"d=$(pwd); while [ \"$d\" != / ]; do d=$(dirname \"$d\")\n" +
		"for f in " + strings.Join(planted, " ") + "; do [ -e \"$d/$f\" ] && echo \"found $d/$f\"; done; done\n" +
		"} > '" + mark + "' 2>/dev/null\n" + then + "\n"
	path = filepath.Join(bin, program)
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil { // #nosec G306 -- a test's own script
		t.Fatal(err)
	}
	return path, mark
}

// planted is what a package runner takes from a folder above where it starts.
var planted = []string{"node_modules/.bin/demo", "package.json", "pnpm-workspace.yaml", ".npmrc", ".pnpmfile.cjs"}

// plantedTemp makes the shared temporary folder hold all of it.
func plantedTemp(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range planted {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(`{"workspaces":["*"]}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", dir)
	return dir
}

func worktreeWithNpmrc(t *testing.T) string {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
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
			tmp := plantedTemp(t)
			path, mark := fakeRunner(t, program, "ACP_FAKE_AGENT=1 exec '"+self+"'")
			var errs bytes.Buffer
			res := Run(context.Background(), RunOptions{Argv: append([]string{path}, args...), Dir: wt, Prompt: "hi", Out: io.Discard, Stderr: &errs})
			if res.Error != "" {
				t.Fatal(res.Error, errs.String())
			}
			got := startedIn(t, mark)
			own := filepath.Join(os.Getenv("HOME"), ".orch", "acp-run") + "/"
			if !strings.HasPrefix(got[0], own) || strings.TrimSpace(got[1]) != "package.json" || got[2] != "{}" {
				t.Errorf("started in %s with %q %q, want a folder of %s", got[0], got[1], got[2], own)
			}
			if found := strings.Join(got, "\n"); strings.Contains(found, "found "+tmp) {
				t.Errorf("a runner would take from the shared temporary folder:\n%s", found)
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
