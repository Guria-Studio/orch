package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/worktree"
)

// maxWorktrees caps how many task worktrees one listing returns.
const maxWorktrees = 500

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

// errWorktreeGone is for F1.2: a worktree whose folder no longer exists.
//
//nolint:unused // F1.2 returns it when the layout matches but the root is gone.
func errWorktreeGone(root string) error {
	return codedErr("files.worktree_gone", "the worktree "+root+" no longer exists", "root", root)
}

// Worktrees is bound: the task worktrees of projectRoot, an orch project the
// person added, read from disk (no git process).
func (f *Files) Worktrees(projectRoot string) (WorktreeList, error) {
	list := WorktreeList{Worktrees: []TaskWorktree{}}
	projects, _ := f.projects.portfolioRoots()
	if !slices.Contains(projects, projectRoot) {
		return list, errNotAdded(projectRoot)
	}
	// F1.2: the legacy layout, worktree.LegacyDir(projectRoot), is read too, with Legacy: true.
	dir := worktree.Dir(projectRoot)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return list, nil // no worktrees yet
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		root := filepath.Join(dir, e.Name())
		id, gitdir, err := f.projects.resolveWorktree(root, projects)
		if err != nil {
			continue
		}
		if len(list.Worktrees) >= maxWorktrees {
			list.Truncated = true
			break
		}
		list.Worktrees = append(list.Worktrees, TaskWorktree{TaskID: id, Root: root, Branch: branchOf(gitdir)})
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
// task of an orch project the person added; the coded files.not_added when
// it is nothing of the kind, files.not_a_worktree when it sits where a
// worktree does but is not one.
func (p *Projects) taskWorktree(root string) (*os.Root, error) {
	projects, _ := p.portfolioRoots()
	if _, _, err := p.resolveWorktree(root, projects); err != nil {
		return nil, err
	}
	// F1.2: open the parent with os.OpenRoot and the worktree with (*os.Root).OpenRoot(id), so a swap after the check cannot redirect later reads.
	return os.OpenRoot(root)
}

// resolveWorktree runs the checks on root: the task id and the worktree's
// gitdir.
func (p *Projects) resolveWorktree(root string, projects []string) (id, gitdir string, err error) {
	// 1. An absolute, clean path.
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return "", "", errNotAdded(root)
	}
	// 2. Its parent is worktree.Dir of an added orch project.
	// F1.2: the legacy layout, worktree.LegacyDir(P), counts too.
	parent := filepath.Dir(root)
	var proj string
	for _, pr := range projects {
		if worktree.Dir(pr) == parent {
			proj = pr
			break
		}
	}
	if proj == "" {
		return "", "", errNotAdded(root)
	}
	id = filepath.Base(root)
	if !validTaskID(id) {
		return "", "", errNotAWorktree(root)
	}
	// F1.2: Lstat the parent and the root: real directories, not symlinks; gone detection (files.worktree_gone).
	// 5. Its .git is a file whose gitdir: target is under <P>/.git/worktrees/.
	// F1.2: read .git through the handle and EvalSymlinks both sides; check <P>/.git is a directory.
	fi, err := os.Lstat(filepath.Join(root, ".git"))
	if err != nil || !fi.Mode().IsRegular() {
		return "", "", errNotAWorktree(root)
	}
	rr, err := os.OpenRoot(root)
	if err != nil {
		return "", "", errNotAWorktree(root)
	}
	defer func() { _ = rr.Close() }()
	body, ok := readSmall(rr, ".git")
	target, found := strings.CutPrefix(strings.TrimSpace(body), "gitdir:")
	if !ok || !found {
		return "", "", errNotAWorktree(root)
	}
	target = strings.TrimSpace(target)
	if !filepath.IsAbs(target) {
		target = filepath.Join(root, target)
	}
	target = filepath.Clean(target)
	rel, err := filepath.Rel(filepath.Join(proj, ".git", "worktrees"), target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || strings.ContainsRune(rel, filepath.Separator) {
		return "", "", errNotAWorktree(root)
	}
	// F1.2: the back-pointer <P>/.git/worktrees/<name>/gitdir resolves to <root>/.git.
	return id, target, nil
}
