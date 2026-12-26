package engine

import (
	"context"
	"fmt"

	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// keepingPusher is a worktree manager whose push says what it kept.
type keepingPusher interface {
	PushKeeping(ctx context.Context, taskID string) (worktree.Replaced, error)
}

type pusher interface {
	Push(ctx context.Context, taskID string) error
}

// forwardPusher is a worktree manager that can push without replacing anything.
type forwardPusher interface {
	PushForward(ctx context.Context, taskID string) error
}

// noteAdder is a backend that can write a note on a task without moving it.
type noteAdder interface {
	AddNote(ctx context.Context, taskID string, note state.Note) error
}

// push publishes a task's branch from wt and, when that replaced commits on
// origin, says where they are kept: in an event and in a note on the task.
func (s *Scheduler) push(ctx context.Context, wt pusher, taskID, backend string) error {
	// Work that goes on over an open branch for line comments must not take off
	// it what somebody pushed meanwhile.
	if f, ok := wt.(forwardPusher); ok && s.goesOnBranch(ctx, taskID) {
		return f.PushForward(ctx, taskID)
	}
	k, ok := wt.(keepingPusher)
	if !ok {
		return wt.Push(ctx, taskID)
	}
	r, err := k.PushKeeping(ctx, taskID)
	if err != nil || r.Branch == "" || s.Backend == nil {
		return err
	}
	if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, EventBranchSalvaged, taskID, backend,
		map[string]any{"branch": r.Branch, "commit": r.Commit, "commits": r.Commits}); err != nil {
		s.logger().Error("recording the kept commits failed", "task", taskID, "branch", r.Branch, "err", err)
	}
	if n, ok := s.Backend.(noteAdder); ok {
		body := fmt.Sprintf("the push replaced %d commit(s) on this task's branch on origin (it was at %.7s); they are kept here on %s",
			r.Commits, r.Commit, r.Branch)
		if err := n.AddNote(ctx, taskID, state.Note{Author: "orch", Body: body}); err != nil {
			s.logger().Error("noting the kept commits failed", "task", taskID, "branch", r.Branch, "err", err)
		}
	}
	return nil
}
