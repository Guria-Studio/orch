package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Guria-Studio/orch/internal/show"
)

// resolveTasks reads the tasks a Tasks component selects, through the same
// hydrated load and filter as orch_list_tasks: the agent names a filter,
// orch supplies every row and status (PRD 004 FR-9, NFR-8).
func (s *server) resolveTasks(ctx context.Context, in json.RawMessage) (show.Shown, error) {
	var req show.TasksIn
	if err := json.Unmarshal(in, &req); err != nil {
		return show.Shown{}, err
	}
	var f show.TaskFilter
	if req.Filter != nil {
		f = *req.Filter
	}
	limit := show.MaxTaskRows
	if req.Limit > 0 && req.Limit < limit {
		limit = req.Limit
	}
	tasks, _, err := s.load(ctx)
	if err != nil {
		return show.Shown{}, err
	}
	matched, total, err := filterTasks(tasks, taskFilter{
		Status: f.Status, IDs: f.IDs, Milestone: f.Milestone, Ready: f.Ready, Limit: limit,
	})
	if err != nil {
		return show.Shown{}, err
	}
	d := show.TasksData{Filter: f, Total: total, Rows: make([]show.TaskRow, 0, len(matched))}
	for _, t := range matched {
		d.Rows = append(d.Rows, show.TaskRow{ID: t.ID, Title: t.Title, Status: string(t.Status), Phase: t.Phase, Deps: len(t.Dependencies)})
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return show.Shown{}, fmt.Errorf("encode the tasks: %w", err)
	}
	return show.Shown{Component: show.Tasks, Source: show.SourceOrch, Data: raw}, nil
}
