package remote

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// overviewProject is a git project P with one commit and the task worktree
// <P>.worktrees/T1 on orch/T1, in a temp folder with its symlinks resolved
// (the daemon compares paths exactly).
func overviewProject(t *testing.T) (proj, wt string) {
	t.Helper()
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	proj = filepath.Join(parent, "app")
	if err := os.Mkdir(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.test", "-c", "init.defaultBranch=main"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git(proj, "init", "-q")
	if err := os.WriteFile(filepath.Join(proj, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(proj, "add", ".")
	git(proj, "commit", "-q", "-m", "first")
	wt = proj + ".worktrees/T1"
	git(proj, "worktree", "add", "-q", "-b", "orch/T1", wt)
	return proj, wt
}

// syncRoots registers folders on the daemon behind c.
func syncRoots(t *testing.T, c *Client, folders ...string) {
	t.Helper()
	admitted, refused, err := c.SyncFolders(ctxT(t), "test-mac", folders)
	if err != nil || len(admitted) != len(folders) || len(refused) != 0 {
		t.Fatalf("SyncFolders = %v, %v, %v", admitted, refused, err)
	}
}

func TestOverviewThroughALoopbackDaemon(t *testing.T) {
	c, _, _ := pipeClient(t)
	proj, wt := overviewProject(t)
	syncRoots(t, c, proj)

	got, err := c.Files().Overview(ctxT(t), []string{proj})
	if err != nil || len(got) != 1 {
		t.Fatalf("Overview = %+v, %v; want one entry", got, err)
	}
	o := got[0]
	if o.ErrorCode != "" || !o.Orch || o.Root != workspace.QualifyRoot(c.Server(), proj) {
		t.Errorf("entry = %+v; want the project's qualified root, Orch, no error", o)
	}
	if o.Checkout.Branch != "main" || !o.Checkout.Repo {
		t.Errorf("checkout = %+v; want the repo on main", o.Checkout)
	}
	if len(o.Worktrees) != 1 {
		t.Fatalf("worktrees = %+v; want T1", o.Worktrees)
	}
	w := o.Worktrees[0]
	if w.TaskID != "T1" || w.Branch != "orch/T1" || w.Root != workspace.QualifyRoot(c.Server(), wt) {
		t.Errorf("worktree = %+v; want T1 on orch/T1 at %s", w, workspace.QualifyRoot(c.Server(), wt))
	}
}

func TestOverviewOfARootNotRegistered(t *testing.T) {
	c, _, _ := pipeClient(t)
	proj, _ := overviewProject(t)
	plain, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outside, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	syncRoots(t, c, proj, plain)

	got, err := c.Files().Overview(ctxT(t), []string{proj, outside, plain})
	if err != nil || len(got) != 3 {
		t.Fatalf("Overview = %+v, %v; want three entries", got, err)
	}
	if got[1].ErrorCode != "files.not_added" || got[1].Params["root"] != outside {
		t.Errorf("unregistered entry = %+v; want files.not_added for %s", got[1], outside)
	}
	for _, i := range []int{0, 2} {
		if got[i].ErrorCode != "" {
			t.Errorf("entry %d = %+v; want it answered", i, got[i])
		}
	}
	if !got[0].Orch || len(got[0].Worktrees) != 1 {
		t.Errorf("project entry = %+v; want its worktree", got[0])
	}
}
