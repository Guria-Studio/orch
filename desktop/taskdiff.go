package main

// Task diff (C5 of docs/arch/001-ide-navigation-and-task-review.md): what a
// task's agent has right now, against the merge-base with the project's base
// branch. The work is the local host's (internal/workspace/local/taskdiff*.go:
// the source resolution, the list and a file's two sides, with their caps and
// timeouts); a root on a server goes to that server's client. What stays here
// is the routing of the three bound methods.

// noSourceErr is a TaskSource that says why there is none, for an error that
// is already coded.
func noSourceErr(err error) TaskSource {
	code, params := codeOf(err)
	return TaskSource{Kind: "none", Error: err.Error(), ErrorCode: code, Params: params}
}

// TaskSource is bound: where projectRoot's task taskID has its changes, the
// live worktree first. A reason there is none is in the value, not a Go error.
func (g *Git) TaskSource(projectRoot, taskID string) TaskSource {
	if h, p, remote, err := g.router.folder(projectRoot); err != nil {
		return noSourceErr(err)
	} else if remote {
		return h.Git().TaskSource(callCtx(), p, taskID)
	}
	return g.core.TaskSource(callCtx(), projectRoot, taskID)
}

// TaskDiff is bound: the files taskID changed against the merge-base with the
// project's base branch.
func (g *Git) TaskDiff(projectRoot, taskID string) TaskDiffList {
	if h, p, remote, err := g.router.folder(projectRoot); err != nil {
		src := noSourceErr(err)
		return TaskDiffList{Source: src, Files: []TaskDiffEntry{}, Error: src.Error, ErrorCode: src.ErrorCode, Params: src.Params}
	} else if remote {
		return h.Git().TaskDiff(callCtx(), p, taskID)
	}
	return g.core.TaskDiff(callCtx(), projectRoot, taskID)
}

// TaskDiffFile is bound: the two sides of one file of TaskDiff's list. The
// source is resolved again by the local host, never trusting a root from the
// page; mergeBase and head (empty for a live source) are only full hex shas.
func (g *Git) TaskDiffFile(projectRoot, taskID string, e TaskDiffEntry, mergeBase, head string) (TaskDiffSides, error) {
	if h, p, remote, err := g.router.folder(projectRoot); err != nil {
		return TaskDiffSides{}, err
	} else if remote {
		return h.Git().TaskDiffFile(callCtx(), p, taskID, e, mergeBase, head)
	}
	return g.core.TaskDiffFile(callCtx(), projectRoot, taskID, e, mergeBase, head)
}
