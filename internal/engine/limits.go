package engine

import (
	"context"
	"slices"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
)

// What `orch run --small` and `--stop-after` keep a run from starting (F31).

// reasonNotSmall is why --small leaves a ready task where it is.
const reasonNotSmall = "not-a-small-route"

// The run_ended details of a limited run: what --stop-after ended, and a
// --small run that found nothing it may start.
const (
	detailStopAfter    = "stop-after"
	detailNothingSmall = "nothing to start: no ready task is on a small route"
)

// startDeadline counts --stop-after from now, the start of the run.
func (s *Scheduler) startDeadline() {
	if s.Opts.StopAfter > 0 {
		s.deadline = s.now().Add(s.Opts.StopAfter)
	}
}

func (s *Scheduler) expired() bool { return !s.deadline.IsZero() && !s.now().Before(s.deadline) }

// closed reports that the run starts nothing more: no dispatch, retry,
// hand-over or conflict fix. What is running still finishes.
func (s *Scheduler) closed() bool { return s.draining || s.capped || s.expired() }

// left reports whether --small leaves task alone on route, and remembers it.
func (s *Scheduler) left(task string, route model.RouteEntry) bool {
	if !s.Opts.OnlySmall || route.SmallTasks() {
		return false
	}
	if s.notSmall == nil {
		s.notSmall = map[string]bool{}
	}
	s.notSmall[task] = true
	return true
}

// leftRed is left for a pull request's red CI or conflict, on the route its
// next attempt would take: to, or the task's own.
func (s *Scheduler) leftRed(ctx context.Context, id string, to *ciTarget) bool {
	if !s.Opts.OnlySmall {
		return false
	}
	if to != nil {
		return s.left(id, to.route)
	}
	task, ok := s.Queue.Task(id)
	if !ok {
		return false
	}
	_, route, ok, err := s.currentRoute(ctx, task)
	return err == nil && ok && s.left(id, route)
}

// startableRetries counts the queued retries this run may still start.
func (s *Scheduler) startableRetries() int {
	n := 0
	for _, item := range s.retryQueue {
		if !s.left(item.Task.ID, s.routeFor(item.Route)) && s.acpWaiting[item.Task.ID] == "" {
			n++
		}
	}
	return n
}

// leftForNormalRun is the tasks --small leaves to a run without it, sorted.
func (s *Scheduler) leftForNormalRun() []string {
	var ids []string
	for id := range s.notSmall {
		if st, _ := s.Queue.Status(id); st != model.StatusDone {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// untilDeadline caps a sleep so the run sees its deadline on time.
func (s *Scheduler) untilDeadline(d time.Duration) time.Duration {
	if s.deadline.IsZero() {
		return d
	}
	return max(min(d, s.deadline.Sub(s.now())), 0)
}
