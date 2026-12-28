package verify

// The review of a task whose dependencies orch merged into its branch (#1068):
// their work is not the task's, and is reviewed with their own.

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"

	"github.com/Guria-Studio/orch/internal/ci"
)

// ownChange is how the task's own changes are told from its dependencies'.
type ownChange struct {
	// from is the tree the branch is compared with: where it left the base,
	// with the dependencies merged in. "" compares with the base alone.
	from string
	// note is what the reviewer is told of the dependencies' work, "" when
	// the diff has none to speak of.
	note string
}

const depsLeftOut = "The branch also contains the work of the tasks this one depends on: " +
	"it is not under review, and the diff leaves it out."

// maxNamed is how many of the dependencies' files a reviewer is told by name.
const maxNamed = 100

// ownChange reads how to compare dir's branch, given v.deps. Where the
// dependencies' work cannot be taken out (an older git, a conflict, a history
// rewritten by a squash or a rebase) the whole diff is reviewed, and the note
// names the files they changed.
func (v Verifier) ownChange(ctx context.Context, taskID, dir string) ownChange {
	if v.deps == "" {
		return ownChange{}
	}
	ref := v.baseRef(ctx, dir)
	// As stored, and stdout alone: a tree id or file names are read from it.
	read := func(args ...string) (string, error) {
		out, err := git(ctx, dir, nil, "", args...)
		return strings.TrimSpace(out), err
	}
	ancestor := func(a, b string) bool {
		_, err := read("merge-base", "--is-ancestor", a, b)
		return err == nil
	}
	fork, err := read("merge-base", ref, "HEAD")
	if err != nil {
		slog.Warn("verify: finding where the branch left the base failed; reviewing the dependencies' work with the task's", "task", taskID, "err", err)
		return v.together(ctx, taskID, read, ref)
	}
	switch {
	case ancestor(v.deps, fork):
		return ownChange{} // the base has it all
	case !ancestor(v.deps, "HEAD"):
		slog.Warn("verify: the branch no longer holds the dependencies orch merged into it; reviewing their work with the task's", "task", taskID)
	default:
		tree, err := mergeTree(ctx, dir, fork, v.deps)
		if err != nil {
			slog.Warn("verify: the dependencies' work could not be taken out of the diff (a conflict, or a git older than 2.38); reviewing it with the task's",
				"task", taskID, "err", err)
			break
		}
		// The base has it under other commits: merged or squashed.
		if had, err := read("rev-parse", fork+"^{tree}"); err == nil && had == tree {
			return ownChange{}
		}
		return ownChange{from: tree, note: depsLeftOut}
	}
	return v.together(ctx, taskID, read, ref)
}

// together is the review of the whole diff, naming the dependencies' files.
func (v Verifier) together(ctx context.Context, taskID string, read func(...string) (string, error), ref string) ownChange {
	const lead = "The branch also contains the work of the tasks this one depends on, which could not be left out of the diff. "
	const rest = " Do not report what that work did in them; what this task changed in them is under review."
	var out string
	shared, err := read("merge-base", ref, v.deps)
	if err == nil {
		out, err = read("diff", "--name-only", "--no-renames", "-z", shared, v.deps, "--")
	}
	if err != nil {
		slog.Warn("verify: listing the dependencies' files failed", "task", taskID, "err", err)
		return ownChange{note: lead + "orch could not list the files they changed."}
	}
	var names []string
	for _, f := range strings.Split(out, "\x00") {
		if f != "" {
			// Quoted: a name is not the reviewer's instructions.
			names = append(names, strconv.Quote(f))
		}
	}
	if len(names) == 0 {
		return ownChange{}
	}
	if n := len(names) - maxNamed; n > 0 {
		names = append(names[:maxNamed], "and "+strconv.Itoa(n)+" more")
	}
	return ownChange{note: lead + "They changed these files: " + strings.Join(names, ", ") + "." + rest}
}

// mergeTree is the tree of ours and theirs merged, as git merges them with no
// settings of the repository: a merge driver configured there is a command,
// and the tree it writes is what the review would compare with. The merge is
// made in an empty repository that reads and writes dir's objects. It needs
// git 2.38 or newer, and fails on a conflict.
func mergeTree(ctx context.Context, dir, ours, theirs string) (string, error) {
	out, err := git(ctx, dir, nil, "", "rev-parse", "--show-object-format", "--path-format=absolute", "--git-path", "objects")
	if err != nil {
		return "", err
	}
	format, objects, ok := strings.Cut(strings.TrimSpace(out), "\n")
	if !ok {
		return "", fmt.Errorf("git rev-parse: unexpected answer %q", out)
	}
	bare, err := os.MkdirTemp("", "orch-merge-*")
	if err != nil {
		return "", err
	}
	defer func() {
		if err := os.RemoveAll(bare); err != nil {
			slog.Warn("verify: removing the repository made to merge in failed", "err", err)
		}
	}()
	if _, err := git(ctx, bare, nil, "", "init", "--quiet", "--bare", "--template=", "--object-format="+format); err != nil {
		return "", err
	}
	tree, err := git(ctx, bare, []string{"GIT_OBJECT_DIRECTORY=" + objects}, "", "merge-tree", "--write-tree", "--no-messages", ours, theirs)
	return strings.TrimSpace(tree), err
}

// screened is what the secret rules read before diff is sent: diff, and, where
// it leaves out the dependencies' work, all the branch changes against its
// base, which a reviewer's copy or a later prompt may hold.
func (v Verifier) screened(ctx context.Context, dir, diff string) (string, error) {
	if v.own.from == "" {
		return diff, nil
	}
	all, err := ci.Diff(ctx, dir, v.baseRef(ctx, dir))
	return all + diff, err
}
