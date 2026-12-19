package main

import (
	"context"
	"os"
)

// Branch is bound: the branch checked out in root, read from .git/HEAD
// without running git (local.Files.Branch). A detached HEAD is its short
// hash; a folder that is not a repository, or a HEAD that is neither, is "".
// root must be one of the folders added to orch: a remote root is read on its
// server (its host's Files().Branch), a local one on this machine.
func (f *Files) Branch(root string) (string, error) {
	if h, p, remote, err := f.router.folder(root); err != nil {
		return "", err
	} else if remote {
		return h.Files().Branch(context.Background(), p)
	}
	return f.localFiles("").Branch(context.Background(), root)
}

// Checkout is bound: root's Checkout, read from .git without running git
// (local.Files.Checkout). A linked worktree's .git is a file naming
// <repo>/.git/worktrees/<name>; a submodule's is no worktree. A remote root
// is read on its server (its host's Files().Checkout).
func (f *Files) Checkout(root string) (Checkout, error) {
	if h, p, remote, err := f.router.folder(root); err != nil {
		return Checkout{}, err
	} else if remote {
		return h.Files().Checkout(context.Background(), p)
	}
	return f.localFiles("").Checkout(context.Background(), root)
}

// Machine is bound: this computer's name, for a conversation's footer.
func (f *Files) Machine() string {
	name, _ := os.Hostname()
	return name
}
