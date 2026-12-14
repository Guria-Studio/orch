package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// fakeRepos stands in for local.Repos on this Mac: production refuses file://
// URLs, so a real local clone is tested in internal/workspace/local
// (repos_test.go) with the file transport; here a "clone" makes the folder,
// and the test checks what the bound method does with it.
type fakeRepos struct{ clones [][3]string }

func (f *fakeRepos) Clone(_ context.Context, parent, name, url string) (string, error) {
	f.clones = append(f.clones, [3]string{parent, name, url})
	dest := filepath.Join(parent, name)
	return dest, os.Mkdir(dest, 0o750)
}

func (f *fakeRepos) Create(context.Context, string, string) (string, error) {
	panic("not used")
}

// localProjects is a Projects on a temp HOME with no folders yet.
func localProjects(t *testing.T) *Projects {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	p := newProjects(Settings{})
	p.path = filepath.Join(home, "desktop.json")
	t.Cleanup(func() { _ = p.ServiceShutdown() })
	return p
}

func realTemp(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// A local clone goes to this Mac's Repos, then the folder is added as Add adds
// one: it is in the list and admitted.
func TestCloneLocallyAddsTheFolder(t *testing.T) {
	p := localProjects(t)
	fr := &fakeRepos{}
	p.repos = fr
	parent := realTemp(t)

	root, err := p.Clone(context.Background(), "", parent, "app", "git@github.com:o/app.git")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(parent, "app"); root != want {
		t.Fatalf("Clone = %q, want %q", root, want)
	}
	if len(fr.clones) != 1 || fr.clones[0] != [3]string{parent, "app", "git@github.com:o/app.git"} {
		t.Errorf("Repos.Clone got %q", fr.clones)
	}
	if !slices.Contains(p.Status().Paths, root) {
		t.Errorf("Status().Paths = %v, want %s", p.Status().Paths, root)
	}
	if _, others := p.portfolioRoots(); !slices.Contains(others, root) {
		t.Errorf("the clone is not admitted: others = %v", others)
	}
}

// With the real Repos, a file:// URL is refused and nothing is added.
func TestCloneLocallyRefusesAFileURL(t *testing.T) {
	p := localProjects(t)
	parent := realTemp(t)
	_, err := p.Clone(context.Background(), "", parent, "x", "file://"+parent)
	wantFolderCode(t, err, "git.bad_url")
	if len(p.Status().Paths) != 0 {
		t.Errorf("a refused clone added %v", p.Status().Paths)
	}
}

// CreateNew makes a repository and adds it; a second time the name is taken.
func TestCreateNewLocally(t *testing.T) {
	p := localProjects(t)
	parent := realTemp(t)

	root, err := p.CreateNew(context.Background(), "", parent, "fresh")
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(root, ".git")); err != nil || !fi.IsDir() {
		t.Errorf("no repository at %s: %v", root, err)
	}
	if !slices.Contains(p.Status().Paths, root) {
		t.Errorf("Status().Paths = %v, want %s", p.Status().Paths, root)
	}
	_, err = p.CreateNew(context.Background(), "", parent, "fresh")
	wantFolderCode(t, err, "project.exists")
	_, err = p.CreateNew(context.Background(), "", parent, "../up")
	wantFolderCode(t, err, "project.bad_name")
}

// On a server: CreateNew makes the repository there and registers it through
// folders.sync, so its qualified root lists; a file:// clone is refused by
// the server and nothing is saved.
func TestCreateNewAndCloneOnAServer(t *testing.T) {
	p, s, f, id := folderServer(t)
	p.router = newRouter(nil, s)
	parent := realTemp(t)

	root, err := p.CreateNew(context.Background(), id, parent, "fresh")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, "fresh")
	if want := "remote://" + id + path; root != want {
		t.Fatalf("CreateNew = %q, want %q", root, want)
	}
	if fi, err := os.Stat(filepath.Join(path, ".git")); err != nil || !fi.IsDir() {
		t.Errorf("no repository at %s: %v", path, err)
	}
	if got := p.remoteFolderPaths(id); !slices.Equal(got, []string{path}) {
		t.Errorf("remote folders = %v, want [%s]", got, path)
	}
	if _, err := f.List(root, ""); err != nil {
		t.Errorf("List of the new root: %v", err)
	}

	_, err = p.Clone(context.Background(), id, parent, "copy", "file://"+path)
	wantFolderCode(t, err, "git.bad_url")
	if got := p.remoteFolderPaths(id); len(got) != 1 {
		t.Errorf("a refused clone saved %v", got)
	}
}

// A target that is not a saved server is remote.bad_target, before anything.
func TestCloneOnAnUnknownServerIsRefused(t *testing.T) {
	p, s, _, _ := folderServer(t)
	p.router = newRouter(nil, s)
	parent := realTemp(t)
	for _, target := range []string{"0badc0de", "devbox", "../x"} {
		_, err := p.Clone(context.Background(), target, parent, "a", "https://h/o/a.git")
		wantFolderCode(t, err, "remote.bad_target")
		_, err = p.CreateNew(context.Background(), target, parent, "a")
		wantFolderCode(t, err, "remote.bad_target")
	}
	if entries, _ := os.ReadDir(parent); len(entries) != 0 {
		t.Errorf("parent holds %d entries", len(entries))
	}
}
