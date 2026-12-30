package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/Guria-Studio/orch/internal/collide"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// WorktreeManager is everything the engine asks of internal/worktree: the
// dispatch side creates one per task, the reap side commits, pushes and
// removes it, the CI poller brings it back, and the drain cleans up.
//
// An interface rather than *worktree.Manager directly so the loop is testable
// without git — the ordering it has to honour is a contract the tests assert,
// and asserting it against real `git worktree add` would make them slow and
// dependent on a repo shape.
type WorktreeManager interface {
	// Create branches taskID's worktree from baseBranch and merges in the
	// branches of deps the base does not contain yet (#322). setupEnv is
	// added to dispatch.worktree_setup's environment: the task's compose
	// project and slot (#343), so a setup that starts containers starts the
	// task's own.
	// The second return is the salvage branch Create kept an earlier
	// attempt's unpushed work under, or "" when there was none (#620).
	Create(ctx context.Context, taskID, baseBranch string, setupEnv []string, deps ...string) (string, string, error)
	CommitPending(ctx context.Context, taskID string) error
	// RemoveIndexLock removes the index.lock of taskID's worktree when it
	// was written since since, and reports whether it did.
	RemoveIndexLock(ctx context.Context, taskID string, since time.Time) (bool, error)
	Push(ctx context.Context, taskID string) error
	Remove(ctx context.Context, taskID string) error
	Recreate(ctx context.Context, taskID string) (string, error)
	// MergeBase merges the base into taskID's worktree, leaving a conflict
	// in progress for the agent (#438).
	MergeBase(ctx context.Context, taskID, baseBranch string) (worktree.MergeResult, error)
	// UndoMerge takes back a merge of the base nothing was added to.
	UndoMerge(ctx context.Context, taskID string) error
	// LandLocally squash-merges the task's branch into the base, here, with
	// nothing pushed (vcs.provider: local, #455).
	LandLocally(ctx context.Context, taskID, baseBranch, message string) (worktree.Landing, error)
	RemoveAll(ctx context.Context) error
	// BranchName is what a PR is opened from.
	BranchName(taskID string) string
	// ChangedFiles lists the files the task's own work changed since Create,
	// leaving out what the dependency merges brought in.
	ChangedFiles(ctx context.Context, taskID string) ([]string, error)
	// Diff is the same work as a patch, for the pre-PR guard (#484).
	Diff(ctx context.Context, taskID string) (string, error)
	// BranchConflicts names the files on which the two tasks' branches
	// conflict with each other (#482).
	BranchConflicts(ctx context.Context, taskID, otherID string) ([]string, error)
}

// managerAdapter wraps internal/worktree's Manager in the engine's interface.
//
// The shapes differ in three ways, each deliberate on the other side:
// Manager's methods take no context (it bounds every git command with its own
// timeout instead), CommitPending takes the message and reports whether there
// was anything to commit, and RemoveAll returns the ids it failed on rather
// than an error. This is where those meet.
type managerAdapter struct{ m *worktree.Manager }

// NewWorktreeManager adapts a worktree.Manager for the engine.
func NewWorktreeManager(m *worktree.Manager) WorktreeManager { return managerAdapter{m: m} }

func (a managerAdapter) Create(_ context.Context, taskID, baseBranch string, setupEnv []string, deps ...string) (string, string, error) {
	return a.m.CreateWithEnv(taskID, baseBranch, setupEnv, deps...)
}

// CommitPending stages and commits whatever the agent left behind.
//
// "Nothing to commit" is not an error: an agent that made no changes is a
// legitimate outcome, and Manager reports it as (false, nil).
func (a managerAdapter) RemoveIndexLock(_ context.Context, taskID string, since time.Time) (bool, error) {
	return a.m.RemoveIndexLock(taskID, since)
}

func (a managerAdapter) CommitPending(_ context.Context, taskID string) error {
	_, err := a.m.CommitPending(taskID, fmt.Sprintf("%s: orch auto-commit", taskID))
	return err
}

func (a managerAdapter) Push(_ context.Context, taskID string) error { return a.m.Push(taskID) }

func (a managerAdapter) ClearFinished(taskID string) error { return a.m.ClearFinished(taskID) }

func (a managerAdapter) Pushes() bool { return a.m.Pushes() }

func (a managerAdapter) PushForward(_ context.Context, taskID string) error {
	return a.m.PushForward(taskID)
}

func (a managerAdapter) SetAside(_ context.Context, taskID string) (string, error) {
	return a.m.SetAside(taskID)
}

func (a managerAdapter) ForgetHanded(taskID string) { a.m.ForgetHanded(taskID) }

func (a managerAdapter) HasRemote() bool { return a.m.HasRemote() }

func (a managerAdapter) PushKeeping(_ context.Context, taskID string) (worktree.Replaced, error) {
	return a.m.PushKeeping(taskID)
}

func (a managerAdapter) Remove(_ context.Context, taskID string) error {
	return a.m.Remove(taskID)
}

func (a managerAdapter) Head(_ context.Context, taskID string) (string, error) {
	return a.m.Tip(taskID)
}

// Holds implements holder.
func (a managerAdapter) Holds(_ context.Context, taskID, commit string) (bool, string) {
	return a.m.Holds(taskID, commit)
}

func (a managerAdapter) Reopen(_ context.Context, taskID, baseBranch string, setupEnv []string) (string, error) {
	return a.m.Reopen(taskID, baseBranch, setupEnv)
}

func (a managerAdapter) Continue(_ context.Context, taskID, baseBranch string, setupEnv []string) (string, bool, error) {
	return a.m.Continue(taskID, baseBranch, setupEnv)
}

func (a managerAdapter) Recreate(_ context.Context, taskID string) (string, error) {
	return a.m.Recreate(taskID)
}

func (a managerAdapter) MergeBase(_ context.Context, taskID, baseBranch string) (worktree.MergeResult, error) {
	return a.m.MergeBase(taskID, baseBranch)
}

func (a managerAdapter) UndoMerge(_ context.Context, taskID string) error {
	return a.m.UndoMerge(taskID)
}

func (a managerAdapter) LandLocally(_ context.Context, taskID, baseBranch, message string) (worktree.Landing, error) {
	return a.m.LandLocally(taskID, baseBranch, message)
}

// RemoveAll reports the worktrees it could not remove, as one error naming
// them — the engine logs it and carries on, because a leftover worktree is a
// tidiness problem and the run is already over.
func (a managerAdapter) RemoveAll(_ context.Context) error {
	if failed := a.m.RemoveAll(); len(failed) > 0 {
		return fmt.Errorf("could not remove %d worktree(s): %v", len(failed), failed)
	}
	return nil
}

func (a managerAdapter) BranchName(taskID string) string { return a.m.BranchName(taskID) }

func (a managerAdapter) ChangedFiles(_ context.Context, taskID string) ([]string, error) {
	return a.m.ChangedFiles(taskID)
}

func (a managerAdapter) Diff(_ context.Context, taskID string) (string, error) {
	return a.m.Diff(taskID)
}

func (a managerAdapter) BranchConflicts(_ context.Context, taskID, otherID string) ([]string, error) {
	return a.m.BranchConflicts(taskID, otherID)
}

func (a managerAdapter) Collisions(ctx context.Context, taskID, baseBranch string, rules []collide.Rule, others []string) ([]collide.Collision, error) {
	return a.m.Collisions(ctx, taskID, baseBranch, rules, others)
}

func (a managerAdapter) Define(_ context.Context, taskID, definition string) error {
	return a.m.Define(taskID, definition)
}

func (a managerAdapter) Adopt(_ context.Context, taskID, definition string, setupEnv []string) (string, int, error) {
	return a.m.Adopt(taskID, definition, setupEnv)
}

func (a managerAdapter) Marked(_ context.Context, taskID, base string) ([]string, error) {
	return a.m.Marked(taskID, base)
}

func (a managerAdapter) AbortMerge(_ context.Context, taskID, base string) (bool, error) {
	return a.m.AbortMerge(taskID, base)
}

func (a managerAdapter) OpenOperation(_ context.Context, taskID string) (string, error) {
	return a.m.OpenOperation(taskID)
}

func (a managerAdapter) SetAsideOpen(_ context.Context, taskID, base string) (string, []string, error) {
	return a.m.SetAsideOpen(taskID, base)
}

func (a managerAdapter) Disown(taskID string) { a.m.Disown(taskID) }

func (a managerAdapter) Uncommitted(_ context.Context, taskID string) (bool, error) {
	return a.m.Uncommitted(taskID)
}

func (a managerAdapter) BehindBase(_ context.Context, taskID, baseBranch string) (bool, []string, error) {
	return a.m.BehindBase(taskID, baseBranch)
}
