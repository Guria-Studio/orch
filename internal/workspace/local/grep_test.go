package local

import (
	"context"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// grepFixture is a throwaway repository and a job on it. started and finished
// count the git processes the engine ran: equal once the engine has returned
// means none is left behind (runGit returns only after the process is reaped).
type grepFixture struct {
	r                 *gitRepo
	job               searchJob
	started, finished atomic.Int32
}

func newGrepFixture(t *testing.T) *grepFixture {
	t.Helper()
	r := newGitRepo(t, false)
	fx := &grepFixture{r: r}
	inner := r.g.run
	r.g.run = func(ctx context.Context, c gitCall) (gitOut, error) {
		fx.started.Add(1)
		defer fx.finished.Add(1)
		return inner(ctx, c)
	}
	root, err := os.OpenRoot(r.root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	fx.job = searchJob{Path: r.root, Root: root, Git: r.g.GitService}
	return fx
}

// search runs the engine and returns the files it emitted by path.
func (fx *grepFixture) search(t *testing.T, ctx context.Context, q string, matchCase bool) (map[string]SearchFile, string, error) {
	t.Helper()
	fx.job.Query, fx.job.MatchCase = q, matchCase
	got := map[string]SearchFile{}
	trunc, err := grepEngine(ctx, fx.job, func(f SearchFile) bool {
		if _, dup := got[f.Path]; dup {
			t.Errorf("%s emitted twice", f.Path)
		}
		got[f.Path] = f
		return true
	})
	if fx.started.Load() != fx.finished.Load() {
		t.Errorf("%d git processes started, %d finished", fx.started.Load(), fx.finished.Load())
	}
	return got, trunc, err
}

func grepPaths(m map[string]SearchFile) []string {
	out := make([]string, 0, len(m))
	for p := range m {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

func TestGrepFindsFuzzyScoreIgnoringCase(t *testing.T) {
	fx := newGrepFixture(t)
	fx.r.put("src/a.ts", "const x = 1\nexport function fuzzyScore(q) {}\n\nfuzzyScore(x)\n")
	fx.r.sh("add", ".")

	got, trunc, err := fx.search(t, context.Background(), "fuzzyscore", false)
	if err != nil || trunc != "" {
		t.Fatalf("err = %v, truncated = %q", err, trunc)
	}
	f, ok := got["src/a.ts"]
	if !ok || len(f.Matches) != 2 {
		t.Fatalf("got %v", got)
	}
	m := f.Matches[0]
	if m.Line != 2 || m.Column != 17 || m.Text != "export function fuzzyScore(q) {}" || len(m.Ranges) != 1 || m.Ranges[0] != [2]int{16, 26} {
		t.Errorf("first match = %+v", m)
	}
	if f.Matches[1].Line != 4 {
		t.Errorf("second match line = %d; want 4", f.Matches[1].Line)
	}
}

func TestGrepMatchCaseDoesNotFindOtherCasing(t *testing.T) {
	fx := newGrepFixture(t)
	fx.r.put("a.ts", "fuzzyScore\n")
	fx.r.sh("add", ".")

	if got, _, err := fx.search(t, context.Background(), "fuzzyscore", true); err != nil || len(got) != 0 {
		t.Errorf("match case found %v, %v", grepPaths(got), err)
	}
	if got, _, err := fx.search(t, context.Background(), "fuzzyScore", true); err != nil || len(got) != 1 {
		t.Errorf("exact casing found %v, %v", grepPaths(got), err)
	}
}

func TestGrepQueryIsLiteralNotAPattern(t *testing.T) {
	fx := newGrepFixture(t)
	fx.r.put("lit.txt", "a.b\n")
	fx.r.put("other.txt", "axb\n")
	fx.r.sh("add", ".")

	got, _, err := fx.search(t, context.Background(), "a.b", true)
	if err != nil || !slices.Equal(grepPaths(got), []string{"lit.txt"}) {
		t.Errorf("a.b found %v, %v; want only lit.txt", grepPaths(got), err)
	}
}

func TestGrepFlagLikeQueryIsData(t *testing.T) {
	fx := newGrepFixture(t)
	fx.r.put("flag.txt", "use -p here\n")
	fx.r.put("no.txt", "nothing\n")
	fx.r.sh("add", ".")

	for _, q := range []string{"-p", "--force"} {
		got, _, err := fx.search(t, context.Background(), q, true)
		if err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		want := []string{"flag.txt"}
		if q == "--force" {
			want = nil
		}
		if !slices.Equal(grepPaths(got), want) {
			t.Errorf("%q found %v; want %v", q, grepPaths(got), want)
		}
	}
}

func TestGrepSkipsBinaryFile(t *testing.T) {
	fx := newGrepFixture(t)
	fx.r.put("bin.dat", "head\x00\x01 needle tail\n")
	fx.r.put("text.txt", "needle\n")
	fx.r.sh("add", ".")

	got, _, err := fx.search(t, context.Background(), "needle", true)
	if err != nil || !slices.Equal(grepPaths(got), []string{"text.txt"}) {
		t.Errorf("found %v, %v; want only text.txt", grepPaths(got), err)
	}
}

func TestGrepSkipsFileOverMaxRead(t *testing.T) {
	fx := newGrepFixture(t)
	big := "needle\n" + strings.Repeat("x", 2<<20) + "\n"
	fx.r.put("big.txt", big)
	fx.r.put("small.txt", "needle\n")
	fx.r.sh("add", ".")

	got, _, err := fx.search(t, context.Background(), "needle", true)
	if err != nil || !slices.Equal(grepPaths(got), []string{"small.txt"}) {
		t.Errorf("found %v, %v; want only small.txt", grepPaths(got), err)
	}
}

func TestGrepListsUntrackedButNotIgnored(t *testing.T) {
	fx := newGrepFixture(t)
	fx.r.put(".gitignore", "ignored.txt\n")
	fx.r.put("tracked.txt", "needle\n")
	fx.r.sh("add", ".")
	fx.r.put("untracked.txt", "needle\n")
	fx.r.put("ignored.txt", "needle\n")

	got, _, err := fx.search(t, context.Background(), "needle", true)
	if err != nil || !slices.Equal(grepPaths(got), []string{"tracked.txt", "untracked.txt"}) {
		t.Errorf("found %v, %v", grepPaths(got), err)
	}
}

func TestGrepSkipsTrackedNodeModules(t *testing.T) {
	fx := newGrepFixture(t)
	fx.r.put(".gitignore", "node_modules/\n")
	fx.r.put("node_modules/pkg/index.js", "needle\n")
	fx.r.put("web/node_modules/x.js", "needle\n")
	fx.r.put("src/a.js", "needle\n")
	fx.r.sh("add", "-f", "node_modules/pkg/index.js", "web/node_modules/x.js")
	fx.r.sh("add", ".")

	got, _, err := fx.search(t, context.Background(), "needle", true)
	if err != nil || !slices.Equal(grepPaths(got), []string{"src/a.js"}) {
		t.Errorf("found %v, %v; want only src/a.js", grepPaths(got), err)
	}
}

func TestGrepStopsWhenEmitSaysSo(t *testing.T) {
	fx := newGrepFixture(t)
	for i := 0; i < 30; i++ {
		fx.r.put("f"+string(rune('a'+i%26))+string(rune('a'+i/26))+".txt", "needle\n")
	}
	fx.r.sh("add", ".")
	fx.job.Query, fx.job.MatchCase = "needle", true

	calls := 0
	_, err := grepEngine(context.Background(), fx.job, func(SearchFile) bool {
		calls++
		return false
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Errorf("emit called %d times after it returned false; want 1", calls)
	}
	if fx.started.Load() != fx.finished.Load() {
		t.Errorf("%d git processes started, %d finished", fx.started.Load(), fx.finished.Load())
	}
}

func TestGrepCancelledContextReturnsAndLeavesNoProcess(t *testing.T) {
	fx := newGrepFixture(t)
	for i := 0; i < 30; i++ {
		fx.r.put("f"+string(rune('a'+i%26))+string(rune('a'+i/26))+".txt", "needle\n")
	}
	fx.r.sh("add", ".")

	ctx, cancel := context.WithCancel(context.Background())
	fx.job.Query, fx.job.MatchCase = "needle", true
	calls := 0
	_, _ = grepEngine(ctx, fx.job, func(SearchFile) bool {
		calls++
		cancel() // cancelled while git is still streaming
		return true
	})
	cancel()
	if fx.started.Load() != fx.finished.Load() {
		t.Errorf("%d git processes started, %d finished", fx.started.Load(), fx.finished.Load())
	}

	// Cancelled before it starts: nothing is emitted.
	calls = 0
	_, _ = grepEngine(ctx, fx.job, func(SearchFile) bool { calls++; return true })
	if calls != 0 {
		t.Errorf("a cancelled context still emitted %d files", calls)
	}
	if fx.started.Load() != fx.finished.Load() {
		t.Errorf("%d git processes started, %d finished", fx.started.Load(), fx.finished.Load())
	}
}

func TestGrepNoMatchIsNotAnError(t *testing.T) {
	fx := newGrepFixture(t)
	fx.r.put("a.txt", "hello\n")
	fx.r.sh("add", ".")

	got, trunc, err := fx.search(t, context.Background(), "absent", true)
	if err != nil || trunc != "" || len(got) != 0 {
		t.Errorf("got %v, %q, %v", grepPaths(got), trunc, err)
	}
}

func TestGrepGitMissingIsCoded(t *testing.T) {
	fx := newGrepFixture(t)
	fx.r.put("a.txt", "hello\n")
	fx.r.sh("add", ".")
	t.Setenv("PATH", "")

	_, _, err := fx.search(t, context.Background(), "hello", true)
	if code, _ := workspace.CodeOf(err); code != "git.missing" {
		t.Errorf("err = %v; want code git.missing", err)
	}
}

func TestGrepReachingTheOutputCapReportsOutput(t *testing.T) {
	fx := newGrepFixture(t)
	fx.r.put("a.txt", "needle\nneedle\nneedle\n")
	fx.r.sh("add", ".")
	// searchMaxOut is a var-free const in production; shrink it through the
	// engine's own seam so the test needs no 32 MiB of output.
	old := searchMaxOut
	searchMaxOut = 8
	t.Cleanup(func() { searchMaxOut = old })

	_, trunc, err := fx.search(t, context.Background(), "needle", true)
	if err != nil || trunc != "output" {
		t.Errorf("truncated = %q, err = %v; want output", trunc, err)
	}
}
