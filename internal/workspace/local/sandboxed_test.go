package local

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
)

func TestSandboxedTaskFolderRunsNoGit(t *testing.T) {
	roots, proj, wt := taskFixture(t)
	ran := filepath.Join(t.TempDir(), "ran")
	gitIn(t, proj, "config", "filter.x.clean", "touch "+ran+"; cat")
	sub := filepath.Join(wt, "sub")
	for path, body := range map[string]string{
		filepath.Join(wt, ".gitattributes"): "* filter=x\n",
		filepath.Join(wt, "new.txt"):        "new\n",
		filepath.Join(sub, "a"):             "a\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, proj, "branch", "-f", "main")
	setConfig(t, proj, "dispatch:\n  sandbox: true\n")
	g := newTD(roots)
	ctx := context.Background()

	const code = "git.sandboxed_folder"
	for _, root := range []string{wt, sub} {
		if _, err := RunGit(ctx, GitCall{Dir: root, Args: []string{"status"}, Timeout: gitReadTimeout, MaxOut: 1024}); err != errSandboxedFolder {
			t.Errorf("git in %s: %v", root, err)
		}
	}
	if st := g.Status(ctx, wt); st.ErrorCode != code {
		t.Errorf("Status = %+v", st)
	}
	_, diffErr := g.Diff(ctx, wt, "new.txt", false, 3)
	_, discardErr := g.PrepareDiscard(ctx, wt, "new.txt")
	for name, err := range map[string]error{
		"Diff": diffErr, "PrepareDiscard": discardErr,
		"Stage": g.Stage(ctx, wt, []string{"new.txt"}), "StageAll": g.StageAll(ctx, wt), "UnstageAll": g.UnstageAll(ctx, wt),
	} {
		if got, _ := workspace.CodeOf(err); got != code {
			t.Errorf("%s = %v, want %s", name, err, code)
		}
	}
	if res := g.Commit(ctx, wt, "m"); res.OK {
		t.Errorf("Commit = %+v", res)
	}
	src := g.TaskSource(proj, "T1")
	if src.Kind != "branch" || !src.LiveOff || src.WorktreeGone || src.Root != "" {
		t.Errorf("TaskSource = %+v; want the branch, live changes off", src)
	}
	if list := g.TaskDiff(proj, "T1"); list.Error != "" {
		t.Errorf("TaskDiff = %+v", list)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the filter ran")
	}
	// The project's own folder is not a task's.
	if st := g.Status(ctx, proj); st.Error != "" {
		t.Errorf("Status of the project = %+v", st)
	}

	// The layout orch used before.
	legacy := filepath.Join(proj, ".worktrees", "T1")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o750); err != nil {
		t.Fatal(err)
	}
	gitIn(t, proj, "worktree", "move", wt, legacy)
	if !sandboxedTask(legacy) {
		t.Error("the legacy layout is not covered")
	}
}

func TestSandboxOffTaskFolderIsLive(t *testing.T) {
	roots, proj, wt := taskFixture(t)
	g := newTD(roots)
	if st := g.Status(context.Background(), wt); st.Error != "" || !st.IsRepo {
		t.Errorf("Status = %+v", st)
	}
	if src := g.TaskSource(proj, "T1"); src.Kind != "worktree" || src.LiveOff {
		t.Errorf("TaskSource = %+v", src)
	}
}
