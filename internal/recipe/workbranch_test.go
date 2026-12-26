package recipe

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/worktree"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput() // #nosec G204 -- this test's own repository
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func initRepo(t *testing.T, root, branch string) {
	t.Helper()
	git(t, root, "init", "-q", "-b", branch)
	git(t, root, "config", "user.name", "t")
	git(t, root, "config", "user.email", "t@example.com")
	git(t, root, "config", "commit.gpgsign", "false")
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// repository is a project in a git repository on main, with one commit.
func repository(t *testing.T) string {
	t.Helper()
	root := project(t)
	initRepo(t, root, "main")
	write(t, filepath.Join(root, "a.txt"), "one\n")
	git(t, root, "add", "a.txt")
	git(t, root, "commit", "-q", "-m", "first")
	return root
}

func hasBranch(root, name string) bool {
	return exec.Command("git", "-C", root, "rev-parse", "--verify", "--quiet", "refs/heads/"+name).Run() == nil // #nosec G204 -- this test's own repository
}

func head(t *testing.T, root string) string {
	t.Helper()
	return git(t, root, "symbolic-ref", "--short", "HEAD")
}

func TestWorkBranchIsCreatedAndNotCheckedOut(t *testing.T) {
	root := repository(t)
	rep := apply(t, economic(root))
	if !hasBranch(root, "orch/work") || head(t, root) != "main" {
		t.Fatalf("branch %v, HEAD %s", hasBranch(root, "orch/work"), head(t, root))
	}
	if git(t, root, "rev-parse", "orch/work") != git(t, root, "rev-parse", "main") {
		t.Error("orch/work does not start where main is")
	}
	if cfg := load(t, root).config; cfg.VCS.PRBase != "main" || cfg.Dispatch.BaseBranch != "orch/work" {
		t.Errorf("pr_base %q, base %q", cfg.VCS.PRBase, cfg.Dispatch.BaseBranch)
	}
	if !key(t, rep, "branch orch/work").Set {
		t.Error("not said")
	}
	// Again: nothing moves, and orch/work is never its own pull request's base.
	before := files(t, root)
	git(t, root, "checkout", "-q", "orch/work")
	apply(t, economic(root))
	for f, body := range files(t, root) {
		if body != before[f] {
			t.Errorf("%s changed", f)
		}
	}
}

func TestWorkBranchThatExistsIsReused(t *testing.T) {
	root := repository(t)
	git(t, root, "branch", "orch/work")
	write(t, filepath.Join(root, "a.txt"), "two\n")
	git(t, root, "commit", "-q", "-am", "second")
	was := git(t, root, "rev-parse", "orch/work")
	rep := apply(t, own(root))
	if k := key(t, rep, "branch orch/work"); k.Set || !strings.Contains(k.Note, "already there") {
		t.Errorf("said %+v", k)
	}
	if git(t, root, "rev-parse", "orch/work") != was {
		t.Error("orch/work moved")
	}
}

func TestWorkBranchWithNoCommit(t *testing.T) {
	root := project(t)
	initRepo(t, root, "trunk")
	rep := apply(t, economic(root))
	if hasBranch(root, "orch/work") {
		t.Error("a branch was made")
	}
	if !strings.Contains(said(rep), "no commit") || !strings.Contains(said(rep), "git branch orch/work") {
		t.Errorf("no warning:\n%s", said(rep))
	}
	if cfg := load(t, root).config; cfg.VCS.PRBase != "trunk" {
		t.Errorf("pr_base = %q", cfg.VCS.PRBase)
	}

	// Nor in a folder that is no repository, which leaves pr_base to origin's default.
	root = project(t)
	if rep = apply(t, economic(root)); !strings.Contains(said(rep), "git init") {
		t.Errorf("no warning:\n%s", said(rep))
	}
	if cfg := load(t, root).config; cfg.VCS.PRBase != "" {
		t.Errorf("pr_base = %q", cfg.VCS.PRBase)
	}
}

func TestAnExistingProjectGetsNoBranch(t *testing.T) {
	root := repository(t)
	rep := apply(t, existing(economic(root)))
	if hasBranch(root, "orch/work") {
		t.Error("a branch was made")
	}
	if k := key(t, rep, "dispatch.base_branch"); !strings.Contains(k.Note, "git branch orch/work") {
		t.Errorf("base_branch = %+v", k)
	}
}

func TestWorkBranchNameGitRefuses(t *testing.T) {
	for _, name := range []string{"-x", "a:b", "a..b"} {
		req := economic(repository(t))
		req.WorkBranch = name
		before := files(t, req.Root)
		if _, err := Apply(req); err == nil || !strings.Contains(err.Error(), "branch") {
			t.Errorf("%q: %v", name, err)
		}
		for f, body := range files(t, req.Root) {
			if body != before[f] {
				t.Errorf("%q: %s was written", name, f)
			}
		}
	}
}

// A task lands on the work branch while the folder has uncommitted changes,
// and they stay.
func TestTaskLandsOnTheWorkBranch(t *testing.T) {
	root := repository(t)
	apply(t, economic(root))
	write(t, filepath.Join(root, "a.txt"), "not committed\n")
	base := load(t, root).config.Dispatch.BaseBranch

	m := worktree.NewManager(root, false)
	dir, _, err := m.Create("T-1", base)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "b.txt"), "done\n")
	git(t, dir, "add", "b.txt")
	git(t, dir, "commit", "-q", "-m", "T-1")
	if _, err := m.LandLocally("T-1", base, "T-1: add b"); err != nil {
		t.Fatal(err)
	}

	if got := git(t, root, "show", "orch/work:b.txt"); got != "done" {
		t.Errorf("orch/work:b.txt = %q", got)
	}
	if body := read(t, root, "a.txt"); body != "not committed\n" {
		t.Errorf("a.txt = %q", body)
	}
	if head(t, root) != "main" || git(t, root, "show", "main:a.txt") != "one" {
		t.Error("main moved, or nothing landed")
	}
}
