package verify

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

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
// "" when there is none or no list. A rename counts as both its names. Only
// the task's own changes count, and where they cannot be told apart or listed
// the check passes and unchecked says why: a failure here sends good work to a
// dearer model.
func (v Verifier) outsideScope(ctx context.Context, req contract.VerifyRequest) (failure, unchecked string) {
	if len(req.ScopeFiles) == 0 {
		return "", ""
	}
	skip := func(why string, err error) (string, string) {
		slog.Warn("verify: not checking the task's file list", "task", req.TaskID, "why", why, "err", err)
		return "", "the file list was not checked: " + why
	}
	if req.StartCommit == "" {
		return skip("orch does not know where this task's own work starts", nil)
	}
	// As stored: a replace ref or a graft would fake the history.
	git := func(dir, args string) (string, error) { return gitAsStored(ctx, dir, args) }
	// A squash or a rebase leaves the start off the branch, and then nothing
	// says which commits are the task's own.
	if _, err := git(req.Dir, "merge-base --is-ancestor "+shellQuote(req.StartCommit)+" HEAD"); err != nil {
		return skip("the commit the task started from is not in its history (rewritten by a squash or a rebase)", err)
	}
	// Nor is what the base has the task's: a rebase puts landed commits
	// between the start and HEAD. The base orch read says what that is; the
	// agent can point a branch at its own work, so their names are asked only
	// without one.
	exclude := ""
	if req.BaseCommit != "" {
		exclude = " " + shellQuote(req.BaseCommit)
	} else {
		base := cmp.Or(v.Base, "main")
		for _, ref := range []string{"refs/heads/" + base, "refs/remotes/origin/" + base} {
			if _, err := git(req.Dir, "rev-parse --verify --quiet "+shellQuote(ref)); err == nil {
				exclude += " " + shellQuote(ref)
			}
		}
	}
	if exclude != "" {
		exclude = " --not" + exclude
	}
	// -z keeps a name as it is written; --no-renames lists a rename's two.
	out, err := git(req.Dir, "diff "+strings.Join(v.OutsideSubmodules(), " ")+" --name-status --no-renames -z --merge-base "+shellQuote(v.baseRef(ctx, req.Dir))+" --")
	// The commits on the branch's own line since the start: a merge of the
	// base or of a dependency is not the task's.
	own, oerr := git(req.Dir, "log --first-parent --no-merges --no-renames --name-only -z --format= "+shellQuote(req.StartCommit)+"..HEAD"+exclude+" --")
	// "" unless the project is below the repository. A worktree is checked at
	// its top, so the person's own checkout says where the project is.
	prefix, perr := git(cmp.Or(v.Root, req.Dir), "rev-parse --show-prefix")
	if err := errors.Join(err, oerr, perr); err != nil {
		return skip("git could not list what the task changed", err)
	}
	prefix = strings.TrimSpace(prefix)
	mine := map[string]bool{}
	for _, file := range strings.Split(own, "\x00") {
		mine[strings.TrimLeft(file, "\n")] = true
	}
	var outside, changed []string
	fields := strings.Split(out, "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		status, file := fields[i], fields[i+1]
		rel, inside := strings.CutPrefix(file, prefix)
		changed = append(changed, rel)
		// A list may be written from the project's root or the repository's.
		added := status == "A"
		ok := inside && allowed(req.ScopeFiles, rel, added) || allowed(req.ScopeFiles, file, added)
		if mine[file] && !ok {
			outside = append(outside, "`"+file+"`")
		}
	}
	if len(outside) == 0 || !pathList(req.ScopeFiles, filepath.Join(req.Dir, prefix), changed) {
		return "", ""
	}
	return "This task is limited to its file list (" + strings.Join(req.ScopeFiles, ", ") + "), and your change touches " +
		strings.Join(outside, ", ") + ". Undo those changes. If the task cannot be done without them, block it and say why.\n", ""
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
	case added && newTestFile(file, base):
		return true
	}
	return slices.ContainsFunc(list, func(entry string) bool {
		entry, all := listed(entry)
		// MatchPath knows a path, "dir/" and `**`; a directory written with no
		// slash holds its files too, and a name like app/[id]/page.tsx is
		// itself before it is a glob.
		return all || entry != "" && (entry == file || guard.MatchPath(entry, file) || strings.HasPrefix(file, strings.TrimSuffix(entry, "/")+"/"))
	})
}

// newTestFile is a test, a snapshot or test data by its name: adding one is
// part of any task, changing one that was there is not.
func newTestFile(file, base string) bool {
	dirs := "/" + file
	return strings.HasSuffix(base, "_test.go") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") ||
		strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py") ||
		strings.Contains(dirs, "/testdata/") || strings.Contains(dirs, "/__snapshots__/")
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
