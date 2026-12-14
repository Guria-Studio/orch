package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// fakeRepos records what the daemon asked of its Repos.
type fakeRepos struct {
	clones  chan [3]string
	creates chan [2]string
}

func (f *fakeRepos) Clone(_ context.Context, parent, name, url string) (string, error) {
	f.clones <- [3]string{parent, name, url}
	if url == "https://h/o/locked.git" {
		return "", workspace.NewCoded("git.clone_auth", "needs credentials", "url", url)
	}
	return filepath.Join(parent, name), nil
}

func (f *fakeRepos) Create(_ context.Context, parent, name string) (string, error) {
	f.creates <- [2]string{parent, name}
	return filepath.Join(parent, name), nil
}

// repo.clone and repo.create reach the daemon's Repos with their params and
// answer its path or its coded refusal; they register nothing (folders.sync
// does that next).
func TestRepoMethodsAreServedByTheDaemonsRepos(t *testing.T) {
	fr := &fakeRepos{clones: make(chan [3]string, 2), creates: make(chan [2]string, 1)}
	f := startDaemon(t, func(d *Daemon) { d.repos = fr })
	c, _ := client(t, f)

	path, err := c.Repos().Clone(ctxT(t), "/srv/code", "app", "git@github.com:o/app.git")
	if err != nil || path != "/srv/code/app" {
		t.Fatalf("Clone = %q, %v", path, err)
	}
	if got := wait(t, fr.clones, "the clone"); got != [3]string{"/srv/code", "app", "git@github.com:o/app.git"} {
		t.Errorf("Repos.Clone got %q", got)
	}
	_, err = c.Repos().Clone(ctxT(t), "/srv/code", "", "https://h/o/locked.git")
	if code, _ := workspace.CodeOf(err); code != "git.clone_auth" {
		t.Errorf("Clone of a locked repo = %v, want git.clone_auth", err)
	}
	wait(t, fr.clones, "the second clone")

	path, err = c.Repos().Create(ctxT(t), "/srv/code", "new")
	if err != nil || path != "/srv/code/new" {
		t.Fatalf("Create = %q, %v", path, err)
	}
	if got := wait(t, fr.creates, "the create"); got != [2]string{"/srv/code", "new"} {
		t.Errorf("Repos.Create got %q", got)
	}
	if got := f.d.folders.union(); len(got) != 0 {
		t.Errorf("the registry holds %v after repo.*, want nothing", got)
	}
}

// The real Repos on the daemon: repo.create makes a repository; repo.clone
// refuses a file:// URL before git runs.
func TestRepoCreateAndARefusedCloneOnTheDaemon(t *testing.T) {
	f := startDaemon(t)
	c, _ := client(t, f)
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path, err := c.Repos().Create(ctxT(t), parent, "fresh")
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(path, ".git")); err != nil || !fi.IsDir() {
		t.Errorf("no repository at %s: %v", path, err)
	}
	_, err = c.Repos().Clone(ctxT(t), parent, "copy", "file://"+path)
	if code, _ := workspace.CodeOf(err); code != "git.bad_url" {
		t.Errorf("Clone of file:// = %v, want git.bad_url", err)
	}
	if _, err := os.Lstat(filepath.Join(parent, "copy")); !os.IsNotExist(err) {
		t.Errorf("copy exists: %v", err)
	}
}

// repo.clone without params is invalid params, not a clone.
func TestRepoCloneWithoutParamsIsInvalid(t *testing.T) {
	f := startDaemon(t)
	conn, _ := dial(t, f.sock)
	err := conn.Call(ctxT(t), wire.MethodRepoClone, nil, nil)
	var we *wire.Error
	if !errors.As(err, &we) || we.Code != wire.CodeInvalidParams {
		t.Errorf("repo.clone without params = %v, want invalid params", err)
	}
}
