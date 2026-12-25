package engine

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// goneRun answers for the latest run with a process that is gone.
type goneRun struct{ *state.SQLite }

func (g goneRun) LatestRun(ctx context.Context) (state.Run, error) {
	r, err := g.SQLite.LatestRun(ctx)
	r.ParentPID = 1 << 30
	return r, err
}

// TestTheDeathOfARunDoesNotMove: with --task-locks a living run sweeps the
// newest one, which died, and takes its tasks over, writing their recovered
// outcome under the dead run's id with the time the agent exited. The time the
// run died is what a client compares to know the news from the old, so none of
// that may move it, in any order.
func TestTheDeathOfARunDoesNotMove(t *testing.T) {
	const c1Exit, c2Exit = "2026-09-20T10:20:00Z", "2026-09-20T10:25:00Z"
	verifying := []state.Event{
		{EventType: EventVerifyStarted, TaskID: "C-1", TS: c1Exit},
		{EventType: EventVerifyStarted, TaskID: "C-2", TS: c2Exit},
	}
	cases := []struct {
		name string
		// own are the run's events after it dispatched C-1 and C-2 at 10:00.
		own      []state.Event
		verifies bool
		takeOver []string
	}{
		{"swept only", append(verifying, state.Event{EventType: EventDispatch, TaskID: "C-3", TS: "2026-09-20T10:40:00Z"}), true, nil},
		{"taken over", append(verifying, state.Event{EventType: EventDispatch, TaskID: "C-3", TS: "2026-09-20T10:40:00Z"}), true, []string{"C-1", "C-2"}},
		{"taken over the other way", append(verifying, state.Event{EventType: EventDispatch, TaskID: "C-3", TS: "2026-09-20T10:40:00Z"}), true, []string{"C-2", "C-1"}},
		{"nothing after the last exit", verifying, true, []string{"C-1", "C-2"}},
		{"nothing after the last exit, the other way", verifying, true, []string{"C-2", "C-1"}},
		{"by a run that does not verify", verifying, false, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			tasks := []model.Task{task("C-1", 1, "claude/opus"), task("C-2", 1, "claude/opus"), task("C-3", 1, "claude/opus")}
			rf := newReapFixture(t, tasks, map[string]fakeResponse{}, SchedulerOptions{UseTaskLocks: true, RunID: "run-1"})
			stateDir := rf.s.Opts.StateDir
			raw, _, err := state.Open(ctx, filepath.Join(stateDir, "orch.db"))
			if err != nil {
				t.Fatalf("open state: %v", err)
			}
			t.Cleanup(func() { _ = raw.Close() })
			db := state.NewSQLite(raw, "testproj", rf.s.Opts.Cwd)
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			must(db.Bootstrap(ctx, tasks))
			must(db.StartRun(ctx, "run-1", "auto"))
			must(db.StartRun(ctx, "run-2", "auto")) // the newest: it dies
			started := time.Date(2026, 9, 20, 10, 0, 0, 0, time.UTC)
			for i, id := range []string{"C-1", "C-2"} {
				exit := []string{c1Exit, c2Exit}[i]
				must(db.Transition(ctx, id, model.StatusInProgress, state.Note{At: started}))
				must(db.RecordDispatch(ctx, state.Dispatch{
					RunID: "run-2", TaskID: id, Backend: "claude", PID: 1<<30 - i, Attempt: 1, StartedAt: state.FormatTS(started),
				}))
				must(db.AppendEvent(ctx, "run-2", state.Event{EventType: EventDispatch, TaskID: id, TS: state.FormatTS(started)}))
				must(db.RecordAttempt(ctx, state.Attempt{
					RunID: "run-2", TaskID: id, Attempt: 1, Backend: "claude", Model: "opus", Result: "success", DurationS: 1200, FinishedAt: exit,
				}))
			}
			for _, e := range c.own {
				must(db.AppendEvent(ctx, "run-2", e))
			}

			diedAt := func() string {
				t.Helper()
				run, err := project.ReadRun(ctx, goneRun{db}, stateDir)
				must(err)
				if run.State != project.RunDied {
					t.Fatalf("the run is %s, want it died", run.State)
				}
				return run.EndedAt
			}
			before := diedAt()
			if want := c.own[len(c.own)-1].TS; before != want {
				t.Fatalf("the run died at %s, want %s, its last event", before, want)
			}

			rf.s.Backend = StateRecorder{Backend: db}
			if c.verifies {
				rf.s.Verifier, rf.s.Opts.WorktreeMode = &scriptedVerifier{answers: []string{""}}, true
				rf.s.Worktree = NewWorktreeManager(worktree.NewManager(rf.s.Opts.Cwd, true))
			}
			r := NewRunner(rf.s)
			r.Dispatches, r.Attempts, r.Statuses = db, db, StateRecorder{Backend: db}
			must(r.reconcile(ctx, "tick"))
			if got := diedAt(); got != before {
				t.Errorf("after the sweep the run died at %s, want still %s", got, before)
			}
			for _, id := range c.takeOver {
				u, ok := rf.s.unverified[id]
				if !ok {
					t.Fatalf("%s was not kept to verify", id)
				}
				u.takeOver(ctx)
				if got := diedAt(); got != before {
					t.Errorf("after %s was taken over the run died at %s, want still %s", id, got, before)
				}
			}
		})
	}
}
