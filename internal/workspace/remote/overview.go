package remote

import (
	"context"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// Overview is the server's FolderOverviews (files.Overview). F12.5 fills it;
// until then it answers remote.protocol "not implemented".
func (f files) Overview(context.Context, []string) ([]workspace.FolderOverview, error) {
	return nil, workspace.NewCoded("remote.protocol", "not implemented", "detail", "not implemented")
}

// Overview keeps the placeholder Files whole; it names its part in the error.
func (u unfilled) Overview(context.Context, []string) ([]workspace.FolderOverview, error) {
	return nil, u.Err()
}
