package engine

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/budget"
	"github.com/Guria-Studio/orch/internal/model"
)

// cappedBudget says every provider is capped until reset, and refuses blocked
// alone: a route with no budget of its own still runs.
type cappedBudget struct {
	now     func() time.Time
	reset   time.Time
	blocked string
}

func (c cappedBudget) AllCapped(context.Context) (bool, error)          { return c.now().Before(c.reset), nil }
func (c cappedBudget) EarliestReset(context.Context) (time.Time, error) { return c.reset, nil }
func (c cappedBudget) CanDispatch(_ context.Context, backend string) (budget.Decision, error) {
	return budget.Decision{OK: backend != c.blocked || !c.now().Before(c.reset), Reason: "capped", ResetAt: c.reset}, nil
}

// capFixture runs under cappedBudget for 5 hours.
func capFixture(t *testing.T, blocked string) *pauseFixture {
	t.Helper()
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{})
	c := cappedBudget{now: f.r.now, reset: f.r.now().Add(5 * time.Hour), blocked: blocked}
	f.s.Budget, f.r.Budget = c, c
	return f
}

// longSleeps counts the loop's budget sleeps. A run that waits out the reset
// takes hundreds.
func (f *pauseFixture) longSleeps() int {
	n := 0
	for _, d := range f.sleeps() {
		if d == budgetSleepChunk {
			n++
		}
	}
	return n
}

func TestAHealthyServerDispatchesWhileProvidersAreCapped(t *testing.T) {
	ran := func(t *testing.T, f *pauseFixture, dispatches, maxSleeps int) {
		t.Helper()
		f.runWithin(t, 30*time.Second)
		if f.s.Dispatched() != dispatches || f.longSleeps() > maxSleeps {
			t.Errorf("dispatched %d after %d budget sleeps, want %d after at most %d",
				f.s.Dispatched(), f.longSleeps(), dispatches, maxSleeps)
		}
	}
	t.Run("first dispatch", func(t *testing.T) {
		ran(t, capFixture(t, "codex"), 1, 0)
	})
	t.Run("a retry", func(t *testing.T) {
		f := capFixture(t, "codex")
		f.answer(t, "C-1", upstream(t, "max_turns"))
		ran(t, f, 2, 2)
	})
	t.Run("a resumed server", func(t *testing.T) {
		f := capFixture(t, "codex")
		asked := 0
		f.s.probe = func(context.Context, string) error {
			if asked++; asked == 1 {
				return errRefused
			}
			return nil
		}
		ran(t, f, 1, 3)
	})
	t.Run("a capped route reaches the budget gate", func(t *testing.T) {
		f := capFixture(t, "claude")
		start := f.r.now()
		f.runWithin(t, 30*time.Second)
		if got := f.eventsOf(EventBudgetSkip); len(got) != 1 {
			t.Errorf("budget_skip written %d times, want 1 (events %v)", len(got), f.eventTypes())
		}
		if f.s.Dispatched() != 1 || f.r.now().Sub(start) < 5*time.Hour {
			t.Errorf("dispatched %d, run lasted %s; want it to wait for the reset", f.s.Dispatched(), f.r.now().Sub(start))
		}
	})
}

// semiFixture asks about C-1, on a premium served route, with its slot taken:
// the task is approved and cannot start yet.
func semiFixture(t *testing.T) (*pauseFixture, *[]string) {
	t.Helper()
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{Mode: ModeSemi, PerProvider: map[string]int{"claude": 1}})
	premium := served(pausedServer)
	premium.IsPremium = true
	f.s.Routes["local/a"] = premium
	f.s.Routes["claude/opus"] = route(model.BackendClaude, "opus", true)
	asked := &[]string{}
	f.s.Gate = gateFunc(func(tk model.Task, _ string) Decision {
		*asked = append(*asked, tk.Model)
		return DecisionDispatch
	})
	if !f.s.Sems.TryAcquire("claude") {
		t.Fatal("no slot")
	}
	f.after(t, 0)
	f.after(t, time.Second)
	if len(*asked) != 1 {
		t.Fatalf("asked %v, want once", *asked)
	}
	return f, asked
}

func TestAYesIsForTheRouteAndTaskItWasSaidTo(t *testing.T) {
	t.Run("the same task waits without a second question", func(t *testing.T) {
		f, asked := semiFixture(t)
		f.after(t, time.Second)
		f.s.Sems.Release("claude")
		if n := f.after(t, time.Second); n != 1 || len(*asked) != 1 {
			t.Fatalf("started %d, asked %v; want 1 and one question", n, *asked)
		}
		if len(f.s.approved) != 0 {
			t.Errorf("approved = %v after the dispatch, want none", f.s.approved)
		}
	})
	t.Run("a changed model is asked again", func(t *testing.T) {
		f, asked := semiFixture(t)
		if _, err := f.s.Queue.Reload([]model.Task{task("C-1", 1, "claude/opus")}); err != nil {
			t.Fatal(err)
		}
		f.s.Sems.Release("claude")
		f.after(t, time.Second)
		if want := []string{"local/a", "claude/opus"}; !slices.Equal(*asked, want) {
			t.Errorf("asked %v, want %v", *asked, want)
		}
	})
	t.Run("a changed route is asked again", func(t *testing.T) {
		f, asked := semiFixture(t)
		changed := f.s.Routes["local/a"]
		changed.CLIModel = "another"
		f.s.Routes["local/a"] = changed
		f.s.Sems.Release("claude")
		f.after(t, time.Second)
		if len(*asked) != 2 {
			t.Errorf("asked %v, want twice", *asked)
		}
	})
	t.Run("a block drops it", func(t *testing.T) {
		f, asked := semiFixture(t)
		ctx := context.Background()
		f.s.blockAtDispatch(ctx, task("C-1", 1, "local/a"), f.s.Routes["local/a"], "no spec")
		if err := f.s.Queue.MarkTodo("C-1"); err != nil {
			t.Fatal(err)
		}
		f.s.Sems.Release("claude")
		f.after(t, time.Second)
		if len(*asked) != 2 {
			t.Errorf("asked %v, want twice", *asked)
		}
	})
	t.Run("a block from outside drops it", func(t *testing.T) {
		f, asked := semiFixture(t)
		if err := f.s.Queue.MarkBlocked("C-1"); err != nil {
			t.Fatal(err)
		}
		f.after(t, time.Second)
		if err := f.s.Queue.MarkTodo("C-1"); err != nil {
			t.Fatal(err)
		}
		f.s.Sems.Release("claude")
		f.after(t, time.Second)
		if len(*asked) != 2 {
			t.Errorf("asked %v, want twice", *asked)
		}
	})
}

// A slot freed while an answer is old must not go to a task of lower priority.
func TestAFreedSlotGoesToTheServedTaskOfHigherPriority(t *testing.T) {
	f := newPauseFixture(t, []model.Task{
		task("C-1", 1, "claude/opus"), task("C-2", 2, "local/a"), task("C-3", 3, "claude/opus"),
	}, SchedulerOptions{GlobalMax: 1})
	write(t, filepath.Join(f.fakeDir, "C-1"+fakeSleepExt), "0.3")
	if n := f.after(t, 0); n != 1 {
		t.Fatalf("started %d, want C-1", n)
	}
	f.after(t, 0) // takes the first answer
	f.after(t, 6*time.Second)
	f.after(t, 0)
	if _, err := f.s.DrainWait(context.Background(), 30*time.Second); err != nil {
		t.Fatal(err)
	}
	// Eleven seconds after the first answer.
	f.after(t, 5*time.Second)
	var last string
	if got := f.eventsOf(EventDispatch); len(got) > 0 {
		last = got[len(got)-1].taskID
	}
	if last != "C-2" {
		t.Errorf("the freed slot went to %q, want C-2", last)
	}
}

func TestMessagesOfAServerThatComesAndGoes(t *testing.T) {
	// resumedOnce pauses the server, announced, and brings it back, then
	// fails it again a minute later: a muted pause.
	muted := func(t *testing.T) *pauseFixture {
		t.Helper()
		f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{PerProvider: map[string]int{"claude": 1}})
		if !f.s.Sems.TryAcquire("claude") {
			t.Fatal("no slot")
		}
		f.pause(t)
		f.probe.set(nil)
		for range 2 {
			f.after(t, 15*time.Second)
			f.after(t, 100*time.Millisecond)
		}
		f.probe.set(errRefused)
		f.after(t, time.Minute)
		f.after(t, 100*time.Millisecond)
		if len(f.notify.downs) != 1 || len(f.notify.backs) != 1 || len(f.eventsOf(EventRoutePaused)) != 2 {
			t.Fatalf("downs %v backs %v", f.notify.downs, f.notify.backs)
		}
		return f
	}
	comeBack := func(f *pauseFixture, t *testing.T) {
		t.Helper()
		f.probe.set(nil)
		for range 3 {
			f.after(t, 15*time.Second)
			f.after(t, 100*time.Millisecond)
		}
		if len(f.eventsOf(EventRouteResumed)) != 2 {
			t.Fatal("the server did not resume")
		}
	}
	t.Run("a muted pause that ends says nothing", func(t *testing.T) {
		f := muted(t)
		comeBack(f, t)
		if len(f.notify.downs) != 1 || len(f.notify.backs) != 1 {
			t.Errorf("downs %v backs %v, want one of each", f.notify.downs, f.notify.backs)
		}
	})
	t.Run("a muted pause that lasts is announced", func(t *testing.T) {
		f := muted(t)
		f.after(t, 9*time.Minute)
		f.after(t, 100*time.Millisecond)
		if len(f.notify.downs) != 1 {
			t.Fatalf("announced before 10 minutes: %v", f.notify.downs)
		}
		f.after(t, time.Minute)
		f.after(t, time.Minute)
		if len(f.notify.downs) != 2 {
			t.Fatalf("downs = %v, want the muted pause announced once", f.notify.downs)
		}
		comeBack(f, t)
		if len(f.notify.backs) != 2 {
			t.Errorf("backs = %v, want this one's too", f.notify.backs)
		}
	})
}

func TestAnAnswerSentBeforeThePauseSaysNothingOfIt(t *testing.T) {
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{})
	ctx := context.Background()
	f.s.pauseServer(ctx, pausedServer, pauseDown, "C-1", "claude", errRefused)
	before := f.s.now().Add(-time.Second)
	for range serverUpsToResume {
		f.s.takeAnswer(ctx, probeAnswer{server: pausedServer, sent: before})
	}
	if got := f.eventsOf(EventRouteResumed); len(got) != 0 {
		t.Errorf("resumed on answers from before the pause: %v", got)
	}
}

func TestWorkAnEarlierRunLeftWaitsForNoServer(t *testing.T) {
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{})
	ctx := context.Background()
	f.s.pauseServer(ctx, pausedServer, pauseDown, "C-1", "claude", errRefused)
	tk, r := task("C-1", 1, "local/a"), f.s.Routes["local/a"]
	if !f.s.serverHolds(ctx, tk, r) {
		t.Fatal("a paused server holds its task")
	}
	f.s.unverified = map[string]unverifiedWork{"C-1": {}}
	if f.s.serverHolds(ctx, tk, r) {
		t.Error("work to verify with no agent waits for the server")
	}
}

func TestAServerThatAnswersDropsTheServerReason(t *testing.T) {
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{})
	ctx := context.Background()
	tk, r := task("C-1", 1, "local/a"), f.s.Routes["local/a"]
	f.s.serverHolds(ctx, tk, r)
	if f.s.deferReasons["C-1"] == "" {
		t.Fatal("no reason while the server is asked")
	}
	f.s.pollServers(ctx)
	if f.s.serverHolds(ctx, tk, r) || f.s.deferReasons["C-1"] != "" {
		t.Errorf("reason = %q, want none", f.s.deferReasons["C-1"])
	}
}

// The probe's answer is taken before the retries, so a retry goes on the very
// tick its server comes back.
func TestADueRetryGoesOnTheTickItsServerResumes(t *testing.T) {
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{})
	f.pause(t)
	f.s.retryQueue = append(f.s.retryQueue, RetryItem{Task: task("C-1", 1, "local/a"), Route: f.s.Routes["local/a"], Attempt: 2})
	f.probe.set(nil)
	f.after(t, 15*time.Second) // first up
	f.after(t, 100*time.Millisecond)
	f.after(t, 15*time.Second) // asks the second
	if n := f.after(t, 100*time.Millisecond); n != 1 {
		t.Errorf("started %d on the tick of the resume, want 1", n)
	}
}
