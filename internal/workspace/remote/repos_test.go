package remote

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// repo.clone carries parent, name and url by name and answers the server's
// path; repo.create the same without a url.
func TestReposSendTheirParamsAndAnswerThePath(t *testing.T) {
	got := make(chan map[string]string, 2)
	f := newFake(t, map[string]wire.Handler{
		wire.MethodRepoClone: func(_ context.Context, params json.RawMessage) (any, error) {
			var p map[string]string
			if err := json.Unmarshal(params, &p); err != nil {
				return nil, err
			}
			got <- p
			return map[string]string{"path": "/srv/code/app"}, nil
		},
		wire.MethodRepoCreate: func(_ context.Context, params json.RawMessage) (any, error) {
			var p map[string]string
			if err := json.Unmarshal(params, &p); err != nil {
				return nil, err
			}
			got <- p
			return map[string]string{"path": "/srv/code/new"}, nil
		},
	})

	path, err := f.c.Repos().Clone(ctxT(t), "/srv/code", "app", "git@github.com:o/app.git")
	if err != nil || path != "/srv/code/app" {
		t.Fatalf("Clone = %q, %v", path, err)
	}
	if p := wait(t, got, "repo.clone"); p["parent"] != "/srv/code" || p["name"] != "app" || p["url"] != "git@github.com:o/app.git" {
		t.Errorf("repo.clone params = %v", p)
	}
	path, err = f.c.Repos().Create(ctxT(t), "/srv/code", "new")
	if err != nil || path != "/srv/code/new" {
		t.Fatalf("Create = %q, %v", path, err)
	}
	if p := wait(t, got, "repo.create"); p["parent"] != "/srv/code" || p["name"] != "new" || len(p) != 2 {
		t.Errorf("repo.create params = %v", p)
	}
}

// The server's refusal reaches the caller with its code and params.
func TestReposCarryTheServersCode(t *testing.T) {
	f := newFake(t, map[string]wire.Handler{
		wire.MethodRepoClone: func(context.Context, json.RawMessage) (any, error) {
			return nil, workspace.NewCoded("git.clone_auth", "needs credentials", "url", "https://h/o/r.git")
		},
	})
	_, err := f.c.Repos().Clone(ctxT(t), "/srv", "", "https://h/o/r.git")
	code, params := workspace.CodeOf(err)
	if code != "git.clone_auth" || params["url"] != "https://h/o/r.git" {
		t.Errorf("Clone = %v (%s %v), want git.clone_auth with the url", err, code, params)
	}
}

// Cancelling a clone cancels the server's handler ($/cancel), which is what
// kills git there; the caller gets its own context's error.
func TestCancellingACloneCancelsTheServersHandler(t *testing.T) {
	started := make(chan struct{})
	cancelled := make(chan error, 1)
	f := newFake(t, map[string]wire.Handler{
		wire.MethodRepoClone: func(ctx context.Context, _ json.RawMessage) (any, error) {
			close(started)
			<-ctx.Done()
			cancelled <- ctx.Err()
			return nil, ctx.Err()
		},
	})
	ctx, cancel := context.WithCancel(ctxT(t))
	res := make(chan error, 1)
	go func() {
		_, err := f.c.Repos().Clone(ctx, "/srv", "app", "https://h/o/app.git")
		res <- err
	}()
	wait(t, started, "the handler to start")
	cancel()
	if err := wait(t, res, "Clone to return"); !errors.Is(err, context.Canceled) {
		t.Errorf("Clone after cancel = %v, want context.Canceled", err)
	}
	if got := wait(t, cancelled, "the handler's context to end"); !errors.Is(got, context.Canceled) {
		t.Errorf("handler ctx = %v, want context.Canceled", got)
	}
}

// End to end with the in-process daemon: repo.create makes a repository on
// the server (outside any registered folder), and repo.clone refuses a
// file:// URL there, whatever the Mac sent.
func TestReposAgainstTheDaemon(t *testing.T) {
	c, _, _ := pipeClient(t)
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")

	path, err := c.Repos().Create(ctxT(t), parent, "fresh")
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(parent, "fresh") {
		t.Errorf("Create = %q", path)
	}
	if fi, err := os.Stat(filepath.Join(path, ".git")); err != nil || !fi.IsDir() {
		t.Errorf("no repository at %s: %v", path, err)
	}

	_, err = c.Repos().Clone(ctxT(t), parent, "copy", "file://"+path)
	if !isCode(err, "git.bad_url") {
		t.Errorf("Clone of file:// = %v, want git.bad_url", err)
	}
	if _, err := os.Lstat(filepath.Join(parent, "copy")); !os.IsNotExist(err) {
		t.Errorf("copy exists after a refused clone: %v", err)
	}
}
