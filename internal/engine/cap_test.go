package engine

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/collide"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/vcs"
)

const capReason = "hand-over cap reached"

type capNotifier struct {
	pauseNotifier
	capped []string
	handed [][]string
	onCap  func()
}

func (n *capNotifier) HandoverCapped(_ context.Context, task string, _ int, handed []string) {
	n.capped = append(n.capped, task)
	n.handed = append(n.handed, slices.Clone(handed))
	if n.onCap != nil {
		n.onCap()
	}
}

type capFix struct {
	*runnerFixture
	said *capNotifier
	ids  []string
}

// cappedFixture has small tasks C-1..C-n, each of which hands over at its first
// failure, under a cap of max hand-overs.
func cappedFixture(t *testing.T, n, max int, opts SchedulerOptions) *capFix {
	t.Helper()
	var tasks []model.Task
	var ids []string
	responses := map[string]fakeResponse{}
	bad := failResponse("500 internal server error")
	bad.out += "\n"
	for i := range n {
		id := "C-" + string(rune('1'+i))
		ids = append(ids, id)
		tasks = append(tasks, task(id, 1, "claude/opus"))
		responses[id] = bad
	}
	f := &capFix{runnerFixture: newRunnerFixture(t, tasks, responses, opts), said: &capNotifier{}, ids: ids}
	smallRoutes(f.reapFixture)
	one := 1
	f.s.Opts.Cfg.Retry.Transient.MaxAttempts = &one
	f.s.Opts.Cfg.Supervision.MaxHandovers = max
	f.s.Notify = f.said
	return f
}

// run walks the loop to its end, which for a capped run is an error.
func (f *capFix) run(t *testing.T) (int, error) {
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
		return got.code, got.err
	case <-time.After(60 * time.Second):
		t.Fatal("the run loop did not finish")
		return 0, nil
	}
}

func (f *capFix) events(kind string) []recordedEvent {
	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	var out []recordedEvent
	for _, e := range f.backend.events {
		if e.eventType == kind {
			out = append(out, e)
		}
	}
	return out
}

// wantCapped checks a run that ended at a cap of max.
func (f *capFix) wantCapped(t *testing.T, max int, code int, err error) string {
	t.Helper()
	detail := capReason + " (" + string(rune('0'+max)) + " in this run)"
	if code != 1 || err == nil {
		t.Fatalf("run = %d, %v, want exit 1 and an error", code, err)
	}
	end := f.events(EventRunEnded)
	if len(end) != 1 || end[0].extra["reason"] != endStuck || end[0].extra["detail"] != detail {
		t.Errorf("run_ended = %v, want stuck, %q", end, detail)
	}
	if n := len(f.events(EventEscalate)); n != max {
		t.Errorf("%d hand-overs, want %d", n, max)
	}
	capped := f.events(EventHandoverCapped)
	if len(capped) == 0 {
		t.Fatal("no handover_capped")
	}
	id := capped[0].taskID
	if got := capped[0].extra; got["from_route"] != "claude/opus" || got["route"] != sonnetKey ||
		got["cause"] != causeFailed || got["count"] != max {
		t.Errorf("handover_capped = %v", got)
	}
	if status, _ := f.s.Queue.Status(id); status != model.StatusBlocked {
		t.Errorf("%s = %s, want blocked", id, status)
	}
	// The person learns all three from the last lines and from the message.
	said := err.Error()
	for _, e := range f.events(EventEscalate) {
		if !strings.Contains(said, e.taskID) {
			t.Errorf("the run's last lines %q do not name %s", said, e.taskID)
		}
		if len(f.said.handed) != 1 || !slices.Contains(f.said.handed[0], e.taskID) {
			t.Errorf("the message names %v, want %s", f.said.handed, e.taskID)
		}
	}
	if !strings.Contains(said, detail) || !strings.Contains(said, "`orch run`") {
		t.Errorf("the run's last lines = %q, want the cap and how to go on", said)
	}
	if !slices.Equal(f.said.capped, []string{id}) {
		t.Errorf("notified of %v, want %s", f.said.capped, id)
	}
	// Nothing starts after it, and what did not finish is todo.
	after := false
	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	for _, e := range f.backend.events {
		after = after || e.eventType == EventHandoverCapped
		if after && e.eventType == EventDispatch {
			t.Errorf("%s was dispatched after the cap", e.taskID)
		}
	}
	for _, other := range f.ids {
		if status := f.backend.status[other]; other != id && status == model.StatusInProgress {
			t.Errorf("%s is left in_progress", other)
		}
	}
	return id
}

func TestTheCapLetsThreeThroughAndStopsTheRun(t *testing.T) {
	f := cappedFixture(t, 5, 3, SchedulerOptions{PerProvider: map[string]int{"claude": 4}, UseTaskLocks: true})
	code, err := f.run(t)
	blocked := f.wantCapped(t, 3, code, err)

	// The fifth stays todo, unless a slot was free for it before the cap: then
	// it failed too, and nothing takes it over.
	started := slices.ContainsFunc(f.events(EventDispatch), func(e recordedEvent) bool { return e.taskID == "C-5" })
	want := model.StatusTodo
	if started {
		want = model.StatusBlocked
	}
	if status, _ := f.s.Queue.Status("C-5"); blocked != "C-5" && status != want {
		t.Errorf("C-5 = %s, want %s (started: %v)", status, want, started)
	}
	// Another run can take every task.
	for _, id := range f.ids {
		lock, err := TryAcquireTaskLock(f.s.Opts.StateDir, id)
		if err != nil || lock == nil {
			t.Fatalf("%s is still locked: %v", id, err)
		}
		lock.Release()
	}
}

func TestACapOfZeroNeverStops(t *testing.T) {
	f := cappedFixture(t, 5, 0, SchedulerOptions{})
	code, err := f.run(t)
	if code != 0 || err != nil {
		t.Errorf("run = %d, %v", code, err)
	}
	if n := len(f.events(EventEscalate)); n != 5 {
		t.Errorf("%d hand-overs, want 5", n)
	}
	if n := len(f.events(EventHandoverCapped)); n != 0 {
		t.Errorf("%d handover_capped with no cap", n)
	}
}

func TestARunningAgentFinishesAfterTheCap(t *testing.T) {
	f := cappedFixture(t, 3, 1, SchedulerOptions{})
	slow := okResponse()
	write(t, filepath.Join(f.fakeDir, "C-3"+fakeOutExt), slow.out+"\n")
	write(t, filepath.Join(f.fakeDir, "C-3"+fakeExitExt), slow.exitCode)
	write(t, filepath.Join(f.fakeDir, "C-3.sh"), "sleep 2")

	code, err := f.run(t)

	f.wantCapped(t, 1, code, err)
	if status, _ := f.s.Queue.Status("C-3"); status != model.StatusDone {
		t.Errorf("C-3 = %s, want done", status)
	}
}

// A provider that is capped and a server that is paused would each be waited
// for; a capped run waits for neither.
func TestTheCapDoesNotWaitForABudgetOrAServer(t *testing.T) {
	f := cappedFixture(t, 4, 1, SchedulerOptions{PerProvider: map[string]int{"claude": 4, "codex": 1, "pi": 1}})
	f.s.Routes["codex/x"] = route(model.BackendCodex, "x", false)
	f.s.Routes["local/a"] = served(pausedServer)
	probe := &fakeProbe{}
	probe.set(errRefused)
	f.s.probe, f.s.spawnProbe = probe.probe, func(fn func()) { fn() }
	t.Cleanup(f.s.stopProbes)
	tasks := f.s.Queue.AllTasks()
	tasks[2].Model, tasks[3].Model = "codex/x", "local/a"
	q, err := NewTaskQueue(tasks)
	if err != nil {
		t.Fatal(err)
	}
	f.s.Queue = q
	// And C-3 waits for a retry, five hours off.
	f.s.retryQueue = []RetryItem{{Task: tasks[2], Route: f.s.Routes["codex/x"], Attempt: 2,
		EarliestAt: f.r.now().Add(5 * time.Hour)}}
	f.s.Budget = cappedBudget{blocked: "codex", now: f.r.now, reset: f.r.now().Add(5 * time.Hour)}

	before := 0
	f.said.onCap = func() { before = len(f.sleeps()) }

	code, err := f.run(t)

	f.wantCapped(t, 1, code, err)
	// Ticks pass while an agent runs; a wait for a budget or a server is longer.
	for _, d := range f.sleeps()[before:] {
		if d > tickInterval {
			t.Fatalf("the run slept %v after the cap", d)
		}
	}
	for _, id := range []string{"C-3", "C-4"} {
		if status, _ := f.s.Queue.Status(id); status != model.StatusTodo {
			t.Errorf("%s = %s, want todo", id, status)
		}
	}
}

// With a drain asked for, the run stops as asked, and the cap is still told.
func TestTheCapDuringADrain(t *testing.T) {
	f := cappedFixture(t, 2, 1, SchedulerOptions{})
	if _, err := f.s.Refill(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.s.StartDraining()

	_, err := f.run(t)

	if err != nil {
		t.Errorf("run: %v", err)
	}
	if end := f.events(EventRunEnded); len(end) != 1 || end[0].extra["reason"] != endStopped {
		t.Errorf("run_ended = %v, want stopped", end)
	}
	if len(f.said.capped) != 1 {
		t.Errorf("notified %v, want the one capped", f.said.capped)
	}
}

func TestACappedRunEndsWithAPRStillPending(t *testing.T) {
	const pr = "https://github.com/o/r/pull/1"
	ci := newCIFixture(t, pendingRow("C-3", pr, 0))
	f := cappedFixture(t, 3, 1, SchedulerOptions{})
	ci.vcs.status[pr] = vcs.CIPending
	f.r.CI = ci.poller
	// C-3 is waiting on CI, not on an agent.
	f.s.Queue.Hydrate(map[string]model.Status{"C-3": model.StatusInProgress})

	code, err := f.run(t)

	f.wantCappedRun(t, code, err)
}

func (f *capFix) wantCappedRun(t *testing.T, code int, err error) {
	t.Helper()
	end := f.events(EventRunEnded)
	if code != 1 || err == nil || len(end) != 1 || end[0].extra["reason"] != endStuck {
		t.Errorf("run = %d, %v, ended %v, want a capped end", code, err, end)
	}
}

func TestACappedRunReopensNothing(t *testing.T) {
	const pr = "https://github.com/o/r/pull/1"
	t.Run("red CI", func(t *testing.T) {
		f := newCIFixture(t, pendingRow("C-1", pr, 0))
		f.vcs.status[pr] = vcs.CIFailure
		f.s.capped = true
		if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
			t.Fatal(err)
		}
		if n := len(f.s.RetryQueue()); n != 0 {
			t.Errorf("%d queued", n)
		}
	})
	t.Run("conflict", func(t *testing.T) {
		f, _, _ := conflictFixture(t, true)
		f.s.capped = true
		if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
			t.Fatal(err)
		}
		if n := len(f.s.RetryQueue()); n != 0 {
			t.Errorf("%d queued", n)
		}
	})
	t.Run("semantic collision", func(t *testing.T) {
		f, _ := semanticCIFixture(t, collide.ModeBlock)
		f.s.capped = true
		if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
			t.Fatal(err)
		}
		if n := len(f.s.RetryQueue()); n != 0 {
			t.Errorf("%d queued", n)
		}
	})
}

// A retry waiting out its backoff when the cap ends the run is left for the
// next one, which is what the run's message promises.
func TestACappedRunLeavesItsQueuedRetryForTheNextRun(t *testing.T) {
	ctx := context.Background()
	f := cappedFixture(t, 2, 1, SchedulerOptions{})
	f.s.Opts.Cfg.Retry.Transient.MaxAttempts = nil
	f.s.Opts.Cfg.Supervision.SmallAttempts = 1
	f.s.Routes["claude/big"] = route(model.BackendClaude, "big", false)
	bad := failResponse("500 internal server error")
	write(t, filepath.Join(f.fakeDir, "N-1"+fakeOutExt), bad.out+"\n")
	write(t, filepath.Join(f.fakeDir, "N-1"+fakeExitExt), bad.exitCode)
	write(t, filepath.Join(f.fakeDir, "N-1.sh"), "sleep 1") // fails after the cap
	tasks := append(f.s.Queue.AllTasks(), task("N-1", 1, "claude/big"))
	q, err := NewTaskQueue(tasks)
	if err != nil {
		t.Fatal(err)
	}
	f.s.Queue = q
	db, _, err := state.Open(ctx, filepath.Join(t.TempDir(), "orch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	real := state.NewSQLite(db, "p", t.TempDir())
	if err := real.Bootstrap(ctx, tasks); err != nil {
		t.Fatal(err)
	}
	rec := NewStateRecorder(real)
	f.s.Backend = rec
	f.r.Dispatches, f.r.Attempts, f.r.Statuses = real, real, rec

	if _, err := f.run(t); err == nil {
		t.Fatal("the run did not reach its cap")
	}
	if len(f.s.RetryQueue()) == 0 {
		t.Fatal("nothing was queued when the run ended")
	}
	for _, item := range f.s.RetryQueue() {
		if st, err := rec.TaskStatus(ctx, item.Task.ID); err != nil || st != model.StatusTodo {
			t.Errorf("%s is %q (%v) after the capped run, want todo", item.Task.ID, st, err)
		}
	}
}
