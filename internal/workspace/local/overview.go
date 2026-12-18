package local

import (
	"context"
	"slices"
	"strconv"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// MaxOverviewRoots is the most roots one Overview call answers.
const MaxOverviewRoots = 200

// Overview is one FolderOverview per root, in the order asked (C1 of
// docs/arch/005-orca-style-sidebar.md). A root must be one of the folders
// Options.Roots names; anything else, a task worktree included, is an entry
// with files.not_added. Nothing here runs git. The call fails only for more
// than MaxOverviewRoots roots or when Roots does.
func (f Files) Overview(ctx context.Context, roots []string) ([]workspace.FolderOverview, error) {
	if len(roots) > MaxOverviewRoots {
		return nil, workspace.NewCoded("remote.protocol", "more than "+strconv.Itoa(MaxOverviewRoots)+" roots in one overview", "detail", "too many roots")
	}
	projects, others, err := rootsOf(ctx, f.opts.Roots)
	if err != nil {
		return nil, err
	}
	out := make([]workspace.FolderOverview, 0, len(roots))
	for _, root := range roots {
		out = append(out, f.overviewOf(ctx, root, slices.Contains(projects, root), slices.Contains(others, root)))
	}
	return out, nil
}

// overviewOf is root's entry; isProject and isOther say what Roots named.
func (f Files) overviewOf(ctx context.Context, root string, isProject, isOther bool) workspace.FolderOverview {
	o := workspace.FolderOverview{
		Root:      root,
		Worktrees: []workspace.WorktreeOverview{},
		PRs:       workspace.PRSummary{State: "off", Open: []workspace.OpenPR{}},
	}
	if !isProject && !isOther {
		return withError(o, ErrNotAdded(root))
	}
	co, err := f.Checkout(ctx, root)
	if err != nil {
		return withError(o, err)
	}
	o.Checkout = co
	if co.Repo {
		o.HeadAt = folderHeadAt(root)
		if f.opts.PRs != nil {
			o.PRs = f.opts.PRs.Summary(root, isProject)
		}
	}
	if !isProject {
		return o
	}
	o.Orch = true
	list, err := ListWorktrees(ctx, f.opts.Roots, root, MaxWorktrees)
	if err != nil {
		return withError(o, err)
	}
	for _, w := range list.Worktrees {
		o.Worktrees = append(o.Worktrees, workspace.WorktreeOverview{TaskID: w.TaskID, Root: w.Root, Branch: w.Branch, Legacy: w.Legacy, HeadAt: folderHeadAt(w.Root)})
	}
	o.Truncated = list.Truncated
	return o
}

// withError is o as the entry of a folder that could not be read: its
// files.* code and params; whatever was read before stays.
func withError(o workspace.FolderOverview, err error) workspace.FolderOverview {
	code, params := workspace.CodeOf(err)
	if code == "" {
		code = "files.unreadable"
		params = map[string]string{"root": o.Root}
	}
	o.ErrorCode, o.Params = code, params
	return o
}
