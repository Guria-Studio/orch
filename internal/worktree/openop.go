package worktree

// A git operation an agent left open: a rebase stopped at `edit` is clean, on
// a detached HEAD the branch already holds, and would pass for finished work.
// Orch does not work out how to finish or undo one: the attempt has failed,
// and its work is set aside whole.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/guard"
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

// The files of a worktree's git dir that name commits and go with it: what
// --autostash put away, which no ref holds, and where a rebase or bisect
// started.
var (
	stashStates = []string{"rebase-merge/autostash", "rebase-apply/autostash", "MERGE_AUTOSTASH"}
	startStates = []string{"rebase-merge/orig-head", "rebase-apply/orig-head", "BISECT_START"}
)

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
		// What to do first: a task's reason is cut short.
		return op, nil, fmt.Errorf("worktree: a %s left open could not be set aside; finish or abort it, then set the task to todo (in %s: %w)",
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

	// unlasting keeps commit unless a ref that outlives the worktree has it:
	// refs/bisect and refs/rewritten do not.
	unlasting := func(kind, commit string) error {
		has, err := m.run(taskID, "git", "-C", wt, "for-each-ref", "--count=1", "--contains", commit, "--format=%(refname)",
			"refs/heads", "refs/remotes", "refs/tags")
		if err != nil || strings.TrimSpace(has) != "" {
			return err
		}
		return keep(kind, commit)
	}
	head, err := m.run(taskID, "git", "-C", wt, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	if err := unlasting("-head", strings.TrimSpace(head)); err != nil {
		return nil, err
	}
	dir, err := m.gitDir(taskID, wt)
	if err != nil {
		return nil, err
	}
	for _, states := range []struct {
		files []string
		kind  string
		keep  func(kind, commit string) error
	}{{stashStates, "-autostash", keep}, {startStates, "-start", unlasting}} {
		for _, file := range states.files {
			data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file))) // #nosec G304 -- git's own files in the worktree's git dir
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			commit, err := m.run(taskID, "git", "-C", wt, "rev-parse", "--verify", "--end-of-options",
				strings.TrimSpace(string(data))+"^{commit}")
			if err != nil {
				return nil, fmt.Errorf("reading %s: %w", file, err)
			}
			if err := states.keep(states.kind, strings.TrimSpace(commit)); err != nil {
				return nil, err
			}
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
	only := append([]string{"git", "rev-list", "--count", "--ignore-missing", "refs/heads/" + branch, "--not"}, m.Published(taskID)...)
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
	rules, err := m.tasksRules(taskID, wt, tmp, git)
	if err != nil {
		return "", err
	}
	var untracked string
	if rules != "" {
		if untracked, err = git("ls-files", "-z", "--others", "--exclude-standard"); err != nil {
			return "", err
		}
	}
	if _, err := git("add", "-A"); err != nil {
		return "", err
	}
	if rules != "" {
		if err := m.applyRules(taskID, dir, rules, untracked, git); err != nil {
			return "", err
		}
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

// tasksRules writes the .gitignore files of the task's branch under tmp and
// returns that folder, "" when HEAD's are the same or there is no branch.
func (m *Manager) tasksRules(taskID, wt, tmp string, git func(...string) (string, error)) (string, error) {
	branch := "refs/heads/" + m.BranchName(taskID)
	if _, err := git("rev-parse", "--verify", "--quiet", branch); err != nil {
		return "", nil
	}
	if _, err := git("diff", "--quiet", "HEAD", branch, "--", ":(glob)**/.gitignore"); err == nil {
		return "", nil
	}
	rules := filepath.Join(tmp, "rules")
	if err := os.Mkdir(rules, 0o750); err != nil {
		return "", err
	}
	files, err := git("ls-tree", "-r", "-z", "--name-only", branch)
	if err != nil {
		return "", err
	}
	for _, file := range strings.Split(files, "\x00") {
		if filepath.Base(file) != ".gitignore" {
			continue
		}
		content, err := m.run(taskID, "git", "-C", wt, "show", branch+":"+file)
		if err != nil {
			return "", err
		}
		to := filepath.Join(rules, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(to), 0o750); err != nil {
			return "", err
		}
		if err := os.WriteFile(to, []byte(content), 0o600); err != nil {
			return "", err
		}
	}
	return rules, nil
}

// applyRules makes the snapshot follow the task's own ignore rules where
// HEAD's differ: of the untracked files `add -A` took, those the task ignores
// come out, and of those HEAD hides, the ones the task does not ignore go in,
// as they would go with the worktree. File by file: a whole folder could
// bring a .env or a node_modules along.
func (m *Manager) applyRules(taskID, gitDir, rules, untracked string, git func(...string) (string, error)) error {
	hidden, err := git("ls-files", "-z", "--others", "--ignored", "--exclude-standard")
	if err != nil {
		return err
	}
	for _, c := range []struct {
		paths   string
		ignored bool // by the task's rules
		args    []string
	}{
		{untracked, true, []string{"rm", "--cached", "--quiet", "--force", "--ignore-unmatch", "--"}},
		{hidden, false, []string{"add", "-f", "--"}},
	} {
		ignored, err := m.ignoredIn(taskID, gitDir, rules, c.paths)
		if err != nil {
			return err
		}
		var take []string
		for _, path := range strings.Split(c.paths, "\x00") {
			if path != "" && ignored[path] == c.ignored {
				take = append(take, path)
			}
		}
		for batch := range slices.Chunk(take, 200) {
			args := slices.Clone(c.args)
			for _, path := range batch {
				args = append(args, ":(literal)"+path)
			}
			if _, err := git(args...); err != nil {
				return err
			}
		}
	}
	return nil
}

// ignoredIn says which of the NUL-separated paths the .gitignore files under
// rules ignore. One process for them all: there may be very many.
func (m *Manager) ignoredIn(taskID, gitDir, rules, paths string) (map[string]bool, error) {
	ignored := map[string]bool{}
	if strings.Trim(paths, "\x00") == "" {
		return ignored, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), m.timeout)
	defer cancel()
	args := []string{"-C", rules, "--git-dir=" + gitDir, "--work-tree=" + rules, "check-ignore", "-z", "--stdin", "--no-index"}
	cmd := exec.CommandContext(ctx, "git", args...) // #nosec G204 -- fixed git subcommand on the task's own git dir
	cmd.Env = guard.NoMonitor(os.Environ())
	if m.Sandboxed {
		common, err := CommonDir(m.root)
		if err != nil {
			return nil, err
		}
		cmd.Env = append(cmd.Env, "GIT_COMMON_DIR="+common)
	}
	cmd.Stdin = strings.NewReader(strings.TrimRight(paths, "\x00") + "\x00")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) { // 1: none
		return nil, &Error{TaskID: taskID, Cmd: append([]string{"git"}, args...), Stderr: stderr.String()}
	}
	for _, path := range strings.Split(string(out), "\x00") {
		ignored[path] = true
	}
	return ignored, nil
}
