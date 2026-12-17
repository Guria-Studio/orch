package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/show"
)

// resolveEstimate computes what the next run would dispatch, cost and take
// for an Estimate component's selector with Project.Estimate, the function
// `orch estimate` calls, so the window shows its figures (PRD 004 FR-15);
// and whether a run holds the project now, which disables Run (FR-16).
func (s *server) resolveEstimate(ctx context.Context, in json.RawMessage) (show.Shown, error) {
	var req show.EstimateIn
	if err := json.Unmarshal(in, &req); err != nil {
		return show.Shown{}, err
	}
	e, err := s.opts.Project.Estimate(ctx, req.Only, req.MaxTasks)
	if err != nil {
		return show.Shown{}, err
	}
	d := show.EstimateData{Only: req.Only, MaxTasks: req.MaxTasks, Estimate: e, Running: s.opts.StateDir != "" && project.RunLockHeld(s.opts.StateDir)}
	raw, err := json.Marshal(d)
	if err != nil {
		return show.Shown{}, fmt.Errorf("encode the estimate: %w", err)
	}
	return show.Shown{Component: show.Estimate, Source: show.SourceOrch, Data: raw}, nil
}
