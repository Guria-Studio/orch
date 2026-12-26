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

// reviewNoter is a backend that can write a note on a task without moving it.
type reviewNoter interface {
	AddNote(ctx context.Context, taskID string, note state.Note) error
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
	return prompt.LatestReview(s.taskComments(ctx, taskID)).Waiting
}

// noteReview writes what an attempt made of the newest batch of line comments,
// when there is one that waits.
func (s *Scheduler) noteReview(ctx context.Context, taskID, kind string) {
	n, ok := s.Backend.(reviewNoter)
	r := prompt.LatestReview(s.taskComments(ctx, taskID))
	if !ok || !r.Waiting || kind == state.NoteKindReviewWorked && !r.Pending {
		return
	}
	body := "line comments: the work was published"
	if kind == state.NoteKindReviewWorked {
		body = "line comments: an attempt worked on them and nothing was published"
	}
	if err := n.AddNote(ctx, taskID, state.Note{Author: "orch", Kind: kind, Body: body}); err != nil {
		s.logger().Error("recording what became of the line comments failed", "task", taskID, "err", err)
	}
}
