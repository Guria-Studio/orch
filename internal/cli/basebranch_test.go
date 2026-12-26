package cli

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/worktree"
)

// #376: what keeps a task from branching off the base, said with the command
// that fixes it, and nothing once the base has a commit.
func TestBaseProblem(t *testing.T) {
	dir := t.TempDir()
	if got := worktree.BaseProblem(dir, "trunk"); !strings.Contains(got, "not a git repository yet: git init") {
		t.Errorf("no repository: %q", got)
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...) // #nosec G204 -- a test driving git on its own temp dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q", "-b", "trunk")
	if got := repoBranch(dir); got != "trunk" {
		t.Errorf("repoBranch = %q, want trunk before any commit", got)
	}
	if got := worktree.BaseProblem(dir, "trunk"); !strings.Contains(got, "trunk, which has no commit yet") {
		t.Errorf("no commit: %q", got)
	}
	git("commit", "-q", "--allow-empty", "-m", "init")
	if got := worktree.BaseProblem(dir, "trunk"); got != "" {
		t.Errorf("with a commit: %q, want none", got)
	}
	// The line that fixes it, not a commit there is nothing to make (F31).
	if got := worktree.BaseProblem(dir, "main"); !strings.HasSuffix(got, "main, which does not exist yet: git branch main") {
		t.Errorf("a base the repository does not have: %q", got)
	}
}

// One line, run once, has to be enough: it ends by making the base branch
// when that is not the branch the commit goes to (F31).
func TestBaseProblemMakesTheBaseBranch(t *testing.T) {
	const commit = `git add -A && git commit -m "orch init"`
	dir := t.TempDir()
	if got := worktree.BaseProblem(dir, "orch/work"); !strings.HasSuffix(got, "git init && "+commit+" && git branch orch/work") {
		t.Errorf("no repository: %q", got)
	}
	if out, err := exec.Command("git", "-C", dir, "init", "-q", "-b", "trunk").CombinedOutput(); err != nil { // #nosec G204 -- this test's own folder
		t.Fatalf("%v\n%s", err, out)
	}
	if got := worktree.BaseProblem(dir, "orch/work"); !strings.HasSuffix(got, commit+" && git branch orch/work") {
		t.Errorf("no commit: %q", got)
	}
	if got := worktree.BaseProblem(dir, "trunk"); !strings.HasSuffix(got, commit) {
		t.Errorf("the branch the commit goes to: %q", got)
	}
}
