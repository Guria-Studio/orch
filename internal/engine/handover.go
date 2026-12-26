package engine

// The hand-over of a small task (F29): a route that cannot do it gives it to a
// stronger one, once, and the task stays there.

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/state"
)

// The causes of an escalate event, beside causeAttempt.
const (
	causeVerify  = "verify"
	causeFailed  = "failed"
	causeTimeout = "timeout"
	causeCI      = "ci"
)

// defaultSmallAttempts is supervision.small_attempts in a Config built in code.
const defaultSmallAttempts = 2

// countsAsTry reports whether a failure of class f counts against route. A
// version drift does only once the route has no fallback model left to try.
func countsAsTry(route model.RouteEntry, f providers.Failure) bool {
	switch f {
	case providers.FailureTransient, providers.FailureParser, providers.FailureOther:
		return true
	case providers.FailureVersionDrift:
		return route.FallbackCLIModel == nil || route.CLIModel == *route.FallbackCLIModel
	}
	return false
}

// handoverCause says why the attempt that just ended hands its task over, ""
// when it does not. It counts the attempt's try, so it is asked once. The
// caller has ruled out what is never handed over: a stop, a block, a failover
// and a server that is down.
func (s *Scheduler) handoverCause(ctx context.Context, entry *InFlight, out Outcome, verifyFailed bool) string {
	if !entry.Route.SmallTasks() {
		return ""
	}
	// A done the agent reported stands, whatever the wrapper made of it.
	if !verifyFailed && (out.Result.Success || s.taskStatusIs(ctx, entry.Task.ID, model.StatusDone)) {
		return ""
	}

	var cause string
	var limit int
	switch {
	case verifyFailed:
		// verify.max_attempts counts send-backs, one fewer than the tries.
		cause, limit = causeVerify, s.verifyMax()+1
	case out.Failure == providers.FailureTimeout:
		return causeTimeout
	case countsAsTry(entry.Route, out.Failure):
		cfg := s.Opts.Cfg.Retry
		cause, limit = causeFailed, retryRuleFor(cfg, out.Failure).Attempts(defaultMaxAttempts(cfg))
	default:
		return ""
	}

	small := s.Opts.Cfg.Supervision.SmallAttempts
	if small < 1 {
		small = defaultSmallAttempts
	}
	if s.tries == nil {
		s.tries = map[string]int{}
	}
	s.tries[entry.Task.ID]++
	if s.tries[entry.Task.ID] < min(small, limit) {
		return ""
	}
	return cause
}

// handoverTarget picks where a task on the small route from goes: its key in
// the router and the route as the task will run it.
func (s *Scheduler) handoverTarget(ctx context.Context, from model.RouteEntry, fromKey string) (string, model.RouteEntry, bool) {
	var written []string
	if from.EscalationModel != nil {
		written = []string{*from.EscalationModel}
	}
	for _, list := range [][]string{written, s.Opts.Cfg.Supervision.HandoverTo, s.defaultTargets()} {
		usable := slices.DeleteFunc(slices.Clone(list), func(key string) bool {
			route, ok := s.Routes[key]
			return !ok || route.SmallTasks() || key == fromKey
		})
		if len(usable) == 0 {
			continue
		}
		// With none free, the first one waits at the usual gates.
		pick := usable[0]
		if i := slices.IndexFunc(usable, func(key string) bool { return s.canTake(ctx, s.Routes[key].Backend) }); i >= 0 {
			pick = usable[i]
		}
		return pick, s.handed(s.routeFor(s.handed(s.Routes[pick]))), true
	}
	return "", model.RouteEntry{}, false
}

// defaultTargets are the routes a small task goes to when none is written:
// the router's claude sonnet ones, then its codex ones, each by key, and none
// on a server of its own.
func (s *Scheduler) defaultTargets() []string {
	var sonnet, codex []string
	for _, key := range slices.Sorted(maps.Keys(s.Routes)) {
		switch route := s.Routes[key]; {
		case serverOf(route) != "": // a server of its own is never a default
		case route.Backend == model.BackendClaude && strings.Contains(route.CLIModel, "sonnet"):
			sonnet = append(sonnet, key)
		case route.Backend == model.BackendCodex:
			codex = append(codex, key)
		}
	}
	return append(sonnet, codex...)
}

// canTake reports whether backend is turned on and within its budget.
func (s *Scheduler) canTake(ctx context.Context, backend model.Backend) bool {
	if s.Providers != nil && providerTurnedOff(s.Providers)(ctx, string(backend)) {
		return false
	}
	if s.Budget == nil {
		return true
	}
	decision, err := s.Budget.CanDispatch(ctx, string(backend))
	return err != nil || decision.OK
}

// atCap reports whether the run has made every hand-over it may.
func (s *Scheduler) atCap() bool {
	limit := s.Opts.Cfg.Supervision.MaxHandovers
	return limit > 0 && len(s.handedOver) >= limit
}

// capDetail is how a capped run and its blocked tasks say what happened.
func (s *Scheduler) capDetail() string {
	return fmt.Sprintf("%s (%d in this run)", model.HandoverCapReached, len(s.handedOver))
}

// capRun blocks the task that would be one hand-over too many, and stops the
// run from starting anything more.
func (s *Scheduler) capRun(ctx context.Context, entry *InFlight, out Outcome, to string, backend model.Backend, cause string) error {
	s.recordCap(ctx, entry.Task, to, backend, cause, int(out.Duration.Seconds()))
	return s.blockTask(ctx, entry, s.capDetail(), out)
}

// recordCap is capRun without the block, for a task with no attempt running.
func (s *Scheduler) recordCap(ctx context.Context, task model.Task, to string, backend model.Backend, cause string, afterS int) {
	id, count := task.ID, len(s.handedOver)
	if s.Backend != nil {
		if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, EventHandoverCapped, id, string(backend), map[string]any{
			"from_route": task.Model, "route": to, "cause": cause,
			"count": count, "after_s": afterS,
		}); err != nil {
			s.logger().Error("recording the hand-over cap failed", "task", id, "err", err)
		}
	}
	// Once a run, though more of its agents may still ask.
	if !s.capped {
		s.capped = true
		s.logger().Warn("hand-over cap reached; the run starts no more tasks", "task", id, "handed_over", s.handedOver)
		if s.Notify != nil {
			s.Notify.HandoverCapped(ctx, id, count, slices.Clone(s.handedOver))
		}
	}
}

// startAfresh forgets what id spent on the route it left: the target starts
// with its own tries, send-backs and time.
func (s *Scheduler) startAfresh(id string) {
	s.handedOver = append(s.handedOver, id)
	delete(s.tries, id)
	delete(s.verifyAttempts, id)
	delete(s.timeoutScale, id)
}

// noRoute is why a task with nowhere to go is blocked. reason is cut so that
// what to set survives the length a reason is kept at.
func noRoute(reason string) string {
	return keepTail(reason, "; "+model.NoHandoverRoute+": set escalation_model on the route or supervision.handover_to")
}

// keepTail appends tail to reason, cut so that tail survives the length a
// reason is kept at.
func keepTail(reason, tail string) string {
	if r := []rune(reason); len(r)+len([]rune(tail)) > reasonLimit {
		reason = string(r[:reasonLimit-len([]rune(tail))])
	}
	return reason + tail
}

// recordHandover writes the escalate event that moves a task, and remembers
// it. The event is the hand-over: with none written there is none.
func (s *Scheduler) recordHandover(ctx context.Context, task model.Task, backend model.Backend, to, cause string,
	afterS int, extra map[string]any) error {
	if s.Backend != nil {
		extra["from_route"], extra["to_route"] = task.Model, to
		extra["cause"], extra["after_s"] = cause, afterS
		if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, EventEscalate, task.ID, string(backend), extra); err != nil {
			return err
		}
	}
	// Only a red CI's writes these two.
	prURL, _ := extra["pr_url"].(string)
	ciAttempts, _ := extra["ci_attempts"].(int)
	s.rememberHandover(task.ID, &project.Handover{
		From: task.Model, To: to, Cause: cause, At: state.FormatTS(s.now()), AfterS: afterS,
		PRURL: prURL, CIAttempts: ciAttempts,
	})
	return nil
}

// handOver gives the task whose attempt just ended to another route, or blocks
// it when there is none.
func (s *Scheduler) handOver(ctx context.Context, entry *InFlight, out Outcome, cause string) error {
	id := entry.Task.ID
	why := truncateReason(out.Result.ErrorMessage)
	if cause == causeVerify {
		why = verifyBlockReason(out.VerifyFailure)
		if s.setAside[id] {
			why = withSetAside(why)
		}
	}
	key, route, ok := s.handoverTarget(ctx, entry.Route, entry.Task.Model)
	if !ok {
		return s.blockTask(ctx, entry, noRoute(why), out)
	}
	if s.atCap() {
		return s.capRun(ctx, entry, out, key, route.Backend, cause)
	}
	if err := s.recordHandover(ctx, entry.Task, route.Backend, key, cause, int(out.Duration.Seconds()), withDoing(entry, map[string]any{
		"attempt":        entry.Attempt + 1,
		"from_cli_model": entry.Route.CLIModel,
		"to_cli_model":   route.CLIModel,
		"failure_class":  string(out.Failure),
		"reason":         why,
	})); err != nil {
		return s.blockTask(ctx, entry, truncateReason("the hand-over could not be recorded: "+err.Error()), out)
	}
	s.startAfresh(id)
	s.logger().Warn("handing the task over", "task", id, "from", entry.Task.Model, "to", key, "cause", cause)

	// The target's attempts count from here; the recorded number goes on.
	if s.attemptBase == nil {
		s.attemptBase = map[string]int{}
	}
	s.attemptBase[id] = entry.Attempt

	if cause == causeVerify && !s.setAside[id] {
		s.keepRejection(id, out)
		if err := writeFeedback(entry.Dispatch.Cwd, "Local verify failed — please fix", out.VerifyFailure); err != nil {
			s.logger().Error("writing the verify feedback failed; the next agent runs without it", "task", id, "err", err)
		}
	} else {
		s.lastFailure[id] = s.failureNote(entry, out)
	}

	if s.Backend != nil {
		// The agent may have reported the task done already, and done only
		// reopens to todo.
		if err := transitionThroughTodo(ctx, s.Backend, id, model.StatusTodo, "handed over to another route"); err != nil {
			s.logger().Error("reopening the task failed", "task", id, "err", err)
		}
	}
	if err := s.Queue.MarkTodo(id); err != nil {
		s.logger().Error("resetting to todo failed", "task", id, "err", err)
	}
	s.retryQueue = append(s.retryQueue, RetryItem{
		Task: entry.Task, Route: route, Attempt: entry.Attempt + 1, EarliestAt: s.now(), Ask: true,
	})
	if s.Notify != nil {
		s.Notify.HandedOver(ctx, id, entry.Task.Model, key, cause, out.Duration)
	}
	return nil
}
