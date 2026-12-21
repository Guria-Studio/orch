package remote

import (
	"context"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// Overview is the server's FolderOverviews of roots (files.Overview), asked
// with the plain server paths. Every absolute path in the answer, each
// folder's Root and each worktree's Root, is qualified as Worktrees does. A
// daemon without the method answers remote.protocol, passed on as it came.
func (f files) Overview(ctx context.Context, roots []string) ([]workspace.FolderOverview, error) {
	if roots == nil {
		roots = []string{}
	}
	out, err := call[[]workspace.FolderOverview](ctx, f, wire.MethodFilesOverview, struct {
		Roots []string `json:"roots"`
	}{roots})
	if err != nil {
		return nil, err
	}
	return qualifyOverviews(f.c.server, out), nil
}

// Overview keeps the placeholder Files whole; it names its part in the error.
func (u unfilled) Overview(context.Context, []string) ([]workspace.FolderOverview, error) {
	return nil, u.Err()
}
