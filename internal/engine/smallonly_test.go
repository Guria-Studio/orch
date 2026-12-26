package engine

import (
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
)

// --small (F31.2.T3): a run that starts only the tasks whose route is small.

func smallOnly(t *testing.T, tasks []model.Task, responses map[string]fakeResponse) *runnerFixture {
	t.Helper()
	f := newRunnerFixture(t, tasks, responses, SchedulerOptions{OnlySmall: true})
	small := route(model.BackendClaude, "haiku", false)
	small.TaskSize = strp(model.TaskSizeSmall)
	f.s.Routes["small/a"] = small
	f.s.Routes[sonnetKey] = route(model.BackendClaude, "claude-sonnet-5", false)
	return f
}

func (f *runnerFixture) started() []string {
	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	var out []string
	for _, e := range f.backend.events {
		if e.eventType == EventDispatch {
			out = append(out, e.taskID)
		}
	}
	return out
}

func (f *runnerFixture) wantStatus(t *testing.T, want map[string]model.Status) {
	t.Helper()
	for id, st := range want {
		if got, _ := f.s.Queue.Status(id); got != st {
			t.Errorf("%s is %q, want %q", id, got, st)
		}
	}
}

// A normal task is left alone, what depends on it waits, and the run ends.
func TestOnlySmallStartsSmallRoutesAndEnds(t *testing.T) {
	f := smallOnly(t, []model.Task{
		task("S-1", 1, "small/a"),
		task("N-1", 1, "claude/opus"),
		task("D-1", 2, "small/a", "N-1"),
	}, map[string]fakeResponse{"S-1": okResponse(), "N-1": okResponse(), "D-1": okResponse()})

	if _, err := f.run(t, nil); err != nil {
		t.Fatal(err)
	}
	f.endedOnce(t)
	if got := f.started(); len(got) != 1 || got[0] != "S-1" {
		t.Errorf("started %v, want S-1 alone", got)
	}
	f.wantStatus(t, map[string]model.Status{"S-1": model.StatusDone, "N-1": model.StatusTodo, "D-1": model.StatusTodo})
	if !strings.Contains(f.logs.String(), "not small") || !strings.Contains(f.logs.String(), "N-1") {
		t.Errorf("the run does not say what it left:\n%s", f.logs.String())
	}
}

// A task handed over in an earlier run runs on a stronger route now.
func TestOnlySmallDoesNotStartAHandedOverTask(t *testing.T) {
	f := smallOnly(t, []model.Task{task("C-1", 1, "small/a")}, map[string]fakeResponse{"C-1": okResponse()})
	f.s.Routes[handedRoute] = route(model.BackendClaude, "big", false)
	if err := f.s.Backend.AppendEngineEvent(t.Context(), "earlier", EventEscalate, "C-1", "claude",
		map[string]any{"attempt": 3, "from_route": "small/a", "to_route": handedRoute, "cause": "attempt", "after_s": 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.run(t, nil); err != nil {
		t.Fatal(err)
	}
	if got := f.started(); len(got) != 0 {
		t.Errorf("started %v, want nothing", got)
	}
}

// The hand-over made during the run waits in the retry queue: the run ends
// without it, and the task goes back to todo.
func TestOnlySmallDoesNotStartTheHandOverItMakes(t *testing.T) {
	bad := failResponse("boom")
	bad.out += "\n"
	f := smallOnly(t, []model.Task{task("C-1", 1, "small/a")}, map[string]fakeResponse{"C-1": bad})
	f.s.Opts.Cfg.Supervision.SmallAttempts = 1
	f.backend.status = map[string]model.Status{"C-1": model.StatusInProgress}
	if _, err := f.run(t, nil); err != nil {
		t.Fatal(err)
	}
	f.endedOnce(t)
	if got := f.started(); len(got) != 1 {
		t.Errorf("started %v, want the small attempt alone", got)
	}
	f.wantLastMove(t, "C-1", model.StatusTodo)
}
