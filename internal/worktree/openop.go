package worktree

// A git operation an agent left open: a rebase stopped at `edit` is clean, on
// a detached HEAD the branch already holds, and would pass for finished work.

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// openOperation names the operation left open in wt, "" when there is none.
// A merge is not one of them: it is concluded or refused by what it left
// unresolved (unresolved, Marked), and orch leaves its own for an agent.
func (m *Manager) openOperation(taskID, wt string) (string, error) {
	out, err := m.run(taskID, "git", "-C", wt, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	dir := strings.TrimSpace(out)
	for _, state := range []struct{ file, name string }{
		{"rebase-merge", "rebase"},
		{"rebase-apply/applying", "am"},
		{"rebase-apply", "rebase"},
		{"CHERRY_PICK_HEAD", "cherry-pick"},
		{"REVERT_HEAD", "revert"},
		{"sequencer", "cherry-pick or revert"},
		{"BISECT_LOG", "bisect"},
	} {
		if pathExists(filepath.Join(dir, filepath.FromSlash(state.file))) {
			return state.name, nil
		}
	}
	return "", nil
}

// Settle undoes a git operation left open in taskID's worktree: what the
// worktree holds goes to a salvage branch when it differs from the task's
// branch, which is then checked out as it was before the operation. An error
// names the operation that could not be undone.
func (m *Manager) Settle(taskID string) error {
	wt := m.WorktreePath(taskID)
	if !pathExists(wt) || m.verifyWorktree(taskID, wt) != nil {
		return nil
	}
	return m.settle(taskID, wt)
}

func (m *Manager) settle(taskID, wt string) error {
	op, err := m.openOperation(taskID, wt)
	if err != nil || op == "" {
		return err
	}
	if err := m.undo(taskID, wt, op); err != nil {
		return fmt.Errorf("worktree: a %s was left open in %s and could not be undone safely; finish or abort it, then set the task to todo: %w", op, wt, err)
	}
	return nil
}

func (m *Manager) undo(taskID, wt, op string) error {
	if err := m.nestedRepos(taskID, wt); err != nil {
		return err
	}
	// The agent's to read, not work.
	if err := os.Remove(filepath.Join(wt, FeedbackFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	git := func(args ...string) (string, error) {
		out, err := m.run(taskID, append([]string{"git", "-C", wt, "-c", "core.hooksPath=/dev/null"}, args...)...)
		return strings.TrimSpace(out), err
	}
	branch := "refs/heads/" + m.BranchName(taskID)
	target, err := git("rev-parse", "--verify", branch)
	if err != nil {
		return err
	}
	dir, err := git("rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	// A sequence of picks moves the branch; this is where it started.
	if was, err := os.ReadFile(filepath.Join(dir, "sequencer", "head")); err == nil { // #nosec G304 -- git's own file in the worktree's git dir
		target = strings.TrimSpace(string(was))
	}

	if err := m.keepWorktreeState(taskID, wt, op, target); err != nil {
		return err
	}

	for _, quit := range []string{"rebase", "am", "cherry-pick", "revert"} {
		// Each fails when its own operation is not the open one.
		_, _ = git(quit, "--quit")
	}
	if _, err := git("checkout", "-q", "-f", m.BranchName(taskID)); err != nil {
		return err
	}
	if _, err := git("reset", "-q", "--hard", target); err != nil {
		return err
	}
	if op == "bisect" {
		if _, err := git("bisect", "reset", "HEAD"); err != nil {
			return err
		}
	}
	if _, err := git("clean", "-q", "-f", "-d"); err != nil {
		return err
	}
	if left, err := m.openOperation(taskID, wt); err != nil || left != "" {
		return errors.Join(errors.New("it is still open"), err)
	}
	return nil
}

// keepWorktreeState commits what wt holds, conflicted or untracked, to a
// salvage branch, unless target already has all of it. It is made on an index
// of its own: the worktree's cannot be committed while it has conflicts.
func (m *Manager) keepWorktreeState(taskID, wt, op, target string) error {
	tmp, err := os.MkdirTemp("", "orch-index-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	git := func(args ...string) (string, error) {
		out, err := m.run(taskID, append([]string{"env", "GIT_INDEX_FILE=" + filepath.Join(tmp, "index"),
			"git", "-C", wt, "-c", "user.email=orch@local", "-c", "user.name=orch"}, args...)...)
		return strings.TrimSpace(out), err
	}
	if _, err := git("read-tree", "HEAD"); err != nil {
		return err
	}
	if _, err := git("add", "-A"); err != nil {
		return err
	}
	tree, err := git("write-tree")
	if err != nil {
		return err
	}
	headTree, err := git("rev-parse", "HEAD^{tree}")
	if err != nil {
		return err
	}
	keep, err := git("rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if tree != headTree {
		if keep, err = git("commit-tree", "--no-gpg-sign", tree, "-p", "HEAD", "-m",
			taskID+": what the worktree held with a "+op+" left open"); err != nil {
			return err
		}
	} else if _, err := git("merge-base", "--is-ancestor", keep, target); err == nil {
		return nil
	}
	salvage, err := m.salvageAs(taskID, "-open", func(name string) error {
		_, err := git("branch", name, keep)
		return err
	})
	if err != nil {
		return err
	}
	slog.Warn("worktree: undid a git operation left open; what the worktree held is kept, review it with `orch task salvage`",
		"task_id", taskID, "operation", op, "branch", salvage)
	return nil
}
