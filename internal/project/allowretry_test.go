package project_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
)

// "Allow and try again" records the decision, puts back a task the refusals
// blocked, and says what happens next.
func TestAllowedRetry(t *testing.T) {
	ctx := context.Background()
	rules := []string{"Bash(ffmpeg:*)"}
	for name, tc := range map[string]struct {
		from    model.Status
		notes   []state.Note // the trail, applied by moving to from
		denied  bool
		running bool // an orch run holds the lock
		next    string
		to      model.Status
	}{
		"blocked by the refusals, no run":  {from: model.StatusBlocked, denied: true, next: "run_needed", to: model.StatusTodo},
		"blocked by the refusals, running": {from: model.StatusBlocked, denied: true, running: true, next: "queued", to: model.StatusTodo},
		"already queued":                   {from: model.StatusTodo, denied: true, running: true, next: "queued", to: model.StatusTodo},
		"running is not interrupted":       {from: model.StatusInProgress, denied: true, running: true, next: "running", to: model.StatusInProgress},
		"blocked for something else":       {from: model.StatusBlocked, denied: false, next: "blocked", to: model.StatusBlocked},
		"a person holds it": {from: model.StatusBlocked, denied: true, next: "held", to: model.StatusBlocked,
			notes: []state.Note{{Author: project.OperatorAuthor, Body: project.HeldReason, Decision: "held"}}},
		"the agent asked something": {from: model.StatusBlocked, denied: true, next: "question", to: model.StatusBlocked,
			notes: []state.Note{{Author: "claude", Body: "which?", Kind: state.NoteKindQuestion}}},
	} {
		t.Run(name, func(t *testing.T) {
			b, s := askBackend(t, model.StatusTodo)
			if tc.from != model.StatusTodo {
				note := state.Note{Author: "claude", Body: "refused"}
				if len(tc.notes) > 0 {
					note = tc.notes[0]
				}
				if tc.from == model.StatusBlocked {
					if err := b.Transition(ctx, "T-1", model.StatusInProgress, state.Note{}); err != nil {
						t.Fatal(err)
					}
				}
				if err := b.Transition(ctx, "T-1", tc.from, note); err != nil {
					t.Fatal(err)
				}
			}
			if tc.running {
				holdRunLock(t, s.StateDir)
			}
			res, err := s.AllowedRetry(ctx, "T-1", rules, tc.denied, marks(t, s))
			if err != nil {
				t.Fatal(err)
			}
			got := taskOf(t, b)
			if res.Next != tc.next || got.Status != tc.to || res.Message == "" {
				t.Errorf("next %q status %s message %q; want %q %s", res.Next, got.Status, res.Message, tc.next, tc.to)
			}
			trail := ""
			for _, c := range got.Comments {
				trail += string(c)
			}
			if !strings.Contains(trail, `"decision":"allowed"`) {
				t.Errorf("no record of the decision: %s", trail)
			}
		})
	}
}

// A queued task whose dependencies are not done says which.
func TestAllowedRetrySaysWhatItWaitsFor(t *testing.T) {
	ctx := context.Background()
	b, s := askBackend(t, model.StatusTodo)
	s.TasksJSON = filepath.Join(s.StateDir, "tasks.json")
	body := `{"meta":{"project":"p"},"tasks":[{"id":"T-0","phase":0,"title":"a","model":"claude/opus","status":"todo"},
		{"id":"T-1","phase":0,"title":"t","model":"claude/opus","status":"todo","dependencies":["T-0"]}]}`
	if err := os.WriteFile(s.TasksJSON, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := b.Bootstrap(ctx, []model.Task{{ID: "T-0", Title: "a", Model: "claude/opus", Status: model.StatusTodo}}); err != nil {
		t.Fatal(err)
	}
	res, err := s.AllowedRetry(ctx, "T-1", []string{"WebFetch"}, true, marks(t, s))
	if err != nil {
		t.Fatal(err)
	}
	if res.Next != "waiting" || !slices.Equal(res.WaitingFor, []string{"T-0"}) {
		t.Errorf("= %q %q, want waiting for T-0", res.Next, res.WaitingFor)
	}
}

// A refused record moves nothing.
func TestAllowedRetryRefusesWhatIsNotARule(t *testing.T) {
	b, s := askBackend(t, model.StatusBlocked)
	if _, err := s.AllowedRetry(context.Background(), "T-1", nil, true, 0); err == nil {
		t.Error("no rules was accepted")
	}
	if got := taskOf(t, b); got.Status != model.StatusBlocked {
		t.Errorf("status = %s", got.Status)
	}
}

// A hold of a running task is recorded as a decision and then noted by the
// run that stopped it: the task stays held.
func TestAllowedRetryKeepsATaskHeldWhileRunning(t *testing.T) {
	ctx := context.Background()
	b, s := askBackend(t, model.StatusTodo)
	for _, to := range []model.Status{model.StatusInProgress, model.StatusBlocked} {
		if err := b.Transition(ctx, "T-1", to, state.Note{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []state.Note{
		{Author: project.OperatorAuthor, Kind: state.NoteKindDecision, Body: "held", Decision: "held"},
		{Author: "orch", Body: "held by the operator"},
	} {
		if err := b.AddNote(ctx, "T-1", n); err != nil {
			t.Fatal(err)
		}
	}
	res, err := s.AllowedRetry(ctx, "T-1", []string{"WebFetch"}, true, marks(t, s))
	if err != nil {
		t.Fatal(err)
	}
	if got := taskOf(t, b); res.Next != "held" || got.Status != model.StatusBlocked {
		t.Errorf("next %q status %s; want held, still blocked", res.Next, got.Status)
	}
}

// marks is what a caller reads before it reads the task's refusals.
func marks(t *testing.T, s project.Steer) int {
	t.Helper()
	task, err := s.Backend.Task(context.Background(), "T-1")
	if err != nil {
		t.Fatal(err)
	}
	return project.Marks(task.Comments)
}

// A task that was blocked again after its refusals were read is left as it is.
func TestAllowedRetryLeavesATaskThatMovedSince(t *testing.T) {
	ctx := context.Background()
	b, s := askBackend(t, model.StatusTodo)
	block := func() {
		t.Helper()
		for _, to := range []model.Status{model.StatusInProgress, model.StatusBlocked} {
			if err := b.Transition(ctx, "T-1", to, state.Note{Author: "claude", Body: "refused"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	block()
	seen := marks(t, s)
	if err := b.Transition(ctx, "T-1", model.StatusTodo, state.Note{Author: project.OperatorAuthor, Body: "again"}); err != nil {
		t.Fatal(err)
	}
	block()
	res, err := s.AllowedRetry(ctx, "T-1", []string{"WebFetch"}, true, seen)
	if err != nil || res.Next != "blocked" || taskOf(t, b).Status != model.StatusBlocked {
		t.Errorf("next %q, %v", res.Next, err)
	}
}
