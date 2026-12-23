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

// crashFixture is verifyFixture over a real database, for what one orch
// leaves there and the next one finds.
type crashFixture struct {
	*reapFixture
	db    *state.SQLite
	tasks []model.Task
}

func newCrashFixture(t *testing.T, v Verifier) *crashFixture {
	t.Helper()
	rf, _ := verifyFixture(t, v, 2)
	f := &crashFixture{reapFixture: rf, tasks: []model.Task{task("C-1", 1, "claude/opus")}}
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

// nextRun is a new orch on the same project and database, run to its end.
func (f *crashFixture) nextRun(t *testing.T, v Verifier) *Scheduler {
	t.Helper()
	ctx := context.Background()
	q, err := NewTaskQueue(f.tasks)
	if err != nil {
		t.Fatal(err)
	}
	st, err := (StateRecorder{Backend: f.db}).TaskStatus(ctx, "C-1")
	if err != nil {
		t.Fatal(err)
	}
	q.Hydrate(map[string]model.Status{"C-1": st})
	opts := f.s.Opts
	opts.RunID = "run-2"
	s := NewScheduler(q, f.s.Routes, opts)
	s.Worktree = NewWorktreeManager(worktree.NewManager(opts.Cwd, true))
	s.Verifier = v
	f.startRun(t, s)

	r := NewRunner(s)
	r.sleep = func(time.Duration) { time.Sleep(time.Millisecond) }
	r.Dispatches, r.Attempts, r.Statuses = f.db, f.db, StateRecorder{Backend: f.db}
	runCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if code, err := r.Run(runCtx); err != nil || code != 0 {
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
	if m := project.ComputeMetrics(after, nil); m.Total.Attempts != 1 || m.Total.Verified != 1 {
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

// TestAnAttemptSurvivesOrchDyingInItsVerify (#1006): the next run finds the
// attempt's spend, keeps its outcome, and does not count it as the new one's.
func TestAnAttemptSurvivesOrchDyingInItsVerify(t *testing.T) {
	v := newBlockingVerifier()
	f := newCrashFixture(t, v)
	f.dieDuringVerify(t, v)

	s := f.nextRun(t, &scriptedVerifier{answers: []string{""}})
	if st, _ := s.Queue.Status("C-1"); st != model.StatusDone {
		t.Errorf("status = %q, want done", st)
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

func (s stubAttempts) Attempts(context.Context) ([]state.Attempt, error)      { return s, nil }
func (s stubAttempts) AppendEvent(context.Context, string, state.Event) error { return nil }
