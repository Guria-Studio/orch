package remote

import (
	"context"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// gitPart is the Git of a remote server (C6). F6.1 is the skeleton: Status
// reaches the daemon's stub (git.Status, remote.protocol {detail: "not
// implemented"}); the other methods answer remote.protocol from the embedded
// unfilled until F6.4 fills them.
type gitPart struct {
	unfilled
	c *Client
}

var _ workspace.Git = gitPart{}

func newGit(c *Client) gitPart { return gitPart{unfilled: unfilled{"git"}, c: c} }

// Status is the server's git.Status; a failure is carried in the result, as
// the local side does.
func (g gitPart) Status(ctx context.Context, root string) workspace.GitStatus {
	var out workspace.GitStatus
	if err := g.c.fileCall(ctx, wire.MethodGitStatus, struct {
		Root string `json:"root"`
	}{root}, &out); err != nil {
		code, _ := workspace.CodeOf(err)
		return workspace.GitStatus{Error: err.Error(), ErrorCode: code}
	}
	return out
}
