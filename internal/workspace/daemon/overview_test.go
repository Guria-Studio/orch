package daemon

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// F12.5.T1: files.Overview served by the daemon host's local.Files over the
// folder registry.

type overviewParams struct {
	Roots []string `json:"roots"`
}

func TestOverviewHandlerAdmitsAgainstTheRegistry(t *testing.T) {
	f := startDaemon(t)
	cfg := "[user]\n\tname = " + serverUser + "\n\temail = server@example.test\n[init]\n\tdefaultBranch = main\n"
	if err := os.WriteFile(filepath.Join(f.home, ".gitconfig"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	proj, wt := projectWithWorktree(t)
	outside, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c, _ := dial(t, f.sock)
	var res foldersSyncResult
	if err := c.Call(ctxT(t), wire.MethodFoldersSync, foldersSyncParams{Client: "test-mac", Folders: []string{proj}}, &res); err != nil || len(res.Admitted) != 1 {
		t.Fatalf("folders.sync = %+v, %v", res, err)
	}

	var got []workspace.FolderOverview
	if err := c.Call(ctxT(t), wire.MethodFilesOverview, overviewParams{Roots: []string{proj, outside, wt}}, &got); err != nil {
		t.Fatalf("files.Overview: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("answer = %+v; want one entry per root, in order", got)
	}
	if p := got[0]; p.Root != proj || p.ErrorCode != "" || !p.Orch || len(p.Worktrees) != 1 || p.Worktrees[0].Root != wt || p.Worktrees[0].Branch != "orch/T1" {
		t.Errorf("registered project = %+v; want its root, Orch and T1 at %s", p, wt)
	}
	for i, root := range []string{outside, wt} {
		if e := got[i+1]; e.Root != root || e.ErrorCode != "files.not_added" || e.Params["root"] != root || len(e.Worktrees) != 0 {
			t.Errorf("entry for %s = %+v; want files.not_added with nothing read", root, e)
		}
	}
}

func TestOverviewHandlerRefusesTooManyRoots(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	roots := make([]string, 201)
	for i := range roots {
		roots[i] = "/srv/r" + strconv.Itoa(i)
	}
	var got []workspace.FolderOverview
	err := c.Call(ctxT(t), wire.MethodFilesOverview, overviewParams{Roots: roots}, &got)
	if code, _ := workspace.CodeOf(err); code != "remote.protocol" {
		t.Fatalf("201 roots = %+v, %v; want remote.protocol", got, err)
	}
	if err := c.Call(ctxT(t), wire.MethodFilesOverview, overviewParams{Roots: roots[:200]}, &got); err != nil || len(got) != 200 {
		t.Errorf("200 roots = %d entries, %v; want them all answered", len(got), err)
	}
}

// F13.1.T1: the daemon's host carries a PRLister, so a registered git project
// answers prs.state pending the first time, not off.
func TestDaemonOverviewHasPRLister(t *testing.T) {
	f := startDaemon(t)
	// startDaemon isolates HOME, so no global git identity exists on a CI runner.
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(k, "test")
	}
	for _, k := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(k, "test@example.com")
	}
	proj, _ := projectWithWorktree(t)
	// The overview starts a gh listing in proj; the daemon's Close waits for
	// it, so close the daemon before proj's TempDir is removed.
	t.Cleanup(func() {
		if err := f.shutdown(); err != nil {
			t.Errorf("ServeListener: %v", err)
		}
	})
	c, _ := dial(t, f.sock)
	var res foldersSyncResult
	if err := c.Call(ctxT(t), wire.MethodFoldersSync, foldersSyncParams{Client: "test-mac", Folders: []string{proj}}, &res); err != nil || len(res.Admitted) != 1 {
		t.Fatalf("folders.sync = %+v, %v", res, err)
	}
	var got []workspace.FolderOverview
	if err := c.Call(ctxT(t), wire.MethodFilesOverview, overviewParams{Roots: []string{proj}}, &got); err != nil || len(got) != 1 {
		t.Fatalf("files.Overview = %+v, %v", got, err)
	}
	if got[0].PRs.State != "pending" || got[0].PRs.Open == nil {
		t.Errorf("prs = %+v; want pending with a non-nil Open", got[0].PRs)
	}
}
