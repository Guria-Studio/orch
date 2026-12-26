package engine

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/vcs"
)

// staleRows answers the sweep with rows read before Accept settled them.
type staleRows struct {
	*state.SQLite
	rows []state.TaskRuntime
}

func (b staleRows) TasksWithPendingCI(context.Context) ([]state.TaskRuntime, error) {
	return b.rows, nil
}

// TestPollerRecordsNoSecondMerge: a merge Accept already recorded is not
// recorded again by a sweep holding the old row; one it did not is.
func TestPollerRecordsNoSecondMerge(t *testing.T) {
	const url = "https://github.com/o/r/pull/1"
	for name, accepted := range map[string]bool{"accepted first": true, "the poller first": false} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			db, _, err := state.Open(ctx, filepath.Join(dir, "orch.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			real := state.NewSQLite(db, "p", dir)
			if err := real.Bootstrap(ctx, []model.Task{task("C-1", 1, "claude/opus")}); err != nil {
				t.Fatal(err)
			}
			if accepted {
				if first, err := project.MarkMerged(ctx, real, "C-1", url, project.OperatorAuthor); err != nil || !first {
					t.Fatalf("MarkMerged = %v, %v", first, err)
				}
			}
			row := pendingRow("C-1", url, 0)
			f := newCIFixture(t, row)
			f.vcs.prState = map[string]vcs.PRState{url: vcs.PRMerged}
			f.poller.Backend = staleRows{real, []state.TaskRuntime{row}}

			if _, err := f.poller.Poll(ctx, f.s); err != nil {
				t.Fatalf("Poll: %v", err)
			}
			var want []string
			if !accepted {
				want = []string{EventPRMerged}
			}
			if got := f.backend.eventTypes("C-1"); !equalStrings(got, want) {
				t.Errorf("events = %v, want %v", got, want)
			}
			if got, _ := f.s.Queue.Status("C-1"); got != model.StatusDone {
				t.Errorf("queue status = %q, want done", got)
			}
		})
	}
}
