package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The two sides of a file (reading a worktree through an os.Root, the caps,
// the binary sniff, the deadlines) are tested where they live,
// internal/workspace/local/taskdiff_file_test.go. This file checks that the
// bound method reaches them.

// sidesGit runs git in dir for a fixture and returns its trimmed stdout.
func sidesGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	full := append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)
	cmd := exec.CommandContext(ctx, "git", full...) // #nosec G204 -- the fixture's own arguments
	cmd.Dir = dir
	var out, errb capBuffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, errb.String())
	}
	return strings.TrimSpace(out.String())
}

func sidesWrite(t *testing.T, root, rel string, body []byte) {
	t.Helper()
	full := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, body, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTaskDiffFileReadsBothSidesOfALiveWorktree(t *testing.T) {
	p, proj, wt := worktreeFixture(t)
	g := newGit(p)
	sidesWrite(t, wt, "mod.txt", []byte("base text\n"))
	sidesGit(t, wt, "add", "-A")
	sidesGit(t, wt, "commit", "-q", "-m", "base")
	base := sidesGit(t, wt, "rev-parse", "HEAD")
	sidesWrite(t, wt, "mod.txt", []byte("task text\n"))

	got, err := g.TaskDiffFile(proj, "T1", TaskDiffEntry{Status: "M", Path: "mod.txt"}, base, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Base.Text != "base text\n" || got.Head.Text != "task text\n" {
		t.Errorf("sides = %+v; want the merge-base's text and the worktree's", got)
	}
}
