package engine

import (
	"context"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/prompt"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/vcs"
)

// worktreeContinuer is a worktree manager that can go on over the branch an
// earlier attempt left.
type worktreeContinuer interface {
	Continue(ctx context.Context, taskID, baseBranch string, setupEnv []string) (string, bool, error)
}

// keepCommentsPR makes a retry that runs in a kept worktree push to the PR
// the comments are on.
func (s *Scheduler) keepCommentsPR(ctx context.Context, taskID string) {
	if r := prompt.LatestReview(s.taskComments(ctx, taskID)); r.Continue && r.PR != "" {
		s.ciRetryPR[taskID] = r.PR
	}
}

// continueWorktree is the worktree of a task with line comments on work that
// is not merged: its branch, with the PR open on it kept for the push. false
// leaves the task to start as any other.
func (s *Scheduler) continueWorktree(ctx context.Context, task model.Task) (string, bool, error) {
	c, ok := s.Worktree.(worktreeContinuer)
	r := prompt.LatestReview(s.taskComments(ctx, task.ID))
	if !ok || !r.Continue {
		return "", false, nil
	}
	if r.PR != "" && s.VCS != nil {
		if st, err := s.VCS.PRState(r.PR); err == nil && (st == vcs.PRMerged || st == vcs.PRClosed) {
			s.logger().Warn("the PR the line comments are on is no longer open; starting from the base", "task", task.ID, "pr", r.PR)
			return "", false, nil
		}
	}
	path, found, err := c.Continue(ctx, task.ID, s.baseBranch(), s.taskEnv(task.ID))
	if found && r.PR != "" {
		s.ciRetryPR[task.ID] = r.PR
	}
	return path, found, err
}

// commentsWaiting reports that a task has line comments whose work is not
// published: nothing merges or finishes what it had before.
func (s *Scheduler) commentsWaiting(ctx context.Context, taskID string) bool {
	return prompt.LatestReview(s.taskComments(ctx, taskID)).Pending
}

// commentsOwed reports line comments whose work is still to be done over the
// branch they are on.
func (s *Scheduler) commentsOwed(ctx context.Context, taskID string) bool {
	r := prompt.LatestReview(s.taskComments(ctx, taskID))
	return r.Pending && r.Continue
}

// goesOnBranch reports that the task's line comments are pending and its work
// goes on over its branch: a merged or closed PR's starts from the base.
func (s *Scheduler) goesOnBranch(ctx context.Context, taskID string) bool {
	r := prompt.LatestReview(s.taskComments(ctx, taskID))
	return r.Continue && (r.PR == "" || s.commentsPR(ctx, taskID) != "" || s.VCS == nil)
}

// publishesNothing reports that no attempt's work ever leaves this machine:
// no PR is opened and there is no remote.
func (s *Scheduler) publishesNothing() bool {
	w, ok := s.Worktree.(interface{ HasRemote() bool })
	return ok && !s.prExpected() && !w.HasRemote()
}

// commentsPR is the PR a push goes to for a task with line comments pending,
// when it is still open. A run that did not check the branch out, one that
// harvests a dead run's work, has no other record of it.
func (s *Scheduler) commentsPR(ctx context.Context, taskID string) string {
	r := prompt.LatestReview(s.taskComments(ctx, taskID))
	if !r.Continue || r.PR == "" || s.VCS == nil {
		return ""
	}
	if st, err := s.VCS.PRState(r.PR); err == nil && (st == vcs.PRMerged || st == vcs.PRClosed) {
		return ""
	}
	return r.PR
}

// notePublished ends the pending batch of line comments, if there is one:
// work done over it is pushed or landed.
func (s *Scheduler) notePublished(ctx context.Context, taskID string) {
	// What was handed out to work on is behind it now.
	if w, ok := s.Worktree.(interface{ ForgetHanded(taskID string) }); ok {
		w.ForgetHanded(taskID)
	}
	n, ok := s.Backend.(noteAdder)
	if !ok || !s.commentsWaiting(ctx, taskID) {
		return
	}
	note := state.Note{Author: "orch", Kind: state.NoteKindReviewPushed, Body: "line comments: the work was published"}
	if err := n.AddNote(ctx, taskID, note); err != nil {
		s.logger().Error("recording that the work over the line comments was published failed", "task", taskID, "err", err)
	}
}
