package engine

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/pricing"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/receipt"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// crashFixture is verifyFixture over a real database, for what one orch
// leaves there and the next one finds.
type crashFixture struct {
	*reapFixture
	pollsCI bool // runPR's runs read pull requests' CI
	db      *state.SQLite
	tasks   []model.Task
	remote  string
	runID   string // the next run's
}

func newCrashFixture(t *testing.T, v Verifier) *crashFixture {
	t.Helper()
	rf, remote := verifyFixture(t, v, 2)
	f := &crashFixture{reapFixture: rf, remote: remote, runID: "run-2", tasks: []model.Task{task("C-1", 1, "claude/opus")}}
	// An agent that changes nothing did nothing (#528), and there is no verify.
	write(t, filepath.Join(rf.fakeDir, "C-1.sh"), "printf 'new\\n' > feature.txt\n")
	db, _, err := state.Open(context.Background(), filepath.Join(rf.s.Opts.StateDir, "orch.db"))
	if err != nil {
		t.Fatalf("open state: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close state: %v", err)
		}
	})
	f.db = state.NewSQLite(db, "testproj", rf.s.Opts.Cwd)
	if err := f.db.Bootstrap(context.Background(), f.tasks); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	f.startRun(t, rf.s)
	return f
}

func (f *crashFixture) startRun(t *testing.T, s *Scheduler) {
	t.Helper()
	s.Backend = StateRecorder{Backend: f.db}
	if err := f.db.StartRun(context.Background(), s.Opts.RunID, "auto"); err != nil {
		t.Fatalf("start run: %v", err)
	}
}

// dieDuringVerify runs C-1's agent and abandons the scheduler while v holds
// its work, as a killed orch does: nothing after that point is written.
func (f *crashFixture) dieDuringVerify(t *testing.T, v *blockingVerifier) {
	t.Helper()
	if _, err := f.s.Refill(context.Background()); err != nil {
		t.Fatalf("Refill: %v", err)
	}
	v.waitStarted(t)
	t.Cleanup(func() {
		close(v.release)
		<-f.s.done // its goroutine still uses the test's directories
	})
}

// agentReports makes C-1's agent leave the task in status when it exits.
func (f *crashFixture) agentReports(t *testing.T, status model.Status) {
	t.Helper()
	if status != model.StatusDone {
		return
	}
	f.s.Backend = reportsDone{StateRecorder{Backend: f.db}}
}

// reportsDone is a database in which the agent reports its task done before
// it exits, as task-finish.sh does.
type reportsDone struct{ StateRecorder }

func (r reportsDone) RecordDispatchAndEvent(ctx context.Context, runID string, d Dispatch, sp *Spawned, attempt int) error {
	if err := r.Transition(ctx, d.Req.TaskID, model.StatusDone, "finished"); err != nil {
		return err
	}
	return r.StateRecorder.RecordDispatchAndEvent(ctx, runID, d, sp, attempt)
}

// newRun is a new orch on the same project and database.
func (f *crashFixture) newRun(t *testing.T, runID string, v Verifier) (*Scheduler, *Runner) {
	t.Helper()
	q, err := NewTaskQueue(f.tasks)
	if err != nil {
		t.Fatal(err)
	}
	st, err := (StateRecorder{Backend: f.db}).TaskStatus(context.Background(), "C-1")
	if err != nil {
		t.Fatal(err)
	}
	q.Hydrate(map[string]model.Status{"C-1": st})
	opts := f.s.Opts
	opts.RunID = runID
	s := NewScheduler(q, f.s.Routes, opts)
	s.Worktree = NewWorktreeManager(worktree.NewManager(opts.Cwd, true))
	s.Verifier = v
	f.startRun(t, s)

	r := NewRunner(s)
	r.sleep = func(time.Duration) { time.Sleep(time.Millisecond) }
	r.Dispatches, r.Attempts, r.Statuses = f.db, f.db, StateRecorder{Backend: f.db}
	return s, r
}

// nextRun is newRun, run to its end.
func (f *crashFixture) nextRun(t *testing.T, v Verifier) *Scheduler {
	t.Helper()
	s, r := f.newRun(t, f.runID, v)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if code, err := r.Run(ctx); err != nil || code != 0 {
		t.Fatalf("Run = %d, %v", code, err)
	}
	return s
}

func (f *crashFixture) spend(t *testing.T) []state.Spend {
	t.Helper()
	rows, err := f.db.AllSpend(context.Background(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func (f *crashFixture) attempts(t *testing.T) []state.Attempt {
	t.Helper()
	rows, err := f.db.Attempts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func (f *crashFixture) events(t *testing.T, eventType string) []state.Event {
	t.Helper()
	all, err := f.db.Events(context.Background(), "C-1", 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []state.Event
	for _, e := range all {
		if e.EventType == eventType {
			out = append(out, e)
		}
	}
	return out
}

// TestAnAttemptIsPaidForWhenItsAgentExits (#1006): while its work is still
// being verified the attempt's cost is in the budget's view and the attempt in
// the metrics, and the verdict then completes the same rows instead of adding
// to them.
func TestAnAttemptIsPaidForWhenItsAgentExits(t *testing.T) {
	v := newBlockingVerifier()
	f := newCrashFixture(t, v)
	ctx := context.Background()
	if _, err := f.s.Refill(ctx); err != nil {
		t.Fatalf("Refill: %v", err)
	}
	v.waitStarted(t)

	if got := f.spend(t); len(got) != 1 || got[0].CostUSD != 0.25 || got[0].TokensOut != 20 {
		t.Errorf("spend during the verify = %+v, want the attempt's $0.25", got)
	}
	during := f.attempts(t)
	if len(during) != 1 || during[0].Result != "success" || during[0].Verify != "" {
		t.Errorf("attempts during the verify = %+v, want one that succeeded, not verified yet", during)
	}
	if got := f.events(t, EventSuccess); len(got) != 0 {
		t.Errorf("success events during the verify = %+v, want none before the verdict", got)
	}

	close(v.release)
	if _, err := f.s.DrainWait(ctx, 30*time.Second); err != nil {
		t.Fatalf("DrainWait: %v", err)
	}
	if got := f.spend(t); len(got) != 1 {
		t.Errorf("spend after the verdict = %+v, want the same row", got)
	}
	after := f.attempts(t)
	if len(after) != 1 || len(during) != 1 || after[0].ID != during[0].ID || after[0].Verify != "pass" {
		t.Errorf("attempts after the verdict = %+v, want the same row, verified", after)
	}
	if got := f.events(t, EventSuccess); len(got) != 1 {
		t.Errorf("success events = %+v, want one", got)
	}
	if m := project.ComputeMetrics(after, nil, project.MetricsSources{}); m.Total.Attempts != 1 || m.Total.Verified != 1 {
		t.Errorf("metrics = %+v, want one attempt, verified", m.Total)
	}
}

// TestAStoppedVerifyRewritesTheAttempt (#1006): the operator stops the task
// while it is verified; the attempt recorded at the exit becomes the stopped
// one, not a second one.
func TestAStoppedVerifyRewritesTheAttempt(t *testing.T) {
	v := newBlockingVerifier()
	f := newCrashFixture(t, v)
	ctx := context.Background()
	if _, err := f.s.Refill(ctx); err != nil {
		t.Fatalf("Refill: %v", err)
	}
	v.waitStarted(t)
	for pid := range f.s.inFlight {
		f.s.stopping[pid] = false
	}
	close(v.release)
	if _, err := f.s.DrainWait(ctx, 30*time.Second); err != nil {
		t.Fatalf("DrainWait: %v", err)
	}
	if got := f.attempts(t); len(got) != 1 || got[0].Result != "stopped" || got[0].CostUSD != 0.25 {
		t.Errorf("attempts = %+v, want the one, stopped", got)
	}
	if got := f.spend(t); len(got) != 1 {
		t.Errorf("spend = %+v, want one row", got)
	}
}

// TestWorkLeftByADeadRunIsVerifiedNotRepeated (#1006): the next run verifies
// and publishes what the dead run's agent left. No agent runs again, and the
// attempt that did the work is the one that ends up verified.
func TestWorkLeftByADeadRunIsVerifiedNotRepeated(t *testing.T) {
	for _, status := range []model.Status{model.StatusInProgress, model.StatusDone} {
		t.Run(string(status), func(t *testing.T) {
			v := newBlockingVerifier()
			f := newCrashFixture(t, v)
			f.agentReports(t, status)
			f.dieDuringVerify(t, v)

			next := &scriptedVerifier{answers: []string{""}}
			s := f.nextRun(t, next)
			if st, _ := s.Queue.Status("C-1"); st != model.StatusDone {
				t.Errorf("status = %q, want done", st)
			}
			if got := f.events(t, EventDispatch); len(got) != 1 {
				t.Errorf("dispatches = %+v, want only the dead run's", got)
			}
			if len(next.reqs) != 1 || next.reqs[0].Attempt != 1 || next.reqs[0].Dir == "" || next.reqs[0].SkipReview {
				t.Errorf("verify requests = %+v, want attempt 1's, with its review", next.reqs)
			}
			if files, ok := remoteBranchFiles(t, f.remote, "orch/C-1"); !ok || !strings.Contains(files, "feature.txt") {
				t.Errorf("pushed files = %q, want the agent's work", files)
			}

			if got := f.spend(t); len(got) != 1 || got[0].CostUSD != 0.25 {
				t.Errorf("spend = %+v, want the one paid attempt", got)
			}
			if got := f.attempts(t); len(got) != 1 || got[0].RunID != "run-1" || got[0].Verify != "pass" {
				t.Errorf("attempts = %+v, want run-1's, verified", got)
			}
			if got := f.events(t, EventSuccess); len(got) != 1 || got[0].RunID != "run-1" {
				t.Errorf("success events = %+v, want one, the dead run's", got)
			}
			if got := f.events(t, EventVerifyPassed); len(got) != 1 || got[0].RunID != "run-2" {
				t.Errorf("verify_passed = %+v, want run-2's", got)
			}
			if rows, err := f.db.InFlightDispatches(context.Background()); err != nil || len(rows) != 0 {
				t.Errorf("in-flight rows = %+v, %v; want none", rows, err)
			}
			all, err := f.db.AllEvents(context.Background(), 0)
			if err != nil {
				t.Fatal(err)
			}
			for run, done := range map[string]int{"run-1": 0, "run-2": 1} {
				if r := receipt.Build(all, nil, nil, nil, pricing.Table{}, run); r == nil || len(r.Done) != done {
					t.Errorf("receipt of %s = %+v, want %d done", run, r, done)
				}
			}
		})
	}
}

// TestWorkLeftByADeadRunCanFailItsVerify (#1006): then it goes back to its
// agent in the same worktree, as it would have.
func TestWorkLeftByADeadRunCanFailItsVerify(t *testing.T) {
	v := newBlockingVerifier()
	f := newCrashFixture(t, v)
	f.dieDuringVerify(t, v)

	next := &scriptedVerifier{answers: []string{"`make test` failed", ""}}
	s := f.nextRun(t, next)
	if st, _ := s.Queue.Status("C-1"); st != model.StatusDone {
		t.Errorf("status = %q, want done", st)
	}
	if !slices.Equal(next.attempts, []int{1, 2}) || len(next.dirs) != 2 || next.dirs[0] != next.dirs[1] {
		t.Errorf("verified attempts %v in %v, want 1 and 2 in one worktree", next.attempts, next.dirs)
	}
	if got := f.spend(t); len(got) != 2 {
		t.Errorf("spend = %+v, want one row per agent run", got)
	}
}

// TestWorkThatCannotBeVerifiedIsDispatchedAgain (#1006): the lost attempt
// stays paid for and keeps its outcome, and is not counted as the new one's.
func TestWorkThatCannotBeVerifiedIsDispatchedAgain(t *testing.T) {
	for name, spoil := range map[string]func(t *testing.T, f *crashFixture, wt string){
		"the worktree is gone": func(t *testing.T, f *crashFixture, wt string) {
			gitRun(t, f.s.Opts.Cwd, "worktree", "remove", "--force", wt)
		},
		"its directory was deleted": func(t *testing.T, _ *crashFixture, wt string) {
			if err := os.RemoveAll(wt); err != nil {
				t.Fatal(err)
			}
		},
		"where the work starts is unknown": func(t *testing.T, f *crashFixture, _ string) {
			if err := os.Remove(filepath.Join(f.s.Opts.Cwd, ".git", "worktrees", "C-1", "orch-start")); err != nil {
				t.Fatal(err)
			}
		},
		"the worktree is on another branch": func(t *testing.T, _ *crashFixture, wt string) {
			gitRun(t, wt, "checkout", "-q", "-b", "mine")
		},
		"the branch was reset to unrelated history": func(t *testing.T, _ *crashFixture, wt string) {
			tree := strings.TrimSpace(gitOut(t, wt, "rev-parse", "HEAD^{tree}"))
			gitRun(t, wt, "reset", "-q", "--hard", strings.TrimSpace(gitOut(t, wt, "-c", "user.name=t", "-c", "user.email=t@example.test", "commit-tree", "-m", "x", tree)))
		},
		"what its agent was asked is unknown": func(t *testing.T, f *crashFixture, _ string) {
			if err := os.Remove(filepath.Join(f.s.Opts.Cwd, ".git", "worktrees", "C-1", "orch-definition")); err != nil {
				t.Fatal(err)
			}
		},
		"the task was changed": func(_ *testing.T, f *crashFixture, _ string) { f.tasks[0].Description = "do it another way" },
		"the work was undone": func(t *testing.T, _ *crashFixture, wt string) {
			gitRun(t, wt, "reset", "-q", "--hard", "HEAD~1")
		},
	} {
		for _, status := range []model.Status{model.StatusInProgress, model.StatusDone} {
			t.Run(name+"/"+string(status), func(t *testing.T) {
				v := newBlockingVerifier()
				f := newCrashFixture(t, v)
				f.agentReports(t, status)
				f.dieDuringVerify(t, v)
				spoil(t, f, filepath.Join(f.s.Opts.Cwd+".worktrees", "C-1"))

				s := f.nextRun(t, &scriptedVerifier{answers: []string{""}})
				if st, _ := s.Queue.Status("C-1"); st != model.StatusDone {
					t.Errorf("status = %q, want done", st)
				}
				if got := f.events(t, EventDispatch); len(got) != 2 {
					t.Errorf("dispatches = %+v, want a new one", got)
				}
				if got := f.spend(t); len(got) != 2 {
					t.Errorf("spend = %+v, want the lost attempt's and the new one's", got)
				}
				attempts := f.attempts(t)
				if len(attempts) != 2 || attempts[0].RunID != "run-1" || attempts[0].Result != "success" || attempts[0].Verify != "" ||
					attempts[1].RunID != "run-2" || attempts[1].Verify != "pass" {
					t.Fatalf("attempts = %+v, want run-1's never verified and run-2's verified", attempts)
				}
				success := f.events(t, EventSuccess)
				if len(success) != 2 || success[0].RunID != "run-1" || success[0].TS != attempts[0].FinishedAt ||
					success[0].Extra["recovered"] != true || success[0].Extra["cost_usd"] != 0.25 || success[1].Extra["recovered"] != nil {
					t.Errorf("success events = %+v, want run-1's dated at its agent's exit, then run-2's", success)
				}
				if rows, err := f.db.InFlightDispatches(context.Background()); err != nil || len(rows) != 0 {
					t.Errorf("in-flight rows = %+v, %v; want none", rows, err)
				}
			})
		}
	}
}

// TestAPersonsDecisionBeatsTheLeftWork (#1006): a status changed after the
// agent exited is somebody's: todo is the task done over, and with the others
// nothing runs.
func TestAPersonsDecisionBeatsTheLeftWork(t *testing.T) {
	for status, dispatches := range map[model.Status]int{model.StatusTodo: 2, model.StatusDone: 1, model.StatusBlocked: 1} {
		t.Run(string(status), func(t *testing.T) {
			v := newBlockingVerifier()
			f := newCrashFixture(t, v)
			f.dieDuringVerify(t, v)
			// The database keeps whole seconds, so the change has to be clearly later.
			exit, _ := state.ParseTS(f.attempts(t)[0].FinishedAt)
			time.Sleep(time.Until(exit.Add(statusSlack + 1100*time.Millisecond)))
			ctx := context.Background()
			if err := f.db.Transition(ctx, "C-1", status, state.Note{Author: "me", Body: "decided"}); err != nil {
				t.Fatal(err)
			}
			next := &scriptedVerifier{answers: []string{""}}
			s, r := f.newRun(t, "run-2", next)
			if err := r.reconcile(ctx, "startup"); err != nil {
				t.Fatal(err)
			}
			if st, _ := s.Queue.Status("C-1"); st != status {
				t.Errorf("status = %q, want the person's %q", st, status)
			}
			if _, err := s.Refill(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := s.DrainWait(ctx, 30*time.Second); err != nil {
				t.Fatal(err)
			}
			if got := f.events(t, EventDispatch); len(got) != dispatches {
				t.Errorf("%d dispatches, want %d", len(got), dispatches)
			}
			if got := f.spend(t); len(got) != dispatches {
				t.Errorf("%d spend rows, want one per dispatch", len(got))
			}
			if len(next.reqs) != dispatches-1 {
				t.Errorf("%d verifies, want only a new dispatch's", len(next.reqs))
			}
		})
	}
}

// TestLeftWorkInARunThatDoesNotVerify (#1006): the task starts over, and the
// agent's "done" for the lost work does not outlive it in the database, where
// the next sweep would take it for the task's.
func TestLeftWorkInARunThatDoesNotVerify(t *testing.T) {
	v := newBlockingVerifier()
	f := newCrashFixture(t, v)
	f.agentReports(t, model.StatusDone)
	f.dieDuringVerify(t, v)

	s, r := f.newRun(t, "run-2", nil)
	ctx := context.Background()
	if err := r.reconcile(ctx, "startup"); err != nil {
		t.Fatal(err)
	}
	r.adoptStatuses(ctx)
	if st, _ := s.Queue.Status("C-1"); st != model.StatusTodo {
		t.Errorf("status = %q, want todo", st)
	}
	if rt, err := f.db.Task(ctx, "C-1"); err != nil || rt.Status != model.StatusTodo {
		t.Errorf("status in the database = %q, %v; want todo", rt.Status, err)
	}
}

// TestDyingAgainKeepsTheWork (#1006): the second orch dies in the verify too,
// and the third still finds the work, paid for once.
func TestDyingAgainKeepsTheWork(t *testing.T) {
	v := newBlockingVerifier()
	f := newCrashFixture(t, v)
	f.dieDuringVerify(t, v)

	v2 := newBlockingVerifier()
	s2, r2 := f.newRun(t, "run-2", v2)
	if err := r2.reconcile(context.Background(), "startup"); err != nil {
		t.Fatal(err)
	}
	if n, err := s2.Refill(context.Background()); err != nil || n != 1 {
		t.Fatalf("Refill = %d, %v; want the verify started", n, err)
	}
	v2.waitStarted(t)
	t.Cleanup(func() {
		close(v2.release)
		<-s2.done
	})
	// Neither its own sweep nor a second look at the ready set repeats it.
	if err := r2.reconcile(context.Background(), "tick"); err != nil {
		t.Fatal(err)
	}
	if st, _ := s2.Queue.Status("C-1"); len(s2.unverified) != 0 || st != model.StatusInProgress {
		t.Errorf("after the sweep the task is %q, waiting = %v; want it still being verified", st, s2.unverified)
	}
	if n, err := s2.Refill(context.Background()); err != nil || n != 0 || len(s2.InFlight()) != 1 {
		t.Errorf("a second Refill = %d, %v with %d in flight; want nothing new", n, err, len(s2.InFlight()))
	}

	f.runID = "run-3"
	f.nextRun(t, &scriptedVerifier{answers: []string{""}})
	if d, sp := f.events(t, EventDispatch), f.spend(t); len(d) != 1 || len(sp) != 1 {
		t.Errorf("%d dispatches and %d spend rows, want one of each", len(d), len(sp))
	}
	if got := f.attempts(t); len(got) != 1 || got[0].Verify != "pass" {
		t.Errorf("attempts = %+v, want one, verified", got)
	}
}

// TestLeftWorkWaitsForItsTurn (#1006): while no slot is free the task keeps
// waiting, and the agent's "done" in the database does not finish it.
func TestLeftWorkWaitsForItsTurn(t *testing.T) {
	v := newBlockingVerifier()
	f := newCrashFixture(t, v)
	f.agentReports(t, model.StatusDone)
	f.dieDuringVerify(t, v)

	s, r := f.newRun(t, "run-2", &scriptedVerifier{answers: []string{""}})
	for s.Sems.TryAcquire("claude") {
		continue
	}
	ctx := context.Background()
	if err := r.reconcile(ctx, "startup"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Refill(ctx); err != nil || n != 0 {
		t.Fatalf("Refill = %d, %v; want nothing started without a slot", n, err)
	}
	r.adoptStatuses(ctx)
	if st, _ := s.Queue.Status("C-1"); st != model.StatusTodo {
		t.Errorf("status = %q, want todo until the work is verified", st)
	}
	s.Sems.Release("claude")
	if n, err := s.Refill(ctx); err != nil || n != 1 {
		t.Errorf("Refill = %d, %v; want the verify started", n, err)
	}
	if _, err := s.DrainWait(ctx, 30*time.Second); err != nil {
		t.Fatal(err)
	}
}

// TestAPersonsDecisionWhileTheLeftWorkWaits (#1006): the wait for a slot can be
// long, and a status set in it stands as one set before the run did. Nothing
// of the old work is verified, reviewed or pushed.
func TestAPersonsDecisionWhileTheLeftWorkWaits(t *testing.T) {
	for _, status := range []model.Status{model.StatusTodo, model.StatusDone, model.StatusBlocked} {
		t.Run(string(status), func(t *testing.T) {
			v := newBlockingVerifier()
			f := newCrashFixture(t, v)
			f.dieDuringVerify(t, v)
			ctx := context.Background()
			next := &scriptedVerifier{answers: []string{"the verify fails", ""}}
			s, r := f.newRun(t, "run-2", next)
			for s.Sems.TryAcquire("claude") {
				continue
			}
			if err := r.reconcile(ctx, "startup"); err != nil || len(s.unverified) != 1 {
				t.Fatalf("reconcile = %v, waiting = %v; want the work waiting", err, s.unverified)
			}
			if n, err := s.Refill(ctx); err != nil || n != 0 {
				t.Fatalf("Refill = %d, %v; want nothing without a slot", n, err)
			}
			exit, _ := state.ParseTS(f.attempts(t)[0].FinishedAt)
			time.Sleep(time.Until(exit.Add(statusSlack + 1100*time.Millisecond)))
			if err := f.db.Transition(ctx, "C-1", status, state.Note{Author: "me", Body: "decided"}); err != nil {
				t.Fatal(err)
			}
			s.Sems.Release("claude")
			if n, err := s.Refill(ctx); err != nil || n != 0 || len(next.reqs) != 0 {
				t.Errorf("Refill = %d, %v with %d verifies; want the old work let go", n, err, len(next.reqs))
			}
			if st, _ := s.Queue.Status("C-1"); st != status {
				t.Errorf("status in the queue = %q, want the person's %q", st, status)
			}
			if rt, err := f.db.Task(ctx, "C-1"); err != nil || rt.Status != status {
				t.Errorf("status in the database = %q, %v; want the person's %q", rt.Status, err, status)
			}
			if files, ok := remoteBranchFiles(t, f.remote, "orch/C-1"); ok {
				t.Errorf("the old work was pushed: %q", files)
			}
			if rows, err := f.db.InFlightDispatches(ctx); err != nil || len(rows) != 0 {
				t.Errorf("in-flight rows = %+v, %v; want none", rows, err)
			}
			// todo is the task done over, and the slot it gave back is there.
			n, err := s.Refill(ctx)
			if want := map[model.Status]int{model.StatusTodo: 1}[status]; err != nil || n != want {
				t.Errorf("the next Refill = %d, %v; want %d dispatched", n, err, want)
			}
			if _, err := s.DrainWait(ctx, 30*time.Second); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestWorkThatCannotBeCommittedIsNotLost (#1006): it is neither pushed without
// the file nor deleted by starting over. The task blocks, naming the worktree,
// and once git works there again, starting over keeps the file on a salvage
// branch.
func TestWorkThatCannotBeCommittedIsNotLost(t *testing.T) {
	v := newBlockingVerifier()
	f := newCrashFixture(t, v)
	f.dieDuringVerify(t, v)
	wt := filepath.Join(f.s.Opts.Cwd+".worktrees", "C-1")
	write(t, filepath.Join(wt, "late.txt"), "not committed\n")
	lock := filepath.Join(f.s.Opts.Cwd, ".git", "worktrees", "C-1", "index.lock")
	write(t, lock, "")

	next := &scriptedVerifier{answers: []string{""}}
	s, r := f.newRun(t, "run-2", next)
	ctx := context.Background()
	if code, err := r.Run(ctx); err != nil {
		t.Fatalf("Run = %d, %v", code, err)
	}
	if st, _ := s.Queue.Status("C-1"); st != model.StatusBlocked || len(next.reqs) != 0 {
		t.Errorf("status = %q after %d verifies, want blocked and none", st, len(next.reqs))
	}
	for _, p := range []string{lock, filepath.Join(wt, "late.txt"), filepath.Join(wt, "feature.txt")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("deleted: %v", err)
		}
	}
	if files, ok := remoteBranchFiles(t, f.remote, "orch/C-1"); ok {
		t.Errorf("pushed %q, want nothing", files)
	}
	if got := f.events(t, EventBlock); len(got) != 1 || !strings.Contains(got[0].Extra["reason"].(string), wt) {
		t.Errorf("block events = %+v, want one naming %s", got, wt)
	}

	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Transition(ctx, "C-1", model.StatusTodo, state.Note{Author: "me"}); err != nil {
		t.Fatal(err)
	}
	f.runID = "run-3"
	f.nextRun(t, &scriptedVerifier{answers: []string{""}})
	branch := strings.Trim(gitOut(t, f.s.Opts.Cwd, "branch", "--list", "orch/C-1-salvage-*"), " *+\n")
	if branch == "" || !strings.Contains(gitOut(t, f.s.Opts.Cwd, "show", branch+":late.txt"), "not committed") {
		t.Errorf("salvage branch %q does not hold the file", branch)
	}
}

// TestAVerifyThatKeepsKillingOrchStops (#1006): each takeover may pay for a
// review, so after maxTakeovers the task blocks, with the work kept.
func TestAVerifyThatKeepsKillingOrchStops(t *testing.T) {
	v := newBlockingVerifier()
	f := newCrashFixture(t, v)
	f.dieDuringVerify(t, v)
	ctx := context.Background()
	for i := range maxTakeovers {
		v := newBlockingVerifier()
		s, r := f.newRun(t, "again-"+string(rune('a'+i)), v)
		if err := r.reconcile(ctx, "startup"); err != nil {
			t.Fatal(err)
		}
		if n, err := s.Refill(ctx); err != nil || n != 1 {
			t.Fatalf("takeover %d: Refill = %d, %v; want the verify started", i+1, n, err)
		}
		v.waitStarted(t)
		t.Cleanup(func() {
			close(v.release)
			<-s.done
		})
	}

	next := &scriptedVerifier{answers: []string{""}}
	s, r := f.newRun(t, "last", next)
	if _, err := r.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Queue.Status("C-1"); st != model.StatusBlocked || len(next.reqs) != 0 {
		t.Errorf("status = %q after %d more verifies, want blocked and none", st, len(next.reqs))
	}
	if rt, err := f.db.Task(ctx, "C-1"); err != nil || rt.Status != model.StatusBlocked {
		t.Errorf("status in the database = %q, %v; want blocked", rt.Status, err)
	}
	if got := f.events(t, EventDispatch); len(got) != 1 {
		t.Errorf("%d dispatches, want no new one", len(got))
	}
	if _, err := os.Stat(filepath.Join(f.s.Opts.Cwd+".worktrees", "C-1", "feature.txt")); err != nil {
		t.Errorf("the work is gone: %v", err)
	}
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...) // #nosec G204 -- fixed git subcommands on the test's own repository
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}

// TestDefinitionOf (#1006): only what changes the agent's work starts it over.
func TestDefinitionOf(t *testing.T) {
	base := model.Task{ID: "C-1", Title: "t", Description: "d", SpecRef: "s", Files: []string{"a", "b"}, Dependencies: []string{"x", "y"}}
	for name, tc := range map[string]struct {
		change func(*model.Task)
		same   bool
	}{
		"title":         {func(t *model.Task) { t.Title = "u" }, false},
		"description":   {func(t *model.Task) { t.Description = "u" }, false},
		"spec":          {func(t *model.Task) { t.SpecRef = "u" }, false},
		"files":         {func(t *model.Task) { t.Files = []string{"a"} }, false},
		"dependencies":  {func(t *model.Task) { t.Dependencies = []string{"x"} }, false},
		"moved between": {func(t *model.Task) { t.Files, t.Dependencies = []string{"a", "b", "x"}, []string{"y"} }, false},
		"order":         {func(t *model.Task) { t.Files, t.Dependencies = []string{"b", "a"}, []string{"y", "x"} }, true},
		"bookkeeping": {func(t *model.Task) {
			t.Status, t.Phase, t.EstimateHours, t.Model, t.Reason = model.StatusDone, 9, 3, "codex/x", "r"
			t.Comments = []json.RawMessage{[]byte(`{}`)}
		}, true},
	} {
		changed := base
		tc.change(&changed)
		if same := definitionOf(changed) == definitionOf(base); same != tc.same {
			t.Errorf("%s: same = %v, want %v", name, same, tc.same)
		}
	}
}

// TestLeftWorkARunDoesNotReachIsKept (#1006): a run of other tasks ends
// without touching the worktree, and the next one still finds the work.
func TestLeftWorkARunDoesNotReachIsKept(t *testing.T) {
	v := newBlockingVerifier()
	f := newCrashFixture(t, v)
	f.dieDuringVerify(t, v)
	f.s.Opts.Only = "X-*"
	f.nextRun(t, &scriptedVerifier{answers: []string{""}})

	f.s.Opts.Only, f.runID = "", "run-3"
	f.nextRun(t, &scriptedVerifier{answers: []string{""}})
	if d, p := f.events(t, EventDispatch), f.events(t, EventVerifyPassed); len(d) != 1 || len(p) != 1 || p[0].RunID != "run-3" {
		t.Errorf("dispatches = %+v, verify_passed = %+v; want run-3 to verify the one dispatch's work", d, p)
	}
}

// TestLeftWorkAnotherOrchHas (#1006): with --task-locks several orchs share the
// project. Work one of them is verifying is not another's to take, nor is work
// it finished while the other waited.
func TestLeftWorkAnotherOrchHas(t *testing.T) {
	ctx := context.Background()
	v := newBlockingVerifier()
	f := newCrashFixture(t, v)
	f.dieDuringVerify(t, v)
	f.s.Opts.UseTaskLocks = true
	lock, err := TryAcquireTaskLock(f.s.Opts.StateDir, "C-1")
	if err != nil || lock == nil {
		t.Fatalf("lock = %v, %v", lock, err)
	}

	s, r := f.newRun(t, "run-2", &scriptedVerifier{answers: []string{""}})
	if err := r.reconcile(ctx, "startup"); err != nil {
		t.Fatal(err)
	}
	if rows, err := f.db.InFlightDispatches(ctx); err != nil || len(rows) != 1 || len(s.unverified) != 0 {
		t.Errorf("rows = %+v, %v, taken = %v; want the row left alone", rows, err, s.unverified)
	}

	lock.Release()
	if err := r.reconcile(ctx, "tick"); err != nil || len(s.unverified) != 1 {
		t.Fatalf("taken = %v, %v; want the work once nobody holds it", s.unverified, err)
	}
	// The other orch gets there first and finishes.
	if err := f.db.Transition(ctx, "C-1", model.StatusDone, state.Note{Author: "orch"}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.ClearDispatch(ctx, "run-1", "C-1"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Refill(ctx); err != nil || n != 0 {
		t.Errorf("Refill = %d, %v; want nothing started", n, err)
	}
	if st, _ := s.Queue.Status("C-1"); st != model.StatusDone {
		t.Errorf("status = %q, want the other orch's done", st)
	}
}

// TestExitedDispatchLeadsToTheSameSpendRow (#1006): the row is told from a
// duplicate by its cost and duration, so both have to survive the database.
func TestExitedDispatchLeadsToTheSameSpendRow(t *testing.T) {
	b := openBackend(t)
	ctx := context.Background()
	start := time.Date(2026, 12, 8, 11, 0, 0, 123456789, time.UTC)
	for i, d := range []time.Duration{1, 999999999, 1001000000, 8582747781260, 61234567891, 7*time.Hour + 333333333, 3*time.Minute + 1} {
		disp := recordDispatch("B-020")
		out := Outcome{Result: providers.Result{Success: true, CostUSD: 0.1 + float64(i)/3}, StartedAt: start.Add(time.Duration(i) * 24 * time.Hour), Duration: d}
		if err := RecordExit(ctx, b, "run-1", disp, out, i+1); err != nil {
			t.Fatal(err)
		}
		rows, err := b.Attempts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		d2, out2 := exitedDispatch(state.Dispatch{}, rows[len(rows)-1], model.RouteEntry{})
		if err := RecordExit(ctx, b, "run-1", d2, out2, i+1); err != nil {
			t.Fatal(err)
		}
		spend, err := b.AllSpend(ctx, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		if rows, err = b.Attempts(ctx); err != nil || len(spend) != i+1 || len(rows) != i+1 {
			t.Fatalf("after %v: %d spend rows and %d attempts (%v), want %d of each", d, len(spend), len(rows), err, i+1)
		}
	}
}

// TestExitOfTellsAttemptsApart: a CI retry starts again at attempt 1 in the
// same run, so an earlier attempt 1 is not the exit of the one running now.
func TestExitOfTellsAttemptsApart(t *testing.T) {
	row := state.Dispatch{RunID: "r", TaskID: "A", Attempt: 1, StartedAt: "2026-12-08T11:00:00Z"}
	at := func(run string, attempt int, finished string) state.Attempt {
		return state.Attempt{RunID: run, TaskID: "A", Attempt: attempt, FinishedAt: finished}
	}
	for name, tc := range map[string]struct {
		attempts []state.Attempt
		found    bool
	}{
		"finished":            {[]state.Attempt{at("r", 1, "2026-12-08T11:05:00Z")}, true},
		"an earlier retry's":  {[]state.Attempt{at("r", 1, "2026-12-08T10:05:00Z")}, false},
		"another run's":       {[]state.Attempt{at("q", 1, "2026-12-08T11:05:00Z")}, false},
		"another number's":    {[]state.Attempt{at("r", 2, "2026-12-08T11:05:00Z")}, false},
		"the older was first": {[]state.Attempt{at("r", 1, "2026-12-08T10:05:00Z"), at("r", 1, "2026-12-08T11:05:00Z")}, true},
	} {
		a, ok, err := exitOf(context.Background(), stubAttempts(tc.attempts), row)
		if err != nil || ok != tc.found || (ok && a.FinishedAt != "2026-12-08T11:05:00Z") {
			t.Errorf("%s: exitOf = %+v, %v, %v; want found %v", name, a, ok, err, tc.found)
		}
	}
}

type stubAttempts []state.Attempt

func (s stubAttempts) Attempts(context.Context) ([]state.Attempt, error) { return s, nil }
func (s stubAttempts) Task(context.Context, string) (state.TaskRuntime, error) {
	return state.TaskRuntime{}, nil
}
func (s stubAttempts) AppendEvent(context.Context, string, state.Event) error { return nil }
