package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"sync"

	"github.com/Guria-Studio/orch/internal/collide"
)

// Landing is what LandLocally did: the squash commit now at the tip of the
// base, or the files that conflict with it. Both empty: the task's branch held
// nothing the base lacks.
type Landing struct {
	Commit string
	// Conflicts are the paths the task's work and the base both changed;
	// nothing was changed, and the task's branch and worktree are kept.
	Conflicts []string
	// Commits are the base's commits that touched them, "<hash> <subject>".
	Commits []string
	// Kept: LandCommit left the task's branch and worktree, which hold work
	// that is not the commit it was given.
	Kept bool
}

// landMu makes the lands of one process take turns.
//
// ponytail: a process lock. Another process landing at the same moment (a
// dashboard Accept next to `orch run`) is caught by the compare-and-swap on
// the base below and gets an error to retry, not a lost commit; a file lock
// would make it wait instead.
var landMu sync.Mutex

// LandLocally squash-merges orch/<taskID> into baseBranch in this repository,
// pushing nothing (vcs.provider: local, #455): one commit on the base with
// message, whose tree is the base with the task's work merged in. It is what a
// forge's squash merge does, done here, and it is the one function both the
// engine and the dashboard's Accept land a task with.
//
// The merge is computed without touching any checkout (`git merge-tree`), so a
// conflict changes nothing: Landing.Conflicts names the files and the task's
// branch and worktree stay for the conflict retry (#438). A clean one moves
// the base: through `merge --ff-only` in the worktree that has it checked out
// — the project root, usually — so its files follow; with `update-ref` and the
// old value when none has. Either refuses if the base moved meanwhile. Then the
// task's worktree and branch are removed, as a forge deletes a merged branch,
// so no dependent merges the unsquashed branch on top of its own squash.
func (m *Manager) LandLocally(taskID, baseBranch, message string) (Landing, error) {
	return m.land(taskID, baseBranch, m.BranchName(taskID), message, func() (bool, error) {
		return false, m.dropLanded(taskID)
	})
}

// LandCommit is LandLocally of one commit of orch/<taskID>, the one the caller
// has read: what reached the branch or the worktree since is not merged, and
// then both are kept (Landing.Kept). Accept's (#454).
func (m *Manager) LandCommit(taskID, baseBranch, commit, message string) (Landing, error) {
	return m.land(taskID, baseBranch, commit, message, func() (bool, error) {
		tip, err := m.Tip(taskID)
		if err != nil || tip != commit {
			return true, err
		}
		if m.Exists(taskID) {
			if dirty, err := m.Uncommitted(taskID); err != nil || dirty {
				return true, err
			}
		}
		return false, m.dropLanded(taskID)
	})
}

// Tip is the commit orch/<taskID> is at.
func (m *Manager) Tip(taskID string) (string, error) {
	out, err := m.run(taskID, "git", "rev-parse", "--verify", "refs/heads/"+m.BranchName(taskID)+"^{commit}")
	return strings.TrimSpace(out), err
}

// land merges branch, a name or a commit, and calls drop once the base holds
// it; drop reports whether it kept the task's branch.
func (m *Manager) land(taskID, baseBranch, branch, message string, drop func() (bool, error)) (Landing, error) {
	landMu.Lock()
	defer landMu.Unlock()

	base, err := m.run(taskID, "git", "rev-parse", "--verify", "refs/heads/"+baseBranch+"^{commit}")
	if err != nil {
		return Landing{}, fmt.Errorf("worktree: reading the base %s: %w", baseBranch, err)
	}
	base = strings.TrimSpace(base)
	ahead, err := m.run(taskID, "git", "rev-list", "--count", base+".."+branch)
	if err != nil {
		return Landing{}, fmt.Errorf("worktree: reading %s: %w", branch, err)
	}
	if strings.TrimSpace(ahead) == "0" {
		kept, err := drop()
		return Landing{Kept: kept}, err
	}

	tree, conflicts, err := m.mergeTree(taskID, base, branch)
	if err != nil {
		return Landing{}, err
	}
	if len(conflicts) > 0 {
		var commits []string
		logArgs := append([]string{"git", "log", "--format=%h %s", branch + ".." + base, "--"}, conflicts...)
		if log, err := m.run(taskID, logArgs...); err == nil {
			commits = strings.FieldsFunc(log, func(r rune) bool { return r == '\n' })
		}
		return Landing{Conflicts: conflicts, Commits: commits}, nil
	}

	commit, err := m.run(taskID, "git", "-c", "user.email=orch@local", "-c", "user.name=orch",
		"commit-tree", tree, "-p", base, "-m", message)
	if err != nil {
		return Landing{}, fmt.Errorf("worktree: committing %s's squash: %w", taskID, err)
	}
	commit = strings.TrimSpace(commit)

	list, err := m.run(taskID, "git", "worktree", "list", "--porcelain")
	if err != nil {
		return Landing{}, fmt.Errorf("worktree: finding where %s is checked out: %w", baseBranch, err)
	}
	if at := worktreeUsing(list, baseBranch); at != "" {
		_, err = m.run(taskID, "git", "-C", at, "merge", "--ff-only", "--quiet", commit)
		if err != nil {
			return Landing{}, fmt.Errorf("worktree: moving %s in %s to %s's work (uncommitted changes to the same files?): %w", baseBranch, at, taskID, err)
		}
	} else if _, err := m.run(taskID, "git", "update-ref", "refs/heads/"+baseBranch, commit, base); err != nil {
		return Landing{}, fmt.Errorf("worktree: moving %s to %s's work: %w", baseBranch, taskID, err)
	}
	m.landed(baseBranch, base, commit)
	kept, err := drop()
	if err != nil {
		slog.Warn("worktree: the task landed, but removing its branch failed", "task_id", taskID, "error", err)
	}
	return Landing{Commit: commit, Kept: kept}, nil
}

// BranchConflicts names the files on which taskID's branch and otherID's
// would conflict if both were merged, without touching any checkout: the
// conflict radar's PR-vs-PR check (#482). Nil when they merge cleanly.
func (m *Manager) BranchConflicts(taskID, otherID string) ([]string, error) {
	_, conflicts, err := m.mergeTree(taskID, m.BranchName(otherID), m.BranchName(taskID))
	return conflicts, err
}

// Collisions runs the semantic collision rules (#522) over what taskID's
// branch adds, against the base — origin's, freshly fetched, with push
// enabled — and against what each of others' branches adds. Another task
// whose branch is not in this repository is skipped.
func (m *Manager) Collisions(ctx context.Context, taskID, baseBranch string, rules []collide.Rule, others []string) ([]collide.Collision, error) {
	ref := "refs/heads/" + baseBranch
	if m.pushEnabled {
		if _, err := m.run(taskID, "git", "fetch", "origin", baseBranch); err != nil {
			return nil, fmt.Errorf("worktree: fetching %s: %w", baseBranch, err)
		}
		ref = "refs/remotes/origin/" + baseBranch
	}
	var branches []collide.Branch
	for _, id := range others {
		b := m.BranchName(id)
		if _, err := m.run(taskID, "git", "rev-parse", "--verify", "--quiet", "refs/heads/"+b); err == nil {
			branches = append(branches, collide.Branch{Label: id, Ref: "refs/heads/" + b})
		}
	}
	return collide.Check(ctx, m.root, rules, collide.Branch{Label: baseBranch, Ref: ref}, "refs/heads/"+m.BranchName(taskID), branches)
}

// BehindBase reports whether baseBranch has commits taskID's branch lacks —
// the base moved since the branch was cut or last caught up — and, if so, the
// files on which merging it in would conflict, without touching any checkout
// (#522). While it is not behind, landing the branch lands exactly the tree
// that was verified. With push enabled the base is origin's, freshly fetched.
func (m *Manager) BehindBase(taskID, baseBranch string) (behind bool, conflicts []string, err error) {
	ref := "refs/heads/" + baseBranch
	if m.pushEnabled {
		if _, err := m.run(taskID, "git", "fetch", "origin", baseBranch); err != nil {
			return false, nil, fmt.Errorf("worktree: fetching %s: %w", baseBranch, err)
		}
		ref = "refs/remotes/origin/" + baseBranch
	}
	base, err := m.run(taskID, "git", "rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return false, nil, fmt.Errorf("worktree: reading the base %s: %w", baseBranch, err)
	}
	base = strings.TrimSpace(base)
	branch := m.BranchName(taskID)

	ctx, cancel := context.WithTimeout(context.Background(), m.timeout)
	defer cancel()
	// #nosec G204 -- fixed git subcommand; base is a hash, branch orch/<task id>.
	cmd := exec.CommandContext(ctx, "git", "merge-base", "--is-ancestor", base, branch)
	cmd.Dir = m.root
	var exit *exec.ExitError
	switch runErr := cmd.Run(); {
	case runErr == nil:
		return false, nil, nil
	case !errors.As(runErr, &exit) || exit.ExitCode() != 1:
		return false, nil, fmt.Errorf("worktree: is %s in %s: %w", baseBranch, branch, runErr)
	}
	_, conflicts, err = m.mergeTree(taskID, base, branch)
	if err != nil {
		return true, nil, err
	}
	return true, conflicts, nil
}

// mergeTree merges branch into base without a checkout, returning the merged
// tree, or the conflicting paths.
func (m *Manager) mergeTree(taskID, base, branch string) (tree string, conflicts []string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), m.timeout)
	defer cancel()
	// #nosec G204 -- fixed git subcommand; base is a hash or orch/<task id>, branch orch/<task id>.
	cmd := exec.CommandContext(ctx, "git", "merge-tree", "--write-tree", "--name-only", "--no-messages", "-z", base, branch)
	cmd.Dir = m.root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, runErr := cmd.Output()
	fields := strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 })
	var exit *exec.ExitError
	switch {
	case runErr == nil && len(fields) > 0:
		return fields[0], nil, nil
	case errors.As(runErr, &exit) && exit.ExitCode() == 1 && len(fields) > 1:
		return "", fields[1:], nil
	}
	return "", nil, fmt.Errorf("worktree: merging %s into %s: %w: %s", branch, base, runErr, strings.TrimSpace(stderr.String()))
}

// dropLanded removes a landed task's worktree and branch.
func (m *Manager) dropLanded(taskID string) error {
	return errors.Join(m.Remove(taskID), m.runBestEffort(taskID, "git", "branch", "-D", m.BranchName(taskID)))
}
