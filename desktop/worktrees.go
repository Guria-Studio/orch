package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/worktree"
)

// maxWorktrees caps how many task worktrees one listing returns. A variable
// so a test can lower it.
var maxWorktrees = 500

// TaskWorktree is one task's git worktree, as orch lays it out next to its
// project (internal/worktree): <project>.worktrees/<task id>.
type TaskWorktree struct {
	TaskID string `json:"taskId"`
	Root   string `json:"root"`   // absolute, verified
	Branch string `json:"branch"` // from its HEAD; "" when detached/unreadable
	Legacy bool   `json:"legacy"` // <project>/.worktrees/<id>
}

// WorktreeList is a project's task worktrees.
type WorktreeList struct {
	Worktrees []TaskWorktree `json:"worktrees"`
	Truncated bool           `json:"truncated"` // more than maxWorktrees
}

// taskID is what a task id may be; the same rule orch applies to the names
// it gives a worktree and a branch.
var taskID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func validTaskID(id string) bool {
	return taskID.MatchString(id) && !strings.HasSuffix(id, ".lock") && !strings.Contains(id, "..")
}

func errNotAdded(root string) error {
	return codedErr("files.not_added", root+" is not one of the folders added to orch", "root", root)
}

func errNotAWorktree(root string) error {
	return codedErr("files.not_a_worktree", root+" is not a task worktree of an orch project", "root", root)
}

func errWorktreeGone(root string) error {
	return codedErr("files.worktree_gone", "the worktree "+root+" no longer exists", "root", root)
}

// Worktrees is bound: the task worktrees of projectRoot, an orch project the
// person added, read from disk (no git process): <P>.worktrees first, then
// the legacy <P>/.worktrees. Capped at maxWorktrees.
func (f *Files) Worktrees(projectRoot string) (WorktreeList, error) {
	list := WorktreeList{Worktrees: []TaskWorktree{}}
	projects, _ := f.projects.portfolioRoots()
	if !slices.Contains(projects, projectRoot) {
		return list, errNotAdded(projectRoot)
	}
	for _, layout := range []struct {
		dir    string
		legacy bool
	}{{worktree.Dir(projectRoot), false}, {worktree.LegacyDir(projectRoot), true}} {
		entries, err := os.ReadDir(layout.dir)
		if err != nil {
			continue // no worktrees in this layout
		}
		for _, e := range entries {
			if !e.IsDir() { // a symlink is not a directory entry
				continue
			}
			root := filepath.Join(layout.dir, e.Name())
			wr, gitdir, err := verifyWorktree(root, projectRoot)
			if err != nil {
				continue
			}
			_ = wr.Close()
			if len(list.Worktrees) >= maxWorktrees {
				list.Truncated = true
				return list, nil
			}
			list.Worktrees = append(list.Worktrees, TaskWorktree{
				TaskID: e.Name(), Root: root, Branch: branchOf(gitdir), Legacy: layout.legacy,
			})
		}
	}
	return list, nil
}

// branchOf is the branch a worktree's gitdir HEAD names, "" when detached or
// unreadable.
func branchOf(gitdir string) string {
	r, err := os.OpenRoot(gitdir)
	if err != nil {
		return ""
	}
	defer func() { _ = r.Close() }()
	head, ok := readSmall(r, "HEAD")
	if !ok {
		return ""
	}
	return parseHead(head)
}

// taskWorktree is root as an os.Root when root is the verified worktree of a
// task of an orch project the person added (C1 of
// docs/arch/001-ide-navigation-and-task-review.md). Otherwise no handle and a
// coded error: files.not_added when root is nothing of the kind,
// files.worktree_gone when it is where a worktree was but no longer exists,
// files.not_a_worktree when it sits where a worktree does but is not one.
func (p *Projects) taskWorktree(root string) (*os.Root, error) {
	projects, _ := p.portfolioRoots()
	proj, err := locateWorktree(root, projects)
	if err != nil {
		return nil, err
	}
	wr, _, err := verifyWorktree(root, proj)
	return wr, err
}

// liveWorktree is the root of taskID's worktree of projectRoot, in either
// layout, once taskWorktree has verified it (an added orch project, the
// layout, the task id, a real directory, the gitdir back-link). The task diff
// asks here rather than spelling a worktree path itself.
func (p *Projects) liveWorktree(projectRoot, taskID string) (string, error) {
	for _, dir := range []string{worktree.Dir(projectRoot), worktree.LegacyDir(projectRoot)} {
		root := filepath.Join(dir, taskID)
		wr, err := p.taskWorktree(root)
		if err != nil {
			continue // not in this layout, or not a worktree: the next one
		}
		_ = wr.Close()
		return root, nil
	}
	return "", errNotAWorktree(filepath.Join(worktree.Dir(projectRoot), taskID))
}

// locateWorktree runs steps 1 and 2 on root: an absolute clean path whose
// parent is worktree.Dir or worktree.LegacyDir of an added orch project, and
// whose base name is a task id. It reads nothing from disk.
func locateWorktree(root string, projects []string) (proj string, err error) {
	// 1. An absolute, clean path.
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return "", errNotAdded(root)
	}
	// 2. Its parent is either layout's dir of an added orch project.
	parent := filepath.Dir(root)
	for _, pr := range projects {
		if worktree.Dir(pr) == parent || worktree.LegacyDir(pr) == parent {
			proj = pr
			break
		}
	}
	if proj == "" {
		return "", errNotAdded(root)
	}
	if !validTaskID(filepath.Base(root)) {
		return "", errNotAWorktree(root)
	}
	return proj, nil
}

// verifyWorktree runs steps 3 to 6 on root, a candidate worktree of proj
// that passed locateWorktree, and returns the verified directory as an
// os.Root opened through its parent, and the resolved gitdir
// <P>/.git/worktrees/<name>. On a refusal it returns no handle.
func verifyWorktree(root, proj string) (*os.Root, string, error) {
	parent, id := filepath.Dir(root), filepath.Base(root)

	// 3. The parent and root are real directories, not symlinks.
	if err := realDir(parent); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, "", errWorktreeGone(root)
		}
		return nil, "", errNotAWorktree(root)
	}
	if err := realDir(root); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, "", errWorktreeGone(root)
		}
		return nil, "", errNotAWorktree(root)
	}

	// 4. Open the parent, then the worktree through it: the handle returned
	// is the directory checked, whatever is swapped in after.
	pr, err := os.OpenRoot(parent)
	if err != nil {
		return nil, "", errNotAWorktree(root)
	}
	wr, err := pr.OpenRoot(id)
	_ = pr.Close()
	if err != nil {
		return nil, "", errNotAWorktree(root)
	}
	gitdir, err := checkGitLinks(wr, root, proj)
	if err != nil {
		_ = wr.Close()
		return nil, "", err
	}
	return wr, gitdir, nil
}

// realDir is nil when path is a directory and not a symlink to one.
func realDir(path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return errors.New("not a directory")
	}
	return nil
}

// checkGitLinks runs steps 5 and 6 through wr: the worktree's .git names
// <P>/.git/worktrees/<name>, and that entry's gitdir names <root>/.git back.
func checkGitLinks(wr *os.Root, root, proj string) (string, error) {
	refuse := errNotAWorktree(root)

	// 5. .git is a regular file "gitdir: X", X under <P>/.git/worktrees.
	fi, err := wr.Lstat(".git")
	if err != nil || !fi.Mode().IsRegular() {
		return "", refuse
	}
	target, ok := gitdirLine(wr, ".git")
	if !ok {
		return "", refuse
	}
	if !filepath.IsAbs(target) { // worktree.useRelativePaths
		target = filepath.Join(root, target)
	}
	if fi, err := os.Lstat(filepath.Join(proj, ".git")); err != nil || !fi.IsDir() {
		return "", refuse
	}
	worktrees, err := filepath.EvalSymlinks(filepath.Join(proj, ".git", "worktrees"))
	if err != nil {
		return "", refuse
	}
	gitdir, err := filepath.EvalSymlinks(target)
	if err != nil || filepath.Dir(gitdir) != worktrees {
		return "", refuse
	}
	name := filepath.Base(gitdir)

	// 6. The back-pointer <P>/.git/worktrees/<name>/gitdir names <root>/.git.
	wtr, err := os.OpenRoot(worktrees)
	if err != nil {
		return "", refuse
	}
	back, ok := gitdirFile(wtr, filepath.Join(name, "gitdir"))
	_ = wtr.Close()
	if !ok {
		return "", refuse
	}
	if !filepath.IsAbs(back) { // relative to <P>/.git/worktrees/<name>
		back = filepath.Join(gitdir, back)
	}
	back, err = filepath.EvalSymlinks(back)
	if err != nil {
		return "", refuse
	}
	own, err := filepath.EvalSymlinks(filepath.Join(root, ".git"))
	if err != nil || back != own {
		return "", refuse
	}
	return gitdir, nil
}

// gitdirLine is X of a "gitdir: X" file confined to r.
func gitdirLine(r *os.Root, name string) (string, bool) {
	body, ok := readSmall(r, name)
	if !ok {
		return "", false
	}
	target, found := strings.CutPrefix(strings.TrimSpace(body), "gitdir:")
	target = strings.TrimSpace(target)
	if !found || target == "" || strings.ContainsAny(target, "\n\r") {
		return "", false
	}
	return target, true
}

// gitdirFile is the one path a worktree's back-pointer file holds.
func gitdirFile(r *os.Root, name string) (string, bool) {
	body, ok := readSmall(r, name)
	body = strings.TrimSpace(body)
	if !ok || body == "" || strings.ContainsAny(body, "\n\r") {
		return "", false
	}
	return body, true
}
