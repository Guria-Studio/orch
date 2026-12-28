package worktree

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// orch merges with its own settings, not the repository's: the content is
// merged in an empty repository that shares the objects, so no merge driver
// configured in this one takes part. Git's configuration outside the
// repository applies as usual.

// Merge is one merge of two commits.
type Merge struct {
	Ours, Theirs string
	// Attrs is the commit whose .gitattributes choose among git's own drivers
	// (union, binary).
	Attrs string
	// TheirsLabel names Theirs on a conflict marker; "" is the commit's name.
	TheirsLabel string
}

// Merged is what a Merge made.
type Merged struct {
	Tree string
	// Conflicts are the paths that conflict, Tree holding their markers.
	Conflicts []string
	// stages is `git update-index --index-info` input that leaves those paths
	// unmerged.
	stages string
}

// mergeSettings are the repository's settings the merge keeps: values that say
// how to merge, none of which names a program.
var mergeSettings = []string{
	"core.sharedRepository", "diff.renames", "merge.conflictStyle",
	"merge.directoryRenames", "merge.renameLimit", "merge.renames",
}

// MergeTree merges m without a checkout, in the repository dir belongs to. It
// needs git 2.38 or newer.
func MergeTree(ctx context.Context, dir string, m Merge) (Merged, error) {
	got, err := mergeTreeClean(ctx, dir, m)
	if err == nil {
		return got, nil
	}
	// A partial clone lacks blobs it never needed, and the empty repository
	// has nowhere to get them: a diff of each side here fetches them.
	if _, promisor := gitIn(ctx, dir, nil, "config", "--get-regexp", `^remote\..*\.promisor$`); promisor != nil {
		return got, err
	}
	for _, sides := range []string{m.Ours + "..." + m.Theirs, m.Theirs + "..." + m.Ours} {
		if _, fetchErr := gitIn(ctx, dir, nil, "diff", "--numstat", "--no-ext-diff", "--no-textconv", sides, "--"); fetchErr != nil {
			return got, errors.Join(err, fetchErr)
		}
	}
	return mergeTreeClean(ctx, dir, m)
}

func mergeTreeClean(ctx context.Context, dir string, m Merge) (Merged, error) {
	out, err := gitIn(ctx, dir, nil, "rev-parse", "--show-object-format", "--path-format=absolute", "--git-common-dir", "--git-path", "objects")
	if err != nil {
		return Merged{}, err
	}
	repo := strings.Split(strings.TrimSpace(out), "\n")
	if len(repo) != 3 {
		return Merged{}, fmt.Errorf("worktree: git rev-parse: unexpected answer %q", out)
	}
	commits := []string{m.Ours, m.Theirs, m.Attrs}
	for i, c := range commits {
		if c == "" {
			continue
		}
		out, err := gitIn(ctx, dir, nil, "rev-parse", "--verify", "--end-of-options", c+"^{commit}")
		if err != nil {
			return Merged{}, err
		}
		commits[i] = strings.TrimSpace(out)
	}
	ours, theirs, attrs := commits[0], commits[1], commits[2]

	bare, err := os.MkdirTemp("", "orch-merge-*")
	if err != nil {
		return Merged{}, err
	}
	defer func() {
		if err := os.RemoveAll(bare); err != nil {
			slog.Warn("worktree: removing the repository made to merge in failed", "error", err)
		}
	}()
	if _, err := gitIn(ctx, bare, nil, "init", "--quiet", "--template=", "--object-format="+repo[0]); err != nil {
		return Merged{}, err
	}
	// A shallow repository's history ends where this file says.
	if shallow, err := os.ReadFile(filepath.Join(repo[1], "shallow")); err == nil { // #nosec G304 -- git's own file in the repository being merged
		if err := os.WriteFile(filepath.Join(bare, ".git", "shallow"), shallow, 0o600); err != nil { // #nosec G703 -- a fixed name in the temp folder
			return Merged{}, err
		}
	}
	env := []string{"GIT_OBJECT_DIRECTORY=" + repo[2], "GIT_NO_REPLACE_OBJECTS=1"}
	if attrs != "" {
		if err := checkoutAttributes(ctx, bare, env, attrs); err != nil {
			return Merged{}, err
		}
	}
	var args []string
	for _, key := range mergeSettings {
		if v, err := gitIn(ctx, dir, nil, "config", "--get", key); err == nil {
			args = append(args, "-c", key+"="+strings.TrimSpace(v))
		}
	}
	// Conflict markers name the sides as they are given: refs of the empty
	// repository give them their names.
	sides := []string{"HEAD", theirs}
	if _, err := gitIn(ctx, bare, env, "update-ref", "--no-deref", "HEAD", ours); err != nil {
		return Merged{}, err
	}
	if m.TheirsLabel != "" {
		if _, err := gitIn(ctx, bare, env, "update-ref", "refs/heads/"+m.TheirsLabel, theirs); err != nil {
			return Merged{}, err
		}
		sides[1] = m.TheirsLabel
	}
	out, err = gitIn(ctx, bare, env, append(args, "merge-tree", "--write-tree", "--no-messages", "-z", sides[0], sides[1])...)
	fields := strings.FieldsFunc(out, func(r rune) bool { return r == 0 })
	var exit *exec.ExitError
	switch {
	case err == nil && len(fields) > 0:
		return Merged{Tree: fields[0]}, nil
	case errors.As(err, &exit) && exit.ExitCode() == 1 && len(fields) > 1:
		return conflicted(fields[0], fields[1:], len(ours)), nil
	}
	return Merged{}, fmt.Errorf("worktree: merging %s into %s: %w", m.Theirs, m.Ours, err)
}

// checkoutAttributes writes commit's .gitattributes files into the repository
// at dir: git merge-tree reads them from the folder it runs in.
func checkoutAttributes(ctx context.Context, dir string, env []string, commit string) error {
	if _, err := gitIn(ctx, dir, env, "read-tree", commit); err != nil {
		return err
	}
	files, err := gitIn(ctx, dir, env, "ls-files", "-z", "--", ":(glob)**/.gitattributes")
	if err != nil || files == "" {
		return err
	}
	_, err = gitIn(ctx, dir, env, append([]string{"checkout-index", "--"}, strings.FieldsFunc(files, func(r rune) bool { return r == 0 })...)...)
	return err
}

// conflicted reads merge-tree's "<mode> <object> <stage>\t<path>" entries.
func conflicted(tree string, entries []string, hashLen int) Merged {
	got := Merged{Tree: tree}
	var removed, staged strings.Builder
	for _, e := range entries {
		_, path, ok := strings.Cut(e, "\t")
		if !ok {
			continue
		}
		if !slices.Contains(got.Conflicts, path) {
			got.Conflicts = append(got.Conflicts, path)
			removed.WriteString("0 " + strings.Repeat("0", hashLen) + "\t" + path + "\x00")
		}
		staged.WriteString(e + "\x00")
	}
	got.stages = removed.String() + staged.String()
	return got
}

// gitIn runs git in dir, on the repository dir names whatever the environment
// says, and returns its standard output, on a failure too.
func gitIn(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	// #nosec G204 -- fixed git subcommands; a ref or a setting is one argument
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(slices.DeleteFunc(os.Environ(), func(e string) bool {
		name, _, _ := strings.Cut(e, "=")
		return slices.Contains([]string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY"}, name)
	}), env...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		err = fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, shown(stderr.String()))
	}
	return string(out), err
}
