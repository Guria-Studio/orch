package worktree

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/guard"
)

// DirtyCheckout is the folder that has branch checked out with uncommitted
// changes to tracked files, which a local merge into branch may trip on
// (land). "" for none, and for a root git cannot read. sandboxed is
// dispatch.sandbox: a worktree's files, the agent's, say where it is, so only
// root's own checkout is looked into.
func DirtyCheckout(ctx context.Context, root, branch string, sandboxed bool) string {
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	git := func(dir string, args ...string) string {
		// #nosec G204 -- fixed git subcommands on the project and a folder git named.
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
		cmd.Env = guard.NoMonitor(os.Environ())
		cmd.WaitDelay = time.Second // a child that keeps the pipe does not outlive the deadline
		out, err := cmd.Output()
		if err != nil {
			return ""
		}
		return string(out)
	}
	at := worktreeUsing(git(root, "worktree", "list", "--porcelain"), branch)
	if at == "" || sandboxed && realPath(at) != realPath(root) || strings.TrimSpace(git(at, "status", "--porcelain", "--untracked-files=no")) == "" {
		return ""
	}
	return at
}
