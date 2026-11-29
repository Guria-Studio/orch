package project_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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

func commentBody(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var c struct {
		Body string `json:"body"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	return c.Body
}

// An agent's question blocks its task until the operator answers it. The
// block's reason — what notifications carry — does not repeat the question;
// the question and its options, line breaks and all, are the open question.
func TestAskBlocksTheTaskOnItsQuestion(t *testing.T) {
	ctx := context.Background()
	b, _ := askBackend(t, model.StatusInProgress)
	question := " Stripe or Paddle for billing?\nOptions:\n- this line is the question's "
	if err := project.Ask(ctx, b, "T-1", question, []string{"Stripe", " ", "Paddle\n(EU only)"}, "claude-opus"); err != nil {
		t.Fatal(err)
	}
	tk := taskOf(t, b)
	if tk.Status != model.StatusBlocked {
		t.Fatalf("status = %s, want blocked", tk.Status)
	}
	if reason := commentBody(t, tk.Comments[len(tk.Comments)-2]); strings.Contains(reason, "Stripe") || !strings.Contains(reason, "orch task answer --id T-1") {
		t.Errorf("block reason = %q, want a generic one naming orch task answer", reason)
	}
	q, ok := project.OpenQuestion(tk.Status, tk.Comments)
	if !ok || q.Text != strings.TrimSpace(question) || !slices.Equal(q.Options, []string{"Stripe", "Paddle\n(EU only)"}) {
		t.Fatalf("OpenQuestion = %+v, %v", q, ok)
	}
	if got, err := q.Option(2); err != nil || got != "Paddle\n(EU only)" {
		t.Errorf("Option(2) = %q, %v", got, err)
	}
	if _, err := q.Option(3); err == nil {
		t.Error("Option(3) of two options was accepted")
	}
}

// What cannot be asked leaves the task as it was: an empty question, one
// holding a secret, or a task that cannot be blocked from its status.
func TestAskRefusesAndWritesNothing(t *testing.T) {
	ctx := context.Background()
	b, _ := askBackend(t, model.StatusInProgress)
	for _, tc := range []struct {
		question string
		options  []string
	}{
		{"  ", nil},
		{"use " + "AKIA" + strings.Repeat("Q", 16) + "?", nil},
		{"which key?", []string{"sk-" + "ant-" + strings.Repeat("x", 26)}},
	} {
		if err := project.Ask(ctx, b, "T-1", tc.question, tc.options, ""); err == nil {
			t.Errorf("Ask(%q, %q) was accepted", tc.question, tc.options)
		}
	}
	if tk := taskOf(t, b); tk.Status != model.StatusInProgress || len(tk.Comments) != 0 {
		t.Errorf("task = %s with %d comments, want it untouched", tk.Status, len(tk.Comments))
	}

	done, _ := askBackend(t, model.StatusDone)
	if err := project.Ask(ctx, done, "T-1", "which?", nil, ""); !errors.Is(err, project.ErrIllegalTransition) {
		t.Fatalf("Ask on a done task = %v, want ErrIllegalTransition", err)
	}
	if tk := taskOf(t, done); tk.Status != model.StatusDone || len(tk.Comments) != 0 {
		t.Errorf("a refused Ask wrote: %s, %d comments", tk.Status, len(tk.Comments))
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

// An answer that looks like a secret is refused: it would be kept in the
// task's notes and sent to the model. The question stays open.
func TestAnswerRefusesASecret(t *testing.T) {
	ctx := context.Background()
	b, steer := askBackend(t, model.StatusInProgress)
	if err := project.Ask(ctx, b, "T-1", "Which key?", nil, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := steer.Answer(ctx, "T-1", "ghp_"+strings.Repeat("A1b2", 9)); err == nil || !strings.Contains(err.Error(), "GitHub token") {
		t.Fatalf("Answer with a token = %v, want a refusal naming it", err)
	}
	tk := taskOf(t, b)
	if _, ok := project.OpenQuestion(tk.Status, tk.Comments); !ok || len(prompt.OperatorNotes(tk.Comments)) != 0 {
		t.Errorf("a refused answer wrote: %s, notes %q", tk.Status, prompt.OperatorNotes(tk.Comments))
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
	if tk := taskOf(t, b); func() bool { _, ok := project.OpenQuestion(tk.Status, tk.Comments); return ok }() {
		t.Error("a question stays open after the task was unblocked")
	}
	if _, err := steer.Answer(ctx, "T-1", "late"); !errors.Is(err, project.ErrNoOpenQuestion) {
		t.Errorf("Answer after an unblock = %v, want ErrNoOpenQuestion", err)
	}
	if _, err := steer.Answer(ctx, "T-1", " "); err == nil {
		t.Error("an empty answer was accepted")
	}
}

// Two answers at once (the CLI and the dashboard): one lands, the other
// finds the question closed, and the task gets one answer.
func TestAnswersAtOnceLandOnce(t *testing.T) {
	ctx := context.Background()
	b, steer := askBackend(t, model.StatusInProgress)
	if err := project.Ask(ctx, b, "T-1", "which?", []string{"a", "b"}, ""); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 6)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = steer.Answer(ctx, "T-1", "b")
		}(i)
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, project.ErrNoOpenQuestion):
			t.Errorf("unexpected error: %v", err)
		}
	}
	if notes := prompt.OperatorNotes(taskOf(t, b).Comments); ok != 1 || len(notes) != 1 {
		t.Errorf("%d answers landed, %d notes; want 1 and 1", ok, len(notes))
	}
}
