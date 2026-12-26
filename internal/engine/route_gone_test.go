package engine

import (
	"context"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/vcs"
)

// A task handed over skips small routes down the whole failover chain, and a
// target that became small is gone (F29).
func TestAHandedOverTaskNeverReachesASmallRoute(t *testing.T) {
	f := newReapFixture(t, []model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()}, SchedulerOptions{})
	small := route(model.BackendPi, "q", false)
	small.TaskSize = strp(model.TaskSizeSmall)
	sonnet := route(model.BackendClaude, "sonnet", false)
	sonnet.Failover = []string{"codex/x"}
	codex := route(model.BackendCodex, "x", false)
	codex.Failover = []string{"local/small"}
	codex.EscalationModel = strp("local/small")
	f.s.Routes["claude/opus"] = small
	f.s.Routes["local/small"] = small
	f.s.Routes["claude/s"] = sonnet
	f.s.Routes["codex/x"] = codex
	f.backend.events = append(f.backend.events, recordedEvent{eventType: EventEscalate, taskID: "C-1",
		extra: map[string]any{"from_route": "claude/opus", "to_route": "claude/s", "cause": causeAttempt}})

	tk := task("C-1", 1, "claude/opus")
	_, got, ok, err := f.s.currentRoute(context.Background(), tk)
	if !ok || err != nil {
		t.Fatalf("currentRoute: %v, %v", ok, err)
	}
	next, moved := f.s.nextFailover(got)
	if !moved || next.Backend != model.BackendCodex || next.EscalationModel != nil {
		t.Fatalf("first failover = %s, %v", next.Backend, moved)
	}
	if after, moved := f.s.nextFailover(next); moved || after.SmallTasks() {
		t.Errorf("second failover = %s, a small route", after.Backend)
	}

	sonnet.TaskSize = strp(model.TaskSizeSmall)
	f.s.Routes["claude/s"] = sonnet
	if key, got, ok, _ := f.s.currentRoute(context.Background(), tk); !ok || key != "codex/x" || got.SmallTasks() {
		t.Errorf("target = %q, %v: a target that is small now must be chosen again", key, ok)
	}
}

// A red CI on a task whose target left the router blocks it, once.
func TestARedCIWithAGoneTargetBlocks(t *testing.T) {
	const pr = "https://github.com/o/r/pull/1"
	f := newCIFixture(t, pendingRow("C-1", pr, 0))
	f.vcs.status[pr] = vcs.CIFailure
	f.backend.events = append(f.backend.events, recordedEvent{eventType: EventEscalate, taskID: "C-1",
		extra: map[string]any{"from_route": "claude/opus", "to_route": "claude/gone", "cause": causeAttempt}})

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}

	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusBlocked {
		t.Errorf("status = %q, want blocked", got)
	}
	if len(f.s.RetryQueue()) != 0 {
		t.Error("an attempt was queued")
	}
}
