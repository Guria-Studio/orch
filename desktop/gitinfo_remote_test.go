package main

import (
	"os"
	"path/filepath"
	"testing"
)

// gitFile writes body at path, creating its folders.
func gitFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A remote folder that is a linked worktree answers with its server's
// checkout, not this machine's.
func TestRemoteCheckoutIsTheServers(t *testing.T) {
	_, s, f, id := folderServer(t)
	base := t.TempDir()
	gitdir := filepath.Join(base, "main", ".git", "worktrees", "wt")
	gitFile(t, filepath.Join(gitdir, "HEAD"), "ref: refs/heads/feat/x\n")
	wt := filepath.Join(base, "wt")
	gitFile(t, filepath.Join(wt, ".git"), "gitdir: "+gitdir+"\n")
	root, err := s.AddFolder(id, wt)
	if err != nil {
		t.Fatal(err)
	}

	got, err := f.Checkout(root)
	if err != nil {
		t.Fatalf("Checkout: %v", err)
	}
	if want := (Checkout{Branch: "feat/x", Repo: true, Worktree: true}); got != want {
		t.Errorf("Checkout = %+v, want %+v", got, want)
	}
}

func TestRemoteBranchIsTheServers(t *testing.T) {
	_, s, f, id := folderServer(t)
	dir := t.TempDir()
	gitFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
	root, err := s.AddFolder(id, dir)
	if err != nil {
		t.Fatal(err)
	}

	got, err := f.Branch(root)
	if err != nil {
		t.Fatalf("Branch: %v", err)
	}
	if got != "main" {
		t.Errorf("Branch = %q, want main", got)
	}
}

func TestRemoteBranchAndCheckoutRefuseAFolderNotAdded(t *testing.T) {
	_, _, f, id := folderServer(t)
	root := "remote://" + id + seededDir(t)

	_, err := f.Branch(root)
	wantFolderCode(t, err, "files.not_added")
	_, err = f.Checkout(root)
	wantFolderCode(t, err, "files.not_added")
}
