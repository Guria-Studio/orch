package engine

import (
	"context"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/state"
)

// A retry queued by a run that ended before it started is still owed: the next
// agent works on what the last one left (F29). The queue is in memory, so what
// it owes is read back from the events of the attempt.

// failoverReason starts the reason of a retry that fails over.
const failoverReason = "rate-limit failover: "

// owedRetry reports that the task's last attempt asked for another one over
// its work, and why. A person's reset since that attempt owes nothing.
func (s *Scheduler) owedRetry(ctx context.Context, taskID string) (string, bool, error) {
	b, ok := s.Backend.(StateRecorder)
	if !ok {
		return "", false, nil
	}
	events, err := b.Backend.Events(ctx, taskID, 0)
	if err != nil {
		return "", false, err
	}
	last := -1
	for i, e := range slices.Backward(events) {
		if e.EventType == EventDispatch {
			last = i
			break
		}
	}
	if last < 0 || state.ResetSince(s.taskComments(ctx, taskID), events[last].TS) {
		return "", false, nil
	}
	why, owed := "", false
	for _, e := range events[last+1:] {
		reason, _ := e.Extra["reason"].(string)
		var asks bool
		switch e.EventType {
		case EventEscalate:
			cause, _ := e.Extra["cause"].(string)
			asks = cause != ""
		case EventVerifyFailed:
			asks, _ = e.Extra["sent_back"].(bool)
		case EventTimeout:
			asks = true
		case EventFail:
			asks = e.Extra["failure_class"] == string(providers.FailureServerDown)
		case EventRetry:
			asks = strings.HasPrefix(reason, failoverReason)
		case EventCIConflictRetry:
			asks, _ = e.Extra["local"].(bool)
		}
		if asks {
			why, owed = reason, true
		}
	}
	return why, owed, nil
}

// owedWorktree is the worktree of a task whose retry an earlier run queued:
// its branch, as it was left. false leaves the task to start as any other.
func (s *Scheduler) owedWorktree(ctx context.Context, task model.Task) (string, bool, error) {
	c, ok := s.Worktree.(worktreeContinuer)
	if !ok {
		return "", false, nil
	}
	why, owed, err := s.owedRetry(ctx, task.ID)
	if err != nil || !owed {
		return "", false, err
	}
	path, found, err := c.Continue(ctx, task.ID, s.baseBranch(), s.taskEnv(task.ID))
	if err != nil || !found {
		return "", false, err
	}
	// A run that ended may have committed what no guard had read yet.
	if s.workToSetAside(ctx, task.ID, path) {
		s.logger().Warn("the earlier attempt's work was not carried on: "+setAsideNote, "task", task.ID)
		s.removeWorktree(ctx, task.ID)
		s.setAside[task.ID] = true
		return "", false, nil
	}
	if s.lastFailure[task.ID] == "" && why != "" {
		s.lastFailure[task.ID] = "An earlier run ended before this retry started. The last attempt: " + why + "\n"
	}
	return path, true, nil
}
