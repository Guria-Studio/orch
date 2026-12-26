package engine

// The dispatch of an approved test change (F30): no agent. The work the person
// looked at is checked again and, if it passes, published as any other.

import (
	"context"
	"fmt"
	"os"
	"slices"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/vcs"
)

// keptReopener is a worktree manager that can check out the branch a blocked
// attempt left, as it is.
type keptReopener interface {
	Head(ctx context.Context, taskID string) (string, error)
	Reopen(ctx context.Context, taskID, baseBranch string, setupEnv []string) (string, error)
}

// approvalHolder is a backend that can hold a task for a check that has no
// agent, so that nothing merges or moves it meanwhile.
type approvalHolder interface {
	HoldDispatch(ctx context.Context, row state.Dispatch) error
}

// e2eApproval is the person's approval of the task's changed tests that is
// still to be used.
func (s *Scheduler) e2eApproval(ctx context.Context, taskID string) (project.E2EApproval, bool) {
	reader, ok := s.Backend.(TaskEventReader)
	if !ok {
		return project.E2EApproval{}, false
	}
	events, err := reader.TaskEvents(ctx, taskID)
	if err != nil {
		s.logger().Error("reading the task's events failed; an approval of its tests cannot be seen", "task", taskID, "err", err)
		return project.E2EApproval{}, false
	}
	return project.PendingE2EApproval(events, s.taskComments(ctx, taskID))
}

// approvalOwed reports an approval that this run can use.
func (s *Scheduler) approvalOwed(ctx context.Context, taskID string) bool {
	if !s.verifies() {
		return false
	}
	_, ok := s.e2eApproval(ctx, taskID)
	return ok
}

// lastSuccess is the attempt whose work is on the task's branch.
func (s *Scheduler) lastSuccess(ctx context.Context, taskID string) (state.Attempt, bool) {
	if s.attempts == nil {
		return state.Attempt{}, false
	}
	all, err := s.attempts.Attempts(ctx)
	if err != nil {
		s.logger().Error("reading the task's attempts failed", "task", taskID, "err", err)
	}
	for _, a := range slices.Backward(all) {
		if a.TaskID == taskID && a.Result == "success" {
			return a, true
		}
	}
	return state.Attempt{}, false
}

// resumeApproved checks the approved work, as resumeVerify does the work of a
// dead run: the same slot, verdict, guard and publishing. It takes over the
// lock and reports whether the check started.
func (s *Scheduler) resumeApproved(ctx context.Context, task model.Task, route model.RouteEntry,
	approval project.E2EApproval, a state.Attempt, lock *TaskLock) bool {
	backend := a.Backend
	if !s.Sems.TryAcquire(backend) {
		lock.Release()
		if !s.Sems.Knows(backend) {
			s.noteSkip(task.ID, "no-concurrency-cap:"+backend, "no concurrency cap configured for the provider of its last attempt")
		}
		return false
	}
	s.slots.Acquire(task.ID)
	release := func() {
		s.Sems.Release(backend)
		s.slots.Release(task.ID)
		lock.Release()
	}
	kept, ok := s.Worktree.(keptReopener)
	if !ok {
		release()
		s.blockAtDispatch(ctx, task, route, "its kept branch cannot be checked out to check the approved tests")
		return false
	}
	head, err := kept.Head(ctx, task.ID)
	if err != nil || head != approval.Head {
		release()
		s.voidApproval(ctx, task, route, approval, a, fmt.Sprintf("needs you: the task's branch is no longer at %.7s, "+
			"the commit whose test change was approved. Look at it again", approval.Head))
		return false
	}
	s.reviewBase(ctx, task.ID) // before the branch is checked out against it
	cwd, err := kept.Reopen(ctx, task.ID, s.baseBranch(), s.taskEnv(task.ID))
	if err != nil {
		release()
		s.voidApproval(ctx, task, route, approval, a, fmt.Sprintf("needs you: the approved work could not be checked out: %v", err))
		return false
	}

	route.TaskSize = s.sizeOfAttempt(task, a)
	// The attempt is the one that did the work: its outcome and its spend are
	// written again as they were, which adds nothing.
	row := state.Dispatch{RunID: a.RunID, TaskID: task.ID, Backend: backend, Attempt: a.Attempt, PID: os.Getpid()}
	d, out := exitedDispatch(row, a, route)
	d.Cwd, d.Req.Cwd, d.Req.ConfigPath = cwd, cwd, s.Opts.ConfigPath
	d.Env = withEnv(childEnv(os.Environ(), s.Opts.Cwd, s.Opts.ProjectID), s.taskEnv(task.ID))
	s.holdCheck(ctx, row, out)
	// The push goes to the PR that is open on the branch.
	if s.PRs != nil && s.VCS != nil {
		if pr, err := s.PRs.TaskPR(ctx, task.ID); err == nil && pr != "" {
			if st, err := s.VCS.PRState(pr); err != nil || st != vcs.PRMerged && st != vcs.PRClosed {
				s.ciRetryPR[task.ID] = pr
			}
		}
	}
	s.logger().Info("checking an approved test change, with no agent", "task", task.ID, "attempt", a.Attempt)
	if err := s.Queue.MarkInFlight(task.ID); err != nil {
		s.logger().Error("mark in-flight failed", "task", task.ID, "err", err)
	}

	// No process: a key no pid can take, and a Spawned that already exited.
	s.takenOver++
	key := -s.takenOver
	sp := &Spawned{PID: key, StartedAt: out.StartedAt}
	sp.exited.Store(true)
	s.inFlight[key] = &InFlight{
		Task: task, Route: d.Req.Route, Attempt: a.Attempt, Spawned: sp, Lock: lock,
		StartedAt: out.StartedAt, Dispatch: d, RunID: a.RunID,
	}
	go func() {
		s.recordVerifyStart(d, a.Attempt, out)
		s.verifyOutcome(task, d, a.Attempt, &out, false)
		s.guardOutcome(d, &out)
		s.done <- completion{pid: key, outcome: out}
	}()
	return true
}

// holdCheck marks the task as at work under this process. An orch that dies
// leaves a row the next one clears, and the approval still holds: it has no
// verdict.
func (s *Scheduler) holdCheck(ctx context.Context, row state.Dispatch, out Outcome) {
	h, ok := s.Backend.(approvalHolder)
	if !ok {
		return
	}
	row.StartedAt = state.FormatTS(out.StartedAt)
	row.ProcStart = project.DispatchProcStart(row.PID)
	if err := h.HoldDispatch(ctx, row); err != nil {
		s.logger().Error("holding the task for its check failed", "task", row.TaskID, "err", err)
	}
}

// voidApproval blocks a task whose approved work is not there to check, as one
// that still needs a person, so what is there now can be looked at and accepted.
func (s *Scheduler) voidApproval(ctx context.Context, task model.Task, route model.RouteEntry,
	approval project.E2EApproval, a state.Attempt, reason string) {
	files := make([]string, 0, len(approval.Files))
	for f := range approval.Files {
		files = append(files, f)
	}
	slices.Sort(files)
	if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, EventVerifyFailed, task.ID, a.Backend, map[string]any{
		"attempt": a.Attempt, "reason": reason, "sent_back": false, "needs_person": files,
	}); err != nil {
		s.logger().Error("recording why the approval no longer holds failed", "task", task.ID, "err", err)
	}
	s.blockAtDispatch(ctx, task, route, reason)
}
