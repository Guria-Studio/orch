package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/Guria-Studio/orch/internal/guard"
)

// What Accept reads before it merges (#454). Neither touches the branch, the
// index or the worktree.

// Preview is the commit CommitPending would leave at the tip of taskID's
// branch, made off to the side on a copy of the worktree's index: what the
// guard reads before anything is committed. No ref points to it. It is the
// branch itself when the task has no worktree or nothing is pending.
func (m *Manager) Preview(taskID string) (string, error) {
	branch := "refs/heads/" + m.BranchName(taskID)
	if !m.Exists(taskID) {
		return branch, nil
	}
	wt := m.WorktreePath(taskID)
	for _, check := range []func() error{
		func() error { return m.verifyWorktree(taskID, wt) },
		func() error { return m.onItsBranch(taskID, wt) },
		func() error { return m.nestedRepos(taskID, wt) },
	} {
		if err := check(); err != nil {
			return "", err
		}
	}
	index, err := m.run(taskID, "git", "-C", wt, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp("", "orch-preview-")
	if err != nil {
		return "", fmt.Errorf("worktree: previewing %s: %w", taskID, err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	// The real index, so a file staged by force is in the preview too.
	raw, err := os.ReadFile(strings.TrimSpace(index)) // #nosec G304 -- git's own index of the task's worktree
	if err != nil {
		return "", fmt.Errorf("worktree: previewing %s: %w", taskID, err)
	}
	copied := filepath.Join(tmp, "index")
	if err := os.WriteFile(copied, raw, 0o600); err != nil { // #nosec G703 -- "index" in this call's own temporary directory
		return "", fmt.Errorf("worktree: previewing %s: %w", taskID, err)
	}
	staged := func(args ...string) (string, error) {
		full, dirs, config, err := m.confine(taskID, append([]string{"git", "-C", wt}, args...))
		if err != nil {
			return "", err
		}
		ctx, cancel := context.WithTimeout(context.Background(), m.timeout)
		defer cancel()
		// #nosec G204 -- fixed git subcommands on the task's own worktree.
		cmd := exec.CommandContext(ctx, "git", full[1:]...)
		cmd.Env = guard.NoMonitor(append(os.Environ(), "GIT_INDEX_FILE="+copied))
		if m.Sandboxed {
			cmd.Env = guard.GitConfig(append(cmd.Env, dirs...), config...)
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			return "", &Error{TaskID: taskID, Cmd: append([]string{"git"}, args...), Stderr: stderr.String()}
		}
		return strings.TrimSpace(string(out)), nil
	}
	if _, err := staged("add", "-A"); err != nil {
		return "", err
	}
	// Accept removes orch's files for the agent before it commits.
	if _, err := staged("rm", "--cached", "--quiet", "--force", "--ignore-unmatch", "--", FeedbackFile, PackageDiffFile); err != nil {
		return "", err
	}
	tree, err := staged("write-tree")
	if err != nil {
		return "", err
	}
	args := []string{"-c", "user.email=orch@local", "-c", "user.name=orch", "commit-tree", tree, "-p", "HEAD", "-m", "preview"}
	// A merge left in progress: its commit will have both parents.
	if _, err := staged("rev-parse", "--verify", "--quiet", "MERGE_HEAD"); err == nil {
		args = append(args, "-p", "MERGE_HEAD")
	} else {
		head, err := staged("rev-parse", "HEAD^{tree}")
		if err != nil {
			return "", err
		}
		if head == tree {
			return branch, nil
		}
	}
	return staged(args...)
}

// ErrUnknownCommit is Unpushed's error for a commit this clone does not have
// and origin would not send.
var ErrUnknownCommit = errors.New("the PR's head commit is not in this repository")

// Unpushed counts the commits of taskID's branch that head lacks, leaving out
// those whose patch head already has (the branch of a PR was amended or
// rebased), and what base already has: a base merged into the branch here is not the task's
// work. head is a PR's head as the forge gave it, fetched when this clone
// does not have it. 0 when the task has no branch here.
func (m *Manager) Unpushed(taskID, head, base string) (int, error) {
	branch := "refs/heads/" + m.BranchName(taskID)
	tip, err := m.run(taskID, "git", "for-each-ref", "--format=%(objectname)", branch)
	if err != nil {
		return 0, fmt.Errorf("worktree: reading %s: %w", branch, err)
	}
	if strings.TrimSpace(tip) == "" {
		return 0, nil
	}
	if head == "" || strings.HasPrefix(head, "-") {
		return 0, fmt.Errorf("%w: the forge gave %q", ErrUnknownCommit, head)
	}
	has := func() bool {
		_, err := m.run(taskID, "git", "cat-file", "-e", head+"^{commit}")
		return err == nil
	}
	if !has() {
		// By name, then by hash: the branch may be deleted by now.
		fetchErr := m.runBestEffort(taskID, "git", "fetch", "--quiet", "origin", m.BranchName(taskID))
		if !has() {
			fetchErr = m.runBestEffort(taskID, "git", "fetch", "--quiet", "origin", head)
		}
		if !has() {
			return 0, errors.Join(fmt.Errorf("%w: %s", ErrUnknownCommit, head), fetchErr)
		}
	}
	// The head's very content, however it got there (squashed, rebased over a
	// merge): nothing is left out.
	trees, err := m.run(taskID, "git", "rev-parse", head+"^{tree}", branch+"^{tree}")
	if err != nil {
		return 0, fmt.Errorf("worktree: comparing %s with %s: %w", branch, head, err)
	}
	if f := strings.Fields(trees); len(f) == 2 && f[0] == f[1] {
		return 0, nil
	}
	args := []string{"git", "rev-list", "--count", "--cherry-pick", "--right-only", head + "..." + branch}
	for _, ref := range []string{"refs/remotes/origin/" + base, "refs/heads/" + base} {
		if _, err := m.run(taskID, "git", "rev-parse", "--verify", "--quiet", ref); err == nil {
			args = append(args, "^"+ref)
			break
		}
	}
	out, err := m.run(taskID, args...)
	if err != nil {
		return 0, fmt.Errorf("worktree: comparing %s with %s: %w", branch, head, err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, fmt.Errorf("worktree: comparing %s with %s: %w", branch, head, err)
	}
	return n, nil
}

// Diverged reports that head, which Unpushed has found here, holds commits
// taskID's branch lacks: a push of the branch would be refused.
func (m *Manager) Diverged(taskID, head string) bool {
	_, err := m.run(taskID, "git", "merge-base", "--is-ancestor", head, "refs/heads/"+m.BranchName(taskID))
	return err != nil
}
