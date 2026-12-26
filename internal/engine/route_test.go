package engine

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/collide"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/vcs"
)

const handedRoute = "claude/big"

// handOver puts on record that task id left route from for handedRoute, and
// gives the scheduler that route.
func handOver(t *testing.T, s *Scheduler, id, from string) {
	t.Helper()
	s.Routes[handedRoute] = route(model.BackendClaude, "big", false)
	if err := s.Backend.AppendEngineEvent(context.Background(), "earlier", EventEscalate, id, "claude",
		map[string]any{"attempt": 3, "from_route": from, "to_route": handedRoute, "cause": "attempt", "after_s": 5}); err != nil {
		t.Fatal(err)
	}
}

func (s *Scheduler) dispatchedModels() []string {
	var out []string
	for _, e := range s.InFlight() {
		out = append(out, e.Route.CLIModel)
	}
	return out
}

// startOn refills once and reports the models the started children run.
func startOn(t *testing.T, f *reapFixture) []string {
	t.Helper()
	if _, err := f.s.Refill(context.Background()); err != nil {
		t.Fatalf("Refill: %v", err)
	}
	models := f.s.dispatchedModels()
	if _, err := f.s.DrainWait(context.Background(), 30*time.Second); err != nil {
		t.Fatalf("DrainWait: %v", err)
	}
	return models
}

func handedFixture(t *testing.T) *reapFixture {
	t.Helper()
	f := newReapFixture(t, []model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()}, SchedulerOptions{})
	return f
}

// A new run, or a task put back to todo, has nothing in memory: the record
// says where the task goes.
func TestATaskHandedOverIsDispatchedOnItsNewRoute(t *testing.T) {
	f := handedFixture(t)
	handOver(t, f.s, "C-1", "claude/opus")
	escalation, smaller := "claude/opus", "claude/small"
	big := f.s.Routes[handedRoute]
	big.EscalationModel, big.Failover = &escalation, []string{smaller, "claude/opus"}
	f.s.Routes[handedRoute] = big
	small := route(model.BackendClaude, "tiny", false)
	size := model.TaskSizeSmall
	small.TaskSize = &size
	f.s.Routes[smaller] = small

	if _, err := f.s.Refill(context.Background()); err != nil {
		t.Fatal(err)
	}
	in := slices.Collect(maps.Values(f.s.InFlight()))
	if len(in) != 1 || in[0].Route.CLIModel != "big" {
		t.Fatalf("running %v, want the hand-over's route", f.s.dispatchedModels())
	}
	if r := in[0].Route; r.EscalationModel != nil || len(r.Failover) != 1 || r.Failover[0] != "claude/opus" {
		t.Errorf("route = %+v, want no escalation and no small failover", r)
	}
	if in[0].Task.Model != "claude/opus" {
		t.Errorf("the task's model = %q, want the one tasks.json names", in[0].Task.Model)
	}
}

func TestARedCIRunsOnTheHandedRoute(t *testing.T) {
	const url = "https://github.com/o/r/pull/1"
	f := newCIFixture(t, pendingRow("C-1", url, 0))
	handOver(t, f.s, "C-1", "claude/opus")
	f.vcs.status[url] = vcs.CIFailure
	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatal(err)
	}
	wantQueuedOn(t, f.s, "big")
}

func TestAConflictRunsOnTheHandedRoute(t *testing.T) {
	f, _, _ := conflictFixture(t, true)
	handOver(t, f.s, "C-2", "claude/opus")
	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatal(err)
	}
	wantQueuedOn(t, f.s, "big")
}

func TestASemanticCollisionRunsOnTheHandedRoute(t *testing.T) {
	f, _ := semanticCIFixture(t, collide.ModeBlock)
	handOver(t, f.s, "C-2", "claude/opus")
	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatal(err)
	}
	wantQueuedOn(t, f.s, "big")
}

func wantQueuedOn(t *testing.T, s *Scheduler, cliModel string) {
	t.Helper()
	q := s.RetryQueue()
	if len(q) != 1 || q[0].Route.CLIModel != cliModel {
		t.Fatalf("retry queue = %+v, want one attempt on %s", q, cliModel)
	}
}

// X, then Y, then X again: the hand-over from X does not come back. The
// edit is on record by whoever saw it: `orch task edit` and atomize write it,
// and a run that finds the model changed writes it itself.
func TestAModelEditedAndBackDoesNotReviveTheHandover(t *testing.T) {
	for _, by := range []string{"a command", "a reload"} {
		t.Run(by, func(t *testing.T) {
			f := handedFixture(t)
			handOver(t, f.s, "C-1", "claude/opus")
			f.s.Routes["claude/y"] = route(model.BackendClaude, "y", false)
			r := NewRunner(f.s)
			if by == "a command" {
				if err := f.s.Backend.AppendEngineEvent(context.Background(), "", project.EventTaskEdited, "C-1", "",
					map[string]any{"source": "cli", "fields": []string{"model"}}); err != nil {
					t.Fatal(err)
				}
			} else {
				for _, m := range []string{"claude/y", "claude/opus"} {
					r.ReloadTasks = func(context.Context) ([]model.Task, bool, error) {
						return []model.Task{task("C-1", 1, m)}, true, nil
					}
					r.reloadTasks(context.Background())
				}
			}
			if got := startOn(t, f); len(got) != 1 || got[0] != "opus" {
				t.Errorf("running %v, want the task's own route", got)
			}
		})
	}
}

func TestSemiModeAsksAboutAPremiumHandoverInBothQueues(t *testing.T) {
	for _, queue := range []string{"ready", "retry"} {
		for _, answer := range []Decision{DecisionDispatch, DecisionDefer} {
			f := handedFixture(t)
			f.s.Opts.Mode = ModeSemi
			var asked []string
			f.s.Gate = gateFunc(func(tk model.Task, _ string) Decision { asked = append(asked, tk.Model); return answer })
			handOver(t, f.s, "C-1", "claude/opus")
			f.s.Routes[handedRoute] = route(model.BackendClaude, "big", true)
			if queue == "retry" {
				tk, _ := f.s.Queue.Task("C-1")
				f.s.retryQueue = []RetryItem{{Task: tk, Route: f.s.Routes[handedRoute], Attempt: 3, Ask: true}}
			}
			got := startOn(t, f)
			if len(asked) != 1 || asked[0] != handedRoute {
				t.Errorf("%s queue: asked about %v, want once about %s", queue, asked, handedRoute)
			}
			if answer == DecisionDispatch && (len(got) != 1 || got[0] != "big") {
				t.Errorf("%s queue: running %v after a yes", queue, got)
			}
			if answer == DecisionDefer && (len(got) != 0 || len(f.s.RetryQueue()) != 0 || !f.s.deferred["C-1"]) {
				t.Errorf("%s queue: running %v, queued %d after a defer", queue, got, len(f.s.RetryQueue()))
			}
		}
	}
}

func TestATasksEventsAreReadOnce(t *testing.T) {
	f := handedFixture(t)
	handOver(t, f.s, "C-1", "claude/opus")
	f.s.Sems.TryAcquire("claude")
	for range 3 {
		f.s.Sems.TryAcquire("claude")
	}
	for range 20 {
		if _, err := f.s.Refill(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.backend.eventReads; n != 1 {
		t.Errorf("read the task's events %d times in 20 ticks, want once", n)
	}
}

// A second process writes to the same log; the run's cursor sees it.
func TestASecondWritersEventIsSeen(t *testing.T) {
	f := handedFixture(t)
	f.s.Routes[handedRoute] = route(model.BackendClaude, "big", false)
	tk, _ := f.s.Queue.Task("C-1")
	if key, _, _, err := f.s.currentRoute(context.Background(), tk); err != nil || key != "claude/opus" {
		t.Fatalf("route = %q, %v", key, err)
	}
	handOver(t, f.s, "C-1", "claude/opus")
	r := NewRunner(f.s)
	r.Requests = eventLog{{ID: 1, EventType: EventEscalate, TaskID: "C-1"}}
	r.takeStopRequests(context.Background())
	if key, _, _, err := f.s.currentRoute(context.Background(), tk); err != nil || key != handedRoute {
		t.Errorf("route = %q, %v; want the one written since", key, err)
	}
}

type eventLog []project.Event

func (l eventLog) LatestEventID(context.Context) (int64, error) { return 0, nil }

func (l eventLog) EventsSince(_ context.Context, after int64, _ int) ([]project.Event, error) {
	if after > 0 {
		return nil, nil
	}
	return l, nil
}

func TestAHandoverThatCannotBeReadDispatchesNothing(t *testing.T) {
	f := handedFixture(t)
	handOver(t, f.s, "C-1", "claude/opus")
	f.backend.eventsErr = errors.New("database is locked")
	if got := startOn(t, f); len(got) != 0 {
		t.Fatalf("running %v on a failed read", got)
	}
	f.backend.eventsErr = nil
	if got := startOn(t, f); len(got) != 1 || got[0] != "big" {
		t.Errorf("running %v once the read works", got)
	}
}

func TestAHandoverToARouteThatIsGoneBlocks(t *testing.T) {
	f := handedFixture(t)
	handOver(t, f.s, "C-1", "claude/opus")
	delete(f.s.Routes, handedRoute)
	if got := startOn(t, f); len(got) != 0 {
		t.Fatalf("running %v, want nothing on the old route", got)
	}
	if status, _ := f.s.Queue.Status("C-1"); status != model.StatusBlocked {
		t.Errorf("status = %s, want blocked", status)
	}
}

// The third attempt's escalation is put on record with its cause, so it is
// remembered.
func TestTheThirdAttemptEscalationIsRemembered(t *testing.T) {
	f := handedFixture(t)
	f.s.Routes[handedRoute] = route(model.BackendClaude, "big", false)
	to := handedRoute
	own := f.s.Routes["claude/opus"]
	own.EscalationModel = &to
	f.s.Routes["claude/opus"] = own
	tk, _ := f.s.Queue.Task("C-1")
	entry := &InFlight{Task: tk, Route: own, Attempt: 2}
	out := Outcome{Duration: 90 * time.Second}
	if err := f.s.queueRetry(context.Background(), entry, RetryDecision{
		Retry: true, Escalated: true, ToRouteKey: handedRoute, Route: f.s.Routes[handedRoute], Attempt: 3,
	}, out); err != nil {
		t.Fatal(err)
	}
	events, err := f.backend.TaskEvents(context.Background(), "C-1")
	if err != nil {
		t.Fatal(err)
	}
	h, ok := project.CurrentHandover(tk, events)
	if !ok || h.To != handedRoute || h.Cause != "attempt" || h.AfterS != 90 {
		t.Errorf("on record: %+v, %v", h, ok)
	}
	if q := f.s.RetryQueue(); len(q) != 1 || !q[0].Ask {
		t.Errorf("retry queue = %+v, want one item to ask about", q)
	}
}
