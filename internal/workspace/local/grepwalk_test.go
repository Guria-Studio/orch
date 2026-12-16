package local

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// walkFixture is a folder without git and a job on it.
type walkFixture struct {
	dir string
	job searchJob
}

func newWalkFixture(t *testing.T, files map[string]string) *walkFixture {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		writeWalkFile(t, dir, name, body)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return &walkFixture{dir: dir, job: searchJob{Path: dir, Root: root}}
}

func writeWalkFile(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// search runs walkEngine and returns the files it emitted by path.
func (fx *walkFixture) search(t *testing.T, ctx context.Context, q string, matchCase bool) (map[string]SearchFile, string, error) {
	t.Helper()
	fx.job.Query, fx.job.MatchCase = q, matchCase
	got := map[string]SearchFile{}
	trunc, err := walkEngine(ctx, fx.job, func(f SearchFile) bool {
		if _, dup := got[f.Path]; dup {
			t.Errorf("%s emitted twice", f.Path)
		}
		got[f.Path] = f
		return true
	})
	return got, trunc, err
}

func walkFound(m map[string]SearchFile) []string {
	out := make([]string, 0, len(m))
	for p := range m {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

func wantWalk(t *testing.T, got map[string]SearchFile, want ...string) {
	t.Helper()
	slices.Sort(want)
	if g := walkFound(got); !slices.Equal(g, want) {
		t.Errorf("files = %v, want %v", g, want)
	}
}

func TestWalkCaseIgnoredAndMatchCase(t *testing.T) {
	fx := newWalkFixture(t, map[string]string{
		"a.txt":     "first\nHello World\n",
		"sub/b.txt": "hello there\nnothing\n",
		"c.txt":     "no match\n",
	})
	got, trunc, err := fx.search(t, context.Background(), "hello", false)
	if err != nil || trunc != "" {
		t.Fatalf("err=%v trunc=%q", err, trunc)
	}
	wantWalk(t, got, "a.txt", "sub/b.txt")
	m := got["a.txt"].Matches
	if len(m) != 1 || m[0].Line != 2 || m[0].Column != 1 || m[0].Text != "Hello World" || m[0].Ranges[0] != [2]int{0, 5} {
		t.Errorf("a.txt matches = %+v", m)
	}

	got, _, err = fx.search(t, context.Background(), "hello", true)
	if err != nil {
		t.Fatal(err)
	}
	wantWalk(t, got, "sub/b.txt")
}

func TestWalkQueryIsLiteral(t *testing.T) {
	fx := newWalkFixture(t, map[string]string{
		"dot.txt":   "a.b\n",
		"other.txt": "axb\n",
	})
	got, _, err := fx.search(t, context.Background(), "a.b", true)
	if err != nil {
		t.Fatal(err)
	}
	wantWalk(t, got, "dot.txt")
}

func TestWalkSkipsBinaryAndLargeFiles(t *testing.T) {
	fx := newWalkFixture(t, map[string]string{
		"ok.txt":     "needle\n",
		"nul.bin":    "needle\x00more\n",
		"big.txt":    strings.Repeat("needle\n", 2<<20/7+1),
		"exact.txt":  "needle\n" + strings.Repeat("x", MaxRead-len("needle\n")),
		"late.txt":   strings.Repeat("a", 9000) + "\x00needle\n",
		"toobig.txt": "needle\n" + strings.Repeat("x", MaxRead),
	})
	got, _, err := fx.search(t, context.Background(), "needle", true)
	if err != nil {
		t.Fatal(err)
	}
	// A NUL past the first 8 KiB does not make a file binary (the editor's rule).
	wantWalk(t, got, "ok.txt", "exact.txt", "late.txt")
}

func TestWalkSkipsGitAndNodeModules(t *testing.T) {
	fx := newWalkFixture(t, map[string]string{
		"src/a.txt":                   "needle\n",
		"node_modules/pkg/i.js":       "needle\n",
		"src/node_modules/pkg/i.js":   "needle\n",
		".git/config":                 "needle\n",
		"src/.git/HEAD":               "needle\n",
		"src/not_node_modules/ok.txt": "needle\n",
	})
	got, _, err := fx.search(t, context.Background(), "needle", true)
	if err != nil {
		t.Fatal(err)
	}
	wantWalk(t, got, "src/a.txt", "src/not_node_modules/ok.txt")
}

func TestWalkDoesNotFollowSymlinksOut(t *testing.T) {
	outside := t.TempDir()
	writeWalkFile(t, outside, "secret.txt", "needle\n")
	writeWalkFile(t, outside, "deep/more.txt", "needle\n")
	fx := newWalkFixture(t, map[string]string{"in.txt": "needle\n"})
	for name, target := range map[string]string{
		"linkdir":  outside,
		"linkfile": filepath.Join(outside, "secret.txt"),
	} {
		if err := os.Symlink(target, filepath.Join(fx.dir, name)); err != nil {
			t.Skipf("no symlinks: %v", err)
		}
	}
	got, _, err := fx.search(t, context.Background(), "needle", true)
	if err != nil {
		t.Fatal(err)
	}
	wantWalk(t, got, "in.txt")
}

func TestWalkStopsWhenEmitReturnsFalse(t *testing.T) {
	files := map[string]string{}
	for i := range 200 {
		files[fmt.Sprintf("d%d/f%d.txt", i%10, i)] = "needle\n"
	}
	fx := newWalkFixture(t, files)
	fx.job.Query, fx.job.MatchCase = "needle", true
	calls := 0
	_, err := walkEngine(context.Background(), fx.job, func(SearchFile) bool {
		calls++
		return false
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Errorf("emit called %d times, want 1 (it returned false the first time)", calls)
	}
}

func TestWalkCancelledContextEmitsNothing(t *testing.T) {
	files := map[string]string{}
	for i := range 100 {
		files[fmt.Sprintf("f%d.txt", i)] = "needle\n"
	}
	fx := newWalkFixture(t, files)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, _, _ := fx.search(t, ctx, "needle", true)
	if len(got) != 0 {
		t.Errorf("a cancelled search emitted %d files", len(got))
	}
}

func TestWalkCancelMidwayReturns(t *testing.T) {
	files := map[string]string{}
	for i := range 3000 {
		files[fmt.Sprintf("d%d/f%d.txt", i%20, i)] = "needle\n"
	}
	fx := newWalkFixture(t, files)
	fx.job.Query, fx.job.MatchCase = "needle", true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	n := 0
	_, err := walkEngine(ctx, fx.job, func(SearchFile) bool {
		n++
		if n == 5 {
			cancel() // emit still says true: the engine must see ctx on its own
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	// Returning at all is the point; only the files already in flight may follow.
	if n >= len(files) {
		t.Errorf("emitted %d of %d files after cancel", n, len(files))
	}
}

func TestWalkTenThousandFiles(t *testing.T) {
	files := map[string]string{}
	for i := range 10000 {
		body := "line one\nline two\n"
		if i%100 == 0 {
			body += "needle here\n"
		}
		files[fmt.Sprintf("d%d/e%d/f%d.txt", i%50, i%7, i)] = body
	}
	fx := newWalkFixture(t, files)
	got, trunc, err := fx.search(t, context.Background(), "needle", true)
	if err != nil || trunc != "" {
		t.Fatalf("err=%v trunc=%q", err, trunc)
	}
	if len(got) != 100 {
		t.Errorf("found %d files, want 100", len(got))
	}
}

func TestWalkNonASCIIFold(t *testing.T) {
	fx := newWalkFixture(t, map[string]string{"u.txt": "ÁRBOL y 😀 árbol\n"})
	got, _, err := fx.search(t, context.Background(), "árbol", false)
	if err != nil {
		t.Fatal(err)
	}
	wantWalk(t, got, "u.txt")
	if n := len(got["u.txt"].Matches); n != 1 {
		t.Errorf("matches = %d, want 1 line", n)
	}
}

func TestWalkEmptyQueryFindsNothing(t *testing.T) {
	fx := newWalkFixture(t, map[string]string{"a.txt": "x\n"})
	got, _, err := fx.search(t, context.Background(), "", true)
	if err != nil || len(got) != 0 {
		t.Errorf("got=%v err=%v", got, err)
	}
}
