package main

// taskDiffSides reads e's two sides: the merge-base's and the task's (the
// worktree's file when src is live, head's otherwise). TaskDiffFile has
// already checked src and that mergeBase and head are full shas. A stub until
// F4.3: two missing sides.
func (g *Git) taskDiffSides(projectRoot string, src TaskSource, e TaskDiffEntry, mergeBase, head string) (TaskDiffSides, error) {
	return TaskDiffSides{Base: DiffSide{Missing: true}, Head: DiffSide{Missing: true}}, nil
}
