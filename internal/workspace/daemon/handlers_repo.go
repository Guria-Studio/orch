package daemon

import (
	"context"
	"encoding/json"

	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// repo.clone and repo.create: the "Add project" menu on this server
// (workspace.Repos, local/repos.go). Like fs.browse they act outside the
// folder registry, in a directory the person picked: the new folder is not
// registered here. The Mac registers it next with folders.sync, as adding a
// folder does, so admission stays the registry's alone. git runs with the SSH
// user's own credentials on this server (its ssh-agent, its credential
// helper); it may not ask for any, so a clone that needs one fails with
// git.clone_auth. A $/cancel ends the handler's context, which kills git.

type repoCloneParams struct {
	Parent string `json:"parent"`
	Name   string `json:"name"`
	URL    string `json:"url"`
}

type repoCreateParams struct {
	Parent string `json:"parent"`
	Name   string `json:"name"`
}

// repoResult is the new folder's path on this server.
type repoResult struct {
	Path string `json:"path"`
}

func (c *conn) repoHandlers() map[string]wire.Handler {
	return map[string]wire.Handler{
		wire.MethodRepoClone:  c.repoClone,
		wire.MethodRepoCreate: c.repoCreate,
	}
}

func (c *conn) repoClone(ctx context.Context, params json.RawMessage) (any, error) {
	var p repoCloneParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	path, err := c.d.repos.Clone(ctx, p.Parent, p.Name, p.URL)
	if err != nil {
		return nil, err
	}
	return repoResult{Path: path}, nil
}

func (c *conn) repoCreate(ctx context.Context, params json.RawMessage) (any, error) {
	var p repoCreateParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	path, err := c.d.repos.Create(ctx, p.Parent, p.Name)
	if err != nil {
		return nil, err
	}
	return repoResult{Path: path}, nil
}
