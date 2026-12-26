package engine

import (
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
)

// --stop-after (F31.2.T3): no new dispatch once the time is up, on the run's
// injected clock. The fake child runs in real time while that clock leaps.

const endedStopAfter = "run_ended / map[detail:stop-after reason:stopped]"

func (f *runnerFixture) slow(t *testing.T, id string) {
	t.Helper()
	write(t, f.fakeDir+"/"+id+".sleep", "1")
}

func (f *runnerFixture) wantLastMove(t *testing.T, id string, want model.Status) {
	t.Helper()
	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	var last model.Status
	for _, m := range f.backend.transitions {
		if m.taskID == id {
			last = m.to
		}
	}
	if last != want {
		t.Errorf("%s was last moved to %q, want %q", id, last, want)
	}
}

func TestStopAfterFinishesWhatRunsAndStartsNothingNew(t *testing.T) {
	f := newRunnerFixture(t, []model.Task{task("C-1", 1, "claude/opus"), task("C-2", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse(), "C-2": okResponse()},
		SchedulerOptions{GlobalMax: 1, StopAfter: time.Second})
	f.slow(t, "C-1")

	code, err := f.run(t, nil)
	if err != nil || code != 0 {
		t.Fatalf("code %d, err %v", code, err)
	}
	if got := f.started(); len(got) != 1 {
		t.Errorf("started %v, want C-1 alone", got)
	}
	f.wantStatus(t, map[string]model.Status{"C-1": model.StatusDone, "C-2": model.StatusTodo})
	f.wantRunEvents(t, endedStopAfter)
}

func TestStopAfterStartsNoRetry(t *testing.T) {
	f := newRunnerFixture(t, []model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": failResponse("boom")}, SchedulerOptions{StopAfter: time.Second})
	f.slow(t, "C-1")
	// What the database says of a task whose attempt failed.
	f.backend.status = map[string]model.Status{"C-1": model.StatusInProgress}

	if _, err := f.run(t, nil); err != nil {
		t.Fatal(err)
	}
	if got := f.started(); len(got) != 1 {
		t.Errorf("started %v, want one attempt", got)
	}
	f.wantLastMove(t, "C-1", model.StatusTodo)
	f.wantRunEvents(t, endedStopAfter)
}

// A route whose server is down does not keep the run past its time.
func TestStopAfterDoesNotWaitForAPausedServer(t *testing.T) {
	f := newRunnerFixture(t, []model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()}, SchedulerOptions{StopAfter: time.Hour})
	r := route(model.BackendClaude, "opus", false)
	server := pausedServer
	r.Server = &server
	f.s.Routes["claude/opus"] = r
	probe := &fakeProbe{}
	probe.set(errRefused)
	f.s.probe, f.s.spawnProbe = probe.probe, func(run func()) { run() }

	if _, err := f.run(t, nil); err != nil {
		t.Fatal(err)
	}
	if got := f.started(); len(got) != 0 {
		t.Errorf("started %v", got)
	}
	f.endedOnce(t)
	if end := f.backend.events[len(f.backend.events)-1].extra; end["detail"] != "stop-after" {
		t.Errorf("run_ended = %v", end)
	}
}

// The queue emptied before the time was up, or while the last task ran: the
// run finished, and says that.
func TestStopAfterAFinishedRunIsFinished(t *testing.T) {
	f := newRunnerFixture(t, []model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()}, SchedulerOptions{StopAfter: time.Second})
	f.slow(t, "C-1")
	if _, err := f.run(t, nil); err != nil {
		t.Fatal(err)
	}
	f.wantRunEvents(t, EventSprintDone, endedFinished)
}
