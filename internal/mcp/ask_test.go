package mcp

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
)

// orch_ask blocks the task on the question, options and all, and tells the
// agent to stop.
func TestAskBlocksTheTaskOnTheQuestion(t *testing.T) {
	cs, _, backend := newTestSession(t)
	ctx := context.Background()
	if err := project.SetStatus(ctx, backend, "F0.T1", model.StatusInProgress, project.Note{}); err != nil {
		t.Fatal(err)
	}

	var out askOut
	res := call(t, cs, "orch_ask", map[string]any{
		"task_id": "F0.T1", "question": "Postgres or SQLite for the dev database?",
		"options": []string{"Postgres", "SQLite"}, "author": "claude/sonnet",
	}, &out)
	if res.IsError || !out.OK {
		t.Fatalf("orch_ask = %+v", out)
	}
	tk, err := backend.Task(ctx, "F0.T1")
	if err != nil {
		t.Fatal(err)
	}
	q, ok := project.OpenQuestion(tk.Status, tk.Comments)
	if tk.Status != model.StatusBlocked || !ok || q.Text != "Postgres or SQLite for the dev database?" || !slices.Equal(q.Options, []string{"Postgres", "SQLite"}) {
		t.Fatalf("task = %s, question = %+v, %v", tk.Status, q, ok)
	}
}

func TestAskRequiresAQuestion(t *testing.T) {
	cs, _, backend := newTestSession(t)
	var out askOut
	res := call(t, cs, "orch_ask", map[string]any{"task_id": "F0.T1", "question": " "}, &out)
	if !res.IsError || out.OK {
		t.Fatalf("an empty question was accepted: %+v", out)
	}
	if tk, _ := backend.Task(context.Background(), "F0.T1"); tk.Status != model.StatusTodo {
		t.Errorf("status = %s, want it untouched", tk.Status)
	}
}

// A question that holds a secret is refused: the answer and the question are
// kept in the task's notes and sent to models.
func TestAskRefusesASecret(t *testing.T) {
	cs, _, backend := newTestSession(t)
	var out askOut
	res := call(t, cs, "orch_ask", map[string]any{"task_id": "F0.T1", "question": "is " + "AKIA" + strings.Repeat("Q", 16) + " the right key?"}, &out)
	if !res.IsError || out.OK {
		t.Fatalf("a question with a key was accepted: %+v", out)
	}
	if tk, _ := backend.Task(context.Background(), "F0.T1"); tk.Status != model.StatusTodo {
		t.Errorf("status = %s, want it untouched", tk.Status)
	}
}
