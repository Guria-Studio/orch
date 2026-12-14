package remote

import (
	"context"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// searchPart is the Search of a remote server (C6). F6.1 is the skeleton:
// Paths reaches the daemon's stub (search.paths, remote.protocol {detail:
// "not implemented"}); Start and Cancel answer remote.protocol from the
// embedded unfilled until F6.5 fills them.
type searchPart struct {
	unfilled
	c *Client
}

var _ workspace.Search = searchPart{}

func newSearch(c *Client) searchPart { return searchPart{unfilled: unfilled{"search"}, c: c} }

// Paths is the server's search.paths.
func (s searchPart) Paths(ctx context.Context, root string) (workspace.PathList, error) {
	var out workspace.PathList
	if err := s.c.fileCall(ctx, wire.MethodSearchPaths, struct {
		Root string `json:"root"`
	}{root}, &out); err != nil {
		return workspace.PathList{}, err
	}
	return out, nil
}
