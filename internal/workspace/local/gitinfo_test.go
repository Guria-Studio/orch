package local

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// Moved from desktop/gitinfo_test.go (F6.2.T2): the footer of a conversation
// names the branch of its folder, read from .git/HEAD alone, and only for a
// folder that was admitted.
func TestFilesBranch(t *testing.T) {
	dir := t.TempDir()
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	onBranch := filepath.Join(dir, "onbranch")
	write(filepath.Join(onBranch, ".git", "HEAD"), "ref: refs/heads/desktop/wails-ide\n")
	detached := filepath.Join(dir, "detached")
	sha := "0123456789abcdef0123456789abcdef01234567"
	write(filepath.Join(detached, ".git", "HEAD"), sha+"\n")
	plain := filepath.Join(dir, "plain")
	write(filepath.Join(plain, "a.txt"), "x")
	garbage := filepath.Join(dir, "garbage")
	write(filepath.Join(garbage, ".git", "HEAD"), "whatever you like\n")
	// A linked worktree: .git is a file pointing at the real git dir.
	gitdir := filepath.Join(dir, "main", ".git", "worktrees", "wt")
	write(filepath.Join(gitdir, "HEAD"), "ref: refs/heads/feature\n")
	linked := filepath.Join(dir, "linked")
	write(filepath.Join(linked, ".git"), "gitdir: "+gitdir+"\n")
	// A submodule's .git file names <repo>/.git/modules/<name>: no worktree.
	submodule := filepath.Join(dir, "sub")
	modDir := filepath.Join(dir, "main", ".git", "modules", "sub")
	write(filepath.Join(modDir, "HEAD"), "ref: refs/heads/main\n")
	write(filepath.Join(submodule, ".git"), "gitdir: ../main/.git/modules/sub\n")
	outside := t.TempDir()

	f := newTF("", onBranch, detached, plain, garbage, linked, submodule).f

	for root, want := range map[string]string{
		onBranch: "desktop/wails-ide",
		detached: sha[:7],
		plain:    "",
		garbage:  "",
		linked:   "feature",
	} {
		got, err := f.Branch(bg, root)
		if err != nil {
			t.Fatalf("Branch(%s): %v", filepath.Base(root), err)
		}
		if got != want {
			t.Errorf("Branch(%s) = %q, want %q", filepath.Base(root), got, want)
		}
	}
	if _, err := f.Branch(bg, outside); err == nil {
		t.Error("Branch of a folder that was not added should fail")
	}

	// The footer also says whether the folder is the repository's main
	// checkout (.git a directory) or a linked worktree.
	for root, want := range map[string]workspace.Checkout{
		onBranch:  {Branch: "desktop/wails-ide", Repo: true},
		detached:  {Branch: sha[:7], Repo: true},
		plain:     {},
		linked:    {Branch: "feature", Repo: true, Worktree: true},
		submodule: {Branch: "main", Repo: true},
	} {
		got, err := f.Checkout(bg, root)
		if err != nil {
			t.Fatalf("Checkout(%s): %v", filepath.Base(root), err)
		}
		if got != want {
			t.Errorf("Checkout(%s) = %+v, want %+v", filepath.Base(root), got, want)
		}
	}
	if _, err := f.Checkout(bg, outside); err == nil {
		t.Error("Checkout of a folder that was not added should fail")
	}
}
