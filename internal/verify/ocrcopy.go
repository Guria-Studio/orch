package verify

// The clean copy Open Code Review reads: a temporary repository that borrows
// the task's objects and holds two commits of its own, base and work, without
// the files it must not see. Nothing is checked out, so there is no link, hook,
// attribute or rule file for it to follow, and nothing is written to the
// person's repository.

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/guard"
)

// gitQuiet is what keeps git from the person's global and system settings.
var gitQuiet = append([]string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}, guard.GitAsStored...)

// git runs git in dir with stdin and returns its stdout. No GIT_ variable of
// orch's own environment reaches it: one exported by a hook would answer for
// another repository.
func git(ctx context.Context, dir string, env []string, stdin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append(slices.Clone(guard.GitAsStoredArgs), args...)...) // #nosec G204 -- fixed git subcommands; refs are resolved ids or orch's base branch
	cmd.Dir = dir
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GIT_") })
	cmd.Env = guard.EnvFor(ctx, dir, append(append(cmd.Env, gitQuiet...), env...))
	cmd.Stdin = strings.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

// ocrChange is the task's change as the copy is made from it.
type ocrChange struct {
	// base is where the branch left the base, whose files brief the reviewer;
	// from is what head is compared with: base, or ownChange's tree.
	base, from, head string
	// files are the change under review, from from; added all the branch adds
	// over base, which the secret and protected-file rules read.
	files, added []changedFile
}

type changedFile struct {
	name    string
	deleted bool
}

// change reads what the commits of dir changed since they left ref, or
// against the tree from when there is one.
func change(ctx context.Context, dir, ref, from string) (ocrChange, error) {
	var c ocrChange
	head, err := git(ctx, dir, nil, "", "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return c, err
	}
	base, err := git(ctx, dir, nil, "", "merge-base", ref, "HEAD")
	if err != nil {
		return c, err
	}
	c.base, c.head = strings.TrimSpace(base), strings.TrimSpace(head)
	c.from = cmp.Or(from, c.base)
	if c.files, err = changedSince(ctx, dir, c.from, c.head); err != nil {
		return c, err
	}
	c.added = c.files
	if c.from != c.base {
		c.added, err = changedSince(ctx, dir, c.base, c.head)
	}
	return c, err
}

// changedSince are the files that differ between from and head.
func changedSince(ctx context.Context, dir, from, head string) ([]changedFile, error) {
	// A rename is its two files: each name is judged on its own.
	out, err := git(ctx, dir, nil, "", "diff", "--name-status", "-z", "--no-renames", from, head, "--")
	if err != nil {
		return nil, err
	}
	var files []changedFile
	fields := strings.Split(out, "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		files = append(files, changedFile{name: fields[i+1], deleted: fields[i] == "D"})
	}
	return files, nil
}

// text is the whole diff of the change under review: a file an attribute calls
// binary is shown too, since the copy has no attributes.
func (c ocrChange) text(ctx context.Context, dir string) (string, error) {
	return textSince(ctx, dir, c.from, c.head)
}

// screened is what the secret rule reads: the change, and all the branch adds
// over base where the change leaves a dependency's work out.
func (c ocrChange) screened(ctx context.Context, dir string) (string, error) {
	text, err := c.text(ctx, dir)
	if err != nil || c.from == c.base {
		return text, err
	}
	all, err := textSince(ctx, dir, c.base, c.head)
	return all + text, err
}

func textSince(ctx context.Context, dir, from, head string) (string, error) {
	return git(ctx, dir, nil, "", "diff", "--text", "--no-ext-diff", "--no-textconv", "--no-renames", from, head, "--")
}

// secretPath reports whether file is one whose change goes to no reviewer.
func secretPath(file string, protected []string) bool {
	return guard.SecretFile(file) || slices.ContainsFunc(protected, func(g string) bool { return guard.MatchPath(g, file) })
}

// ownRules is the folder of a repository's own Open Code Review rules.
const ownRules = ".opencodereview"

func inOwnRules(file string) bool {
	return slices.ContainsFunc(strings.Split(file, "/"), func(s string) bool { return strings.EqualFold(s, ownRules) })
}

// keptFromOCR reports whether file is left out of the copy.
func keptFromOCR(file string, protected []string) bool {
	base := strings.ToLower(path.Base(file))
	return strings.HasPrefix(base, ".env") || base == ".gitattributes" || base == ".gitignore" ||
		inOwnRules(file) || secretPath(file, protected)
}

// cleanCopy makes the copy under tmp and returns the repository, whose
// branches base and work are the change.
func cleanCopy(ctx context.Context, dir, tmp string, c ocrChange, protected []string) (string, error) {
	repo := filepath.Join(tmp, "repo")
	if _, err := git(ctx, tmp, nil, "", "init", "--quiet", "--template=", repo); err != nil {
		return "", err
	}
	objects, err := git(ctx, dir, nil, "", "rev-parse", "--path-format=absolute", "--git-path", "objects")
	if err != nil {
		return "", err
	}
	alternates := filepath.Join(repo, ".git", "objects", "info", "alternates")
	if err := os.MkdirAll(filepath.Dir(alternates), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(alternates, []byte(objects), 0o600); err != nil {
		return "", err
	}
	// commit writes the tree of rev, less the files kept from OCR, through an
	// index of its own.
	commit := func(rev, name string, parent ...string) (string, error) {
		index := []string{"GIT_INDEX_FILE=" + filepath.Join(tmp, "index-"+name),
			"GIT_AUTHOR_NAME=orch", "GIT_AUTHOR_EMAIL=orch@localhost", "GIT_COMMITTER_NAME=orch", "GIT_COMMITTER_EMAIL=orch@localhost"}
		if _, err := git(ctx, repo, index, "", "read-tree", rev+"^{tree}"); err != nil {
			return "", err
		}
		all, err := git(ctx, repo, index, "", "ls-files", "-z", "--cached")
		if err != nil {
			return "", err
		}
		var out strings.Builder
		for _, f := range strings.Split(all, "\x00") {
			if f != "" && keptFromOCR(f, protected) {
				out.WriteString(f + "\x00")
			}
		}
		if _, err := git(ctx, repo, index, out.String(), "update-index", "--force-remove", "-z", "--stdin"); err != nil {
			return "", err
		}
		tree, err := git(ctx, repo, index, "", "write-tree")
		if err != nil {
			return "", err
		}
		args := []string{"commit-tree", "-m", name}
		for _, p := range parent {
			args = append(args, "-p", p)
		}
		id, err := git(ctx, repo, index, "", append(args, strings.TrimSpace(tree))...)
		if err != nil {
			return "", err
		}
		id = strings.TrimSpace(id)
		_, err = git(ctx, repo, nil, "", "update-ref", "refs/heads/"+name, id)
		return id, err
	}
	base, err := commit(c.from, "base")
	if err != nil {
		return "", err
	}
	if _, err := commit(c.head, "work", base); err != nil {
		return "", err
	}
	_, err = git(ctx, repo, nil, "", "symbolic-ref", "HEAD", "refs/heads/work")
	return repo, err
}
