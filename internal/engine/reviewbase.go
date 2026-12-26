package engine

// The base the verify and the guard compare a task's work against is a commit,
// not a ref: the agent can move every ref of the repository. The worktree
// manager reads it when it fetches or merges the base, and the dispatch event
// keeps it for a run that did not.

import (
	"context"
	"regexp"
	"slices"
)

type baseKeeper interface {
	Commits(taskID string) (base, start string)
	RestoreCommits(taskID, base, start string)
	ResolveBase(taskID, baseBranch string)
	Published(taskID string) []string
}

func (a managerAdapter) Commits(taskID string) (string, string) { return a.m.Commits(taskID) }
func (a managerAdapter) RestoreCommits(taskID, base, start string) {
	a.m.RestoreCommits(taskID, base, start)
}
func (a managerAdapter) ResolveBase(taskID, baseBranch string) { a.m.ResolveBase(taskID, baseBranch) }
func (a managerAdapter) Published(taskID string) []string      { return a.m.Published(taskID) }

var commitID = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// DispatchedCommits are the commits of the task's latest dispatch event, ""
// for one an older orch wrote.
func (r StateRecorder) DispatchedCommits(ctx context.Context, taskID string) (base, start string, err error) {
	events, err := r.Backend.Events(ctx, taskID, 0)
	if err != nil {
		return "", "", err
	}
	for _, e := range slices.Backward(events) {
		if e.EventType != EventDispatch {
			continue
		}
		read := func(key string) string {
			v, _ := e.Extra[key].(string)
			if !commitID.MatchString(v) {
				return ""
			}
			return v
		}
		return read("base_commit"), read("start_commit"), nil
	}
	return "", "", nil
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
	b, ok := s.Backend.(interface {
		DispatchedCommits(context.Context, string) (string, string, error)
	})
	if !ok {
		return ""
	}
	base, start, err := b.DispatchedCommits(ctx, taskID)
	if err != nil {
		s.logger().Warn("reading the base recorded at dispatch failed; the work is compared against the base by name",
			"task", taskID, "err", err)
		return ""
	}
	k.RestoreCommits(taskID, base, start)
	return base
}
