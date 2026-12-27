package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/budget"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/vcs"
)

// newRunnerFixture builds a runner over a reap fixture, with the clock and
// the signal channel under the test's control so nothing waits on real time.
type runnerFixture struct {
	*reapFixture
	r       *Runner
	signals chan os.Signal
	// slept records every sleep the loop asked for, so the budget pause can
	// be asserted without spending it.
	slept []time.Duration
	mu    sync.Mutex
	now   time.Time
	// cancel ends the context of the run that run started, and logs is what
	// that run logged.
	cancel context.CancelFunc
	logs   bytes.Buffer
}

func newRunnerFixture(t *testing.T, tasks []model.Task, responses map[string]fakeResponse, opts SchedulerOptions) *runnerFixture {
	t.Helper()
	rf := newReapFixture(t, tasks, responses, opts)

	f := &runnerFixture{
		reapFixture: rf,
		signals:     make(chan os.Signal, 4),
		now:         time.Date(2026, 9, 12, 12, 0, 0, 0, time.UTC),
	}
	f.r = NewRunner(rf.s)
	f.r.Signals = f.signals
	f.r.now = func() time.Time {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.now
	}
	f.r.sleep = func(d time.Duration) {
		f.mu.Lock()
		f.slept = append(f.slept, d)
		f.now = f.now.Add(d)
		f.mu.Unlock()
	}
	rf.s.now = f.r.now
	return f
}

func (f *runnerFixture) sleeps() []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]time.Duration(nil), f.slept...)
}

// runWithin runs the loop and fails if it does not finish in time, so a
// hanging loop is a failure rather than a stuck suite.
func (f *runnerFixture) runWithin(t *testing.T, d time.Duration) int {
	t.Helper()
	type result struct {
		code int
		err  error
	}
	done := make(chan result, 1)
	go func() {
		code, err := f.r.Run(context.Background())
		done <- result{code, err}
	}()

	select {
	case got := <-done:
		if got.err != nil {
			t.Fatalf("Run: %v", got.err)
		}
		f.endedOnce(t)
		return got.code
	case <-time.After(d):
		t.Fatal("the run loop did not finish")
		return -1
	}
}

// ---- Termination ---------------------------------------------------------

func TestRunLoopFinishesTheWork(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus"), task("C-2", 1, "claude/opus", "C-1")},
		map[string]fakeResponse{"C-1": okResponse(), "C-2": okResponse()},
		SchedulerOptions{})

	if code := f.runWithin(t, 30*time.Second); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}

	for _, id := range []string{"C-1", "C-2"} {
		if got, _ := f.s.Queue.Status(id); got != model.StatusDone {
			t.Errorf("%s = %q, want done", id, got)
		}
	}
	// C-2 depended on C-1, so the loop had to come back round for it — that
	// is the whole point of looping rather than dispatching once.
	if f.s.Dispatched() != 2 {
		t.Errorf("dispatched = %d, want 2", f.s.Dispatched())
	}
}

func TestRunLoopExitsWithNothingToDo(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{{ID: "C-1", Phase: 1, Title: "t", Model: "claude/opus", Status: model.StatusDone}},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{})

	if code := f.runWithin(t, 10*time.Second); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if f.s.Dispatched() != 0 {
		t.Errorf("dispatched %d with nothing to do", f.s.Dispatched())
	}
}

// TestRunLoopWaitsOnPendingCI: #239. With every task either dispatched and
// under review or waiting on those, the loop used to see nothing running and
// nothing ready and exit, taking the CI poller with it: the PRs were never
// finished and their dependents never dispatched. A PR waiting on CI is work.
func TestRunLoopWaitsOnPendingCI(t *testing.T) {
	url := "https://github.com/o/r/pull/1"
	f := newRunnerFixture(t,
		[]model.Task{
			{ID: "C-1", Phase: 1, Title: "t", Model: "claude/opus", Status: model.StatusInProgress, EstimateHours: 1},
			{ID: "C-2", Phase: 1, Title: "t", Model: "claude/opus", Status: model.StatusTodo, EstimateHours: 1, Dependencies: []string{"C-1"}},
		},
		map[string]fakeResponse{"C-2": okResponse()},
		SchedulerOptions{})
	v := &fakeVCS{status: map[string]vcs.CIState{url: vcs.CIPending}}
	ci := &fakeCIBackend{rows: []state.TaskRuntime{pendingRow("C-1", url, 0)}, counters: map[string]int{}}
	f.r.CI = &CIPoller{Provider: v, Backend: ci, PollInterval: time.Second}

	// CI goes green a minute into the run, by the loop's own clock.
	sleep := f.r.sleep
	start := f.r.now()
	f.r.sleep = func(d time.Duration) {
		sleep(d)
		if f.r.now().Sub(start) > time.Minute {
			v.mu.Lock()
			v.status[url] = vcs.CISuccess
			v.mu.Unlock()
		}
	}

	if code := f.runWithin(t, 30*time.Second); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusDone {
		t.Errorf("C-1 = %q, want done: the run exited before its CI resolved", got)
	}
	if got, _ := f.s.Queue.Status("C-2"); got != model.StatusDone {
		t.Errorf("C-2 = %q, want done: its dependency's CI passed during the run", got)
	}
}

// TestRunLoopStopsWhenEverythingIsBlocked: a task that fails past its
// attempts blocks, and the loop ends rather than spinning on a ready set that
// will never refill.
func TestRunLoopStopsWhenEverythingIsBlocked(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": failResponse("authentication_error: bad key")},
		SchedulerOptions{})

	if code := f.runWithin(t, 30*time.Second); code != 0 {
		t.Errorf("exit code = %d, want 0 — a blocked task is a finished run, not a crash", code)
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusBlocked {
		t.Errorf("status = %q, want blocked", got)
	}
}

// TestRunLoopAdoptsStatusesChangedOutsideIt pins #255 and the exit in #276.
// This run holds C-1 as blocked while the database has it done: a failed
// bookkeeping write, or a person fixing it by hand. With nothing else ready
// the loop used to exit and leave C-2, whose dependency is done, undispatched.
func TestRunLoopAdoptsStatusesChangedOutsideIt(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{
			{ID: "C-1", Phase: 1, Title: "t", Model: "claude/opus", Status: model.StatusBlocked, EstimateHours: 1},
			task("C-2", 1, "claude/opus", "C-1"),
		},
		map[string]fakeResponse{"C-2": okResponse()},
		SchedulerOptions{})
	f.r.Statuses = statusMap{"C-1": model.StatusDone}

	if code := f.runWithin(t, 30*time.Second); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if got, _ := f.s.Queue.Status("C-2"); got != model.StatusDone {
		t.Errorf("C-2 = %q, want done: its dependency is done in the database", got)
	}
}

// TestALiveRunTakesAnUnblockedTask: what the desktop's "Back in the queue"
// promises after a person unblocks a task the run holds as blocked.
func TestALiveRunTakesAnUnblockedTask(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{{ID: "C-1", Phase: 1, Title: "t", Model: "claude/opus", Status: model.StatusBlocked, EstimateHours: 1}},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{})
	f.r.Statuses = &unblockedOnce{}

	if code := f.runWithin(t, 30*time.Second); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusDone {
		t.Errorf("C-1 = %q, want done: unblocked, it is dispatched", got)
	}
}

// unblockedOnce answers todo, a person's unblock, then nothing: the run's own
// writes are not in this database.
type unblockedOnce struct{ told bool }

func (u *unblockedOnce) TaskStatus(context.Context, string) (model.Status, error) {
	if u.told {
		return "", state.ErrTaskNotFound
	}
	u.told = true
	return model.StatusTodo, nil
}

// TestAdoptingStatusesSkipsTasksUnderReview: a task waiting on its PR's CI is
// done in the database (the agent said so) but not accepted yet. Adopting
// that would release its dependents onto unreviewed work (#230).
func TestAdoptingStatusesSkipsTasksUnderReview(t *testing.T) {
	url := "https://github.com/o/r/pull/1"
	f := newRunnerFixture(t,
		[]model.Task{{ID: "C-1", Phase: 1, Title: "t", Model: "claude/opus", Status: model.StatusInProgress, EstimateHours: 1}},
		nil, SchedulerOptions{})
	f.r.Statuses = statusMap{"C-1": model.StatusDone}
	f.r.CI = &CIPoller{
		Provider: &fakeVCS{status: map[string]vcs.CIState{url: vcs.CIPending}},
		Backend:  &fakeCIBackend{rows: []state.TaskRuntime{pendingRow("C-1", url, 0)}, counters: map[string]int{}},
	}

	if n := f.r.adoptStatuses(context.Background()); n != 0 {
		t.Errorf("adopted %d statuses, want 0", n)
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusInProgress {
		t.Errorf("C-1 = %q, want in-progress until its CI passes", got)
	}
}

// statusMap is a StatusReader over a fixed map; a task not in it is unknown.
type statusMap map[string]model.Status

func (m statusMap) TaskStatus(_ context.Context, id string) (model.Status, error) {
	st, ok := m[id]
	if !ok {
		return "", state.ErrTaskNotFound
	}
	return st, nil
}

// TestRunLoopWaitsOutARetry: the loop must not decide the work is done while
// a retry is sitting in the queue on a backoff.
func TestRunLoopWaitsOutARetry(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": failResponse("503 service unavailable")},
		SchedulerOptions{})

	// Both attempts fail, so the run ends with the task blocked — but it
	// must have taken two dispatches to get there.
	if code := f.runWithin(t, 30*time.Second); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if f.s.Dispatched() != 2 {
		t.Errorf("dispatched = %d, want 2 (the first attempt and its retry)", f.s.Dispatched())
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusBlocked {
		t.Errorf("status = %q, want blocked after the last attempt", got)
	}
}

// ---- Signals -------------------------------------------------------------

// TestSignalDrainsAndExits130: a signal stops new dispatches, lets what is
// running finish, and exits with the shell's interrupted code.
func TestSignalDrainsAndExits130(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus"), task("C-2", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse(), "C-2": okResponse()},
		SchedulerOptions{GlobalMax: 1, PerProvider: map[string]int{"claude": 1}})

	f.signals <- syscall.SIGINT

	if code := f.runWithin(t, 30*time.Second); code != ExitInterrupted {
		t.Errorf("exit code = %d, want %d", code, ExitInterrupted)
	}
	if !f.s.Draining() {
		t.Error("the scheduler should be draining after a signal")
	}
	if len(f.s.InFlight()) != 0 {
		t.Errorf("%d children left running after the drain", len(f.s.InFlight()))
	}
	// The signal arrived before anything was dispatched, so nothing should
	// have started: draining means no NEW work.
	if f.s.Dispatched() != 0 {
		t.Errorf("dispatched %d after the drain began", f.s.Dispatched())
	}
}

func TestSigtermDrainsLikeSigint(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{})

	f.signals <- syscall.SIGTERM

	if code := f.runWithin(t, 30*time.Second); code != ExitInterrupted {
		t.Errorf("exit code = %d, want %d — kill <pid> behaves like Ctrl-C", code, ExitInterrupted)
	}
}

// TestSecondSignalKillsTheGroups: the first signal is polite, the second is
// not. A child ignoring SIGTERM must still die.
func TestSecondSignalKillsTheGroups(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": {out: "never printed", exitCode: "0"}},
		SchedulerOptions{})
	// Dispatch first, so there is something in flight to kill.
	if _, err := f.s.Refill(context.Background()); err != nil {
		t.Fatalf("Refill: %v", err)
	}
	if len(f.s.InFlight()) != 1 {
		t.Fatalf("nothing in flight to interrupt")
	}

	f.signals <- syscall.SIGINT
	f.signals <- syscall.SIGINT

	if code := f.runWithin(t, 30*time.Second); code != ExitInterrupted {
		t.Errorf("exit code = %d, want %d", code, ExitInterrupted)
	}
	if len(f.s.InFlight()) != 0 {
		t.Errorf("%d children survived two signals", len(f.s.InFlight()))
	}
}

// TestCancelledContextDrains: a cancelled context behaves like a signal —
// stop dispatching, let what is running finish.
func TestCancelledContextDrains(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	code, err := f.r.Run(ctx)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if code != ExitInterrupted {
		t.Errorf("exit code = %d, want %d", code, ExitInterrupted)
	}
}

// ---- The budget window ---------------------------------------------------

type stubWindow struct {
	capped    bool
	cappedErr error
	resetAt   time.Time
	resetErr  error
	// allCappedCalls and resetCalls prove the ordering.
	allCappedCalls int
	resetCalls     int
	mu             sync.Mutex
}

func (w *stubWindow) AllCapped(context.Context) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.allCappedCalls++
	return w.capped, w.cappedErr
}

func (w *stubWindow) EarliestReset(context.Context) (time.Time, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.resetCalls++
	return w.resetAt, w.resetErr
}

func (w *stubWindow) setCapped(capped bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.capped = capped
}

func (w *stubWindow) setErr(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.cappedErr = err
}

func (w *stubWindow) moveReset(d time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.resetAt = w.resetAt.Add(d)
}

func (w *stubWindow) counts() (allCapped, reset int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.allCappedCalls, w.resetCalls
}

// TestEarliestResetIsNeverConsultedWithoutAllCapped is the trap in
// budget.EarliestReset: it answers with the soonest reset among the providers
// that are BLOCKED, not with a promise that they all are. Sleeping on it
// without checking AllCapped would park a run that still had a free provider.
//
// The retry waiting out its backoff is the work the window is asked about.
func TestEarliestResetIsNeverConsultedWithoutAllCapped(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": failResponse("503 service unavailable")},
		SchedulerOptions{})

	w := &stubWindow{capped: false, resetAt: f.now.Add(time.Hour)}
	f.r.Budget = w

	if code := f.runWithin(t, 30*time.Second); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}

	allCapped, reset := w.counts()
	if allCapped == 0 {
		t.Error("AllCapped was never consulted")
	}
	if reset != 0 {
		t.Errorf("EarliestReset was consulted %d times while providers were free", reset)
	}
	for _, d := range f.sleeps() {
		if d >= time.Second {
			t.Errorf("the loop slept %v with a free provider", d)
		}
	}
}

// TestSleepsUntilTheWindowResets, in chunks, so a signal still lands.
func TestSleepsUntilTheWindowResets(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{})

	w := &stubWindow{capped: true, resetAt: f.now.Add(2 * time.Minute)}
	f.r.Budget = w
	// The task waits for the same window, or there would be nothing to sleep
	// for.
	held := &stubBudget{decision: budget.Decision{Reason: "claude over threshold", ResetAt: w.resetAt}}
	f.s.Budget = held

	// Uncap once the loop has actually parked twice, so the run can end.
	// Counting only the long sleeps matters: the loop also sleeps a 200ms
	// tick between passes, and counting those would uncap the window before
	// a single budget pause had happened — which is what this test is for.
	sleep := f.r.sleep
	f.r.sleep = func(d time.Duration) {
		sleep(d)
		if countLongSleeps(f.sleeps()) >= 2 {
			w.setCapped(false)
			held.decision.OK = true
		}
	}

	if code := f.runWithin(t, 30*time.Second); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}

	long := longSleeps(f.sleeps())
	if len(long) == 0 {
		t.Fatal("the loop never parked while every provider was capped")
	}
	for _, d := range long {
		if d > budgetSleepChunk {
			t.Errorf("slept %v in one go, over the %v chunk — a signal would not land", d, budgetSleepChunk)
		}
	}

	// The pause is recorded against "-", because it is the run's and not any
	// one task's.
	found := false
	f.backend.mu.Lock()
	for _, e := range f.backend.events {
		if e.eventType == EventBudgetPause && e.taskID == "-" {
			found = true
		}
	}
	f.backend.mu.Unlock()
	if !found {
		t.Error("no budget_pause event was recorded")
	}
}

// TestBudgetWindowFailureDoesNotStopTheRun: the same fail-open the
// per-dispatch gate takes. A window that cannot be read is not a reason to
// stop dispatching.
//
// The task waits for its budget meanwhile, or the run would end before it
// read the window at all.
func TestBudgetWindowFailureDoesNotStopTheRun(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{})
	// Whatever comes with the error is not an answer.
	w := &stubWindow{capped: true, resetAt: f.now.Add(time.Hour), cappedErr: errors.New("database is locked")}
	f.r.Budget = w
	free := f.hold()

	code, err := f.run(t, func(elapsed time.Duration) {
		if elapsed >= time.Minute {
			free()
		}
	})
	if code != 0 || err != nil {
		t.Errorf("Run = %d, %v; want 0", code, err)
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusDone {
		t.Errorf("status = %q — an unreadable budget window stopped the work", got)
	}
	if n, _ := w.counts(); n == 0 {
		t.Error("the window was never read, so this proves nothing")
	}
	f.noSleepOverATick(t)
	f.wantRunEvents(t, EventSprintDone, endedFinished)
}

// TestCappedWithNoResetDoesNotSleepForever: with no reset to wait for, the
// loop ticks on until the task's budget frees, and records no pause.
func TestCappedWithNoResetDoesNotSleepForever(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{})
	w := &stubWindow{capped: true} // zero reset time
	f.r.Budget = w
	free := f.hold()

	code, err := f.run(t, func(elapsed time.Duration) {
		if elapsed >= time.Minute {
			free()
		}
	})
	if code != 0 || err != nil {
		t.Errorf("Run = %d, %v; want 0", code, err)
	}
	if _, n := w.counts(); n == 0 {
		t.Error("the reset was never read, so this proves nothing")
	}
	f.noSleepOverATick(t)
	f.wantRunEvents(t, EventSprintDone, endedFinished)
}

// ---- How a run ends, and its waits (F26.1.T2) ----------------------------

// idleLimit is how long a run may go with nothing running, on the test's
// clock, before run gives up on it.
const idleLimit = 6 * time.Hour

// run walks the loop to its end on the test's clock, keeping its log. at, when
// not nil, runs after every sleep with the time the run has taken. A loop
// that would idle forever is cancelled and fails the test, instead of
// spinning.
func (f *runnerFixture) run(t *testing.T, at func(elapsed time.Duration)) (int, error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.cancel = cancel
	f.s.Log = slog.New(slog.NewTextHandler(&f.logs, nil))
	sleep, start, idle := f.r.sleep, f.r.now(), time.Duration(0)
	f.r.sleep = func(d time.Duration) {
		sleep(d)
		if at != nil {
			at(f.r.now().Sub(start))
		}
		// A child runs in real time while the clock leaps: not idling.
		if len(f.s.InFlight()) > 0 {
			return
		}
		if idle += d; idle > idleLimit && ctx.Err() == nil {
			t.Errorf("the run idled for %v without ending", idleLimit)
			cancel()
		}
	}
	return f.r.Run(ctx)
}

// hold keeps every task waiting for its provider's budget, until free.
func (f *runnerFixture) hold() (free func()) {
	held := &stubBudget{decision: budget.Decision{Reason: "claude over threshold"}}
	f.s.Budget = held
	return func() { held.decision.OK = true }
}

// wantRunEvents compares the events that belong to the run rather than to one
// of its tasks, in order, each as `type task/backend extra`, and that the run
// ended once.
func (f *runnerFixture) wantRunEvents(t *testing.T, want ...string) {
	t.Helper()
	f.endedOnce(t)
	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	var got []string
	for _, e := range f.backend.events {
		switch {
		case e.eventType == EventSprintDone:
			got = append(got, e.eventType) // its counts have tests of their own
		case e.taskID == "" || e.taskID == "-":
			got = append(got, fmt.Sprintf("%s %s/%s %v", e.eventType, e.taskID, e.backend, e.extra))
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("the run's events =\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// endedOnce fails unless the run wrote exactly one run_ended, as its last
// event. runWithin asks it of every run, whatever the test is about.
func (f *runnerFixture) endedOnce(t *testing.T) {
	t.Helper()
	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	var got []string
	ended := 0
	for _, e := range f.backend.events {
		got = append(got, e.eventType)
		if e.eventType == EventRunEnded {
			ended++
		}
	}
	if ended != 1 || got[len(got)-1] != EventRunEnded {
		t.Errorf("events = %v, want exactly one run_ended, the last", got)
	}
}

// The run_ended of a run whose queue emptied, as wantRunEvents spells it.
const endedFinished = "run_ended / map[detail: reason:finished]"

// noSleepOverATick fails when the loop parked.
func (f *runnerFixture) noSleepOverATick(t *testing.T) {
	t.Helper()
	for _, d := range f.sleeps() {
		if d > tickInterval {
			t.Fatalf("the loop slept %v with nothing waiting for a provider", d)
		}
	}
}

// pickyBackend records as fakeBackend does, but refuses an event the way a
// database does: with err, or when the context is over.
type pickyBackend struct {
	*fakeBackend
	err error
}

func (b pickyBackend) AppendEngineEvent(ctx context.Context, runID, eventType, taskID, backend string, extra map[string]any) error {
	if b.err != nil {
		return b.err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return b.fakeBackend.AppendEngineEvent(ctx, runID, eventType, taskID, backend, extra)
}

// TestATaskHeldByTheBudgetIsWorkLeft is what lets the loop ask whether the
// run is over before it waits for a provider: a task only the budget holds is
// neither finished work nor a stuck run, and one that can never go does not
// make it one.
func TestATaskHeldByTheBudgetIsWorkLeft(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus"), task("Z-1", 1, "nowhere/model")},
		nil, SchedulerOptions{})
	f.hold()
	ctx := context.Background()
	if n, err := f.s.Refill(ctx); n != 0 || err != nil {
		t.Fatalf("Refill = %d, %v; want nothing dispatched", n, err)
	}
	if f.r.workIsDone(ctx) {
		t.Error("the work is done with a task waiting for its provider's budget")
	}
	if stuck := f.r.permanentlyStuck(context.Background()); len(stuck) != 0 {
		t.Errorf("stuck = %v while C-1 only waits for the budget", stuck)
	}
}

// TestAFinishedRunEndsWithEveryProviderCapped (D1): the last task spends the
// last of the budget, and the run used to sleep until the window reset, with
// nothing left to do in it. The window is not even read.
func TestAFinishedRunEndsWithEveryProviderCapped(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{})
	w := &stubWindow{capped: true, resetAt: f.now.Add(24 * time.Hour)}
	f.r.Budget = w

	if code, err := f.run(t, nil); code != 0 || err != nil {
		t.Errorf("Run = %d, %v; want 0", code, err)
	}
	f.noSleepOverATick(t)
	if n, _ := w.counts(); n != 0 {
		t.Errorf("the budget window was read %d times with no work waiting for it", n)
	}
	f.wantRunEvents(t, EventSprintDone, endedFinished)
}

// TestACappedRunStillAdoptsStatuses: a run out of work takes the database's
// statuses before it gives up, capped or not, and what that makes ready is
// waited for.
func TestACappedRunStillAdoptsStatuses(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{
			{ID: "C-1", Phase: 1, Title: "t", Model: "claude/opus", Status: model.StatusBlocked, EstimateHours: 1},
			task("C-2", 1, "claude/opus", "C-1"),
		},
		map[string]fakeResponse{"C-2": okResponse()},
		SchedulerOptions{})
	f.r.Statuses = statusMap{"C-1": model.StatusDone}
	w := &stubWindow{capped: true, resetAt: f.now.Add(24 * time.Hour)}
	f.r.Budget = w
	free := f.hold()

	code, err := f.run(t, func(elapsed time.Duration) {
		// Only once C-2 waits for the budget, which takes C-1's new status.
		if elapsed >= time.Minute && slices.Contains(f.backend.eventTypes("C-2"), EventBudgetSkip) {
			w.setCapped(false)
			free()
		}
	})
	if code != 0 || err != nil {
		t.Errorf("Run = %d, %v; want 0", code, err)
	}
	if got, _ := f.s.Queue.Status("C-2"); got != model.StatusDone {
		t.Errorf("C-2 = %q, want done: its dependency is done in the database", got)
	}
	f.wantRunEvents(t,
		"budget_pause -/all map[reset_at:2026-09-13T12:00:00Z wait_seconds:86400]",
		"budget_resumed -/all map[waited_s:60]",
		EventSprintDone, endedFinished)
}

// TestACappedSemiRunOffersDeferredTasksOnceMore: the second offer comes
// before the run gives up, capped or not, and there is only one.
func TestACappedSemiRunOffersDeferredTasksOnceMore(t *testing.T) {
	for _, tt := range []struct {
		name   string
		answer Decision // to the second offer
		want   model.Status
	}{
		{"taken", DecisionDispatch, model.StatusDone},
		{"deferred again", DecisionDefer, model.StatusTodo},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newRunnerFixture(t,
				[]model.Task{task("C-1", 1, "claude/opus")},
				map[string]fakeResponse{"C-1": okResponse()},
				SchedulerOptions{Mode: ModeSemi})
			f.s.Routes["claude/opus"] = route(model.BackendClaude, "opus", true) // critical: the gate is asked
			asked := 0
			f.s.Gate = gateFunc(func(model.Task, string) Decision {
				if asked++; asked == 1 {
					return DecisionDefer
				}
				return tt.answer
			})
			f.r.Budget = &stubWindow{capped: true, resetAt: f.now.Add(24 * time.Hour)}

			if code, err := f.run(t, nil); code != 0 || err != nil {
				t.Errorf("Run = %d, %v; want 0", code, err)
			}
			if asked != 2 {
				t.Errorf("the gate was asked %d times, want 2", asked)
			}
			if got, _ := f.s.Queue.Status("C-1"); got != tt.want {
				t.Errorf("C-1 = %q, want %q", got, tt.want)
			}
			f.noSleepOverATick(t)
			f.wantRunEvents(t, EventSprintDone, endedFinished)
		})
	}
}

const cappedLine = "every provider is capped; waiting for the window to reset"

// TestALongWaitIsTwoEvents (D7): a wait used to write one event per sleep
// chunk, and hid the history of the project's tasks. The reset estimate moves
// on every read here, always ahead, which is not news.
func TestALongWaitIsTwoEvents(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{})
	w := &stubWindow{capped: true, resetAt: f.now.Add(10 * time.Minute)}
	f.r.Budget = w
	free := f.hold()

	code, err := f.run(t, func(elapsed time.Duration) {
		w.moveReset(time.Second)
		if elapsed == 5*time.Minute {
			w.setErr(errors.New("database is locked")) // says nothing about the wait
		} else {
			w.setErr(nil)
		}
		if elapsed >= 9*time.Minute {
			w.setCapped(false)
			free()
		}
	})
	if code != 0 || err != nil {
		t.Errorf("Run = %d, %v; want 0", code, err)
	}
	if n := countLongSleeps(f.sleeps()); n < 18 {
		t.Errorf("the wait took %d chunks, want it in chunks of %v", n, budgetSleepChunk)
	}
	f.wantRunEvents(t,
		"budget_pause -/all map[reset_at:2026-09-12T12:10:00Z wait_seconds:600]",
		"budget_resumed -/all map[waited_s:540]",
		EventSprintDone, endedFinished)
	if n := strings.Count(f.logs.String(), cappedLine); n != 1 {
		t.Errorf("the wait was logged %d times, want 1", n)
	}
	if want := `level=INFO msg="` + cappedLine + `" sleeping=30s resets_at=2026-09-12T12:10:00Z` + "\n"; !strings.Contains(f.logs.String(), want) {
		t.Errorf("log =\n%s\nwant the line %s", f.logs.String(), want)
	}
}

// TestASecondPauseWhenTheResetPassesForALaterOne: the time a wait gave is
// only wrong once it has passed with another still ahead. Until the provider
// names one, the loop asks every second and writes nothing.
func TestASecondPauseWhenTheResetPassesForALaterOne(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{})
	w := &stubWindow{capped: true, resetAt: f.now.Add(time.Minute)}
	f.r.Budget = w
	free := f.hold()

	code, err := f.run(t, func(elapsed time.Duration) {
		switch elapsed {
		case 70 * time.Second: // ten reads past the first reset
			w.moveReset(4 * time.Minute)
		case 5 * time.Minute:
			w.setCapped(false)
			free()
		}
	})
	if code != 0 || err != nil {
		t.Errorf("Run = %d, %v; want 0", code, err)
	}
	f.wantRunEvents(t,
		"budget_pause -/all map[reset_at:2026-09-12T12:01:00Z wait_seconds:60]",
		"budget_pause -/all map[reset_at:2026-09-12T12:05:00Z wait_seconds:230]",
		"budget_resumed -/all map[waited_s:300]",
		EventSprintDone, endedFinished)
	if n := strings.Count(f.logs.String(), cappedLine); n != 2 {
		t.Errorf("the wait was logged %d times, want 2", n)
	}
}

// TestARetryIsWorkWaitingForAProvider: a retry is waited for even when the
// ready set does not have its task, as with a CI retry outside --only.
func TestARetryIsWorkWaitingForAProvider(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{Only: "Z-*"})
	tk, _ := f.s.Queue.Task("C-1")
	f.s.retryQueue = []RetryItem{{Task: tk, Route: f.s.Routes[tk.Model], Attempt: 2, EarliestAt: f.now}}
	w := &stubWindow{capped: true, resetAt: f.now.Add(time.Hour)}
	f.r.Budget = w
	free := f.hold()

	code, err := f.run(t, func(elapsed time.Duration) {
		if elapsed >= time.Minute {
			w.setCapped(false)
			free()
		}
	})
	if code != 0 || err != nil {
		t.Errorf("Run = %d, %v; want 0", code, err)
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusDone {
		t.Errorf("C-1 = %q, want its retry dispatched and done", got)
	}
	f.wantRunEvents(t,
		"budget_pause -/all map[reset_at:2026-09-12T13:00:00Z wait_seconds:3600]",
		"budget_resumed -/all map[waited_s:60]",
		EventSprintDone, endedFinished)
}

// TestAPRWaitingOnCINeedsNoBudget: with only a PR's CI left, a capped window
// used to hide the stall behind its sleep, and the pause it wrote said the
// run waited for a provider.
func TestAPRWaitingOnCINeedsNoBudget(t *testing.T) {
	url := "https://github.com/o/r/pull/1"
	f := newRunnerFixture(t,
		[]model.Task{{ID: "C-1", Phase: 1, Title: "t", Model: "claude/opus", Status: model.StatusInProgress, EstimateHours: 1}},
		nil, SchedulerOptions{})
	n := &recordingNotifier{}
	f.s.Notify = n
	w := &stubWindow{capped: true, resetAt: f.now.Add(24 * time.Hour)}
	f.r.Budget = w
	v := &fakeVCS{status: map[string]vcs.CIState{url: vcs.CIPending}}
	ci := &fakeCIBackend{rows: []state.TaskRuntime{pendingRow("C-1", url, 0)}, counters: map[string]int{}}
	f.r.CI = &CIPoller{Provider: v, Backend: ci, PollInterval: time.Minute}

	code, err := f.run(t, func(elapsed time.Duration) {
		if elapsed > stallThreshold+time.Minute {
			v.mu.Lock()
			v.status[url] = vcs.CISuccess
			v.mu.Unlock()
		}
	})
	if code != 0 || err != nil {
		t.Errorf("Run = %d, %v; want 0", code, err)
	}
	if want := []string{"30m0s: CI on C-1 (" + url + ")"}; !slices.Equal(n.stallList(), want) {
		t.Errorf("stalls = %v, want %v", n.stallList(), want)
	}
	f.noSleepOverATick(t)
	if n, _ := w.counts(); n != 0 {
		t.Errorf("the budget window was read %d times with no work waiting for it", n)
	}
	f.wantRunEvents(t, EventSprintDone, endedFinished)
}

// TestAStuckRunSaysSoWhenCapped: a task no window reset can help ends the run
// as an error, capped or not, and run_ended carries the message.
func TestAStuckRunSaysSoWhenCapped(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "nowhere/model")}, nil, SchedulerOptions{})
	f.r.Budget = &stubWindow{capped: true, resetAt: f.now.Add(24 * time.Hour)}

	code, err := f.run(t, nil)
	if code != 1 || err == nil || !strings.Contains(err.Error(), "C-1 (no route for model 'nowhere/model')") {
		t.Fatalf("Run = %d, %v; want 1 and the stuck task", code, err)
	}
	f.noSleepOverATick(t)
	f.wantRunEvents(t, fmt.Sprintf("run_ended / map[detail:%v reason:stuck]", err))
}

// TestAStoppedRunSaysWhatStoppedIt: every way a person or a caller stops a
// run, while it ticks and in the middle of a wait. The backend refuses a
// cancelled context, as a database does.
func TestAStoppedRunSaysWhatStoppedIt(t *testing.T) {
	for _, tt := range []struct {
		name   string
		stop   func(f *runnerFixture)
		code   int
		detail string
	}{
		{"SIGINT", func(f *runnerFixture) { f.signals <- syscall.SIGINT }, ExitInterrupted, "signal: interrupt"},
		{"SIGTERM", func(f *runnerFixture) { f.signals <- syscall.SIGTERM }, ExitInterrupted, "signal: terminated"},
		{"a cancelled context", func(f *runnerFixture) { f.cancel() }, ExitInterrupted, "context canceled"},
		{"a quit at the gate", func(f *runnerFixture) {
			f.s.Gate = gateFunc(func(model.Task, string) Decision { return DecisionQuit })
		}, 0, "the operator quit"},
	} {
		for _, waiting := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, waiting=%v", tt.name, waiting), func(t *testing.T) {
				f := newRunnerFixture(t,
					[]model.Task{task("C-1", 1, "claude/opus")}, nil, SchedulerOptions{Mode: ModeSemi})
				f.s.Backend = pickyBackend{fakeBackend: f.backend}
				f.s.Routes["claude/opus"] = route(model.BackendClaude, "opus", true)
				f.s.Gate = gateFunc(func(model.Task, string) Decision { return DecisionDispatch })
				f.hold()
				f.r.Budget = &stubWindow{capped: waiting, resetAt: f.now.Add(time.Hour)}

				stopped := false
				code, err := f.run(t, func(elapsed time.Duration) {
					if elapsed >= 2*time.Minute && !stopped {
						stopped = true
						tt.stop(f)
					}
				})
				if code != tt.code || err != nil {
					t.Errorf("Run = %d, %v; want %d", code, err, tt.code)
				}
				want := []string{"run_ended / map[detail:" + tt.detail + " reason:stopped]"}
				if waiting {
					want = append([]string{
						"budget_pause -/all map[reset_at:2026-09-12T13:00:00Z wait_seconds:3600]",
						"budget_resumed -/all map[waited_s:120]",
					}, want...)
				}
				f.wantRunEvents(t, want...)
			})
		}
	}
}

// cancelledRead is a CI backend whose context is cancelled under the nth read
// of the pending rows, which then fails as a database's does.
type cancelledRead struct {
	*fakeCIBackend
	nth    int
	cancel func()
}

func (b *cancelledRead) TasksWithPendingCI(ctx context.Context) ([]state.TaskRuntime, error) {
	if b.nth--; b.nth == 0 {
		b.cancel()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return b.fakeCIBackend.TasksWithPendingCI(ctx)
}

// TestACancelledTickIsNotAFinishedRun: with the context gone, the question
// "is a PR still waiting on CI" fails and reads as no. That is not the queue
// emptying.
func TestACancelledTickIsNotAFinishedRun(t *testing.T) {
	url := "https://github.com/o/r/pull/1"
	f := newRunnerFixture(t,
		[]model.Task{{ID: "C-1", Phase: 1, Title: "t", Model: "claude/opus", Status: model.StatusInProgress, EstimateHours: 1}},
		nil, SchedulerOptions{})
	ci := &fakeCIBackend{rows: []state.TaskRuntime{pendingRow("C-1", url, 0)}, counters: map[string]int{}}
	f.r.CI = &CIPoller{
		Provider: &fakeVCS{status: map[string]vcs.CIState{url: vcs.CIPending}},
		// The poll reads first, then the loop asks whether it is done.
		Backend:      &cancelledRead{fakeCIBackend: ci, nth: 2, cancel: func() { f.cancel() }},
		PollInterval: time.Minute,
	}

	if code, err := f.run(t, nil); code != ExitInterrupted || err != nil {
		t.Errorf("Run = %d, %v; want %d", code, err, ExitInterrupted)
	}
	f.wantRunEvents(t, "run_ended / map[detail:context canceled reason:stopped]")
}

// TestRunEndedComesAfterTheDrain: the agents a stopped run waits for write
// their outcome before the run says it is over. This one goes on until the
// run was told to stop: a signal lets it finish, a cancelled context ends it.
func TestRunEndedComesAfterTheDrain(t *testing.T) {
	for _, tt := range []struct {
		name     string
		stop     func(f *runnerFixture)
		finishes bool
		want     []string
	}{
		{"a signal", func(f *runnerFixture) { f.signals <- syscall.SIGINT }, true,
			[]string{EventDispatch, EventSuccess, EventRunEnded}},
		{"a cancelled context", func(f *runnerFixture) { f.cancel() }, false,
			[]string{EventDispatch, EventFail, EventRetry, EventRunEnded}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newRunnerFixture(t,
				[]model.Task{task("C-1", 1, "claude/opus")},
				map[string]fakeResponse{"C-1": okResponse()},
				SchedulerOptions{})
			gate := filepath.Join(t.TempDir(), "go")
			write(t, filepath.Join(f.fakeDir, "C-1.sh"), "until [ -e '"+gate+"' ]; do sleep 0.01; done\n")
			stopped := false
			code, err := f.run(t, func(time.Duration) {
				switch {
				case !stopped:
					stopped = true
					tt.stop(f)
				case tt.finishes:
					write(t, gate, "")
				}
			})
			if code != ExitInterrupted || err != nil {
				t.Errorf("Run = %d, %v; want %d", code, err, ExitInterrupted)
			}
			var got []string
			for _, e := range f.backend.events {
				got = append(got, e.eventType)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("events = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestAFailedRunSaysWhy: a refill that cannot go on is the run's error, at
// once or in the middle of a wait.
func TestAFailedRunSaysWhy(t *testing.T) {
	for _, waiting := range []bool{false, true} {
		t.Run(fmt.Sprintf("waiting=%v", waiting), func(t *testing.T) {
			f := newRunnerFixture(t,
				[]model.Task{task("C-1", 1, "claude/opus")}, nil, SchedulerOptions{UseTaskLocks: true})
			f.hold()
			f.r.Budget = &stubWindow{capped: waiting, resetAt: f.now.Add(time.Hour)}
			locks, broken := filepath.Join(f.s.Opts.StateDir, TaskLocksDir), false

			code, err := f.run(t, func(elapsed time.Duration) {
				if broken || waiting && elapsed < 2*time.Minute {
					return
				}
				// A file where the lock directory goes.
				broken = true
				if err := os.RemoveAll(locks); err != nil {
					t.Error(err)
				}
				write(t, locks, "")
			})
			if code != 1 || err == nil || !strings.HasPrefix(err.Error(), "refill: task lock for C-1: ") {
				t.Fatalf("Run = %d, %v; want 1 and the refill's error", code, err)
			}
			want := []string{fmt.Sprintf("run_ended / map[detail:%v reason:failed]", err)}
			if waiting {
				want = append([]string{
					"budget_pause -/all map[reset_at:2026-09-12T13:00:00Z wait_seconds:3600]",
					"budget_resumed -/all map[waited_s:120]",
				}, want...)
			}
			f.wantRunEvents(t, want...)
		})
	}
}

// TestARunEndsWithoutItsRecord: the end of a run is a side-channel row. A
// write that fails is logged and the run ends as it was going to; with no
// backend there is nothing to write.
func TestARunEndsWithoutItsRecord(t *testing.T) {
	for _, tt := range []struct {
		name    string
		backend func(f *runnerFixture) RecordBackend
		logged  bool
	}{
		{"a refused write", func(f *runnerFixture) RecordBackend {
			return pickyBackend{fakeBackend: f.backend, err: errors.New("database is locked")}
		}, true},
		{"no backend", func(*runnerFixture) RecordBackend { return nil }, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newRunnerFixture(t,
				[]model.Task{task("C-1", 1, "claude/opus")},
				map[string]fakeResponse{"C-1": okResponse()},
				SchedulerOptions{})
			f.s.Backend = tt.backend(f)
			w := &stubWindow{capped: true, resetAt: f.now.Add(time.Hour)}
			f.r.Budget = w
			free := f.hold()
			code, err := f.run(t, func(elapsed time.Duration) {
				if elapsed >= time.Minute {
					w.setCapped(false)
					free()
				}
			})
			if code != 0 || err != nil {
				t.Errorf("Run = %d, %v; want 0", code, err)
			}
			if got := strings.Contains(f.logs.String(), "could not record the run_ended event"); got != tt.logged {
				t.Errorf("the failed write in the log = %v, want %v:\n%s", got, tt.logged, f.logs.String())
			}
		})
	}
}

// TestTheEndIsOneLine: an error of several lines is one detail.
func TestTheEndIsOneLine(t *testing.T) {
	f := newRunnerFixture(t, []model.Task{task("C-1", 1, "claude/opus")}, nil, SchedulerOptions{})
	f.r.recordRunEnded(context.Background(), runEnd{endFailed, "refill: git said:\n\tfatal: no\n"})
	f.wantRunEvents(t, "run_ended / map[detail:refill: git said: fatal: no reason:failed]")
}

// ---- Resume and the orphan sweep ----------------------------------------

type stubDispatches struct {
	mu      sync.Mutex
	rows    []state.Dispatch
	cleared []string
	listErr error
}

func (d *stubDispatches) InFlightDispatches(context.Context) ([]state.Dispatch, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.listErr != nil {
		return nil, d.listErr
	}
	return append([]state.Dispatch(nil), d.rows...), nil
}

func (d *stubDispatches) ClearDispatch(_ context.Context, _, taskID string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.cleared = append(d.cleared, taskID)
	// A cleared row is gone from the next listing.
	var kept []state.Dispatch
	for _, r := range d.rows {
		if r.TaskID != taskID {
			kept = append(kept, r)
		}
	}
	d.rows = kept
	return nil
}

func (d *stubDispatches) clearedIDs() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.cleared...)
}

// deadPID returns a pid that is certainly not running: a child started and
// reaped, so the number existed and no longer does.
func deadPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("sh", "-c", "exit 0")
	if err := cmd.Start(); err != nil {
		t.Fatalf("starting a throwaway child: %v", err)
	}
	pid := cmd.Process.Pid
	if err := cmd.Wait(); err != nil {
		t.Fatalf("waiting for it: %v", err)
	}
	return pid
}

// TestStartupReconcileFreesAnOrphanedTask is the resume case: a previous orch
// died leaving a dispatch row and a task stuck in-progress. Without the
// sweep, that task never becomes ready again.
func TestStartupReconcileFreesAnOrphanedTask(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{})

	// The state a crashed run leaves behind.
	if err := f.s.Queue.MarkInFlight("C-1"); err != nil {
		t.Fatal(err)
	}
	d := &stubDispatches{rows: []state.Dispatch{
		{RunID: "old-run", TaskID: "C-1", PID: deadPID(t), Backend: "claude"},
	}}
	f.r.Dispatches = d

	if code := f.runWithin(t, 30*time.Second); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}

	if got := d.clearedIDs(); !equalStrings(got, []string{"C-1"}) {
		t.Errorf("cleared = %v, want the orphan C-1", got)
	}
	// Freed, then dispatched, then done — the point of the sweep.
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusDone {
		t.Errorf("status = %q, want done: the orphan should have been picked up", got)
	}

	found := false
	f.backend.mu.Lock()
	for _, e := range f.backend.events {
		if e.eventType == EventReconciled {
			found = true
		}
	}
	f.backend.mu.Unlock()
	if !found {
		t.Error("no reconciled event was recorded")
	}
}

// TestReconcileLeavesLiveProcessesAlone. Reaping a row whose process is still
// running would orphan a real agent mid-edit.
func TestReconcileLeavesLiveProcessesAlone(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{})

	// This test process is certainly alive.
	d := &stubDispatches{rows: []state.Dispatch{
		{RunID: "other-run", TaskID: "SOMEONE-ELSES", PID: os.Getpid(), Backend: "claude"},
	}}
	f.r.Dispatches = d

	if code := f.runWithin(t, 30*time.Second); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if got := d.clearedIDs(); len(got) != 0 {
		t.Errorf("cleared %v — a live process was reaped", got)
	}
}

// TestReconcileSeesAReusedPID (#541): a live process under the row's PID that
// started at another time is not the dispatch — the PID was reused after a
// crash — and the task is freed. The same PID with the same start time is
// left alone.
func TestReconcileSeesAReusedPID(t *testing.T) {
	self := project.ProcStart(os.Getpid())
	if self == "" {
		t.Skip("this platform cannot tell a process's start time")
	}
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{})
	if err := f.s.Queue.MarkInFlight("C-1"); err != nil {
		t.Fatal(err)
	}
	reused := state.Dispatch{RunID: "old-run", TaskID: "C-1", PID: os.Getpid(), ProcStart: self + "1", Backend: "claude"}
	same := state.Dispatch{RunID: "other-run", TaskID: "SOMEONE-ELSES", PID: os.Getpid(), ProcStart: self, Backend: "claude"}
	if runtime.GOOS == "darwin" {
		// The column is empty there: the time of the dispatch decides.
		reused.ProcStart, reused.StartedAt = "", state.FormatTS(time.Now().Add(-time.Hour))
		same.ProcStart, same.StartedAt = "", state.FormatTS(time.Now())
	}
	d := &stubDispatches{rows: []state.Dispatch{reused, same}}
	f.r.Dispatches = d

	if code := f.runWithin(t, 30*time.Second); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if got := d.clearedIDs(); !equalStrings(got, []string{"C-1"}) {
		t.Errorf("cleared = %v, want only C-1, whose PID was reused", got)
	}
}

// TestReconcileIgnoresOurOwnChildren: a row this process is supervising right
// now is not an orphan, even though another orch would see it as one.
func TestReconcileIgnoresOurOwnChildren(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{})

	if _, err := f.s.Refill(context.Background()); err != nil {
		t.Fatalf("Refill: %v", err)
	}
	var pid int
	for p := range f.s.InFlight() {
		pid = p
	}
	if pid == 0 {
		t.Fatal("nothing in flight")
	}

	d := &stubDispatches{rows: []state.Dispatch{
		{RunID: "run-1", TaskID: "C-1", PID: pid, Backend: "claude"},
	}}
	f.r.Dispatches = d

	if err := f.r.reconcile(context.Background(), "test"); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if got := d.clearedIDs(); len(got) != 0 {
		t.Errorf("cleared %v — the sweep reaped a child we are supervising", got)
	}

	if _, err := f.s.DrainWait(context.Background(), 30*time.Second); err != nil {
		t.Fatalf("DrainWait: %v", err)
	}
}

// TestReconcileFailureDoesNotStopTheRun: an observability sweep must not be
// able to end a run, the same reasoning as the budget gate's fail-open.
func TestReconcileFailureDoesNotStopTheRun(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{})
	f.r.Dispatches = &stubDispatches{listErr: errors.New("database is locked")}

	if code := f.runWithin(t, 30*time.Second); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusDone {
		t.Errorf("status = %q — a failed sweep stopped the work", got)
	}
}

func TestPidAlive(t *testing.T) {
	t.Run("this process is alive", func(t *testing.T) {
		alive, known := pidAlive(os.Getpid())
		if !alive || !known {
			t.Errorf("pidAlive(self) = (%v, %v), want (true, true)", alive, known)
		}
	})

	t.Run("a reaped child is gone", func(t *testing.T) {
		alive, known := pidAlive(deadPID(t))
		if alive || !known {
			t.Errorf("pidAlive(reaped) = (%v, %v), want (false, true)", alive, known)
		}
	})

	t.Run("pid 1 exists and belongs to someone else", func(t *testing.T) {
		// EPERM means the process EXISTS and is not ours, which is alive.
		// Reading that as dead would reap running dispatches.
		alive, known := pidAlive(1)
		if !alive || !known {
			t.Errorf("pidAlive(1) = (%v, %v), want (true, true)", alive, known)
		}
	})

	t.Run("a non-pid is unknown", func(t *testing.T) {
		for _, pid := range []int{0, -1} {
			if alive, known := pidAlive(pid); alive || known {
				t.Errorf("pidAlive(%d) = (%v, %v), want (false, false)", pid, alive, known)
			}
		}
	})
}

// ---- Semi mode's second offer -------------------------------------------

// TestSemiModeReoffersDeferredTasksOnce: "not now" should not silently become
// "never", but it also must not loop forever.
func TestSemiModeReoffersDeferredTasksOnce(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{Mode: ModeSemi})

	asked := 0
	f.s.Gate = gateFunc(func(model.Task, string) Decision {
		asked++
		if asked == 1 {
			return DecisionDefer
		}
		return DecisionDispatch
	})
	// Make the task critical so the gate is consulted at all.
	f.s.Routes["claude/opus"] = route(model.BackendClaude, "opus", true)

	if code := f.runWithin(t, 30*time.Second); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if asked != 2 {
		t.Errorf("the gate was asked %d times, want 2 — deferred once, then re-offered", asked)
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusDone {
		t.Errorf("status = %q, want done on the second offer", got)
	}
}

// TestSemiModeGivesUpOnAPersistentDefer: re-offering must not loop forever.
func TestSemiModeGivesUpOnAPersistentDefer(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{Mode: ModeSemi})

	asked := 0
	f.s.Gate = gateFunc(func(model.Task, string) Decision {
		asked++
		if asked > 20 {
			t.Error("the loop kept re-offering a deferred task")
			return DecisionQuit
		}
		return DecisionDefer
	})
	f.s.Routes["claude/opus"] = route(model.BackendClaude, "opus", true)

	code := f.runWithin(t, 30*time.Second)
	if code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if asked > 3 {
		t.Errorf("the gate was asked %d times for one task; a second offer is enough", asked)
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusTodo {
		t.Errorf("status = %q, want todo — a deferred task is not blocked", got)
	}
}

// gateFunc adapts a function to the Gate interface.
type gateFunc func(model.Task, string) Decision

func (g gateFunc) Ask(t model.Task, reason string) Decision { return g(t, reason) }

// longSleeps filters out the loop's short inter-tick naps, leaving the ones
// that can only be a budget pause.
func longSleeps(all []time.Duration) []time.Duration {
	var out []time.Duration
	for _, d := range all {
		if d >= time.Second {
			out = append(out, d)
		}
	}
	return out
}

func countLongSleeps(all []time.Duration) int { return len(longSleeps(all)) }

// ---- The loop must not spin on work it can never do ---------------------

// TestLoopStopsWhenNothingCanEverBeDispatched.
//
// Python's terminate condition is "nothing in flight, nothing ready, no
// retries", so a ready task that can never be dispatched — no route for its
// model, a backend with no adapter, a backend with no configured cap — keeps
// the ready set non-empty forever and the loop ticks on in silence. A hung
// orchestrator with no output is worse than an error, so this stops and says
// which tasks and why.
func TestLoopStopsWhenNothingCanEverBeDispatched(t *testing.T) {
	tests := []struct {
		name    string
		prepare func(f *runnerFixture)
		want    string
	}{
		{
			name: "no route for the task's model",
			prepare: func(f *runnerFixture) {
				delete(f.s.Routes, "claude/opus")
			},
			want: "no route for model",
		},
		{
			name: "no concurrency cap configured for the backend",
			prepare: func(f *runnerFixture) {
				f.s.Sems = NewSems(4, map[string]int{"codex": 2})
			},
			want: "no concurrency cap",
		},
		{
			// Until G3.4 this was an unported backend; every Python backend
			// has an adapter now, so the reachable case is a route naming a
			// backend this binary does not know.
			name: "a backend no adapter serves",
			prepare: func(f *runnerFixture) {
				f.s.Routes["claude/opus"] = route(model.Backend("nosuch"), "some-model", false)
				f.s.Sems = NewSems(4, map[string]int{"nosuch": 2})
			},
			want: "unknown backend",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newRunnerFixture(t,
				[]model.Task{task("C-1", 1, "claude/opus")},
				map[string]fakeResponse{"C-1": okResponse()},
				SchedulerOptions{})
			tt.prepare(f)

			done := make(chan error, 1)
			go func() {
				_, err := f.r.Run(context.Background())
				done <- err
			}()

			select {
			case err := <-done:
				if err == nil {
					t.Fatal("want an error naming the stuck task")
				}
				if !strings.Contains(err.Error(), "C-1") {
					t.Errorf("err = %q, want it to name the task", err)
				}
				if !strings.Contains(err.Error(), tt.want) {
					t.Errorf("err = %q, want it to contain %q", err, tt.want)
				}
			case <-time.After(15 * time.Second):
				t.Fatal("the loop spun on a task it can never dispatch")
			}
		})
	}
}

// TestLoopKeepsGoingWhileSomethingCanStillRun: one undispatchable task must
// not stop a run that still has work it can do.
func TestLoopKeepsGoingWhileSomethingCanStillRun(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{
			task("C-1", 1, "claude/opus"),
			task("Z-1", 1, "nowhere/model"), // no route at all
		},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{})

	done := make(chan error, 1)
	go func() {
		_, err := f.r.Run(context.Background())
		done <- err
	}()

	select {
	case err := <-done:
		// C-1 runs and finishes; only then is Z-1 the only thing left, and
		// only then does the loop give up — naming Z-1, not C-1.
		if err == nil {
			t.Fatal("want an error once only the unroutable task is left")
		}
		if !strings.Contains(err.Error(), "Z-1") {
			t.Errorf("err = %q, want it to name Z-1", err)
		}
		if got, _ := f.s.Queue.Status("C-1"); got != model.StatusDone {
			t.Errorf("C-1 = %q, want done — the runnable task should have run", got)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the loop did not finish")
	}
}

// ---- sprint_done (F4.7) ---------------------------------------------------

// sprintDoneEvents returns the run-level events the backend recorded.
func sprintDoneEvents(b *fakeBackend) []recordedEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []recordedEvent
	for _, e := range b.events {
		if e.eventType == EventSprintDone {
			out = append(out, e)
		}
	}
	return out
}

// TestSprintDoneIsEmittedOnceWhenTheQueueEmpties is F4.7's whole contract:
// one event, at the end, carrying what the run finished with.
func TestSprintDoneIsEmittedOnceWhenTheQueueEmpties(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus"), task("C-2", 1, "claude/opus", "C-1")},
		map[string]fakeResponse{"C-1": okResponse(), "C-2": okResponse()},
		SchedulerOptions{RunID: "run-1"})

	if code := f.runWithin(t, 30*time.Second); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}

	events := sprintDoneEvents(f.backend)
	if len(events) != 1 {
		t.Fatalf("sprint_done emitted %d times, want exactly 1", len(events))
	}
	ev := events[0]
	// Run-level: no task owns it. A task id here would put the row in one
	// task's `orch events` history, which is not where a reader looks for
	// "the run finished".
	if ev.taskID != "" {
		t.Errorf("task_id = %q, want empty — sprint_done belongs to the run", ev.taskID)
	}
	for key, want := range map[string]int{"total": 2, "done": 2, "blocked": 0, "dispatched": 2} {
		if got, ok := ev.extra[key].(int); !ok || got != want {
			t.Errorf("extra[%q] = %v, want %d", key, ev.extra[key], want)
		}
	}
	if ev.extra["mode"] != string(ModeAuto) && ev.extra["mode"] != "" {
		t.Errorf("extra[mode] = %v", ev.extra["mode"])
	}
}

// A run whose remaining work is all blocked still emptied its queue, and the
// counts are what say so. Emitting nothing here would leave a cron job unable
// to tell "finished" from "still going"; emitting a bare "done" would claim
// the work succeeded. `blocked > 0` is the difference, in the row itself.
func TestSprintDoneCountsBlockedWork(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": failResponse("authentication_error: bad key")},
		SchedulerOptions{RunID: "run-1"})

	if code := f.runWithin(t, 30*time.Second); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}

	events := sprintDoneEvents(f.backend)
	if len(events) != 1 {
		t.Fatalf("sprint_done emitted %d times, want 1", len(events))
	}
	if got := events[0].extra["blocked"]; got != 1 {
		t.Errorf("extra[blocked] = %v, want 1", got)
	}
	if got := events[0].extra["done"]; got != 0 {
		t.Errorf("extra[done] = %v, want 0", got)
	}
}

// An interrupted run did not finish, and must not say it did. Rule 25: the
// assertion is what the loop did NOT write — a cron job that treated a
// Ctrl-C'd run as a completed sprint would report a sprint nobody finished.
func TestSprintDoneIsNotEmittedAfterASignal(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{RunID: "run-1"})

	f.signals <- syscall.SIGINT
	if code := f.runWithin(t, 30*time.Second); code != ExitInterrupted {
		t.Fatalf("exit code = %d, want %d", code, ExitInterrupted)
	}
	if events := sprintDoneEvents(f.backend); len(events) != 0 {
		t.Errorf("sprint_done was emitted after a signal: %+v", events)
	}
}

// The guard, exercised where it lives.
//
// Through the loop it is unreachable — the single call site is followed by
// `break` — so a test that drove the loop would pass with the guard deleted
// and prove nothing. Calling the method twice is the only way to see it work,
// and this is the shape the next exit path added to Run will lean on.
func TestSprintDoneIsWrittenOnlyOnce(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{RunID: "run-1"})

	ctx := context.Background()
	f.r.recordSprintDone(ctx)
	f.r.recordSprintDone(ctx)

	if events := sprintDoneEvents(f.backend); len(events) != 1 {
		t.Errorf("two calls wrote %d events, want 1", len(events))
	}
}

// ---- Stalls --------------------------------------------------------------

// TestRunLoopWarnsOnceWhenItStalls: #255. A live run waiting on CI that does
// not resolve used to idle in silence. Past stallThreshold it says so, naming
// the PR, and only once however long the stall lasts.
func TestRunLoopWarnsOnceWhenItStalls(t *testing.T) {
	url := "https://github.com/o/r/pull/1"
	f := newRunnerFixture(t,
		[]model.Task{
			{ID: "C-1", Phase: 1, Title: "t", Model: "claude/opus", Status: model.StatusInProgress, EstimateHours: 1},
			{ID: "C-2", Phase: 1, Title: "t", Model: "claude/opus", Status: model.StatusTodo, EstimateHours: 1, Dependencies: []string{"C-1"}},
		},
		map[string]fakeResponse{"C-2": okResponse()},
		SchedulerOptions{})
	n := &recordingNotifier{}
	f.s.Notify = n
	v := &fakeVCS{status: map[string]vcs.CIState{url: vcs.CIPending}}
	ci := &fakeCIBackend{rows: []state.TaskRuntime{pendingRow("C-1", url, 0)}, counters: map[string]int{}}
	f.r.CI = &CIPoller{Provider: v, Backend: ci, PollInterval: time.Minute}

	// CI stays pending for two thresholds, then goes green.
	sleep := f.r.sleep
	start := f.r.now()
	f.r.sleep = func(d time.Duration) {
		sleep(d)
		if f.r.now().Sub(start) > 2*stallThreshold+time.Minute {
			v.mu.Lock()
			v.status[url] = vcs.CISuccess
			v.mu.Unlock()
		}
	}

	if code := f.runWithin(t, 60*time.Second); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	stalls := n.stallList()
	if len(stalls) != 1 {
		t.Fatalf("announced %d stalls, want 1: %v", len(stalls), stalls)
	}
	if want := "30m0s: CI on C-1 (" + url + ")"; stalls[0] != want {
		t.Errorf("stall = %q, want %q", stalls[0], want)
	}
}

// TestStallWarningResetsOnProgress: a stall is reported when it reaches the
// threshold, not before, once, and progress starts the count again.
func TestStallWarningResetsOnProgress(t *testing.T) {
	f := newRunnerFixture(t, []model.Task{task("C-1", 1, "claude/opus")}, nil, SchedulerOptions{})
	n := &recordingNotifier{}
	f.s.Notify = n
	ctx := context.Background()
	f.r.lastProgress = f.r.now()

	step := func(advance time.Duration, progressed bool, want int) {
		t.Helper()
		f.r.sleep(advance)
		f.r.checkStall(ctx, progressed)
		if got := len(n.stallList()); got != want {
			t.Fatalf("after %v more (progressed=%v): %d stalls announced, want %d", advance, progressed, got, want)
		}
	}
	step(stallThreshold-time.Second, false, 0)
	step(time.Second, false, 1)
	step(stallThreshold, false, 1) // still the same stall
	step(time.Minute, true, 1)     // progress
	step(stallThreshold-time.Second, false, 1)
	step(time.Second, false, 2)
}

// TestARunningChildIsNotAStall: a long agent is work, bounded by its own
// timeout.
func TestARunningChildIsNotAStall(t *testing.T) {
	f := newRunnerFixture(t, []model.Task{task("C-1", 1, "claude/opus")}, nil, SchedulerOptions{})
	n := &recordingNotifier{}
	f.s.Notify = n
	task, _ := f.s.Queue.Task("C-1")
	f.s.inFlight[12345] = &InFlight{Task: task}
	f.r.lastProgress = f.r.now()

	f.r.sleep(2 * stallThreshold)
	f.r.checkStall(context.Background(), false)
	if got := n.stallList(); len(got) != 0 {
		t.Errorf("announced %v while a child was running", got)
	}
}

// TestStallSummaryNamesWhatTheRunWaitsOn: one case per thing a stalled run
// can be waiting on.
func TestStallSummaryNamesWhatTheRunWaitsOn(t *testing.T) {
	const url = "https://github.com/o/r/pull/1"
	inProgress := model.Task{ID: "C-1", Phase: 1, Title: "t", Model: "claude/opus", Status: model.StatusInProgress, EstimateHours: 1}
	done := model.Task{ID: "C-1", Phase: 1, Title: "t", Model: "claude/opus", Status: model.StatusDone, EstimateHours: 1}
	tests := []struct {
		name  string
		task  model.Task
		opts  SchedulerOptions
		setup func(f *runnerFixture)
		want  string
	}{
		{
			name: "a PR waiting on CI",
			task: inProgress,
			setup: func(f *runnerFixture) {
				f.r.CI = &CIPoller{Provider: &fakeVCS{}, Backend: &fakeCIBackend{rows: []state.TaskRuntime{pendingRow("C-1", url, 0)}}}
			},
			want: "CI on C-1 (" + url + ")",
		},
		{
			name: "CI that cannot be read",
			task: inProgress,
			setup: func(f *runnerFixture) {
				f.r.CI = &CIPoller{Provider: &fakeVCS{}, Backend: &fakeCIBackend{listErr: errors.New("database is locked")}}
			},
			want: "CI, unreadable: listing tasks with pending CI: database is locked",
		},
		{
			name: "a retry on its backoff",
			task: task("C-1", 1, "claude/opus"),
			setup: func(f *runnerFixture) {
				tk, _ := f.s.Queue.Task("C-1")
				f.s.retryQueue = append(f.s.retryQueue, RetryItem{Task: tk, Attempt: 2, EarliestAt: f.now.Add(time.Hour)})
			},
			want: "a retry of C-1 due 2026-09-12T13:00:00Z",
		},
		{
			name:  "a ready task with a defer reason",
			task:  task("C-1", 1, "claude/opus"),
			setup: func(f *runnerFixture) { f.s.deferReasons["C-1"] = "blocked-by-budget:claude" },
			want:  "C-1 ready but not dispatched: blocked-by-budget:claude",
		},
		{
			name:  "a ready task past --max-tasks",
			task:  task("C-1", 1, "claude/opus"),
			opts:  SchedulerOptions{MaxTasks: 1},
			setup: func(f *runnerFixture) { f.s.dispatched, f.s.dispatchedIDs["C-0"] = 1, true },
			want:  "C-1 ready but not dispatched: --max-tasks reached",
		},
		{
			name:  "a ready task with no reason",
			task:  task("C-1", 1, "claude/opus"),
			setup: func(*runnerFixture) {},
			want:  "C-1 ready but not dispatched: no reason recorded",
		},
		{
			name:  "nothing",
			task:  done,
			setup: func(*runnerFixture) {},
			want:  "nothing this run can name",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newRunnerFixture(t, []model.Task{tt.task}, nil, tt.opts)
			tt.setup(f)
			if got := f.r.stallSummary(context.Background()); got != tt.want {
				t.Errorf("summary = %q, want %q", got, tt.want)
			}
		})
	}
}

// ---- --max-tasks (#346) --------------------------------------------------

// TestMaxTasksDoesNotCountARetry: --max-tasks bounds new tasks, not attempts.
// The cap used to gate the retry queue too, so with --max-tasks 1 the first
// attempt's retry was never dispatched and the run waited on it forever.
func TestMaxTasksDoesNotCountARetry(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": failResponse("503 service unavailable")},
		SchedulerOptions{MaxTasks: 1})

	if code := f.runWithin(t, 30*time.Second); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if f.s.Dispatched() != 2 {
		t.Errorf("dispatched = %d, want 2 (the first attempt and its retry)", f.s.Dispatched())
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusBlocked {
		t.Errorf("status = %q, want blocked after the last attempt", got)
	}
}

// TestMaxTasksExitsWithReadyWorkLeft: once the cap is spent and nothing is
// running, the ready tasks the cap holds back are not work this run can do.
// The loop used to count them as work left and never exit.
func TestMaxTasksExitsWithReadyWorkLeft(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus"), task("C-2", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse(), "C-2": okResponse()},
		SchedulerOptions{MaxTasks: 1})

	if code := f.runWithin(t, 30*time.Second); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if f.s.Dispatched() != 1 {
		t.Errorf("dispatched = %d, want 1", f.s.Dispatched())
	}
	done, todo := 0, 0
	for _, id := range []string{"C-1", "C-2"} {
		switch st, _ := f.s.Queue.Status(id); st {
		case model.StatusDone:
			done++
		case model.StatusTodo:
			todo++
		}
	}
	if done != 1 || todo != 1 {
		t.Errorf("done = %d, todo = %d; want one task run and one left for the next run", done, todo)
	}
}

// TestMaxTasksStillDispatchesACIRetry: the observed hang. The cap is spent on
// C-1, whose PR then fails CI; the poller queues the re-dispatch, and the run
// must start it rather than sit in `waiting on CI` forever.
func TestMaxTasksStillDispatchesACIRetry(t *testing.T) {
	url := "https://github.com/o/r/pull/1"
	f := newRunnerFixture(t,
		[]model.Task{
			{ID: "C-1", Phase: 1, Title: "t", Model: "claude/opus", Status: model.StatusInProgress, EstimateHours: 1},
			task("C-2", 1, "claude/opus"),
		},
		map[string]fakeResponse{"C-1": okResponse(), "C-2": okResponse()},
		SchedulerOptions{MaxTasks: 1})
	f.s.dispatched = 1
	f.s.dispatchedIDs["C-1"] = true
	v := &fakeVCS{status: map[string]vcs.CIState{url: vcs.CIFailure}}
	ci := &fakeCIBackend{rows: []state.TaskRuntime{pendingRow("C-1", url, 0)}, counters: map[string]int{}}
	f.r.CI = &CIPoller{Provider: v, Backend: ci, Worktree: &fakeCIWorktree{dir: t.TempDir()}, PollInterval: time.Second}

	// The re-dispatch's push restarts CI, which goes green once it is reaped.
	// Both flips happen between ticks: a refill is always followed by a
	// sleep, so the poll never sees the old red after the retry started.
	sleep := f.r.sleep
	f.r.sleep = func(d time.Duration) {
		sleep(d)
		if f.s.Dispatched() < 2 {
			return
		}
		v.mu.Lock()
		v.status[url] = vcs.CIPending
		if len(f.s.InFlight()) == 0 {
			v.status[url] = vcs.CISuccess
		}
		v.mu.Unlock()
	}

	if code := f.runWithin(t, 30*time.Second); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if f.s.Dispatched() != 2 {
		t.Errorf("dispatched = %d, want 2: the CI retry of C-1, and nothing new", f.s.Dispatched())
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusDone {
		t.Errorf("C-1 = %q, want done after its CI retry went green", got)
	}
	if got, _ := f.s.Queue.Status("C-2"); got != model.StatusTodo {
		t.Errorf("C-2 = %q, want todo: the cap was already spent", got)
	}
}

// TestRunTakesATaskAddedWhileItRuns is v0.22: a task added to tasks.json
// while the run is going — here, one depending on the task already running —
// is dispatched by the same run, instead of waiting for the next one.
func TestRunTakesATaskAddedWhileItRuns(t *testing.T) {
	f := newRunnerFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse(), "C-2": okResponse()},
		SchedulerOptions{})
	calls := 0
	f.r.ReloadTasks = func(context.Context) ([]model.Task, bool, error) {
		calls++
		if calls != 2 {
			return nil, false, nil
		}
		return []model.Task{task("C-1", 1, "claude/opus"), task("C-2", 1, "claude/opus", "C-1")}, true, nil
	}

	if code := f.runWithin(t, 30*time.Second); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
	if got, _ := f.s.Queue.Status("C-2"); got != model.StatusDone {
		t.Errorf("C-2 = %q, want done by the same run", got)
	}
	if f.s.Dispatched() != 2 {
		t.Errorf("dispatched = %d, want 2", f.s.Dispatched())
	}
}

// sqliteRun puts f on a real database.
func sqliteRun(t *testing.T, f *capFix) (*state.SQLite, StateRecorder) {
	t.Helper()
	ctx := context.Background()
	db, _, err := state.Open(ctx, filepath.Join(t.TempDir(), "orch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	real := state.NewSQLite(db, "p", t.TempDir())
	if err := real.Bootstrap(ctx, f.s.Queue.AllTasks()); err != nil {
		t.Fatal(err)
	}
	rec := NewStateRecorder(real)
	f.s.Backend = rec
	f.r.Dispatches, f.r.Attempts, f.r.Statuses = real, real, rec
	return real, rec
}

// Ctrl-C with a retry waiting: the next run has to find the task.
func TestAStoppedRunLeavesItsQueuedRetryForTheNextRun(t *testing.T) {
	ctx := context.Background()
	f := cappedFixture(t, 1, 5, SchedulerOptions{})
	f.s.Opts.Cfg.Retry.Transient.MaxAttempts = nil
	f.s.Opts.Cfg.Supervision.SmallAttempts = 3
	_, rec := sqliteRun(t, f)
	if _, err := f.s.Refill(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.DrainWait(ctx, drainTimeout); err != nil {
		t.Fatal(err)
	}
	f.s.StartDraining() // what the first Ctrl-C does
	if _, err := f.run(t); err != nil {
		t.Fatal(err)
	}
	if st, err := rec.TaskStatus(ctx, "C-1"); err != nil || len(f.s.RetryQueue()) != 1 || st != model.StatusTodo {
		t.Errorf("queued %d, C-1 is %q (%v), want 1 and todo", len(f.s.RetryQueue()), st, err)
	}
}

// An orch that is killed while a retry waits leaves the task in progress with
// no dispatch row, and so did the releases before this one.
func TestTheNextRunStartsWhatOrchLeftInProgress(t *testing.T) {
	ctx := context.Background()
	f := cappedFixture(t, 1, 5, SchedulerOptions{})
	f.answers(t, okResponse(), "true")
	_, rec := sqliteRun(t, f)
	if err := rec.Transition(ctx, "C-1", model.StatusInProgress, "dispatched to claude/opus"); err != nil {
		t.Fatal(err)
	}
	f.s.Queue.Hydrate(map[string]model.Status{"C-1": model.StatusInProgress})
	if _, err := f.run(t); err != nil {
		t.Fatal(err)
	}
	if st, err := rec.TaskStatus(ctx, "C-1"); err != nil || st != model.StatusDone {
		t.Errorf("C-1 is %q (%v), want done", st, err)
	}
}

func TestOnlyWhatOrchPutInProgressIsTakenBack(t *testing.T) {
	ctx := context.Background()
	dispatched := state.Note{Author: "orch", Body: "dispatched to claude/opus"}
	earlier := dispatched
	earlier.At = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		taskLocks bool
		moves     []state.Note
		want      model.Status
	}{
		"orch dispatched it":         {moves: []state.Note{dispatched}, want: model.StatusTodo},
		"a person set it":            {moves: []state.Note{{Author: "operator"}}, want: model.StatusInProgress},
		"set by hand as orch":        {moves: []state.Note{{Author: "orch"}}, want: model.StatusInProgress},
		"a person set it after orch": {moves: []state.Note{earlier, {Author: "operator"}}, want: model.StatusInProgress},
		"another orch may hold it":   {taskLocks: true, moves: []state.Note{dispatched}, want: model.StatusInProgress},
	} {
		t.Run(name, func(t *testing.T) {
			f := cappedFixture(t, 1, 5, SchedulerOptions{UseTaskLocks: tc.taskLocks})
			_, rec := sqliteRun(t, f)
			for _, note := range tc.moves {
				if err := rec.Backend.Transition(ctx, "C-1", model.StatusInProgress, note); err != nil {
					t.Fatal(err)
				}
			}
			f.s.Queue.Hydrate(map[string]model.Status{"C-1": model.StatusInProgress})
			var logs bytes.Buffer
			f.s.Log = slog.New(slog.NewTextHandler(&logs, nil))
			f.r.reclaimStranded(ctx)
			if st, err := rec.TaskStatus(ctx, "C-1"); err != nil || st != tc.want {
				t.Errorf("C-1 is %q (%v), want %q", st, err, tc.want)
			}
			warned, want := strings.Count(logs.String(), "level=WARN"), 0
			if tc.want == model.StatusInProgress {
				want = 1
			}
			if warned != want || (want == 1 && (!strings.Contains(logs.String(), "orch reset") || !strings.Contains(logs.String(), "C-1"))) {
				t.Errorf("%d warnings, want %d naming C-1 and orch reset:\n%s", warned, want, logs.String())
			}
		})
	}
}

const reclaimPR = "https://github.com/o/r/pull/7"

// inProgressByOrch is C-1 as a dispatch left it, on a real database.
func inProgressByOrch(t *testing.T) (*capFix, *state.SQLite, StateRecorder) {
	t.Helper()
	f := cappedFixture(t, 1, 5, SchedulerOptions{})
	f.answers(t, okResponse(), "true")
	real, rec := sqliteRun(t, f)
	if err := rec.Transition(context.Background(), "C-1", model.StatusInProgress, dispatchNote+"claude/opus"); err != nil {
		t.Fatal(err)
	}
	f.s.Queue.Hydrate(map[string]model.Status{"C-1": model.StatusInProgress})
	return f, real, rec
}

// An agent that exited without reporting done stays in progress while its PR's
// CI runs, with no dispatch row.
func TestATaskWaitingOnCIIsNotTakenBack(t *testing.T) {
	ctx := context.Background()
	for _, verdict := range []string{CIStatusPending, CIStatusSuccess} {
		t.Run(verdict, func(t *testing.T) {
			f, real, rec := inProgressByOrch(t)
			if err := real.SetTaskPR(ctx, "C-1", reclaimPR); err != nil {
				t.Fatal(err)
			}
			if err := real.SetTaskCIStatus(ctx, "C-1", verdict); err != nil {
				t.Fatal(err)
			}
			f.r.CI = &CIPoller{Provider: &fakeVCS{}, Backend: real}
			f.r.reclaimStranded(ctx)
			if st, err := rec.TaskStatus(ctx, "C-1"); err != nil || st != model.StatusInProgress {
				t.Errorf("C-1 is %q (%v), want in-progress", st, err)
			}
		})
	}
}

// Work its agent finished, whose push, PR or landing never got recorded.
func TestFinishedWorkIsNotTakenBack(t *testing.T) {
	ctx := context.Background()
	f, real, rec := inProgressByOrch(t)
	if err := real.RecordAttempt(ctx, state.Attempt{TaskID: "C-1", Attempt: 1, Backend: "claude", Result: "success"}); err != nil {
		t.Fatal(err)
	}
	f.r.reclaimStranded(ctx)
	if st, err := rec.TaskStatus(ctx, "C-1"); err != nil || st != model.StatusInProgress {
		t.Errorf("C-1 is %q (%v), want in-progress", st, err)
	}
}

type unreadableRows struct{ *state.SQLite }

func (unreadableRows) Task(context.Context, string) (state.TaskRuntime, error) {
	return state.TaskRuntime{}, errors.New("database is locked")
}

func TestNothingIsTakenBackWhenTheTasksCannotBeRead(t *testing.T) {
	ctx := context.Background()
	f, real, rec := inProgressByOrch(t)
	f.r.Attempts = unreadableRows{real}
	var logs bytes.Buffer
	f.s.Log = slog.New(slog.NewTextHandler(&logs, nil))
	f.r.reclaimStranded(ctx)
	if st, err := rec.TaskStatus(ctx, "C-1"); err != nil || st != model.StatusInProgress {
		t.Errorf("C-1 is %q (%v), want in-progress", st, err)
	}
	if !strings.Contains(logs.String(), "level=WARN") {
		t.Errorf("no warning:\n%s", logs.String())
	}
}

// blindOnce fails the first listing of the PRs to poll.
type blindOnce struct {
	*state.SQLite
	read bool
}

func (b *blindOnce) TasksWithPendingCI(ctx context.Context) ([]state.TaskRuntime, error) {
	if !b.read {
		b.read = true
		return nil, errors.New("database is locked")
	}
	return b.SQLite.TasksWithPendingCI(ctx)
}

// todoWithPR is C-1 released to todo with its PR's CI still to be read.
func todoWithPR(t *testing.T) (*capFix, *state.SQLite, StateRecorder) {
	t.Helper()
	f, real, rec := inProgressByOrch(t)
	ctx := context.Background()
	if err := real.SetTaskPR(ctx, "C-1", reclaimPR); err != nil {
		t.Fatal(err)
	}
	if err := rec.Transition(ctx, "C-1", model.StatusTodo, "released"); err != nil {
		t.Fatal(err)
	}
	f.s.Queue.Hydrate(map[string]model.Status{"C-1": model.StatusTodo})
	return f, real, rec
}

func TestATaskWithAnUnreadPRIsNotDispatchedFromTheBase(t *testing.T) {
	ctx := context.Background()
	f, real, rec := todoWithPR(t)
	v := &fakeVCS{status: map[string]vcs.CIState{reclaimPR: vcs.CISuccess}}
	f.r.CI = &CIPoller{Provider: v, Backend: &blindOnce{SQLite: real}, PollInterval: time.Millisecond}
	if _, err := f.run(t); err != nil {
		t.Fatal(err)
	}
	attempts, err := real.Attempts(ctx)
	if err != nil || len(attempts) != 0 {
		t.Errorf("%d dispatches (%v), want none", len(attempts), err)
	}
	if st, err := rec.TaskStatus(ctx, "C-1"); err != nil || st != model.StatusDone {
		t.Errorf("C-1 is %q (%v), want done", st, err)
	}
}

// A red verdict that stayed on a todo task is never polled: it is left for a
// person, and does not hold the run.
func TestATaskWithARedPRIsNotDispatchedFromTheBase(t *testing.T) {
	ctx := context.Background()
	f, real, _ := todoWithPR(t)
	if err := real.SetTaskCIStatus(ctx, "C-1", CIStatusFailure); err != nil {
		t.Fatal(err)
	}
	f.r.CI = &CIPoller{Provider: &fakeVCS{}, Backend: real}
	var logs bytes.Buffer
	if _, err := f.run(t); err != nil {
		t.Fatal(err)
	}
	f.s.Log = slog.New(slog.NewTextHandler(&logs, nil))
	if attempts, err := real.Attempts(ctx); err != nil || len(attempts) != 0 {
		t.Errorf("%d dispatches (%v), want none", len(attempts), err)
	}
}

// A person's send back, or move to todo, drops the PR: the task is dispatched.
func TestAPersonsReturnToTodoIsDispatched(t *testing.T) {
	ctx := context.Background()
	for name, back := range map[string]func(project.Steer) error{
		"send back": func(s project.Steer) error { _, err := s.SendBack(ctx, "C-1", "again"); return err },
		"task set": func(s project.Steer) error {
			return s.Backend.Transition(ctx, "C-1", model.StatusTodo, state.Note{Author: "operator"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, real, _ := inProgressByOrch(t)
			if err := real.SetTaskPR(ctx, "C-1", reclaimPR); err != nil {
				t.Fatal(err)
			}
			if err := real.Transition(ctx, "C-1", model.StatusDone, state.Note{Author: "claude"}); err != nil {
				t.Fatal(err)
			}
			if err := back(project.Steer{Backend: real, StateDir: t.TempDir()}); err != nil {
				t.Fatal(err)
			}
			f.s.Queue.Hydrate(map[string]model.Status{"C-1": model.StatusTodo})
			f.r.CI = &CIPoller{Provider: &fakeVCS{}, Backend: real}
			f.r.holdOpenPRs()
			if n, err := f.s.Refill(ctx); err != nil || n != 1 {
				t.Errorf("dispatched %d (%v), want 1", n, err)
			}
			if _, err := f.s.DrainWait(ctx, drainTimeout); err != nil {
				t.Fatal(err)
			}
		})
	}
}
