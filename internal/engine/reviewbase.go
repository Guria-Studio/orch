package engine

// The base the verify and the guard compare a task's work against is a commit,
// not a ref: the agent can move every ref of the repository. The worktree
// manager reads it at the task's dispatch, and the dispatch event keeps it for
// the next attempt and the next run.

import (
	"context"

	"github.com/Guria-Studio/orch/internal/project"
)

type baseKeeper interface {
	Commits(taskID string) (base, start string)
	RestoreCommits(taskID, base, start string)
	ResolveBase(taskID, baseBranch string)
	Published(taskID string) []string
	Forget(taskID string)
}

func (a managerAdapter) Commits(taskID string) (string, string) { return a.m.Commits(taskID) }
func (a managerAdapter) RestoreCommits(taskID, base, start string) {
	a.m.RestoreCommits(taskID, base, start)
}
func (a managerAdapter) ResolveBase(taskID, baseBranch string) { a.m.ResolveBase(taskID, baseBranch) }
func (a managerAdapter) Published(taskID string) []string      { return a.m.Published(taskID) }
func (a managerAdapter) Forget(taskID string)                  { a.m.Forget(taskID) }

// DispatchedCommits is project.RecordedCommits on the run's database.
func (r StateRecorder) DispatchedCommits(ctx context.Context, taskID string) (project.Recorded, error) {
	return project.RecordedCommits(ctx, r.Backend, taskID)
}

type dispatched interface {
	DispatchedCommits(context.Context, string) (project.Recorded, error)
}

// takeKeptBase gives the manager, before a dispatch touches the worktree, the
// base the task has had since its first one, or drops it when a person reset
// the task since.
func (s *Scheduler) takeKeptBase(ctx context.Context, taskID string) {
	k, ok := s.Worktree.(baseKeeper)
	b, recorded := s.Backend.(dispatched)
	if !ok || !recorded {
		return
	}
	got, err := b.DispatchedCommits(ctx, taskID)
	switch {
	case err != nil:
		s.logger().Warn("reading the base recorded at dispatch failed; this attempt is compared against the branch as it is",
			"task", taskID, "err", err)
	case got.Reset:
		k.Forget(taskID)
	default:
		k.RestoreCommits(taskID, got.Base, got.Start)
	}
}

// dispatchCommits is what a dispatch records.
func (s *Scheduler) dispatchCommits(taskID string) (base, start string) {
	k, ok := s.Worktree.(baseKeeper)
	if !ok || !s.Opts.WorktreeMode {
		return "", ""
	}
	if base, _ := k.Commits(taskID); base == "" {
		k.ResolveBase(taskID, s.baseBranch())
	}
	return k.Commits(taskID)
}

// reviewBase is the commit taskID's work is compared against, "" for work an
// older orch dispatched: that compares against the base by name.
func (s *Scheduler) reviewBase(ctx context.Context, taskID string) string {
	k, ok := s.Worktree.(baseKeeper)
	if !ok {
		return ""
	}
	if base, _ := k.Commits(taskID); base != "" {
		return base
	}
	b, ok := s.Backend.(dispatched)
	if !ok {
		return ""
	}
	got, err := b.DispatchedCommits(ctx, taskID)
	if err != nil {
		s.logger().Warn("reading the base recorded at dispatch failed; the work is compared against the base by name",
			"task", taskID, "err", err)
		return ""
	}
	if got.Reset {
		return ""
	}
	k.RestoreCommits(taskID, got.Base, got.Start)
	return got.Base
}
