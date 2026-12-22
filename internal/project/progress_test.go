package project_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
)

func TestCountStatuses(t *testing.T) {
	got := project.CountStatuses([]model.Status{
		model.StatusDone, model.StatusTodo, model.StatusDone, model.StatusBlocked, model.StatusInProgress, model.StatusTodo,
	})
	want := project.StatusCounts{
		Order: []model.Status{model.StatusDone, model.StatusTodo, model.StatusBlocked, model.StatusInProgress},
		By: map[model.Status]int{
			model.StatusDone: 2, model.StatusTodo: 2, model.StatusBlocked: 1, model.StatusInProgress: 1,
		},
		Total: 6,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("CountStatuses = %+v, want %+v", got, want)
	}
	if empty := project.CountStatuses(nil); empty.Total != 0 || len(empty.Order) != 0 || empty.By == nil {
		t.Errorf("no tasks = %+v, want zero counts and a usable map", empty)
	}
}

func TestBlockReason(t *testing.T) {
	c := func(fields map[string]any) json.RawMessage {
		b, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	tests := []struct {
		name     string
		comments []json.RawMessage
		want     string
	}{
		{"none", nil, ""},
		{"the last transition's note", []json.RawMessage{
			c(map[string]any{"author": "orch", "body": "in-progress"}),
			c(map[string]any{"author": "orch", "body": "tests fail on main\nsee the log"}),
		}, "tests fail on main\nsee the log"},
		{"not an agent's question, which may not be for a channel", []json.RawMessage{
			c(map[string]any{"author": "claude", "body": "waiting for the operator's answer"}),
			c(map[string]any{"author": "claude", "body": "which API key?", "kind": state.NoteKindQuestion}),
		}, "waiting for the operator's answer"},
		{"an unreadable comment is skipped", []json.RawMessage{
			c(map[string]any{"author": "orch", "body": "first"}),
			json.RawMessage(`not json`),
		}, "first"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := project.BlockReason(tt.comments); got != tt.want {
				t.Errorf("BlockReason = %q, want %q", got, tt.want)
			}
		})
	}
}

// SpendSum prices the rows as `orch status` does: billed dollars as they
// are, an unbilled row from pricing.yaml.
func TestSpendSum(t *testing.T) {
	p := estimateProject(t)
	got, err := p.SpendSum(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// The fixture's three rows were all billed: 0.8 + 1.2 + 0.3.
	if got.Rows != 3 || got.Reported < 2.2999 || got.Reported > 2.3001 || got.Estimated != 0 {
		t.Errorf("SpendSum = %+v, want 3 rows, $2.30 billed, nothing estimated", got)
	}
}
