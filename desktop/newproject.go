package main

import (
	"context"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// The "Add project" menu's backend (the page comes later): clone a git URL,
// or create an empty repository, on this Mac (target "") or on a saved,
// connected server (target its id), then admit the new folder exactly as
// adding one does: Projects.Add here, Servers.AddFolder (folders.sync) on a
// server. The git and the filesystem work is the seam's, never this layer's:
// local.Repos on the Mac, repo.clone / repo.create on the server
// (internal/workspace/local/repos.go for the checks and the git hardening).
// Both take the call's context, so the page cancels a clone by cancelling its
// promise: git is killed and what it wrote removed. A clone answers when it is
// done (the page shows it busy); its progress is not streamed.

// defaultRepos is this Mac's Repos: one for the app, so its bound on clones
// running at once holds across calls.
var defaultRepos workspace.Repos = local.NewRepos()

// localRepos is p.repos when a test set one, else this Mac's.
func (p *Projects) localRepos() workspace.Repos {
	if p.repos != nil {
		return p.repos
	}
	return defaultRepos
}

// Clone is bound: `git clone` of url into parent/name on target ("" is this
// Mac, else a server id), then the new folder added as a project folder; it
// returns its root (a local path, or remote://<id><path>). name "" is taken
// from the URL (git@host:o/app.git is app). parent is an absolute folder: the
// native dialog's choice here, Servers.Browse's on a server. Refused before
// git runs: a URL that is not https://, ssh:// or user@host:path (file://,
// local paths, ext::, fd::, a password in it: git.bad_url), a bad name or
// parent, and a destination that exists and is not empty. A clone that needs
// credentials git may not ask for is git.clone_auth; on a server the server's
// own are used. When the clone worked but adding the folder failed, the error
// is the add's and the folder stays on disk.
func (p *Projects) Clone(ctx context.Context, target, parent, name, url string) (string, error) {
	if target == "" {
		path, err := p.localRepos().Clone(ctx, parent, name, url)
		if err != nil {
			return "", err
		}
		return path, p.Add(path)
	}
	repos, s, err := p.serverRepos(target)
	if err != nil {
		return "", err
	}
	path, err := repos.Clone(ctx, parent, name, url)
	if err != nil {
		return "", err
	}
	return s.AddFolder(target, path)
}

// CreateNew is bound: makes parent/name on target ("" is this Mac, else a
// server id), refused when it exists, runs `git init` in it and adds it as a
// project folder; it returns its root. `orch init` is a separate step
// (InitOrch), which the page chains.
func (p *Projects) CreateNew(ctx context.Context, target, parent, name string) (string, error) {
	if target == "" {
		path, err := p.localRepos().Create(ctx, parent, name)
		if err != nil {
			return "", err
		}
		return path, p.Add(path)
	}
	repos, s, err := p.serverRepos(target)
	if err != nil {
		return "", err
	}
	path, err := repos.Create(ctx, parent, name)
	if err != nil {
		return "", err
	}
	return s.AddFolder(target, path)
}

// serverRepos is server id's Repos over its live connection, and the Servers
// that adds the folder after: remote.bad_target for an id that is not a saved
// server, remote.offline for one not connected.
func (p *Projects) serverRepos(id string) (workspace.Repos, *Servers, error) {
	if p.router == nil || p.router.servers == nil || !isServerID(id) {
		return nil, nil, badTarget(id)
	}
	s := p.router.servers
	cl, known, err := s.remoteClient(id)
	if !known {
		return nil, nil, badTarget(id)
	}
	if err != nil {
		return nil, nil, err
	}
	return cl.Repos(), s, nil
}
