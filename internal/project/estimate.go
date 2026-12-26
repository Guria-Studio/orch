package project

import (
	"context"
	"fmt"
	"time"

	"github.com/Guria-Studio/orch/internal/estimate"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/pricing"
	"github.com/Guria-Studio/orch/internal/router"
)

// Estimate is what the next `orch run --only only --max-tasks maxTasks`
// would dispatch, cost and take (#357), over the project's hydrated tasks.
// `orch estimate` prints it and orch_show's Estimate component draws it, so
// both show the same figures (PRD 004 FR-15).
func (p *Project) Estimate(ctx context.Context, only string, maxTasks int) (estimate.Estimate, error) {
	tasks, err := p.Tasks(ctx)
	if err != nil {
		return estimate.Estimate{}, err
	}
	return p.EstimateTasks(ctx, tasks, only, maxTasks, nil)
}

// EstimateTasks is Estimate over tasks the caller already holds, which must
// carry their runtime status (Tasks, Hydrate): `orch run` estimates the
// tasks it is about to dispatch, `orch knowledge curate` the one task it
// builds. elapsed is estimate.Input's, nil before a run starts.
func (p *Project) EstimateTasks(ctx context.Context, tasks []model.Task, only string, maxTasks int, elapsed map[string]float64) (estimate.Estimate, error) {
	return p.estimate(ctx, tasks, only, maxTasks, elapsed, false)
}

// EstimateSmallTasks is EstimateTasks for `orch run --small`.
func (p *Project) EstimateSmallTasks(ctx context.Context, tasks []model.Task, only string, maxTasks int, elapsed map[string]float64) (estimate.Estimate, error) {
	return p.estimate(ctx, tasks, only, maxTasks, elapsed, true)
}

// NotSmall is the tasks whose route is not a small one now, a hand-over
// included: those `orch run --small` does not start.
func NotSmall(tasks []model.Task, routes router.Router, events []Event) map[string]bool {
	byTask := map[string][]Event{}
	for _, e := range events {
		byTask[e.TaskID] = append(byTask[e.TaskID], e)
	}
	out := map[string]bool{}
	for _, t := range tasks {
		key := t.Model
		if h, ok := CurrentHandover(t, byTask[t.ID]); ok {
			key = h.To
		}
		if !routes[key].SmallTasks() {
			out[t.ID] = true
		}
	}
	return out
}

func (p *Project) estimate(ctx context.Context, tasks []model.Task, only string, maxTasks int, elapsed map[string]float64, small bool) (estimate.Estimate, error) {
	spend, err := p.Backend.AllSpend(ctx, time.Time{})
	if err != nil {
		return estimate.Estimate{}, fmt.Errorf("reading past spend: %w", err)
	}
	// A model_router.yaml that does not load routes nothing, as `orch run`
	// tolerates it.
	rtr, err := router.Load(p.Paths.RouterYAML())
	if err != nil {
		rtr = router.Router{}
	}
	var skip map[string]bool
	if small {
		events, err := p.Backend.AllEvents(ctx, 0)
		if err != nil {
			return estimate.Estimate{}, fmt.Errorf("reading the hand-overs: %w", err)
		}
		skip = NotSmall(tasks, rtr, events)
	}
	return estimate.Compute(estimate.Input{
		Skip:  skip,
		Tasks: tasks, Routes: rtr, Spend: spend,
		Prices: pricing.Load(p.Paths.Root), Slots: p.Config.Concurrency.GlobalMax,
		Only: only, MaxTasks: maxTasks, TypicalTokens: p.Config.TypicalDispatchToken, Elapsed: elapsed,
	}), nil
}
