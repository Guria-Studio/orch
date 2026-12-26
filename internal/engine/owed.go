package engine

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/worktree"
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
	var why, cause, class, verify string
	var findings any
	owed := false
	for _, e := range events[last+1:] {
		reason, _ := e.Extra["reason"].(string)
		var asks bool
		switch e.EventType {
		case EventEscalate:
			cause, _ = e.Extra["cause"].(string)
			// An attempt's own escalation starts from the base in the run
			// that made it, so the next run does too.
			asks = cause != "" && cause != causeAttempt
		case EventVerifyFailed:
			verify, findings = reason, e.Extra["findings"]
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
			class, _ = e.Extra["failure_class"].(string)
		}
	}
	if owed {
		why = owedNote(why, cause, class, verify, findings)
	}
	return why, owed, nil
}

// owedNote is what the next agent reads of the last attempt, as far as its
// events hold what the same run would have given it. A verify's own words go
// before the hand-over's one line of them.
func owedNote(why, cause, class, verify string, findings any) string {
	// Work set aside is not quoted, as in the same run.
	if strings.Contains(why, setAsideNote) {
		return why
	}
	if verify == "" {
		if class != "" {
			return "Failure class: " + class + ".\nMessage: " + why
		}
		return why
	}
	var b strings.Builder
	if cause == causeVerify {
		b.WriteString("local verify still failing after the agent's retries.\n")
	}
	b.WriteString(verify)
	// The list comes back from the database as plain JSON values.
	var list []VerifyFinding
	if raw, err := json.Marshal(findings); err == nil && json.Unmarshal(raw, &list) == nil {
		writeFindings(&b, list)
	}
	return b.String()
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
	if err != nil && !unanswered(err) {
		// Nobody may be there to unblock it: a fresh worktree keeps the
		// work on a salvage branch and starts from the base.
		s.logger().Warn("the earlier attempt's work could not be carried on; starting from the base", "task", task.ID, "err", err)
		return "", false, nil
	}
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

// unanswered reports that origin did not answer: the work may well go on over
// the branch once it does.
func unanswered(err error) bool {
	var git *worktree.Error
	return errors.As(err, &git) && len(git.Cmd) > 1 && (git.Cmd[1] == "ls-remote" || git.Cmd[1] == "fetch")
}
