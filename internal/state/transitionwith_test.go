package state

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
)

// TransitionWith writes its notes and the move together, after its build
// has seen the task as the transaction reads it.
func TestTransitionWithWritesEveryNoteAndTheMove(t *testing.T) {
	ctx := context.Background()
	b := seeded(t, "T1")
	err := b.TransitionWith(ctx, "T1", model.StatusBlocked, func(status model.Status, comments []json.RawMessage) ([]Note, error) {
		if status != model.StatusTodo || len(comments) != 0 {
			t.Errorf("build saw %s with %d comments, want todo with none", status, len(comments))
		}
		return []Note{{Author: "a", Body: "why"}, {Author: "a", Body: "which?", Kind: "k", Options: []string{"x", "y\nz"}}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := b.Task(ctx, "T1")
	if got.Status != model.StatusBlocked || len(got.Comments) != 2 {
		t.Fatalf("task = %s with %d comments", got.Status, len(got.Comments))
	}
	var last struct {
		Kind    string   `json:"kind"`
		Options []string `json:"options"`
	}
	if err := json.Unmarshal(got.Comments[1], &last); err != nil || last.Kind != "k" || len(last.Options) != 2 || last.Options[1] != "y\nz" {
		t.Errorf("last comment = %s (%v)", got.Comments[1], err)
	}
}

// A build that refuses, or a move the table forbids, writes nothing.
func TestTransitionWithRollsBack(t *testing.T) {
	ctx := context.Background()
	b := seeded(t, "T1")
	refused := errors.New("no")
	err := b.TransitionWith(ctx, "T1", model.StatusBlocked, func(model.Status, []json.RawMessage) ([]Note, error) {
		return nil, refused
	})
	if !errors.Is(err, refused) {
		t.Fatalf("err = %v, want the build's", err)
	}
	if err := b.Transition(ctx, "T1", model.StatusDone, Note{}); err != nil {
		t.Fatal(err)
	}
	err = b.TransitionWith(ctx, "T1", model.StatusBlocked, func(model.Status, []json.RawMessage) ([]Note, error) {
		return []Note{{Body: "a"}, {Body: "b"}}, nil
	})
	if !errors.Is(err, ErrIllegalTransition) {
		t.Fatalf("err = %v, want ErrIllegalTransition", err)
	}
	got, _ := b.Task(ctx, "T1")
	if got.Status != model.StatusDone || len(got.Comments) != 1 {
		t.Errorf("task = %s with %d comments, want done with the one from the move", got.Status, len(got.Comments))
	}
}

// Two writers racing on the same condition: the build of the second sees
// the first's write, so only one gets through.
func TestTransitionWithSerializesItsBuild(t *testing.T) {
	ctx := context.Background()
	b := seeded(t, "T1")
	if err := b.Transition(ctx, "T1", model.StatusBlocked, Note{Body: "open"}); err != nil {
		t.Fatal(err)
	}
	closed := errors.New("already answered")
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = b.TransitionWith(ctx, "T1", model.StatusTodo, func(status model.Status, _ []json.RawMessage) ([]Note, error) {
				if status != model.StatusBlocked {
					return nil, closed
				}
				return []Note{{Body: "answer"}}, nil
			})
		}(i)
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, closed):
			t.Errorf("unexpected error: %v", err)
		}
	}
	got, _ := b.Task(ctx, "T1")
	if ok != 1 || len(got.Comments) != 2 {
		t.Errorf("%d writers got through, %d comments; want 1 and 2", ok, len(got.Comments))
	}
}
