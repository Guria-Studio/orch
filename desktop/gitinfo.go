package main

import (
	"context"
	"os"
)

// Branch is bound: the branch checked out in root, read from .git/HEAD
// without running git (local.Files.Branch). A detached HEAD is its short
// hash; a folder that is not a repository, or a HEAD that is neither, is "".
// root must be one of the folders added to orch.
func (f *Files) Branch(root string) (string, error) {
	return f.localFiles("").Branch(context.Background(), root)
}

// Checkout is bound: root's Checkout, read from .git without running git
// (local.Files.Checkout). A linked worktree's .git is a file naming
// <repo>/.git/worktrees/<name>; a submodule's is no worktree.
func (f *Files) Checkout(root string) (Checkout, error) {
	return f.localFiles("").Checkout(context.Background(), root)
}

// Machine is bound: this computer's name, for a conversation's footer.
func (f *Files) Machine() string {
	name, _ := os.Hostname()
	return name
}
