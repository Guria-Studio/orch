package project_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/prompt"
	"github.com/Guria-Studio/orch/internal/state"
)

func askBackend(t *testing.T, status model.Status) (state.Backend, project.Steer) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	db, _, err := state.Open(ctx, filepath.Join(dir, "orch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	backend := state.NewSQLite(db, "p", dir)
	if err := backend.Bootstrap(ctx, []model.Task{{ID: "T-1", Title: "t", Model: "claude/opus", Status: status}}); err != nil {
		t.Fatal(err)
	}
	return backend, project.Steer{Backend: backend, StateDir: dir, Source: "cli"}
}

func taskOf(t *testing.T, b state.Backend) state.TaskRuntime {
	t.Helper()
	tk, err := b.Task(context.Background(), "T-1")
	if err != nil {
		t.Fatal(err)
	}
	return tk
}

// An agent's question blocks its task until the operator answers it, and the
// task shows it as the open question, options and all.
func TestAskBlocksTheTaskOnItsQuestion(t *testing.T) {
	ctx := context.Background()
	b, _ := askBackend(t, model.StatusInProgress)
	if err := project.Ask(ctx, b, "T-1", " Stripe or Paddle for billing? ", []string{"Stripe", " ", "Paddle"}, "claude-opus"); err != nil {
		t.Fatal(err)
	}
	tk := taskOf(t, b)
	if tk.Status != model.StatusBlocked {
		t.Fatalf("status = %s, want blocked", tk.Status)
	}
	q, ok := project.OpenQuestion(tk.Status, tk.Comments)
	if !ok || q.Text != "Stripe or Paddle for billing?" || !slices.Equal(q.Options, []string{"Stripe", "Paddle"}) {
		t.Fatalf("OpenQuestion = %+v, %v", q, ok)
	}
	if got, err := q.Option(2); err != nil || got != "Paddle" {
		t.Errorf("Option(2) = %q, %v", got, err)
	}
	if _, err := q.Option(3); err == nil {
		t.Error("Option(3) of two options was accepted")
	}
}

func TestAskRefusesAnEmptyQuestion(t *testing.T) {
	b, _ := askBackend(t, model.StatusInProgress)
	if err := project.Ask(context.Background(), b, "T-1", "  ", nil, ""); err == nil {
		t.Fatal("an empty question was accepted")
	}
	if tk := taskOf(t, b); tk.Status != model.StatusInProgress {
		t.Errorf("status = %s, want it untouched", tk.Status)
	}
}

// The answer goes back to todo with a note the next attempt's prompt shows,
// and the question is closed.
func TestAnswerReachesTheNextAttempt(t *testing.T) {
	ctx := context.Background()
	b, steer := askBackend(t, model.StatusInProgress)
	if err := project.Ask(ctx, b, "T-1", "Stripe or Paddle?", nil, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := steer.Answer(ctx, "T-1", "Stripe, test mode"); err != nil {
		t.Fatal(err)
	}
	tk := taskOf(t, b)
	if tk.Status != model.StatusTodo {
		t.Fatalf("status = %s, want todo", tk.Status)
	}
	if _, ok := project.OpenQuestion(tk.Status, tk.Comments); ok {
		t.Error("the question is still open after the answer")
	}
	notes := prompt.OperatorNotes(tk.Comments)
	if len(notes) != 1 || !strings.Contains(notes[0], "Stripe or Paddle?") || !strings.Contains(notes[0], "Stripe, test mode") {
		t.Errorf("operator notes = %q, want the question and the answer", notes)
	}
}

func TestAnswerNeedsAnOpenQuestion(t *testing.T) {
	ctx := context.Background()

	// Blocked by orch_block, not by a question.
	b, steer := askBackend(t, model.StatusInProgress)
	if err := project.SetStatus(ctx, b, "T-1", model.StatusBlocked, project.Note{Author: "a", Body: "no API key"}); err != nil {
		t.Fatal(err)
	}
	if _, err := steer.Answer(ctx, "T-1", "here it is"); !errors.Is(err, project.ErrNoOpenQuestion) {
		t.Errorf("Answer on a plain block = %v, want ErrNoOpenQuestion", err)
	}

	// Asked, then the operator unblocked it some other way: closed.
	b, steer = askBackend(t, model.StatusInProgress)
	if err := project.Ask(ctx, b, "T-1", "which?", nil, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := steer.Move(ctx, "T-1", model.StatusTodo, ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := project.OpenQuestion(taskOf(t, b).Status, taskOf(t, b).Comments); ok {
		t.Error("a question stays open after the task was unblocked")
	}
	if _, err := steer.Answer(ctx, "T-1", "late"); !errors.Is(err, project.ErrNoOpenQuestion) {
		t.Errorf("Answer after an unblock = %v, want ErrNoOpenQuestion", err)
	}
	if _, err := steer.Answer(ctx, "T-1", " "); err == nil {
		t.Error("an empty answer was accepted")
	}
}
