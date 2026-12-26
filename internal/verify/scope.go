package verify

import (
	"context"
	"errors"
	"log/slog"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/contract"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// F31.3: a small task stays in its files.

// lockfiles are what the package managers of package.json, go.mod, Cargo.toml
// and pyproject.toml write on their own.
var lockfiles = []string{
	"package-lock.json", "npm-shrinkwrap.json", "pnpm-lock.yaml", "yarn.lock", "bun.lock", "bun.lockb",
	"go.sum", "go.work.sum", "Cargo.lock", "poetry.lock", "uv.lock", "pdm.lock",
}

// outsideScope sends back a change to a path that is not in req.ScopeFiles,
// "" when there is none or no list. A rename counts as both its names. A
// change that cannot be listed passes, as for the other checks on it.
func (v Verifier) outsideScope(ctx context.Context, req contract.VerifyRequest) string {
	if len(req.ScopeFiles) == 0 {
		return ""
	}
	git := func(args string) (string, error) { return run(ctx, req.Dir, nil, "git "+args, time.Minute) }
	// -z keeps a name as it is written; --no-renames lists a rename's two.
	out, err := git("diff --name-status --no-renames -z --merge-base " + shellQuote(v.baseRef(ctx, req.Dir)) + " --")
	prefix, perr := git("rev-parse --show-prefix") // "" unless the project is below the repository
	if err != nil || perr != nil {
		slog.Warn("verify: listing the changed files failed; not checking the task's file list", "task", req.TaskID, "err", errors.Join(err, perr))
		return ""
	}
	prefix = strings.TrimSpace(prefix)
	var outside []string
	fields := strings.Split(out, "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		status, file := fields[i], fields[i+1]
		if rel, ok := strings.CutPrefix(file, prefix); !ok || !allowed(req.ScopeFiles, rel, status == "A") {
			outside = append(outside, "`"+file+"`")
		}
	}
	if len(outside) == 0 {
		return ""
	}
	return "This task is limited to its file list (" + strings.Join(req.ScopeFiles, ", ") + "), and your change touches " +
		strings.Join(outside, ", ") + ". Undo those changes. If the task cannot be done without them, block it and say why.\n"
}

// allowed reports whether a task with this file list may change file.
func allowed(list []string, file string, added bool) bool {
	base := path.Base(file)
	switch {
	// What orch itself leaves in a worktree.
	case file == worktree.FeedbackFile, file == worktree.PackageDiffFile,
		strings.HasPrefix(file, ".orch/knowledge/"), strings.HasPrefix(file, ".orchestrator/"):
		return true
	case slices.Contains(lockfiles, base):
		return true
	case added && (strings.HasSuffix(base, "_test.go") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") ||
		strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py")):
		return true
	}
	// An entry is a path, a directory, or a glob.
	return slices.ContainsFunc(list, func(entry string) bool {
		entry = strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(entry, "./"), "/**"), "/")
		ok, _ := path.Match(entry, file) // a malformed glob matches nothing
		return ok || entry == file || strings.HasPrefix(file, entry+"/")
	})
}
