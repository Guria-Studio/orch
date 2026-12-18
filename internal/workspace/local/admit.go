package local

import (
	"context"
	"os"
	"slices"
)

// Roots is the folders a host admits: the orch projects and the other added
// folders (on the Mac Projects.portfolioRoots, on a server its folder
// registry). A nil Roots admits nothing.
type Roots = func(ctx context.Context) (projects, others []string, err error)

// Admitter is what the local host offers the process that links it: the
// admission every folder from the page goes through (C2 of
// docs/arch/002-remote-workspace.md).
type Admitter interface {
	Admit(ctx context.Context, root string) (*os.Root, error)
}

// Admit is root as an os.Root, which refuses any path that leaves it (.., an
// absolute path, a symlink out), once root is a folder roots names exactly or
// the verified worktree of a task of one of its orch projects. Anything else
// is refused with a coded error: files.not_added, files.not_a_worktree or
// files.worktree_gone. No path is built here: root is compared, then opened.
func Admit(ctx context.Context, roots Roots, root string) (*os.Root, error) {
	projects, others, err := rootsOf(ctx, roots)
	if err != nil {
		return nil, err
	}
	if slices.Contains(projects, root) || slices.Contains(others, root) {
		return os.OpenRoot(root)
	}
	return TaskWorktree(ctx, roots, root)
}

// rootsOf asks roots, nil admitting nothing.
func rootsOf(ctx context.Context, roots Roots) (projects, others []string, err error) {
	if roots == nil {
		return nil, nil, nil
	}
	return roots(ctx)
}

// Admit is the package's Admit over the host's Options.Roots.
func (h *host) Admit(ctx context.Context, root string) (*os.Root, error) {
	return Admit(ctx, h.opts.Roots, root)
}
