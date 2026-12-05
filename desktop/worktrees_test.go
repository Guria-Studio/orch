package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

// worktreeFixture is an added orch project P with a commit and one task
// worktree <P>.worktrees/T1 on orch/T1, the layout internal/worktree makes.
func worktreeFixture(t *testing.T) (p *Projects, proj, wt string) {
	t.Helper()
	isolateGit(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	proj = filepath.Join(base, "proj")
	copyProject(t, proj)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = proj
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	git("-c", "user.name=t", "-c", "user.email=t@t", "add", "-A")
	git("-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "init")
	wt = filepath.Join(base, "proj.worktrees", "T1")
	git("worktree", "add", "-q", wt, "-b", "orch/T1")
	p = newProjects(Settings{})
	t.Cleanup(func() { _ = p.ServiceShutdown() })
	if err := p.Add(proj); err != nil {
		t.Fatal(err)
	}
	return p, proj, wt
}

func TestWorktreesListsTaskWorktree(t *testing.T) {
	p, proj, wt := worktreeFixture(t)
	f := &Files{projects: p}
	list, err := f.Worktrees(proj)
	if err != nil {
		t.Fatal(err)
	}
	want := []TaskWorktree{{TaskID: "T1", Root: wt, Branch: "orch/T1"}}
	if !reflect.DeepEqual(list.Worktrees, want) || list.Truncated {
		t.Errorf("Worktrees = %+v; want %+v", list, want)
	}
}

func TestWorktreeRootIsBrowsableAndWritable(t *testing.T) {
	p, _, wt := worktreeFixture(t)
	f := &Files{projects: p}
	paths, others := p.portfolioRoots()
	status := p.Status().Paths

	entries, err := f.List(wt, "")
	if err != nil || len(entries) == 0 {
		t.Fatalf("List worktree = %v, %v", entries, err)
	}
	if _, err := os.Stat(filepath.Join(wt, "tasks.json")); err == nil {
		if c, err := f.Read(wt, "tasks.json"); err != nil || c.Text == "" {
			t.Errorf("Read worktree = %+v, %v", c, err)
		}
	} else {
		t.Fatalf("fixture has no tasks.json in the worktree: %v", err)
	}
	if _, err := f.Write(wt, "note.txt", "hello\n", ""); err != nil {
		t.Fatalf("Write worktree: %v", err)
	}
	if c, err := f.Read(wt, "note.txt"); err != nil || c.Text != "hello\n" {
		t.Errorf("Read back = %+v, %v", c, err)
	}

	// FR-5: opening a worktree adds nothing to the portfolio.
	paths2, others2 := p.portfolioRoots()
	if !reflect.DeepEqual(paths, paths2) || !reflect.DeepEqual(others, others2) || !reflect.DeepEqual(status, p.Status().Paths) {
		t.Errorf("portfolio changed: %v %v -> %v %v, paths %v -> %v", paths, others, paths2, others2, status, p.Status().Paths)
	}
}

func TestWorktreeRefusals(t *testing.T) {
	p, _, wt := worktreeFixture(t)
	f := &Files{projects: p}

	stranger := t.TempDir()
	_, err := f.List(stranger, "")
	if code, _ := codeOf(err); code != "files.not_added" {
		t.Errorf("List stranger = %v; want files.not_added", err)
	}
	if _, err := f.Worktrees(stranger); err == nil {
		t.Error("Worktrees on a folder that is not an added project must be refused")
	}
	if _, err := f.Worktrees(wt); err == nil {
		t.Error("Worktrees on a worktree root must be refused")
	}

	// The browser's local-file route never serves a worktree.
	b := newBrowser(p)
	if _, err := b.FileURL(wt, "tasks.json"); err == nil {
		t.Error("FileURL on a worktree root must be refused")
	}
}
