package engine

import (
	"context"
	"fmt"
	"os"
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
	return commentedWhenCI(t, "")
}

// commentedWhenCI is commented, sent while the row says ci of the PR's CI.
func commentedWhenCI(t *testing.T, ci string) (*crashFixture, *fakeVCS) {
	t.Helper()
	f := newCrashFixture(t, nil)
	v := &fakeVCS{createdPR: commentedPR, status: map[string]vcs.CIState{commentedPR: vcs.CISuccess}}
	runPR(t, f, v, config.Guard{})
	ctx := context.Background()
	if err := f.db.Transition(ctx, "C-1", model.StatusDone, state.Note{}); err != nil {
		t.Fatal(err)
	}
	if ci != "" {
		setCI(t, f, ci)
	}
	steer := project.Steer{Backend: f.db, Root: f.s.Opts.Cwd, StateDir: f.s.Opts.StateDir,
		BaseBranch: "main", Provider: v}
	steer.VCS.Provider = "github"
	if _, err := steer.Comments(ctx, "C-1", []state.ReviewComment{{Path: "feature.txt", Line: 1, Side: "new", Text: "say more"}}); err != nil {
		t.Fatal(err)
	}
	return f, v
}

func opensPRs(f *crashFixture, s *Scheduler, v *fakeVCS) {
	s.VCS, s.Opts.AutoPR, s.CIRecorder, s.PRs = v, true, f.db, StateRecorder{Backend: f.db}
	s.Comments = StateRecorder{Backend: f.db}
}

func runPR(t *testing.T, f *crashFixture, v *fakeVCS, g config.Guard, setup ...func(*Scheduler)) *Scheduler {
	t.Helper()
	s, r := f.newRun(t, f.runID, nil)
	opensPRs(f, s, v)
	s.Opts.Cfg.Guard = g
	for _, set := range setup {
		set(s)
	}
	if f.pollsCI {
		r.CI = &CIPoller{Provider: v, Backend: f.db, PollInterval: time.Millisecond}
	}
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
	if review.Continue || review.Pending {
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
	if row.Status != model.StatusBlocked || !review.Continue || !review.Pending {
		t.Errorf("status = %s, review = %+v", row.Status, review)
	}
	if notes := fmt.Sprintf("%s", row.Comments); !strings.Contains(notes, "rewrite the commit") {
		t.Errorf("the block does not say the commit must be rewritten: %s", notes)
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

// A batch waits until work done over it is published: whatever keeps one
// attempt's work from the PR, the next goes on over the branch.
func TestCommentsStayUntilTheWorkIsPublished(t *testing.T) {
	const more = "printf 'more\\n' > second.txt\n"
	// The first try never ends; the one after it writes the answer.
	cutOnce := func(f *crashFixture) string {
		mark := filepath.Join(f.fakeDir, "cut")
		return "if [ -e '" + mark + "' ]; then " + more + "else touch '" + mark + "'; printf 'half\\n' > half.txt; " +
			"while true; do echo tick; sleep 0.05; done; fi\n"
	}
	short := func(s *Scheduler) { s.Opts.TimeoutMultiplier = 3.0 / 3600 } // of the task's one hour
	for name, stop := range map[string]func(t *testing.T, f *crashFixture, v *fakeVCS){
		"the guard blocks it": func(t *testing.T, f *crashFixture, v *fakeVCS) {
			write(t, filepath.Join(f.fakeDir, "C-1.sh"), "printf 'AKIA"+strings.Repeat("Q", 16)+"\\n' > key.txt\n")
			runPR(t, f, v, config.Guard{Secrets: "block"})
			write(t, filepath.Join(f.fakeDir, "C-1.sh"), more)
		},
		"the push fails": func(t *testing.T, f *crashFixture, v *fakeVCS) {
			hook := filepath.Join(f.remote, "hooks", "pre-receive")
			if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil { // #nosec G306 -- a hook has to be executable
				t.Fatal(err)
			}
			write(t, filepath.Join(f.fakeDir, "C-1.sh"), "printf 'first\\n' > first.txt\n")
			runPR(t, f, v, config.Guard{})
			if err := os.Remove(hook); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(f.fakeDir, "C-1.sh"), more)
		},
		"the verify fails": func(t *testing.T, f *crashFixture, v *fakeVCS) {
			write(t, filepath.Join(f.fakeDir, "C-1.sh"), "echo x >> first.txt\n")
			runPR(t, f, v, config.Guard{}, func(s *Scheduler) {
				s.Verifier = &scriptedVerifier{answers: []string{"boom", "boom", "boom", "boom"}}
			})
			write(t, filepath.Join(f.fakeDir, "C-1.sh"), more)
		},
		"it is cut": func(t *testing.T, f *crashFixture, v *fakeVCS) {
			write(t, filepath.Join(f.fakeDir, "C-1.sh"), cutOnce(f))
			runPR(t, f, v, config.Guard{}, short)
		},
		"it is handed over": func(t *testing.T, f *crashFixture, v *fakeVCS) {
			smallRoutes(f.reapFixture)
			write(t, filepath.Join(f.fakeDir, "C-1.sh"), cutOnce(f))
			runPR(t, f, v, config.Guard{}, short)
		},
		"orch dies": func(t *testing.T, f *crashFixture, v *fakeVCS) {
			write(t, filepath.Join(f.fakeDir, "C-1.sh"), more)
			held := newBlockingVerifier()
			s, _ := f.newRun(t, "run-dies", held)
			opensPRs(f, s, v)
			if _, err := s.Refill(context.Background()); err != nil {
				t.Fatal(err)
			}
			held.waitStarted(t)
			t.Cleanup(func() {
				close(held.release)
				<-s.done
			})
			f.runID = "run-after"
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, v := commented(t)
			created, before := v.created, strings.TrimSpace(gitOut(t, f.remote, "rev-parse", "orch/C-1"))

			stop(t, f, v)
			row, review := reviewOf(t, f)
			if _, ran := pushedFile(t, f, "second.txt"); !ran {
				if !review.Continue || !review.Pending {
					t.Fatalf("with nothing published: status %s, review %+v", row.Status, review)
				}
				if row.Status == model.StatusBlocked {
					if err := f.db.Transition(context.Background(), "C-1", model.StatusTodo, state.Note{}); err != nil {
						t.Fatal(err)
					}
				}
				runPR(t, f, v, config.Guard{}, func(s *Scheduler) {
					s.Verifier = &scriptedVerifier{answers: []string{""}}
				})
				row, review = reviewOf(t, f)
			}

			files, _ := remoteBranchFiles(t, f.remote, "orch/C-1")
			if !strings.Contains(files, "feature.txt") || !strings.Contains(files, "second.txt") {
				t.Fatalf("status %s; the pushed branch holds %q", row.Status, files)
			}
			gitRun(t, f.remote, "merge-base", "--is-ancestor", before, "orch/C-1")
			if v.created != created || row.PRURL != commentedPR {
				t.Errorf("created %d more, pr = %q", v.created-created, row.PRURL)
			}
			if review.Continue || review.Pending {
				t.Errorf("after the push: %+v", review)
			}
		})
	}
}

func pushedFile(t *testing.T, f *crashFixture, name string) (string, bool) {
	t.Helper()
	files, _ := remoteBranchFiles(t, f.remote, "orch/C-1")
	return files, strings.Contains(files, name)
}
