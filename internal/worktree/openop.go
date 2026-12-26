package worktree

// A git operation an agent left open: a rebase stopped at `edit` is clean, on
// a detached HEAD the branch already holds, and would pass for finished work.
// Orch does not work out how to finish or undo one: the attempt has failed,
// and its work is set aside whole.

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// operationStates are the files in a worktree's git dir that say an operation
// was started. A merge is not one: it is concluded or refused by what it left
// unresolved (unresolved, Marked), and orch leaves its own for an agent.
var operationStates = []struct{ file, name string }{
	{"rebase-merge", "rebase"},
	{"rebase-apply/applying", "am"},
	{"rebase-apply", "rebase"},
	{"CHERRY_PICK_HEAD", "cherry-pick"},
	{"REVERT_HEAD", "revert"},
	{"sequencer", "cherry-pick or revert"},
	{"BISECT_LOG", "bisect"},
}

// OpenOperation names the git operation left open in taskID's worktree, ""
// when there is none.
func (m *Manager) OpenOperation(taskID string) (string, error) {
	wt := m.WorktreePath(taskID)
	if !pathExists(wt) || m.verifyWorktree(taskID, wt) != nil {
		return "", nil
	}
	return m.openOperation(taskID, wt)
}

func (m *Manager) openOperation(taskID, wt string) (string, error) {
	dir, err := m.gitDir(taskID, wt)
	if err != nil {
		return "", err
	}
	op := ""
	for _, state := range operationStates {
		if pathExists(filepath.Join(dir, filepath.FromSlash(state.file))) {
			op = state.name
			break
		}
	}
	if op == "" {
		return "", nil
	}
	// A state left behind by an agent that finished by hand: the task's
	// branch is checked out, nothing is uncommitted and nothing waits.
	if m.headBranch(taskID, wt) != m.BranchName(taskID) || waiting(dir) {
		return op, nil
	}
	status, err := m.run(taskID, "git", "-C", wt, "status", "--porcelain", "--untracked-files=normal",
		"--ignore-submodules=none", "--", ".", ":(exclude)"+FeedbackFile)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(status) != "" {
		return op, nil
	}
	return "", nil
}

// waiting reports whether an am or a sequence of picks has steps it has not
// applied. What cannot be read counts as waiting.
func waiting(dir string) bool {
	read := func(name string) (string, bool) {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name))) // #nosec G304 -- git's own files in the worktree's git dir
		return string(data), !errors.Is(err, fs.ErrNotExist)
	}
	// git removes an am's state when it ends, and at its last patch nothing
	// says whether that one was applied.
	if _, ok := read("rebase-apply/applying"); ok {
		return true
	}
	todo, ok := read("sequencer/todo")
	// The first step is the one in hand, concluded when the worktree is clean.
	return ok && len(strings.Split(strings.TrimSpace(todo), "\n")) > 1
}

func (m *Manager) gitDir(taskID, wt string) (string, error) {
	out, err := m.run(taskID, "git", "-C", wt, "rev-parse", "--absolute-git-dir")
	return strings.TrimSpace(out), err
}

// SetAsideOpen sets aside the work of a task whose worktree has a git
// operation open (see setAside), and reports the operation, "" when there is
// none, and the salvage branches made.
func (m *Manager) SetAsideOpen(taskID, base string) (string, []string, error) {
	op, err := m.OpenOperation(taskID)
	if err != nil || op == "" {
		return "", nil, err
	}
	kept, err := m.setAside(taskID, base, op)
	if err != nil {
		return op, nil, fmt.Errorf("worktree: a %s was left open in %s and its work could not be set aside; finish or abort it, then set the task to todo: %w",
			op, m.WorktreePath(taskID), err)
	}
	return op, kept, nil
}

// setAside keeps all of an attempt's work on salvage branches and removes its
// worktree: HEAD where no ref has it, what the worktree holds, and the task's
// branch where neither base nor a remote has its commits, so that the next
// worktree starts from base. Nothing is reset or checked out in place.
func (m *Manager) setAside(taskID, base, what string) ([]string, error) {
	wt := m.WorktreePath(taskID)
	if err := m.nestedRepos(taskID, wt); err != nil {
		return nil, err
	}
	// The agent's to read, not work.
	if err := os.Remove(filepath.Join(wt, FeedbackFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var kept []string
	keep := func(kind, commit string) error {
		name, err := m.salvageAs(taskID, kind, func(name string) error {
			_, err := m.run(taskID, "git", "-C", wt, "branch", "--no-track", name, commit)
			return err
		})
		if err == nil {
			kept = append(kept, name)
		}
		return err
	}

	head, err := m.run(taskID, "git", "-C", wt, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	head = strings.TrimSpace(head)
	has, err := m.run(taskID, "git", "-C", wt, "for-each-ref", "--count=1", "--contains", head, "--format=%(refname)")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(has) == "" {
		if err := keep("-head", head); err != nil {
			return nil, err
		}
	}
	held, err := m.snapshot(taskID, wt, what)
	if err != nil {
		return nil, err
	}
	if held != "" {
		if err := keep("-open", held); err != nil {
			return nil, err
		}
	}
	if err := m.Remove(taskID); err != nil {
		return nil, err
	}

	branch := m.BranchName(taskID)
	if _, err := m.run(taskID, "git", "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		return kept, nil
	}
	only := []string{"git", "rev-list", "--count", "refs/heads/" + branch, "--not", "--remotes"}
	if _, err := m.run(taskID, "git", "rev-parse", "--verify", "--quiet", base); err == nil {
		only = append(only, base)
	}
	n, err := m.run(taskID, only...)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(n) != "0" {
		name, err := m.salvageAs(taskID, "", func(name string) error {
			_, err := m.run(taskID, "git", "branch", "-m", branch, name)
			return err
		})
		if err != nil {
			return nil, err
		}
		kept = append(kept, name)
	}
	slog.Warn("worktree: set an attempt's work aside; review it with `orch task salvage`",
		"task_id", taskID, "because", what, "branches", strings.Join(kept, " "))
	return kept, nil
}

// snapshot is a commit of what wt holds beyond HEAD, "" when that is nothing:
// conflicted files as they are, untracked ones, and what `add -f` put in. It
// is made on a copy of the index, as one with conflicts cannot be committed.
func (m *Manager) snapshot(taskID, wt, what string) (string, error) {
	dir, err := m.gitDir(taskID, wt)
	if err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp("", "orch-index-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	index := filepath.Join(tmp, "index")
	data, err := os.ReadFile(filepath.Join(dir, "index")) // #nosec G304 -- git's own file in the worktree's git dir
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(index, data, 0o600); err != nil { // #nosec G703 -- a temporary folder made above
		return "", err
	}
	git := func(args ...string) (string, error) {
		out, err := m.run(taskID, append([]string{"env", "GIT_INDEX_FILE=" + index,
			"git", "-C", wt, "-c", "user.email=orch@local", "-c", "user.name=orch"}, args...)...)
		return strings.TrimSpace(out), err
	}
	if _, err := git("add", "-A"); err != nil {
		return "", err
	}
	if err := m.addIgnoredOnlyAtHead(taskID, wt, dir, tmp, git); err != nil {
		return "", err
	}
	tree, err := git("write-tree")
	if err != nil {
		return "", err
	}
	headTree, err := git("rev-parse", "HEAD^{tree}")
	if err != nil || tree == headTree {
		return "", err
	}
	return git("commit-tree", "--no-gpg-sign", tree, "-p", "HEAD", "-m",
		taskID+": what the worktree held ("+what+")")
}

// addIgnoredOnlyAtHead adds the files HEAD's .gitignore hides and the task's
// branch does not: stopped on another commit, they would go with the worktree
// though nothing the task's work says ignores them.
func (m *Manager) addIgnoredOnlyAtHead(taskID, wt, gitDir, tmp string, git func(...string) (string, error)) error {
	branch := "refs/heads/" + m.BranchName(taskID)
	if _, err := git("diff", "--quiet", "HEAD", branch, "--", ":(glob)**/.gitignore"); err == nil {
		return nil // the same rules, or no branch to ask
	}
	ignored, err := git("ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
	if err != nil {
		return err
	}
	rules := filepath.Join(tmp, "rules")
	if err := os.Mkdir(rules, 0o750); err != nil {
		return err
	}
	files, err := git("ls-tree", "-r", "-z", "--name-only", branch)
	if err != nil {
		return err
	}
	for _, file := range strings.Split(files, "\x00") {
		if filepath.Base(file) != ".gitignore" {
			continue
		}
		content, err := m.run(taskID, "git", "-C", wt, "show", branch+":"+file)
		if err != nil {
			return err
		}
		to := filepath.Join(rules, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(to), 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(to, []byte(content), 0o600); err != nil {
			return err
		}
	}
	for _, path := range strings.Split(ignored, "\x00") {
		if path == "" {
			continue
		}
		if _, err := m.run(taskID, "git", "--git-dir="+gitDir, "--work-tree="+rules, "check-ignore", "-q", "--no-index", "--", path); err != nil {
			if _, err := git("add", "-f", "--", path); err != nil {
				return err
			}
		}
	}
	return nil
}
