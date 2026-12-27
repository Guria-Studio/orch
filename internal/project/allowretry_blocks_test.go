package project_test

import (
	"context"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
)

// Only a block the task's own agent made is taken back: what the engine, CI
// or a person blocked stays.
func TestAllowedRetryLeavesOtherBlocks(t *testing.T) {
	ctx := context.Background()
	for name, notes := range map[string][]state.Note{
		"the engine's hold":   {{Author: "orch", Body: "held by the operator"}},
		"out of retries":      {{Author: "orch", Body: "failed 3 times"}},
		"a CI verdict":        {{Author: "orch", Body: "CI failed", KeepPR: true}},
		"a note after orch's": {{Author: "orch", Body: "x"}, {Author: "operator", Body: "see this", Kind: state.NoteKindOperator}},
	} {
		t.Run(name, func(t *testing.T) {
			b, s := askBackend(t, model.StatusTodo)
			if err := b.Transition(ctx, "T-1", model.StatusInProgress, state.Note{Author: "claude"}); err != nil {
				t.Fatal(err)
			}
			if err := b.Transition(ctx, "T-1", model.StatusBlocked, notes[0]); err != nil {
				t.Fatal(err)
			}
			for _, n := range notes[1:] {
				if err := b.AddNote(ctx, "T-1", n); err != nil {
					t.Fatal(err)
				}
			}
			res, err := s.AllowedRetry(ctx, "T-1", []string{"WebFetch"}, true, marks(t, s))
			if err != nil {
				t.Fatal(err)
			}
			// A hold the run was asked for is a person's.
			want := "blocked"
			if name == "the engine's hold" {
				want = "held"
			}
			if got := taskOf(t, b); res.Next != want || got.Status != model.StatusBlocked {
				t.Errorf("next %q, status %s", res.Next, got.Status)
			}
		})
	}
}
