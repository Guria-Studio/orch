package engine

// A merge left in progress when the run ends is one the next run's memory
// knows nothing about.

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/worktree"
)

func TestAConflictQueuedWhenTheRunEndsDoesNotBlockTheNext(t *testing.T) {
	f, root, _ := landFixture(t, &scriptedVerifier{answers: []string{""}}, true)
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "echo port=82 > config.txt; echo port=81 > '"+root+
		"/config.txt'; git -C '"+root+"' -c user.email=t@t.test -c user.name=t commit -qam base")
	db, _, err := state.Open(context.Background(), filepath.Join(t.TempDir(), "orch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	real := state.NewSQLite(db, "p", root)
	if err := real.Bootstrap(context.Background(), f.s.Queue.AllTasks()); err != nil {
		t.Fatal(err)
	}
	if err := real.StartRun(context.Background(), f.s.Opts.RunID, "auto"); err != nil {
		t.Fatal(err)
	}
	f.s.Backend = NewStateRecorder(real)
	if _, err := f.s.Refill(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.s.capped = true // another task reached the cap while this agent ran
	if _, err := f.s.DrainWait(context.Background(), drainTimeout); err != nil {
		t.Fatal(err)
	}
	if f.s.conflictRetry["C-1"] == nil {
		t.Fatal("no conflict was queued")
	}
	f.s.CleanupWorktrees(context.Background())
	row, err := real.Task(context.Background(), "C-1")
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%s", row.Comments); !strings.Contains(got, "goes on over the task's branch") || strings.Contains(got, "task salvage") {
		t.Errorf("note = %s", got)
	}

	// The next run has nothing in memory.
	f.s.capped, f.s.retryQueue = false, nil
	clear(f.s.retryWorktree)
	clear(f.s.conflictRetry)
	clear(f.s.landConflicts)
	f.s.Worktree = NewWorktreeManager(worktree.NewManager(root, false))
	q, err := NewTaskQueue(f.s.Queue.AllTasks())
	if err != nil {
		t.Fatal(err)
	}
	f.s.Queue = q
	f.s.Queue.Hydrate(map[string]model.Status{"C-1": model.StatusTodo})
	seen := filepath.Join(f.fakeDir, "seen")
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "cat config.txt > '"+seen+"'")
	f.runOnce(t)
	if got := readSeen(t, seen); !strings.Contains(got, "port=82") {
		t.Errorf("the next run did not go on over the branch: %q", got)
	}
	if got, _ := f.s.Queue.Status("C-1"); got == model.StatusBlocked {
		t.Fatalf("status = %s", got)
	}
	if got := gitText(t, root, "log", "--all", "--format=", "-p"); !strings.Contains(got, "+port=82") {
		t.Errorf("the first attempt's work is gone:\n%s", got)
	}
}

// Stopped at `edit`, the worktree is clean and on a commit the branch has: the
// attempt has failed all the same, and the next one starts from the base.
func TestAnAttemptThatLeavesARebaseOpenFails(t *testing.T) {
	f, root, _ := landFixture(t, &scriptedVerifier{answers: []string{""}}, false)
	f.answers(t, okResponse(), `g(){ git -c user.name=a -c user.email=a@b "$@"; }; echo 1 > one; g add -A; g commit -qm one; echo 2 > two; g add -A; g commit -qm two
GIT_SEQUENCE_EDITOR="perl -pi -e 's/^pick/edit/ if \$. == 1'" g rebase -q -i HEAD~2`)
	f.runOnce(t)
	if got := f.status(t); got != model.StatusTodo {
		t.Fatalf("status = %s: %v", got, f.backend.notes)
	}
	if onMain(t, root, "one") || f.s.retryWorktree["C-1"] != "" {
		t.Error("its work was published or carried over")
	}
	if got := gitText(t, root, "log", "--format=%s", "--branches=orch/C-1-salvage*"); !strings.Contains(got, "two") {
		t.Errorf("salvage holds %q", got)
	}
	f.answers(t, okResponse(), "test ! -e one && echo ok > done.txt")
	f.later(t)
	if !onMain(t, root, "done.txt") || onMain(t, root, "one") {
		t.Errorf("status = %s: %v", f.status(t), f.backend.notes)
	}
}

// Work that cannot be set aside blocks the task with that, not with the
// failure of the attempt.
func TestAnOpenOperationThatCannotBeSetAsideBlocksSayingSo(t *testing.T) {
	f, _, _ := landFixture(t, &scriptedVerifier{answers: []string{""}}, false)
	f.answers(t, okResponse(), `git rev-parse HEAD > "$(git rev-parse --git-dir)/CHERRY_PICK_HEAD"; git init -q sub && echo x > sub/x`)
	f.runOnce(t)
	if got := f.status(t); got != model.StatusBlocked {
		t.Fatalf("status = %s: %v", got, f.backend.notes)
	}
	if got := fmt.Sprint(f.backend.notes); !strings.Contains(got, "could not be set aside; finish or abort it, then set the task to todo") {
		t.Errorf("notes = %s", got)
	}
}
