package guard

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Refused is a file orch does not read into what a provider is sent, and why.
type Refused struct{ File, Why string }

func (r *Refused) Error() string { return r.File + " is not read: " + r.Why }

// ReadRepoFile reads name, a path relative to dir, for text a provider is
// sent: a spec, a checklist, a rule. dir is often an agent's worktree, so a
// path or a link that leaves dir's repository, git's own files and a secret
// file (SecretFile) are refused with a *Refused. A link that stays inside is
// followed.
func ReadRepoFile(dir, name string) ([]byte, error) {
	refuse := func(why string) ([]byte, error) { return nil, &Refused{File: filepath.ToSlash(name), Why: why} }
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	root := repoRoot(abs)
	path := filepath.Join(abs, filepath.FromSlash(name))
	if _, inside := within(root, path); !inside {
		return refuse("outside the repository")
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	rel, inside := within(realRoot, real)
	switch {
	case !inside:
		return refuse("a link that leads outside the repository")
	case slices.ContainsFunc(strings.Split(rel, "/"), func(s string) bool { return strings.EqualFold(s, ".git") }):
		return refuse("git's own files")
	case SecretFile(filepath.ToSlash(path)) || SecretFile(rel):
		return refuse("a secret file")
	}
	// A pipe would hold the read for ever.
	if info, err := os.Stat(real); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() && !info.IsDir() {
		return refuse("not a regular file")
	}
	return os.ReadFile(real) // #nosec G304 -- resolved inside the repository just above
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
