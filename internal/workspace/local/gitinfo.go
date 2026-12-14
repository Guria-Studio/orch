package local

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// Branch is the branch checked out in root, read from .git/HEAD without
// running git. A detached HEAD is its short hash; a folder that is not a
// repository, or a HEAD that is neither, is "". root is admitted first.
func (f Files) Branch(ctx context.Context, root string) (string, error) {
	c, err := f.Checkout(ctx, root)
	return c.Branch, err
}

// Checkout is root's Checkout, read from .git without running git. A linked
// worktree's .git is a file naming <repo>/.git/worktrees/<name>; a
// submodule's names <repo>/.git/modules/<name> and is no worktree.
func (f Files) Checkout(ctx context.Context, root string) (workspace.Checkout, error) {
	r, err := f.Admit(ctx, root)
	if err != nil {
		return workspace.Checkout{}, err
	}
	defer func() { _ = r.Close() }()
	if head, ok := readSmall(r, ".git/HEAD"); ok {
		return workspace.Checkout{Branch: parseHead(head), Repo: true}, nil
	}
	// A linked worktree or submodule: .git is a file naming the git dir.
	link, isFile := readSmall(r, ".git")
	dir, found := strings.CutPrefix(strings.TrimSpace(link), "gitdir:")
	if !isFile || !found {
		return workspace.Checkout{}, nil
	}
	dir = strings.TrimSpace(dir)
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}
	b, err := os.ReadFile(filepath.Join(dir, "HEAD")) // #nosec G304 -- HEAD of the git dir the folder's own .git names
	if err != nil || len(b) > 512 {
		return workspace.Checkout{}, nil
	}
	return workspace.Checkout{Branch: parseHead(string(b)), Repo: true, Worktree: filepath.Base(filepath.Dir(filepath.Clean(dir))) == "worktrees"}, nil
}

// parseHead and readSmall are in worktrees.go, which reads HEAD the same way.
