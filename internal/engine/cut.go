package engine

// The cut of a small task's stuck agent (F29.6): the watch ends it and marks
// the attempt, and the reaper reads the mark.

import (
	"context"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/notify"
	"github.com/Guria-Studio/orch/internal/providers"
)

// The causes of the hand-over of a cut attempt.
const (
	causeStalled = "stalled"
	causeLooping = "looping"
)

// cutMark is what the watch leaves on an attempt it ends: the hand-over's
// cause, the attempt's failure, and the agent's last call. It lives on the
// InFlight, so it is that attempt's and no later process's with the same pid.
type cutMark struct{ cause, reason, doing string }

// cutStuck ends the agent of a small task that the watch found stalled or
// looping, and reports whether that is so: the person is then told by the
// hand-over, not that the agent looks stuck. call is the last one it made, or
// the one it repeats; silent is for how long it has been so.
func (s *Scheduler) cutStuck(pid int, e *InFlight, cause, call string, silent time.Duration) bool {
	if !s.Opts.Cfg.Supervision.CutStuckSmall || !e.Route.SmallTasks() {
		return false
	}
	// Ended since the watch looked: there is nothing to cut or to say.
	if e.cut != nil || e.Spawned.Exited() {
		return true
	}
	// Cleaned whole, then cut: a cut token is one no pattern knows.
	doing := ""
	if call != "" {
		doing = providers.Bound(notify.CleanReason(call))
	}
	e.cut = &cutMark{cause: cause, doing: doing}
	if cause == causeLooping {
		e.cut.reason = "cut by orch: repeating " + doing
	} else {
		e.cut.reason = "cut by orch: silent for " + silent.Round(time.Second).String()
	}
	s.logger().Warn("cutting the stuck agent", "task", e.Task.ID, "pid", pid, "reason", e.cut.reason)
	e.Spawned.terminate()
	return true
}

// cutFailed makes the outcome of a cut attempt the failure it is, and reports
// whether its task is then handed over. The caller has ruled out an operator's
// stop. A task that reads done or blocked is the agent's own word, a server
// that is down is waited for, and an agent that ended by itself before the
// kill reached it did its attempt.
func (s *Scheduler) cutFailed(ctx context.Context, entry *InFlight, out *Outcome) bool {
	if entry.cut == nil || out.Failure == providers.FailureServerDown ||
		out.Result.Success && out.Result.ExitCode == 0 ||
		s.taskStatusIs(ctx, entry.Task.ID, model.StatusDone) ||
		s.taskStatusIs(ctx, entry.Task.ID, model.StatusBlocked) {
		return false
	}
	out.Result.Success = false
	out.Result.ErrorMessage = entry.cut.reason
	out.Failure = providers.FailureStuck
	return true
}

// withDoing adds to the extra of a cut attempt's hand-over what its agent was
// doing.
func withDoing(entry *InFlight, extra map[string]any) map[string]any {
	if entry.cut != nil && entry.cut.doing != "" {
		extra["doing"] = entry.cut.doing
	}
	return extra
}
