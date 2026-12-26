package worktree

import (
	"context"
	"os/exec"
	"strings"
)

// DirtyCheckout is the folder that has branch checked out with uncommitted
// changes to tracked files, which a local merge into branch may trip on
// (land). "" for none, and for a root git cannot read.
func DirtyCheckout(ctx context.Context, root, branch string) string {
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	git := func(dir string, args ...string) string {
		// #nosec G204 -- fixed git subcommands on the project and a folder git named.
		out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).Output()
		if err != nil {
			return ""
		}
		return string(out)
	}
	at := worktreeUsing(git(root, "worktree", "list", "--porcelain"), branch)
	if at == "" || strings.TrimSpace(git(at, "status", "--porcelain", "--untracked-files=no")) == "" {
		return ""
	}
	return at
}
