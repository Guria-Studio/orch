package engine

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/prompt"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/vcs"
)

const commentedPR = "https://github.com/o/r/pull/7"

// commented is a task whose first attempt opened a PR, finished, and then got
// a comment on a line.
func commented(t *testing.T) (*crashFixture, *fakeVCS) {
	t.Helper()
	f := newCrashFixture(t, nil)
	v := &fakeVCS{createdPR: commentedPR, status: map[string]vcs.CIState{commentedPR: vcs.CISuccess}}
	runPR(t, f, v, config.Guard{})
	ctx := context.Background()
	if err := f.db.Transition(ctx, "C-1", model.StatusDone, state.Note{}); err != nil {
		t.Fatal(err)
	}
	steer := project.Steer{Backend: f.db, Root: f.s.Opts.Cwd, StateDir: f.s.Opts.StateDir,
		BaseBranch: "main", Provider: v}
	steer.VCS.Provider = "github"
	if _, err := steer.Comments(ctx, "C-1", []state.ReviewComment{{Path: "feature.txt", Line: 1, Side: "new", Text: "say more"}}); err != nil {
		t.Fatal(err)
	}
	return f, v
}

func runPR(t *testing.T, f *crashFixture, v *fakeVCS, g config.Guard) *Scheduler {
	t.Helper()
	s, r := f.newRun(t, f.runID, nil)
	s.VCS, s.Opts.AutoPR, s.CIRecorder, s.PRs = v, true, f.db, StateRecorder{Backend: f.db}
	s.Comments = StateRecorder{Backend: f.db}
	s.Opts.Cfg.Guard = g
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if code, err := r.Run(ctx); err != nil || code != 0 {
		t.Fatalf("Run = %d, %v", code, err)
	}
	return s
}

func reviewOf(t *testing.T, f *crashFixture) (state.TaskRuntime, prompt.Review) {
	t.Helper()
	row, err := f.db.Task(context.Background(), "C-1")
	if err != nil {
		t.Fatal(err)
	}
	return row, prompt.LatestReview(row.Comments)
}

// TestLineCommentsGoOnOverTheBranch: the next run's attempt has the work the
// comments are on, pushes on top of it and keeps the PR.
func TestLineCommentsGoOnOverTheBranch(t *testing.T) {
	f, v := commented(t)
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "test -f feature.txt && printf 'more\\n' > second.txt\n")
	created := v.created

	runPR(t, f, v, config.Guard{})

	files, _ := remoteBranchFiles(t, f.remote, "orch/C-1")
	if !strings.Contains(files, "feature.txt") || !strings.Contains(files, "second.txt") {
		t.Fatalf("the pushed branch holds %q", files)
	}
	row, review := reviewOf(t, f)
	if v.created != created || row.PRURL != commentedPR || row.CIStatus != CIStatusPending {
		t.Errorf("created %d more, pr = %q, ci = %q", v.created-created, row.PRURL, row.CIStatus)
	}
	if review.Continue || review.Waiting {
		t.Errorf("after the push: %+v", review)
	}
}

// The guard reads the whole branch: a secret committed before this attempt
// is not pushed with it.
func TestLineCommentsGuardTheWholeBranch(t *testing.T) {
	f, v := commented(t)
	root := f.s.Opts.Cwd
	wt := filepath.Join(t.TempDir(), "by-hand")
	gitRun(t, root, "worktree", "add", "-q", wt, "orch/C-1")
	write(t, filepath.Join(wt, "key.txt"), "AKIA"+strings.Repeat("Q", 16)+"\n")
	gitRun(t, wt, "add", "-A")
	gitRun(t, wt, "commit", "-q", "-m", "by hand")
	gitRun(t, root, "worktree", "remove", wt)
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "printf 'more\\n' > second.txt\n")

	runPR(t, f, v, config.Guard{Secrets: "block"})

	if files, _ := remoteBranchFiles(t, f.remote, "orch/C-1"); strings.Contains(files, "key.txt") {
		t.Fatalf("the secret was pushed: %q", files)
	}
	row, review := reviewOf(t, f)
	if row.Status != model.StatusBlocked || review.Continue || !review.Waiting {
		t.Errorf("status = %s, review = %+v", row.Status, review)
	}
}

// A sweep that read the row before the comments were sent does not merge.
func TestWaitingCommentsAreNotMerged(t *testing.T) {
	f, v := commented(t)
	ctx := context.Background()
	if err := f.db.SetTaskPR(ctx, "C-1", commentedPR); err != nil { // the stale row
		t.Fatal(err)
	}
	s, _ := f.newRun(t, f.runID, nil)
	s.Comments = StateRecorder{Backend: f.db}
	p := &CIPoller{Provider: v, Backend: f.db, AutoMerge: true}
	if _, err := p.Poll(ctx, s); err != nil {
		t.Fatal(err)
	}
	if len(v.merged) != 0 {
		t.Errorf("merged %v with comments waiting", v.merged)
	}
}

// A retry the run had queued when the comments came runs in the worktree it
// kept, and still pushes to the PR they are on.
func TestAQueuedRetryTakesTheCommentsPR(t *testing.T) {
	f, _ := commented(t)
	s, _ := f.newRun(t, f.runID, nil)
	s.Comments = StateRecorder{Backend: f.db}
	s.retryWorktree["C-1"] = t.TempDir()
	if _, _, err := s.taskWorktree(context.Background(), f.tasks[0]); err != nil {
		t.Fatal(err)
	}
	if got := s.ciRetryPR["C-1"]; got != commentedPR {
		t.Errorf("the push would go to %q", got)
	}
}
