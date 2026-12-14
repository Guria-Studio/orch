package main

import (
	"context"
	"os"

	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// maxWorktrees caps how many task worktrees one listing returns. A variable
// so a test can lower it.
var maxWorktrees = local.MaxWorktrees

// validTaskID is whether id may name a task's worktree and branch; the rule
// lives with the local host's worktree resolver.
func validTaskID(id string) bool { return local.ValidTaskID(id) }

func errNotAdded(root string) error { return local.ErrNotAdded(root) }

func errNotAWorktree(root string) error { return local.ErrNotAWorktree(root) }

// Worktrees is bound: the task worktrees of projectRoot, an orch project the
// person added, read from disk (no git process) by the local host's resolver
// (internal/workspace/local/worktrees.go): <P>.worktrees first, then the
// legacy <P>/.worktrees. Capped at maxWorktrees.
func (f *Files) Worktrees(projectRoot string) (WorktreeList, error) {
	return local.ListWorktrees(context.Background(), f.projects.roots, projectRoot, maxWorktrees)
}

// taskWorktree is root as an os.Root when root is the verified worktree of a
// task of an orch project the person added (C1 of
// docs/arch/001-ide-navigation-and-task-review.md), as the local host
// resolves it; otherwise no handle and its coded refusal (files.not_added,
// files.not_a_worktree, files.worktree_gone).
func (p *Projects) taskWorktree(root string) (*os.Root, error) {
	return local.TaskWorktree(context.Background(), p.roots, root)
}

// liveWorktree is the root of taskID's worktree of projectRoot, in either
// layout, once taskWorktree has verified it. The task diff asks here rather
// than spelling a worktree path itself.
func (p *Projects) liveWorktree(projectRoot, taskID string) (string, error) {
	return local.LiveWorktree(context.Background(), p.roots, projectRoot, taskID)
}
