package local

import (
	"bytes"
	"context"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// maxTaskDiffFiles caps how many changed files one TaskDiff lists; past it the
// list says Truncated. A var so a test can lower it.
var maxTaskDiffFiles = 1000

// taskDiffMaxOut caps what one list command may print. A path is at most a
// few KiB, so the cap is generous for maxTaskDiffFiles entries; a command
// stopped by it makes the list Truncated. A var so a test can lower it.
var taskDiffMaxOut = 8 << 20

// taskDiffShaMaxOut caps what rev-parse and merge-base may print: one sha.
const taskDiffShaMaxOut = 4 << 10

// localRef and originRef are a branch's fully qualified refs. A short name is
// never handed to git: it resolves refs/tags/<name> before refs/heads/<name>
// (gitrevisions), so a tag named orch/<id> or origin/main would stand in for
// the branch, or for one that is missing. The short names stay in what the
// page sees (workspace.TaskSource.Ref, workspace.TaskDiffList.BaseRef).
func localRef(branch string) string  { return "refs/heads/" + branch }
func originRef(branch string) string { return "refs/remotes/origin/" + branch }

// maxMergedCandidates and mergedLogMaxOut bound the search for a task's
// merged commit: the commits that mention the task, newest first.
const (
	maxMergedCandidates = "50"
	mergedLogMaxOut     = 1 << 20
)

// merged is whether src is a task already merged: its branch is gone and
// Commit is its commit on the base (mergedSource).
func merged(src workspace.TaskSource) bool { return src.Commit != "" }

// mergedSource is a task with neither a worktree nor a branch: the newest
// commit on the base, local or origin's (a local merge is only on the first
// until pushed, a forge's only on the second until pulled), whose message has
// the line Task: `<id>` (project.PRText writes it). Only the first parents are
// read: a commit of a merged branch holds a part of the task's change, not
// all of it. A zero source says there is no such commit; one that is there
// but whose parent is not (a shallow clone) cannot be shown, and says so.
func (g *GitService) mergedSource(ctx context.Context, projectRoot, taskID, base string) workspace.TaskSource {
	var refs []string
	for _, ref := range []string{originRef(base), localRef(base)} {
		sha, err := g.resolveCommit(ctx, projectRoot, ref)
		if err != nil {
			return noSourceErr(err)
		}
		if sha != "" {
			refs = append(refs, sha)
		}
	}
	if len(refs) == 0 {
		return workspace.TaskSource{}
	}
	line := "Task: `" + taskID + "`"
	// --no-show-signature: log.showSignature would run gpg.program, which the
	// repository's config names.
	args := append([]string{"log", "--first-parent", "--date-order", "--no-show-signature", "--no-ext-diff", "--no-textconv",
		"--no-color", "--fixed-strings", "--grep=" + line, "--max-count=" + maxMergedCandidates, "--format=%x00%H%x00%B"}, refs...)
	out, err := g.git(ctx, projectRoot, true, gitReadTimeout, mergedLogMaxOut, nil, append(args, "--")...)
	if err != nil {
		return noSourceErr(err)
	}
	if !out.Capped && out.Code != 0 {
		return noSourceErr(errGitFailed("log", out))
	}
	fields := bytes.Split(out.Stdout, []byte{0})
	for i := 1; i+1 < len(fields); i += 2 {
		sha := string(fields[i])
		// --grep also finds the line quoted inside a longer one.
		if !slices.ContainsFunc(strings.Split(string(fields[i+1]), "\n"), func(l string) bool { return strings.TrimRight(l, " \r") == line }) {
			continue
		}
		parent, err := g.resolveCommit(ctx, projectRoot, sha+"^1")
		if err != nil {
			return noSourceErr(err)
		}
		if parent == "" {
			return noSource("git.task_commit_no_parent", "the parent of the commit that merged task "+taskID+" is not in this repository (a shallow clone?)", "task", taskID)
		}
		return workspace.TaskSource{Kind: "branch", Commit: sha, WorktreeGone: true}
	}
	return workspace.TaskSource{}
}

// headRef is the ref src's changes end at: the worktree's HEAD for a live
// source, the commit of a merged task, else the qualified ref of its branch.
func headRef(src workspace.TaskSource) string {
	switch src.Kind {
	case "worktree":
		return "HEAD"
	case "remote":
		return "refs/remotes/" + src.Ref // src.Ref is origin/orch/<id>
	}
	if merged(src) {
		return src.Commit
	}
	return localRef(src.Ref)
}

// resolveCommit is the full sha of the commit ref names in dir, "" when ref
// is no commit there (rev-parse --verify --quiet exits 1). Any other exit is
// git failing, not a missing ref, and is an error. --end-of-options keeps ref
// a revision whatever it is spelled like.
func (g *GitService) resolveCommit(ctx context.Context, dir, ref string) (string, error) {
	out, err := g.git(ctx, dir, true, gitReadTimeout, taskDiffShaMaxOut, nil, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return "", err
	}
	switch {
	case out.Code == 1:
		return "", nil
	case out.Code != 0:
		return "", errGitFailed("rev-parse", out)
	}
	sha := strings.TrimSpace(string(out.Stdout))
	if !fullSha.MatchString(sha) {
		return "", nil
	}
	return sha, nil
}

// branchSource is where a task's changes are when it has no live worktree:
// its branch, local (orch/<id>) or else on origin (origin/orch/<id>). A
// worktree that is gone is why a branch is the source, so WorktreeGone is
// set. Neither ref is no source.
func (g *GitService) branchSource(ctx context.Context, projectRoot, taskID string) workspace.TaskSource {
	branch := worktree.NewManager(projectRoot, false).BranchName(taskID)
	for _, c := range []struct{ kind, ref, full string }{
		{"branch", branch, localRef(branch)},
		{"remote", "origin/" + branch, originRef(branch)},
	} {
		sha, err := g.resolveCommit(ctx, projectRoot, c.full)
		if err != nil {
			return noSourceErr(err)
		}
		if sha != "" {
			return workspace.TaskSource{Kind: c.kind, Ref: c.ref, WorktreeGone: true}
		}
	}
	return noSource("git.task_no_source", "task "+taskID+" has no worktree or branch to compare", "task", taskID)
}

// codeNotARepo is git.go's code, translated in scm.ts, not in taskdiff.ts.
const codeNotARepo = "git.not_a_repo"

// errGitFailed is a git that ran and failed. Its own words may name paths,
// so a coded sentence stands for them: "not a repository" only when git says
// that is why, else the step that failed.
func errGitFailed(step string, out gitOut) error {
	if bytes.Contains(out.Stderr, []byte("not a git repository")) {
		return codedErr(codeNotARepo, "this folder is not a git repository")
	}
	return errListFailed(step)
}

// errListFailed is a git step that ran and failed in a repository: the step
// says which, not "not a repository".
func errListFailed(step string) error {
	return codedErr("git.list_failed", "git could not list the task's changed files ("+step+")", "step", step)
}

// inNodeModules is whether a repo-relative path sits under a node_modules
// directory: those never enter the list, ignored by the project or not.
func inNodeModules(p string) bool {
	return slices.Contains(strings.Split(p, "/"), "node_modules")
}

// failedList is a list that says why there is none.
func failedList(src workspace.TaskSource, err error) workspace.TaskDiffList {
	l := workspace.TaskDiffList{Source: src, Files: []workspace.TaskDiffEntry{}, Error: err.Error()}
	l.ErrorCode, l.Params = workspace.CodeOf(err)
	return l
}

// taskDiffList lists src's changed files against the merge-base of base and
// the task's head. A live worktree is read where it is (committed and
// uncommitted tracked changes, plus the untracked files that are not
// ignored); a branch is read from the project root, tip against merge-base.
func (g *GitService) taskDiffList(ctx context.Context, projectRoot string, src workspace.TaskSource, base string) workspace.TaskDiffList {
	live := src.Kind == "worktree"
	dir := projectRoot
	if live {
		dir = src.Root
	}
	list := workspace.TaskDiffList{Source: src, Files: []workspace.TaskDiffEntry{}}
	fail := func(err error) workspace.TaskDiffList { return failedList(src, err) }

	// The base: what origin has, else the local branch.
	var baseSha string
	for _, c := range []struct{ name, full string }{{"origin/" + base, originRef(base)}, {base, localRef(base)}} {
		sha, err := g.resolveCommit(ctx, dir, c.full)
		if err != nil {
			return fail(err)
		}
		// A merged task's base is the one that holds its commit: a local
		// merge is not on origin until pushed.
		if sha != "" && merged(src) {
			mb, err := g.git(ctx, dir, true, gitReadTimeout, taskDiffShaMaxOut, nil, "merge-base", sha, src.Commit)
			if err != nil {
				return fail(err)
			}
			if strings.TrimSpace(string(mb.Stdout)) != src.Commit {
				continue
			}
		}
		if sha != "" {
			list.BaseRef, baseSha = c.name, sha
			break
		}
	}
	if baseSha == "" {
		return fail(codedErr("git.no_base", "the base branch "+base+" was not found, on origin or locally", "base", base))
	}

	headSha, err := g.resolveCommit(ctx, dir, headRef(src))
	if err != nil {
		return fail(err)
	}
	if headSha == "" && merged(src) {
		return fail(errListFailed("rev-parse"))
	}
	if headSha == "" { // the branch went away since branchSource saw it
		task := strings.TrimPrefix(strings.TrimPrefix(src.Ref, "origin/"), "orch/")
		return fail(codedErr("git.task_no_source", "task "+task+" has no worktree or branch to compare", "task", task))
	}
	if !live {
		list.Head = headSha
	}

	// Both shas resolved: from here a failing git is a step that failed, not
	// a folder that is no repository.
	var mergeBase string
	if merged(src) {
		// The commit is on the base: what it changed is against its parent.
		if mergeBase, err = g.resolveCommit(ctx, dir, headSha+"^1"); err != nil {
			return fail(err)
		}
		if mergeBase == "" {
			return fail(errListFailed("rev-parse"))
		}
	} else {
		mb, err := g.git(ctx, dir, true, gitReadTimeout, taskDiffShaMaxOut, nil, "merge-base", baseSha, headSha)
		if err != nil {
			return fail(err)
		}
		mergeBase = strings.TrimSpace(string(mb.Stdout))
		switch {
		case mb.Code == 1: // no common ancestor
			return fail(codedErr("git.no_merge_base", "the task has no commit in common with "+base, "base", base))
		case mb.Code != 0 || !fullSha.MatchString(mergeBase):
			return fail(errListFailed("merge-base"))
		}
	}
	list.MergeBase = mergeBase

	diffArgs := []string{"diff", "--name-status", "-z", "-M", "--no-ext-diff", "--no-textconv", mergeBase}
	if !live {
		diffArgs = append(diffArgs, headSha)
	}
	diffArgs = append(diffArgs, "--")
	out, err := g.git(ctx, dir, true, gitReadTimeout, taskDiffMaxOut, nil, diffArgs...)
	if err != nil {
		return fail(err)
	}
	if out.Code != 0 {
		return fail(errListFailed("diff"))
	}
	files, truncated := parseNameStatus(out.Stdout)
	truncated = truncated || out.Capped

	if live {
		// --exclude keeps node_modules out of the output, so an unignored one
		// cannot fill the cap; the path check below is for a file so named.
		un, err := g.git(ctx, dir, true, gitReadTimeout, taskDiffMaxOut, nil,
			"ls-files", "--others", "--exclude-standard", "--exclude=node_modules/", "-z")
		if err != nil {
			return fail(err)
		}
		if un.Code != 0 {
			return fail(errListFailed("ls-files"))
		}
		files = addUntracked(files, nulFields(un.Stdout))
		truncated = truncated || un.Capped
	}

	slices.SortStableFunc(files, func(a, b workspace.TaskDiffEntry) int { return strings.Compare(a.Path, b.Path) })
	if len(files) > maxTaskDiffFiles {
		files, truncated = files[:maxTaskDiffFiles], true
	}
	list.Files, list.Truncated = files, truncated
	return list
}

// addUntracked adds a live worktree's untracked files to its tracked changes.
// An untracked path the index no longer has under that name existed in the
// merge-base and exists now, so it is changed, not deleted: a deletion
// becomes M, and a rename away from it becomes M of the old path plus A of
// the new one.
func addUntracked(files []workspace.TaskDiffEntry, untracked [][]byte) []workspace.TaskDiffEntry {
	byPath := make(map[string]int, len(files))
	byOld := map[string]int{}
	for i, f := range files {
		byPath[f.Path] = i
		if f.OldPath != "" {
			byOld[f.OldPath] = i
		}
	}
	for _, raw := range untracked {
		p := string(raw)
		if p == "" || inNodeModules(p) {
			continue
		}
		if i, ok := byPath[p]; ok {
			if files[i].Status == "D" {
				files[i] = workspace.TaskDiffEntry{Status: "M", Path: p}
			}
			continue
		}
		if i, ok := byOld[p]; ok {
			files[i] = workspace.TaskDiffEntry{Status: "A", Path: files[i].Path}
			files = append(files, workspace.TaskDiffEntry{Status: "M", Path: p})
			continue
		}
		files = append(files, workspace.TaskDiffEntry{Status: "A", Path: p})
	}
	return files
}

// nulFields are the complete NUL-terminated fields of b. A tail with no NUL
// is a record the output cap (or a killed process) cut, so it is dropped.
func nulFields(b []byte) [][]byte {
	toks := bytes.Split(b, []byte{0})
	return toks[:len(toks)-1]
}

// parseNameStatus reads the output of diff --name-status -z: NUL-terminated
// tokens, a status then one path, or then two (old, new) for a rename or a
// copy. A record the output cap cut short is dropped (nulFields, and a status
// whose paths are missing). It stops at maxTaskDiffFiles+1 entries and says
// so, so a huge diff is not all held. A status outside A, M, D, R is a change
// of an existing path (a type change) and shows as M; a copy is a new file,
// A. node_modules is left out on both sides of a rename: one into it is the
// source deleted, one out of it the destination added.
func parseNameStatus(b []byte) (files []workspace.TaskDiffEntry, truncated bool) {
	files = []workspace.TaskDiffEntry{}
	toks := nulFields(b)
	for i := 0; i < len(toks); {
		st := string(toks[i])
		i++
		if st == "" {
			continue
		}
		paths := 1
		if st[0] == 'R' || st[0] == 'C' {
			paths = 2
		}
		if i+paths > len(toks) {
			break
		}
		e := workspace.TaskDiffEntry{Status: st[:1], Path: string(toks[i+paths-1])}
		if paths == 2 {
			e.OldPath = string(toks[i])
		}
		i += paths
		switch e.Status {
		case "A", "M", "D", "R":
		case "C":
			e.Status, e.OldPath = "A", ""
		default:
			e.Status = "M"
		}
		oldOut, newOut := e.OldPath != "" && inNodeModules(e.OldPath), inNodeModules(e.Path)
		switch {
		case newOut && (e.OldPath == "" || oldOut):
			continue
		case newOut:
			e = workspace.TaskDiffEntry{Status: "D", Path: e.OldPath}
		case oldOut:
			e = workspace.TaskDiffEntry{Status: "A", Path: e.Path}
		}
		if len(files) > maxTaskDiffFiles {
			return files, true
		}
		files = append(files, e)
	}
	return files, false
}
