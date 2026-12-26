package engine

// The base the verify and the guard compare a task's work against is a commit,
// not a ref: the agent can move every ref of the repository. The worktree
// manager reads it at the task's dispatch, and the dispatch event keeps it for
// the next attempt and the next run.

import (
	"context"

	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/worktree"
)

type baseKeeper interface {
	Commits(taskID string) (base, start string)
	RestoreCommits(taskID, base, start string)
	ResolveBase(taskID, baseBranch string)
	Published(taskID string) []string
	Forget(taskID string)
	Refresh(taskID, baseBranch string)
	Lands(baseBranch string, commits []string)
	TaskOrigin(taskID string) worktree.Origin
	RestoreOrigin(taskID string, was worktree.Origin)
}

func (a managerAdapter) Commits(taskID string) (string, string) { return a.m.Commits(taskID) }
func (a managerAdapter) RestoreCommits(taskID, base, start string) {
	a.m.RestoreCommits(taskID, base, start)
}
func (a managerAdapter) ResolveBase(taskID, baseBranch string) { a.m.ResolveBase(taskID, baseBranch) }
func (a managerAdapter) Published(taskID string) []string      { return a.m.Published(taskID) }
func (a managerAdapter) Forget(taskID string)                  { a.m.Forget(taskID) }
func (a managerAdapter) Refresh(taskID, baseBranch string)     { a.m.Refresh(taskID, baseBranch) }
func (a managerAdapter) Lands(baseBranch string, commits []string) {
	a.m.Lands(baseBranch, commits)
}
func (a managerAdapter) TaskOrigin(taskID string) worktree.Origin { return a.m.TaskOrigin(taskID) }
func (a managerAdapter) RestoreOrigin(taskID string, was worktree.Origin) {
	a.m.RestoreOrigin(taskID, was)
}

// DispatchedCommits is project.RecordedCommits on the run's database.
func (r StateRecorder) DispatchedCommits(ctx context.Context, taskID string) (project.Recorded, error) {
	return project.RecordedCommits(ctx, r.Backend, taskID)
}

// LandedCommits are what orch merged into branch, in this run or before.
func (r StateRecorder) LandedCommits(ctx context.Context, branch string) ([]string, error) {
	events, err := r.Backend.AllEvents(ctx, 0)
	if err != nil {
		return nil, err
	}
	var commits []string
	for _, e := range events {
		commit, _ := e.Extra["commit"].(string)
		if e.EventType == EventMergedLocally && e.Extra["base"] == branch && project.IsCommitID(commit) {
			commits = append(commits, commit)
		}
	}
	return commits, nil
}

// learnLands tells the manager of orch's lands, which move a task's base: a
// restart, or an Accept from the dashboard, made some it has not seen.
func (s *Scheduler) learnLands(ctx context.Context, k baseKeeper) {
	b, ok := s.Backend.(interface {
		LandedCommits(context.Context, string) ([]string, error)
	})
	if !ok {
		return
	}
	commits, err := b.LandedCommits(ctx, s.baseBranch())
	if err != nil {
		s.logger().Warn("reading what orch merged failed; a task's base may be older, and its change larger", "err", err)
		return
	}
	k.Lands(s.baseBranch(), commits)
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
	s.learnLands(ctx, k)
	got, err := b.DispatchedCommits(ctx, taskID)
	switch {
	case err != nil:
		s.logger().Warn("reading the base recorded at dispatch failed; this attempt is compared against the branch as it is",
			"task", taskID, "err", err)
	case got.Reset:
		k.Forget(taskID)
	default:
		k.RestoreCommits(taskID, got.Base, got.Start)
		k.RestoreOrigin(taskID, worktree.Origin{ID: got.OriginID, Local: got.OriginLocal})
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
	s.learnLands(ctx, k)
	if base, _ := k.Commits(taskID); base == "" && !s.restoreBase(ctx, k, taskID) {
		return ""
	}
	k.Refresh(taskID, s.baseBranch())
	base, _ := k.Commits(taskID)
	return base
}

// restoreBase brings back what taskID's dispatch recorded, for a run that did
// not make it.
func (s *Scheduler) restoreBase(ctx context.Context, k baseKeeper, taskID string) bool {
	b, ok := s.Backend.(dispatched)
	if !ok {
		return false
	}
	got, err := b.DispatchedCommits(ctx, taskID)
	if err != nil {
		s.logger().Warn("reading the base recorded at dispatch failed; the work is compared against the base by name",
			"task", taskID, "err", err)
		return false
	}
	if got.Reset || got.Base == "" {
		return false
	}
	k.RestoreCommits(taskID, got.Base, got.Start)
	k.RestoreOrigin(taskID, worktree.Origin{ID: got.OriginID, Local: got.OriginLocal})
	return true
}

// dispatchOrigin names, for the dispatch event, where taskID's base is asked.
func (s *Scheduler) dispatchOrigin(taskID string) (id string, local bool) {
	k, ok := s.Worktree.(baseKeeper)
	if !ok || !s.Opts.WorktreeMode {
		return "", false
	}
	o := k.TaskOrigin(taskID)
	return o.ID, o.Local
}
