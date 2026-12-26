package verify

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/contract"
	"github.com/Guria-Studio/orch/internal/guard"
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
	var outside, changed []string
	fields := strings.Split(out, "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		status, file := fields[i], fields[i+1]
		changed = append(changed, strings.TrimPrefix(file, prefix))
		if rel, ok := strings.CutPrefix(file, prefix); !ok || !allowed(req.ScopeFiles, rel, status == "A") {
			outside = append(outside, "`"+file+"`")
		}
	}
	if len(outside) == 0 || !pathList(req.ScopeFiles, req.Dir, changed) {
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
	return slices.ContainsFunc(list, func(entry string) bool {
		entry, all := listed(entry)
		// MatchPath knows a path, "dir/" and `**`; a directory written with no
		// slash holds its files too.
		return all || entry != "" && (guard.MatchPath(entry, file) || strings.HasPrefix(file, strings.TrimSuffix(entry, "/")+"/"))
	})
}

// lineOrAnchor ends an entry that names a place in a file.
var lineOrAnchor = regexp.MustCompile(`(#.*|(:\d+(-\d+)?)+)$`)

// namedFile is a Dockerfile or a Makefile, which may be yet to be made.
var namedFile = regexp.MustCompile(`^[A-Z][a-z]+file$`)

// listed is a file list's entry as a repository path or glob; all reports one
// that names the whole project. The atomizer copies what a spec writes between
// backticks.
func listed(entry string) (path string, all bool) {
	entry = strings.Trim(strings.TrimSpace(entry), "`")
	switch entry {
	case ".", "./", "/", "**":
		return "", true
	}
	return strings.TrimPrefix(strings.TrimPrefix(lineOrAnchor.ReplaceAllString(entry, ""), "./"), "/"), false
}

// pathList reports whether any entry can be a path: one that looks like it, or
// names something in dir or in the change. A list of only words is no list.
func pathList(list []string, dir string, changed []string) bool {
	return slices.ContainsFunc(list, func(entry string) bool {
		entry, all := listed(entry)
		switch {
		case all:
			return true
		case entry == "":
			return false
		case !strings.ContainsAny(entry, " \t") && (strings.ContainsAny(entry, "/.*") || namedFile.MatchString(entry)):
			return true
		}
		_, err := os.Stat(filepath.Join(dir, entry))
		return err == nil || slices.Contains(changed, entry)
	})
}
