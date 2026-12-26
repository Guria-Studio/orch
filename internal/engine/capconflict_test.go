package engine

// A merge left in progress when the run ends is one the next run's memory
// knows nothing about.

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/worktree"
)

func TestAConflictQueuedWhenTheRunEndsDoesNotBlockTheNext(t *testing.T) {
	f, root, _ := landFixture(t, &scriptedVerifier{answers: []string{""}}, true)
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "echo port=82 > config.txt; echo port=81 > '"+root+
		"/config.txt'; git -C '"+root+"' -c user.email=t@t.test -c user.name=t commit -qam base")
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

	// The next run has nothing in memory.
	f.s.capped, f.s.retryQueue = false, nil
	clear(f.s.retryWorktree)
	clear(f.s.conflictRetry)
	f.s.Worktree = NewWorktreeManager(worktree.NewManager(root, false))
	q, err := NewTaskQueue(f.s.Queue.AllTasks())
	if err != nil {
		t.Fatal(err)
	}
	f.s.Queue = q
	f.s.Queue.Hydrate(map[string]model.Status{"C-1": model.StatusTodo})
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "true")
	f.runOnce(t)
	if got := f.status(t); got == model.StatusBlocked {
		t.Fatalf("status = %s: %v", got, f.backend.notes)
	}
	if got := gitText(t, root, "log", "--all", "--format=", "-p"); !strings.Contains(got, "+port=82") {
		t.Errorf("the first attempt's work is gone:\n%s", got)
	}
}
