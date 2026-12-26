package engine

// The route a task is on (F29): the one tasks.json names, or the one it was
// handed over to. The event log remembers it; the run keeps what it read.

import (
	"context"
	"fmt"
	"slices"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/pyfmt"
)

// TaskEventReader reads a task's events, oldest first. A RecordBackend without
// it has no hand-overs.
type TaskEventReader interface {
	TaskEvents(ctx context.Context, taskID string) ([]project.Event, error)
}

// currentRoute is the route task is dispatched on now, and its key in the
// router; ok is false when the router has no such key. After an error nothing
// may be dispatched: the task could be on another route than its own.
func (s *Scheduler) currentRoute(ctx context.Context, task model.Task) (key string, route model.RouteEntry, ok bool, err error) {
	h, err := s.handoverOf(ctx, task)
	if err != nil {
		return "", model.RouteEntry{}, false, err
	}
	if h == nil {
		route, ok = s.Routes[task.Model]
		if ok {
			route = s.routeFor(route)
		}
		return task.Model, route, ok, nil
	}
	route, ok = s.Routes[h.To]
	// A target that now takes small tasks only is as gone as a removed one.
	if ok && !route.SmallTasks() {
		// Twice: the failover it may move to has settings of its own.
		return h.To, s.handed(s.routeFor(s.handed(route))), true, nil
	}

	// Another is chosen, never the route it left. With none, ok is false and
	// the key is the gone one.
	own := s.Routes[task.Model]
	key, route, ok = s.handoverTarget(ctx, own, task.Model)
	if !ok {
		return h.To, model.RouteEntry{}, false, nil
	}
	extra := map[string]any{
		"from_cli_model": own.CLIModel,
		"to_cli_model":   route.CLIModel,
		"reason":         "the route " + pyfmt.Quote(h.To) + " is gone",
	}
	// The new target has what is left of the same allowance (ciAllowance).
	if h.Cause == causeCI {
		extra["pr_url"], extra["ci_attempts"] = h.PRURL, h.CIAttempts
	}
	if err := s.recordHandover(ctx, task, route.Backend, key, h.Cause, 0, extra); err != nil {
		return "", model.RouteEntry{}, false, fmt.Errorf("recording the new hand-over of %s: %w", task.ID, err)
	}
	return key, route, true, nil
}

// handed is route as a task handed over to it runs it: no third attempt
// elsewhere, and no failover, however far down the chain, to a small route.
func (s *Scheduler) handed(route model.RouteEntry) model.RouteEntry {
	route.EscalationModel = nil
	route.Handed = true
	route.Failover = slices.DeleteFunc(slices.Clone(route.Failover), func(key string) bool {
		return s.Routes[key].SmallTasks()
	})
	return route
}

// handoverOf is task's live hand-over, nil when it has none. The task's events
// are read once, until the run writes one or sees one written.
func (s *Scheduler) handoverOf(ctx context.Context, task model.Task) (*project.Handover, error) {
	h, known := s.handovers[task.ID]
	if !known {
		reader, can := s.Backend.(TaskEventReader)
		if !can {
			return nil, nil
		}
		events, err := reader.TaskEvents(ctx, task.ID)
		if err != nil {
			return nil, fmt.Errorf("reading the hand-over of %s: %w", task.ID, err)
		}
		if last, ok := project.LastHandover(events); ok {
			h = &last
		}
		s.rememberHandover(task.ID, h)
	}
	if h != nil && h.From != task.Model {
		// tasks.json names another model than the one it was handed over
		// from. Put on record, or going back to that one would revive it.
		if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, project.EventTaskEdited, task.ID, "",
			map[string]any{"source": "run", "fields": []string{"model"}}); err != nil {
			return nil, fmt.Errorf("recording the new model of %s: %w", task.ID, err)
		}
		h = nil
		s.rememberHandover(task.ID, nil)
	}
	return h, nil
}

func (s *Scheduler) rememberHandover(taskID string, h *project.Handover) {
	if s.handovers == nil {
		s.handovers = map[string]*project.Handover{}
	}
	s.handovers[taskID] = h
}

// keyOf is the key of the route task is on. After a failed read it is the
// task's own: what picks a route to dispatch on is currentRoute.
func (s *Scheduler) keyOf(ctx context.Context, task model.Task) string {
	if h, err := s.handoverOf(ctx, task); err == nil && h != nil {
		return h.To
	}
	return task.Model
}

// checkHandovers looks at every task's hand-over, so that a model changed by
// hand is put on record when the run sees tasks.json, not when it next needs
// the task's route.
func (s *Scheduler) checkHandovers(ctx context.Context) {
	for _, task := range s.Queue.AllTasks() {
		if _, err := s.handoverOf(ctx, task); err != nil {
			s.logger().Warn("reading a hand-over failed; trying again when the task is next needed", "err", err)
		}
	}
}

// goneRoute is why a task whose hand-over names no route it can take is
// blocked. It is never sent back to the route it left.
func goneRoute(key string) string {
	return "it was handed over to " + pyfmt.Quote(key) + ", which model_router.yaml no longer has as a route " +
		"for it; add the route again, without task_size: small, or edit the task's model to send it back"
}
