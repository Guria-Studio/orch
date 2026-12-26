package guard

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Refused is a file orch does not read into what a provider is sent, and why.
type Refused struct{ File, Why string }

func (r *Refused) Error() string { return r.File + " is not read: " + r.Why }

// Checkout says whose the files of a folder are. The zero value trusts none:
// every link and path that leaves the repository is refused.
type Checkout struct {
	// Base is the ref or commit a task's change is compared with: a link the
	// merge base already has is the person's.
	Base string
	// Own is the person's own checkout, which a task's worktree was made
	// from; "" when the folder read is it.
	Own string
	// Outside reads a path the person wrote that leaves the repository, as
	// `../notes/f1.md`, from Own when that is set.
	Outside bool
}

const outsideByLink = "a link that leads outside the repository"

// ReadRepoFile reads name, a path relative to dir, for text a provider is
// sent: a spec, a checklist, a rule. dir is often an agent's worktree, so git's
// own files and a secret file (SecretFile) are refused with a *Refused, and so
// is a link that leaves dir's repository when the task made it. A link that
// stays inside is followed.
func ReadRepoFile(dir, name string, from Checkout) ([]byte, error) {
	refuse := func(why string) ([]byte, error) { return nil, &Refused{File: filepath.ToSlash(name), Why: why} }
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	root := repoRoot(abs)
	path := filepath.Join(abs, filepath.FromSlash(name))
	written, inside := within(root, path)
	if !inside && !from.Outside {
		return refuse("outside the repository")
	}
	// Such a path means what it does from the person's checkout: beside a
	// task's worktree, anything may have been written by the task.
	if !inside && from.Own != "" {
		beside := path
		path = filepath.Join(from.Own, filepath.FromSlash(name))
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) && path != beside {
			if _, err := os.Lstat(beside); err == nil {
				return refuse("outside the repository")
			}
		}
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	rel, stays := within(realRoot, real)
	if !stays && inside {
		for _, link := range links(realRoot, written) {
			if from.made(realRoot, link) {
				return refuse(outsideByLink)
			}
		}
	}
	switch {
	case slices.ContainsFunc(strings.Split(filepath.ToSlash(real), "/"), func(s string) bool { return strings.EqualFold(s, ".git") }):
		return refuse("git's own files")
	case SecretFile(filepath.ToSlash(path)) || SecretFile(filepath.ToSlash(real)) || stays && SecretFile(rel):
		return refuse("a secret file")
	}
	// A pipe would hold the read for ever.
	if info, err := os.Stat(real); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() && !info.IsDir() {
		return refuse("not a regular file")
	}
	return os.ReadFile(real) // #nosec G304 -- checked just above
}

// links are the symbolic links inside root that resolving rel, a path below
// it, goes through, each relative to root.
func links(root, rel string) []string {
	var found []string
	at, rest := root, strings.Split(rel, "/")
	for hops := 0; len(rest) > 0 && hops < 40; {
		part := rest[0]
		rest = rest[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			at = filepath.Dir(at)
			continue
		}
		next := filepath.Join(at, part)
		info, err := os.Lstat(next)
		if err != nil || info.Mode()&fs.ModeSymlink == 0 {
			at = next
			continue
		}
		hops++
		if link, inside := within(root, next); inside {
			found = append(found, link)
		}
		target, err := os.Readlink(next)
		if err != nil {
			return found
		}
		if filepath.IsAbs(target) {
			at = filepath.VolumeName(target) + string(filepath.Separator)
		}
		rest = append(strings.Split(filepath.ToSlash(target), "/"), rest...)
	}
	return found
}

// made reports whether the task added or changed the link at rel, below root.
// What the merge base has is the person's, and so is what git does not track
// in their checkout.
func (c Checkout) made(root, rel string) bool {
	if c.Base == "" {
		return true
	}
	if _, err := gitRead(root, "rev-parse", "--git-dir"); err != nil {
		return false // no repository: nothing is a task's change
	}
	target, err := os.Readlink(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return true
	}
	own, err := filepath.EvalSymlinks(c.Own)
	theirs := c.Own == "" || err == nil && repoRoot(own) == root
	fork, err := gitRead(root, "merge-base", "HEAD", c.Base)
	if err != nil && theirs {
		// No base to compare with: HEAD is what their checkout holds.
		fork, err = "HEAD", nil
	}
	if err == nil && linkAt(root, strings.TrimSpace(fork), rel) == target {
		return false
	}
	if tracked(root, rel) {
		return true
	}
	if theirs {
		return false
	}
	// A task's worktree starts with no untracked link: one is the task's,
	// unless the person's checkout has the same one (a setup command's).
	other := repoRoot(own)
	same, err := os.Readlink(filepath.Join(other, filepath.FromSlash(rel)))
	return err != nil || same != target || tracked(other, rel)
}

// linkAt is where the link at rel points in rev, "" when rev has no link there.
func linkAt(root, rev, rel string) string {
	out, err := gitRead(root, "ls-tree", "-z", rev, "--", rel)
	f := strings.Fields(strings.Split(out, "\t")[0])
	if err != nil || len(f) != 3 || f[0] != "120000" {
		return ""
	}
	target, err := gitRead(root, "cat-file", "blob", f[2])
	if err != nil {
		return ""
	}
	return target
}

func tracked(root, rel string) bool {
	_, err := gitRead(root, "ls-files", "--error-unmatch", "--", rel)
	return err == nil
}

// gitRead runs a git command that reads root's repository, as it is stored and
// with no GIT_ variable of orch's own environment.
func gitRead(root string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	args = append(append([]string{"--literal-pathspecs"}, GitAsStoredArgs...), args...)
	cmd := exec.CommandContext(ctx, "git", args...) // #nosec G204 -- fixed git subcommands; a ref or a path is one argument
	cmd.Dir = root
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GIT_") })
	cmd.Env = append(cmd.Env, GitAsStored...)
	out, err := cmd.Output()
	return string(out), err
}

// repoRoot is the nearest folder at or above dir that holds .git, else dir.
func repoRoot(dir string) string {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		if filepath.Dir(d) == d {
			return dir
		}
	}
}

// within returns path relative to root, slash separated, and whether it is
// inside it.
func within(root, path string) (string, bool) {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return "", false
	}
	rel = filepath.ToSlash(rel)
	return rel, rel != ".." && !strings.HasPrefix(rel, "../")
}
