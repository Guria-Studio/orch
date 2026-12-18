package local

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// listOf runs listPaths on a repo made by newRepo.
func listOf(t *testing.T, r *gitRepo) PathList {
	t.Helper()
	list, err := listRoot(context.Background(), r.g.GitService, r.root)
	if err != nil {
		t.Fatalf("listPaths: %v", err)
	}
	return list
}

// listRoot is listPaths on root, opened as Admit would hand it over.
func listRoot(ctx context.Context, g *GitService, root string) (PathList, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return PathList{}, err
	}
	return listPaths(ctx, r, g, root)
}

// plainFolder is a folder with no git, with files made, and a GitService.
func plainFolder(t *testing.T, files map[string]string) (*GitService, string) {
	t.Helper()
	isolateGit(t)
	root := t.TempDir()
	for rel, body := range files {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return newGitT(fixedRoots(nil, []string{root})).GitService, root
}

func TestListPathsGit(t *testing.T) {
	r := newGitRepo(t, true)
	r.put(".gitignore", "ignored.txt\nbuild/\n")
	r.put("ignored.txt", "x")
	r.put("build/out.js", "x")
	r.put("untracked.txt", "x")
	r.put("src/a.go", "x")
	r.sh("add", ".gitignore", "src")
	list := listOf(t, r)
	if list.Source != "git" || list.Truncated {
		t.Errorf("Source/Truncated = %q/%v; want git/false", list.Source, list.Truncated)
	}
	for _, want := range []string{"README.md", ".gitignore", "untracked.txt", "src/a.go"} {
		if !slices.Contains(list.Paths, want) {
			t.Errorf("Paths = %v; want %s in it", list.Paths, want)
		}
	}
	for _, bad := range []string{"ignored.txt", "build/out.js"} {
		if slices.Contains(list.Paths, bad) {
			t.Errorf("Paths = %v; %s is ignored and must not be listed", list.Paths, bad)
		}
	}
}

func TestListPathsGitDropsNodeModulesEvenWhenTracked(t *testing.T) {
	r := newGitRepo(t, true)
	r.put("node_modules/pkg/index.js", "x")
	r.put("web/node_modules/pkg/index.js", "x")
	r.put("keep.js", "x")
	r.sh("add", "-f", "node_modules", "web/node_modules", "keep.js")
	list := listOf(t, r)
	if !slices.Contains(list.Paths, "keep.js") {
		t.Errorf("Paths = %v; want keep.js", list.Paths)
	}
	for _, p := range list.Paths {
		if slices.Contains(strings.Split(p, "/"), "node_modules") {
			t.Errorf("Paths lists %s; node_modules is dropped", p)
		}
	}
}

func TestListPathsNothingUnderDotGit(t *testing.T) {
	r := newGitRepo(t, true)
	// git itself refuses to track a .git segment; a nested clone's folder is
	// the closest a working tree gets. None of it may reach the list.
	r.put("nested/.git/config", "x")
	r.put("nested/ok.txt", "x")
	list := listOf(t, r)
	if !slices.Contains(list.Paths, "nested/ok.txt") {
		t.Errorf("Paths = %v; want nested/ok.txt", list.Paths)
	}
	for _, p := range list.Paths {
		if slices.Contains(strings.Split(p, "/"), ".git") {
			t.Errorf("Paths lists %s; .git is dropped", p)
		}
	}
}

func TestHasSkippedSegment(t *testing.T) {
	for p, want := range map[string]bool{
		".git/config": true, "a/.git/x": true, "node_modules/p/i.js": true, "a/node_modules/x": true,
		"a.git/x": false, ".github/ci.yml": false, "src/node_modules_x/a": false, "a/b.go": false,
	} {
		if got := hasSkippedSegment(p); got != want {
			t.Errorf("hasSkippedSegment(%q) = %v; want %v", p, got, want)
		}
	}
}

func TestListPathsUnmergedOnce(t *testing.T) {
	r := newGitRepo(t, true)
	r.put("both.txt", "base\n")
	r.sh("add", ".")
	r.sh("commit", "-q", "-m", "base")
	r.sh("checkout", "-q", "-b", "other")
	r.put("both.txt", "other\n")
	r.sh("commit", "-qam", "other")
	r.sh("checkout", "-q", "main")
	r.put("both.txt", "main\n")
	r.sh("commit", "-qam", "main")
	_, _ = r.run("merge", "other") // conflicts: exits 1
	n := 0
	for _, p := range listOf(t, r).Paths {
		if p == "both.txt" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("both.txt listed %d times; want once", n)
	}
}

func TestListPathsWalkWithoutGit(t *testing.T) {
	g, root := plainFolder(t, map[string]string{
		"a.txt":                     "x",
		"sub/b.txt":                 "x",
		"node_modules/pkg/i.js":     "x",
		"sub/node_modules/pkg/i.js": "x",
	})
	list, err := listRoot(context.Background(), g, root)
	if err != nil {
		t.Fatal(err)
	}
	got := slices.Clone(list.Paths)
	slices.Sort(got)
	if want := []string{"a.txt", "sub/b.txt"}; !slices.Equal(got, want) || list.Source != "walk" || list.Truncated {
		t.Errorf("list = %+v; want walk, %v, not truncated", list, want)
	}
}

func TestListPathsTaskWorktreeThroughGit(t *testing.T) {
	roots, _, wt := worktreeFixture(t)
	list, err := listRoot(context.Background(), newGitT(roots).GitService, wt)
	if err != nil {
		t.Fatal(err)
	}
	if list.Source != "git" || !slices.Contains(list.Paths, "tasks.json") {
		t.Errorf("list = %+v; want git and tasks.json", list)
	}
}

func TestListPathsGitMissing(t *testing.T) {
	r := newGitRepo(t, true)
	r.g.run = func(context.Context, gitCall) (gitOut, error) { return gitOut{}, errGitMissing }
	_, err := listRoot(context.Background(), r.g.GitService, r.root)
	if code, _ := workspace.CodeOf(err); code != "git.missing" {
		t.Errorf("err = %v; want git.missing", err)
	}
}

func TestListPathsTruncatedAtCap(t *testing.T) {
	r := newGitRepo(t, true)
	for i := range 5 {
		r.put(fmt.Sprintf("f%d.txt", i), "x")
	}
	old := maxPaths
	maxPaths = 3
	t.Cleanup(func() { maxPaths = old })
	list := listOf(t, r)
	if !list.Truncated || len(list.Paths) != 3 {
		t.Errorf("git: Truncated=%v len=%d; want true and 3", list.Truncated, len(list.Paths))
	}

	// the walk obeys the same cap
	g, root := plainFolder(t, map[string]string{"w0": "x", "w1": "x", "w2": "x", "w3": "x", "w4": "x"})
	wl, err := listRoot(context.Background(), g, root)
	if err != nil {
		t.Fatal(err)
	}
	if wl.Source != "walk" || !wl.Truncated || len(wl.Paths) != 3 {
		t.Errorf("walk: %+v; want walk, truncated, 3 paths", wl)
	}
}

func TestListPathsTruncatedAtOutputCap(t *testing.T) {
	r := newGitRepo(t, true)
	for i := range 20 {
		r.put(fmt.Sprintf("file-with-a-long-name-%02d.txt", i), "x")
	}
	old := pathsMaxOut
	pathsMaxOut = 100
	t.Cleanup(func() { pathsMaxOut = old })
	list := listOf(t, r)
	if !list.Truncated || len(list.Paths) == 0 || len(list.Paths) >= 20 {
		t.Errorf("Truncated=%v len=%d; want a partial, truncated list", list.Truncated, len(list.Paths))
	}
}

func TestListPathsCancelledContextTruncates(t *testing.T) {
	r := newGitRepo(t, true)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	list, err := listRoot(ctx, r.g.GitService, r.root)
	if err != nil {
		t.Fatalf("listPaths: %v", err)
	}
	if !list.Truncated {
		t.Errorf("list = %+v; a cancelled context reports Truncated", list)
	}
}

func TestListPaths50kFiles(t *testing.T) {
	if testing.Short() {
		t.Skip("50k files")
	}
	r := newGitRepo(t, false)
	const n = 50_000
	for d := range 50 {
		dir := filepath.Join(r.root, fmt.Sprintf("d%02d", d))
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		for i := range n / 50 {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%04d.txt", i)), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	r.sh("add", ".")
	start := time.Now()
	list := listOf(t, r)
	took := time.Since(start)
	t.Logf("listPaths of %d files: %v", len(list.Paths), took)
	if len(list.Paths) != n || list.Truncated {
		t.Fatalf("len=%d truncated=%v; want %d and false", len(list.Paths), list.Truncated, n)
	}
	if took > 2*time.Second {
		t.Errorf("took %v; want under 2s", took)
	}
}
