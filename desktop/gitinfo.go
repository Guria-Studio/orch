package main

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Branch is bound: the branch checked out in root, read from .git/HEAD
// without running git. A detached HEAD is its short hash; a folder that is
// not a repository, or a HEAD that is neither, is "". root must be one of
// the folders added to orch.
func (f *Files) Branch(root string) (string, error) {
	c, err := f.Checkout(root)
	return c.Branch, err
}

// Checkout is what a conversation's footer says of its folder: the branch
// (as Branch), whether the folder is a git checkout at all, and whether it is
// a linked worktree rather than the repository's main checkout.
type Checkout struct {
	Branch   string `json:"branch"`
	Repo     bool   `json:"repo"`
	Worktree bool   `json:"worktree"`
}

// Checkout is bound: root's Checkout, read from .git without running git. A
// linked worktree's .git is a file naming <repo>/.git/worktrees/<name>; a
// submodule's names <repo>/.git/modules/<name> and is no worktree.
func (f *Files) Checkout(root string) (Checkout, error) {
	r, err := f.open(root)
	if err != nil {
		return Checkout{}, err
	}
	defer func() { _ = r.Close() }()
	if head, ok := readSmall(r, ".git/HEAD"); ok {
		return Checkout{Branch: parseHead(head), Repo: true}, nil
	}
	// A linked worktree or submodule: .git is a file naming the git dir.
	link, isFile := readSmall(r, ".git")
	dir, found := strings.CutPrefix(strings.TrimSpace(link), "gitdir:")
	if !isFile || !found {
		return Checkout{}, nil
	}
	dir = strings.TrimSpace(dir)
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}
	b, err := os.ReadFile(filepath.Join(dir, "HEAD")) // #nosec G304 -- HEAD of the git dir the folder's own .git names
	if err != nil || len(b) > 512 {
		return Checkout{}, nil
	}
	return Checkout{Branch: parseHead(string(b)), Repo: true, Worktree: filepath.Base(filepath.Dir(filepath.Clean(dir))) == "worktrees"}, nil
}

// Machine is bound: this computer's name, for a conversation's footer.
func (f *Files) Machine() string {
	name, _ := os.Hostname()
	return name
}

var fullHash = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

func parseHead(head string) string {
	head = strings.TrimSpace(head)
	if ref, ok := strings.CutPrefix(head, "ref: refs/heads/"); ok {
		return ref
	}
	if fullHash.MatchString(head) {
		return head[:7]
	}
	return ""
}

// readSmall reads up to 512 bytes of a regular file confined to r.
func readSmall(r *os.Root, name string) (string, bool) {
	fi, err := r.Stat(name)
	if err != nil || !fi.Mode().IsRegular() {
		return "", false
	}
	file, err := r.Open(name)
	if err != nil {
		return "", false
	}
	defer func() { _ = file.Close() }()
	b, err := io.ReadAll(io.LimitReader(file, 513))
	if err != nil || len(b) > 512 {
		return "", false
	}
	return string(b), true
}
