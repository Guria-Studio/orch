package main

// maxTaskDiffFiles caps how many changed files one TaskDiff lists; past it the
// list says Truncated. F4.2 fills the list with it.
const maxTaskDiffFiles = 1000

// branchSource is where a task's changes are when it has no live worktree:
// its branch, local or remote. A stub until F4.2: no source.
func (g *Git) branchSource(projectRoot, taskID string) TaskSource {
	return noSource("git.task_no_source", "task "+taskID+" has no worktree or branch to compare", "task", taskID)
}

// taskDiffList lists src's changed files against base. A stub until F4.2: an
// empty list.
func (g *Git) taskDiffList(projectRoot string, src TaskSource, base string) TaskDiffList {
	return TaskDiffList{Source: src, Files: []TaskDiffEntry{}}
}
