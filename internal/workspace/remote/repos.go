package remote

import (
	"context"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// The Repos of a server (the "Add project" menu): repo.clone and repo.create
// over the Client's connection. The server checks everything (the URL, the
// name, the parent) and runs git with its own credentials; the path it answers
// is the server's, unqualified, for the caller to register with folders.sync.

const (
	// repoCloneDeadline bounds a repo.clone: the server's 10-minute clone
	// timeout and a margin, so the server's own git.clone_timeout arrives
	// first. Past it the client sends $/cancel and says remote.timeout.
	repoCloneDeadline = 10*time.Minute + 30*time.Second
	// repoCreateDeadline bounds a repo.create (a mkdir and a `git init`).
	repoCreateDeadline = time.Minute
)

type repos struct{ c *Client }

var _ workspace.Repos = repos{}

// Repos is the server's workspace.Repos over this connection.
func (c *Client) Repos() workspace.Repos { return repos{c} }

type repoResult struct {
	Path string `json:"path"`
}

// Clone asks the server to clone url into parent/name (repo.clone) and
// returns the server path. Cancelling ctx sends $/cancel: the server kills git
// and removes what it wrote.
func (r repos) Clone(ctx context.Context, parent, name, url string) (string, error) {
	var out repoResult
	params := struct {
		Parent string `json:"parent"`
		Name   string `json:"name"`
		URL    string `json:"url"`
	}{parent, name, url}
	if err := r.c.callWithin(ctx, repoCloneDeadline, wire.MethodRepoClone, params, &out); err != nil {
		return "", err
	}
	return out.Path, nil
}

// Create asks the server to make parent/name with `git init` (repo.create)
// and returns the server path.
func (r repos) Create(ctx context.Context, parent, name string) (string, error) {
	var out repoResult
	params := struct {
		Parent string `json:"parent"`
		Name   string `json:"name"`
	}{parent, name}
	if err := r.c.callWithin(ctx, repoCreateDeadline, wire.MethodRepoCreate, params, &out); err != nil {
		return "", err
	}
	return out.Path, nil
}
