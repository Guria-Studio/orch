package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func (r *repo) list() PathList {
	r.t.Helper()
	pl, err := listPaths(context.Background(), r.g.files(), r.g, r.root)
	if err != nil {
		r.t.Fatal(err)
	}
	return pl
}

func TestListPathsGit(t *testing.T) {
	t.Run("ignored is out, untracked is in, source is git", func(t *testing.T) {
		r := newRepo(t, true)
		r.put(".gitignore", "secret.txt\n")
		r.put("secret.txt", "x")
		r.put("src/new.go", "x")
		r.sh("add", ".gitignore")
		pl := r.list()
		if pl.Source != "git" || pl.Truncated {
			t.Fatalf("list = %+v", pl)
		}
		if slices.Contains(pl.Paths, "secret.txt") {
			t.Error("an ignored file is listed")
		}
		for _, want := range []string{"README.md", "src/new.go", ".gitignore"} {
			if !slices.Contains(pl.Paths, want) {
				t.Errorf("%s missing from %v", want, pl.Paths)
			}
		}
	})
	t.Run("node_modules and .git are dropped even when tracked", func(t *testing.T) {
		r := newRepo(t, true)
		r.put("node_modules/pkg/index.js", "x")
		r.put("web/node_modules/a.js", "x")
		r.put("ok.txt", "x")
		r.sh("add", "-f", ".")
		pl := r.list()
		for _, p := range pl.Paths {
			seg := strings.Split(p, "/")
			if slices.Contains(seg, "node_modules") || slices.Contains(seg, ".git") {
				t.Errorf("%s listed", p)
			}
		}
		if !slices.Contains(pl.Paths, "ok.txt") {
			t.Error("ok.txt missing")
		}
	})
	t.Run("an unmerged path appears once", func(t *testing.T) {
		r := newRepo(t, true)
		r.put("c.txt", "base\n")
		r.sh("add", ".")
		r.sh("commit", "-q", "-m", "c")
		r.sh("checkout", "-q", "-b", "other")
		r.put("c.txt", "other\n")
		r.sh("commit", "-qam", "other")
		r.sh("checkout", "-q", "main")
		r.put("c.txt", "main\n")
		r.sh("commit", "-qam", "main")
		_, _ = r.run("merge", "other") // conflicts: exits 1
		n := 0
		for _, p := range r.list().Paths {
			if p == "c.txt" {
				n++
			}
		}
		if n != 1 {
			t.Errorf("c.txt listed %d times", n)
		}
	})
	t.Run("a lowered cap reports Truncated", func(t *testing.T) {
		old := maxPaths
		maxPaths = 3
		t.Cleanup(func() { maxPaths = old })
		r := newRepo(t, true)
		for i := range 6 {
			r.put(fmt.Sprintf("f%d.txt", i), "x")
		}
		pl := r.list()
		if !pl.Truncated || len(pl.Paths) != 3 {
			t.Errorf("list = %+v", pl)
		}
	})
	t.Run("50,000 files list quickly", func(t *testing.T) {
		if testing.Short() {
			t.Skip("short")
		}
		r := newRepo(t, true)
		for i := range 100 {
			if err := os.MkdirAll(filepath.Join(r.root, fmt.Sprintf("d%d", i)), 0o750); err != nil {
				t.Fatal(err)
			}
		}
		for i := range 50_000 {
			p := filepath.Join(r.root, fmt.Sprintf("d%d", i%100), fmt.Sprintf("f%d.txt", i))
			if err := os.WriteFile(p, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		start := time.Now()
		pl := r.list()
		took := time.Since(start)
		t.Logf("50k files listed in %s", took)
		if len(pl.Paths) != 50_001 || pl.Truncated {
			t.Errorf("got %d paths, truncated %v", len(pl.Paths), pl.Truncated)
		}
		if took > 2*time.Second {
			t.Errorf("took %s, want < 2s", took)
		}
	})
}

func TestListPathsWalk(t *testing.T) {
	isolateGit(t)
	root := filepath.Join(t.TempDir(), "plain")
	for _, f := range []string{"a.txt", "sub/b.txt", "node_modules/x/y.js", "sub/node_modules/z.js"} {
		p := filepath.Join(root, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p := newProjects(Settings{})
	t.Cleanup(func() { _ = p.ServiceShutdown() })
	if err := p.Add(root); err != nil {
		t.Fatal(err)
	}
	g := newGit(p)
	pl, err := listPaths(context.Background(), g.files(), g, root)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(pl.Paths)
	if pl.Source != "walk" || !slices.Equal(pl.Paths, []string{"a.txt", "sub/b.txt"}) {
		t.Errorf("list = %+v", pl)
	}
}

func TestListPathsTaskWorktree(t *testing.T) {
	p, _, wt := worktreeFixture(t)
	g := newGit(p)
	pl, err := listPaths(context.Background(), g.files(), g, wt)
	if err != nil {
		t.Fatal(err)
	}
	if pl.Source != "git" || len(pl.Paths) == 0 {
		t.Errorf("list = %+v", pl)
	}
}
