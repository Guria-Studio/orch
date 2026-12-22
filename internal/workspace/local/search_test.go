package local

import (
	"context"
	"errors"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

func newTestSearch(roots Roots) *SearchService {
	return NewSearch(SearchOptions{
		Admit: func(ctx context.Context, root string) (*os.Root, error) { return Admit(ctx, roots, root) },
		Git:   newGitT(roots).GitService,
	})
}

func TestSearchPathsOnAddedFolder(t *testing.T) {
	roots, proj, _ := worktreeFixture(t)
	s := newTestSearch(roots)
	list, err := s.Paths(bg, proj)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Paths) == 0 || list.Source == "" {
		t.Fatalf("Paths = %+v; want some paths and a Source", list)
	}
	if !slices.Contains(list.Paths, "tasks.json") {
		t.Errorf("Paths = %v; want tasks.json in it", list.Paths)
	}
}

func TestSearchPathsOnTaskWorktree(t *testing.T) {
	roots, _, wt := worktreeFixture(t)
	s := newTestSearch(roots)
	list, err := s.Paths(bg, wt)
	if err != nil {
		t.Fatalf("Paths on a task worktree: %v", err)
	}
	if len(list.Paths) == 0 || list.Source == "" {
		t.Errorf("Paths = %+v; want some paths and a Source", list)
	}
}

func TestSearchPathsRefusesAFolderNotAdded(t *testing.T) {
	roots, _, _ := worktreeFixture(t)
	s := newTestSearch(roots)
	_, err := s.Paths(bg, t.TempDir())
	if code, _ := workspace.CodeOf(err); code != "files.not_added" {
		t.Errorf("Paths on a stranger = %v; want files.not_added", err)
	}
}

// ---- Start / Cancel ----

// evLog records the "search" events and wakes waiters on every one, so tests
// wait on what the code signals and never on elapsed time. The 5 s timer is
// only a guard that fails a test which would otherwise hang.
type evLog struct {
	mu   sync.Mutex
	cond *sync.Cond
	evs  []SearchEvent
}

func newEvLog() *evLog {
	l := &evLog{}
	l.cond = sync.NewCond(&l.mu)
	return l
}

func (l *evLog) add(e SearchEvent) {
	l.mu.Lock()
	l.evs = append(l.evs, e)
	l.mu.Unlock()
	l.cond.Broadcast()
}

func filterID(evs []SearchEvent, id string) []SearchEvent {
	var out []SearchEvent
	for _, e := range evs {
		if e.ID == id {
			out = append(out, e)
		}
	}
	return out
}

func (l *evLog) forID(id string) []SearchEvent {
	l.mu.Lock()
	defer l.mu.Unlock()
	return filterID(l.evs, id)
}

// waitFor blocks until pred holds for the events of id, then returns them.
func (l *evLog) waitFor(t *testing.T, id, what string, pred func([]SearchEvent) bool) []SearchEvent {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	expired := false
	guard := time.AfterFunc(5*time.Second, func() {
		l.mu.Lock()
		expired = true
		l.mu.Unlock()
		l.cond.Broadcast()
	})
	defer guard.Stop()
	for !pred(filterID(l.evs, id)) {
		if expired {
			t.Fatalf("waiting for %s of %s; got %+v", what, id, filterID(l.evs, id))
		}
		l.cond.Wait()
	}
	return filterID(l.evs, id)
}

func (l *evLog) waitDone(t *testing.T, id string) []SearchEvent {
	t.Helper()
	return l.waitFor(t, id, "Done", func(evs []SearchEvent) bool {
		return len(evs) > 0 && evs[len(evs)-1].Done
	})
}

func oneFile(n int) SearchFile {
	return SearchFile{Path: "f.txt", Matches: make([]SearchMatch, n)}
}

func lineCount(evs []SearchEvent) int {
	n := 0
	for _, e := range evs {
		for _, f := range e.Files {
			n += len(f.Matches)
		}
	}
	return n
}

func nopEngine(context.Context, searchJob, func(SearchFile) bool) (string, error) { return "", nil }

func startFixture(t *testing.T, eng engine) (*SearchService, *evLog, string) {
	t.Helper()
	roots, proj, _ := worktreeFixture(t)
	s := newTestSearch(roots)
	log := newEvLog()
	s.engineFor = func(bool) engine { return eng }
	t.Cleanup(s.wg.Wait)
	return s, log, proj
}

func funcName(f any) string {
	return runtime.FuncForPC(reflect.ValueOf(f).Pointer()).Name()
}

func TestSearchStartReturnsBeforeEngineFinishes(t *testing.T) {
	release := make(chan struct{})
	s, log, proj := startFixture(t, func(ctx context.Context, _ searchJob, emit func(SearchFile) bool) (string, error) {
		<-release
		emit(oneFile(1))
		return "", nil
	})
	// The engine is blocked on release, so Start returning at all proves it
	// does not wait for the engine.
	if err := s.Start(bg, "a", proj, "q", false, log.add); err != nil {
		t.Fatal(err)
	}
	if got := log.forID("a"); len(got) != 0 {
		t.Fatalf("emitted before the engine finished: %+v", got)
	}
	close(release)
	evs := log.waitDone(t, "a")
	if got := evs[len(evs)-1]; !got.Done || got.Error != "" {
		t.Errorf("final = %+v", got)
	}
}

func TestSearchEventsCarryIDBatchAndEndWithOneDone(t *testing.T) {
	s, log, proj := startFixture(t, func(ctx context.Context, _ searchJob, emit func(SearchFile) bool) (string, error) {
		for i := 0; i < 5; i++ {
			emit(oneFile(100)) // 500 lines: a batch every 200 matches
		}
		return "", nil
	})
	if err := s.Start(bg, "run-1", proj, "q", false, log.add); err != nil {
		t.Fatal(err)
	}
	log.waitDone(t, "run-1")
	s.wg.Wait() // nothing can follow Done
	evs := log.forID("run-1")
	dones := 0
	for _, e := range evs {
		if e.ID != "run-1" {
			t.Errorf("event id = %q", e.ID)
		}
		if e.Done {
			dones++
		}
	}
	if dones != 1 || !evs[len(evs)-1].Done {
		t.Errorf("Done events = %d (last done %v); want exactly one, last", dones, evs[len(evs)-1].Done)
	}
	if lines := lineCount(evs); lines != 500 {
		t.Errorf("lines delivered = %d; want 500", lines)
	}
	if len(evs) < 3 {
		t.Errorf("events = %d; want batches (>= 2 data + Done)", len(evs))
	}
}

func TestSearchSplitsAnOversizedFileAtTheBatchBoundary(t *testing.T) {
	s, log, proj := startFixture(t, func(ctx context.Context, _ searchJob, emit func(SearchFile) bool) (string, error) {
		emit(oneFile(500)) // one file: must still leave as 200 + 200 + 100
		return "", nil
	})
	if err := s.Start(bg, "a", proj, "q", false, log.add); err != nil {
		t.Fatal(err)
	}
	evs := log.waitDone(t, "a")
	var sizes []int
	for _, e := range evs {
		if n := lineCount([]SearchEvent{e}); n > 0 {
			sizes = append(sizes, n)
		}
	}
	if !slices.Equal(sizes, []int{200, 200, 100}) {
		t.Errorf("batch sizes = %v; want [200 200 100]", sizes)
	}
}

func TestSearchFlushesOnTheTimerBeforeTheEngineReturns(t *testing.T) {
	release := make(chan struct{})
	s, log, proj := startFixture(t, func(ctx context.Context, _ searchJob, emit func(SearchFile) bool) (string, error) {
		emit(oneFile(3)) // far under 200: only the ticker can send it
		<-release
		return "", nil
	})
	if err := s.Start(bg, "a", proj, "q", false, log.add); err != nil {
		t.Fatal(err)
	}
	evs := log.waitFor(t, "a", "a data event while the engine runs", func(evs []SearchEvent) bool {
		return lineCount(evs) > 0
	})
	if evs[0].Done || lineCount(evs) != 3 {
		t.Errorf("events = %+v; want the 3 lines, not Done", evs)
	}
	close(release)
	log.waitDone(t, "a")
}

func TestSearchSecondStartCancelsFirst(t *testing.T) {
	started := make(chan struct{})
	seen := make(chan struct{})
	exited := make(chan struct{})
	var mu sync.Mutex
	first := true
	s, log, proj := startFixture(t, func(ctx context.Context, _ searchJob, emit func(SearchFile) bool) (string, error) {
		mu.Lock()
		isFirst := first
		first = false
		mu.Unlock()
		if !isFirst {
			return "", nil
		}
		defer close(exited)
		emit(oneFile(1))
		close(started)
		<-ctx.Done()
		close(seen)
		emit(oneFile(1))
		return "", ctx.Err()
	})
	if err := s.Start(bg, "one", proj, "q", false, log.add); err != nil {
		t.Fatal(err)
	}
	<-started
	if err := s.Start(bg, "two", proj, "q", false, log.add); err != nil {
		t.Fatal(err)
	}
	// No event of "one" may exist from here on: Start returned.
	n := len(log.forID("one"))
	select {
	case <-seen:
	case <-time.After(time.Second):
		t.Fatal("first engine did not see ctx.Done within 1 s")
	}
	<-exited
	log.waitDone(t, "two")
	s.wg.Wait()
	if got := len(log.forID("one")); got != n {
		t.Errorf("events of the first id grew after the second Start: %d -> %d", n, got)
	}
	for _, e := range log.forID("one") {
		if e.Done {
			t.Errorf("a superseded search emitted Done: %+v", e)
		}
	}
}

// A scope supersedes only its own search: a Start on another scope, or a
// Cancel of the id there, leaves it running (#819).
func TestSearchScopesDoNotSupersedeEachOther(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	s, log, proj := startFixture(t, func(ctx context.Context, job searchJob, emit func(SearchFile) bool) (string, error) {
		if job.Query == "held" {
			started <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		emit(oneFile(1))
		return "", nil
	})
	a, b := s.Scoped(), s.Scoped()
	t.Cleanup(a.wg.Wait)
	t.Cleanup(b.wg.Wait)
	if err := a.Start(bg, "a", proj, "held", false, log.add); err != nil {
		t.Fatal(err)
	}
	<-started
	if err := b.Start(bg, "b", proj, "q", false, log.add); err != nil {
		t.Fatal(err)
	}
	log.waitDone(t, "b")
	b.Cancel(bg, "a")
	close(release)
	if evs := log.waitDone(t, "a"); lineCount(evs) != 1 || evs[len(evs)-1].Error != "" {
		t.Errorf("a = %+v; want its line and a clean Done", evs)
	}
}

func TestSearchCancel(t *testing.T) {
	started := make(chan struct{})
	stopped := make(chan struct{})
	s, log, proj := startFixture(t, func(ctx context.Context, _ searchJob, _ func(SearchFile) bool) (string, error) {
		close(started)
		<-ctx.Done()
		close(stopped)
		return "", ctx.Err()
	})
	if err := s.Start(bg, "a", proj, "q", false, log.add); err != nil {
		t.Fatal(err)
	}
	<-started
	s.Cancel(bg, "other")
	s.mu.Lock()
	still := s.running != nil && s.running.id == "a" && s.running.ctx.Err() == nil
	s.mu.Unlock()
	if !still {
		t.Fatal("Cancel of another id touched the running search")
	}
	s.Cancel(bg, "a")
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("Cancel of the running id did not stop it")
	}
	s.wg.Wait()
	if evs := log.forID("a"); len(evs) != 0 {
		t.Errorf("a cancelled search emitted %+v", evs)
	}
}

func TestSearchBadQueryAndNotAdded(t *testing.T) {
	s, log, proj := startFixture(t, nopEngine)
	for name, q := range map[string]string{
		"empty": "", "newline": "a\nb", "nul": "a\x00b", "too long": strings.Repeat("a", 1001),
	} {
		err := s.Start(bg, "a", proj, q, false, log.add)
		if code, _ := workspace.CodeOf(err); code != "search.bad_query" {
			t.Errorf("%s: Start = %v; want search.bad_query", name, err)
		}
	}
	if err := s.Start(bg, "a", proj, strings.Repeat("a", 1000), false, log.add); err != nil {
		t.Errorf("1000-byte query refused: %v", err)
	}
	if code, _ := workspace.CodeOf(s.Start(bg, "a", t.TempDir(), "q", false, log.add)); code != "files.not_added" {
		t.Errorf("stranger root code = %q; want files.not_added", code)
	}
	for _, id := range []string{"", strings.Repeat("a", 65), "a b", "a/b"} {
		if err := s.Start(bg, id, proj, "q", false, log.add); err == nil {
			t.Errorf("id %q accepted", id)
		}
	}
}

func TestSearchStopsAtLineCap(t *testing.T) {
	s, log, proj := startFixture(t, func(ctx context.Context, _ searchJob, emit func(SearchFile) bool) (string, error) {
		for ctx.Err() == nil {
			if !emit(oneFile(50)) {
				return "", nil
			}
		}
		return "", ctx.Err()
	})
	if err := s.Start(bg, "a", proj, "q", false, log.add); err != nil {
		t.Fatal(err)
	}
	evs := log.waitDone(t, "a")
	if got := evs[len(evs)-1].Truncated; got != "results" {
		t.Errorf("Truncated = %q; want results", got)
	}
	if lines := lineCount(evs); lines != maxSearchLines {
		t.Errorf("lines delivered = %d; want exactly %d", lines, maxSearchLines)
	}
}

func TestSearchTimeoutReportsTime(t *testing.T) {
	s, log, proj := startFixture(t, func(ctx context.Context, _ searchJob, _ func(SearchFile) bool) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	})
	s.timeout = 50 * time.Millisecond
	if err := s.Start(bg, "a", proj, "q", false, log.add); err != nil {
		t.Fatal(err)
	}
	evs := log.waitDone(t, "a")
	if got := evs[len(evs)-1]; got.Truncated != "time" || got.Error != "" {
		t.Errorf("final = %+v; want Truncated time and no error", got)
	}
}

func TestSearchPassesOutputAndErrors(t *testing.T) {
	s, log, proj := startFixture(t, nopEngine)
	run := func(id string, eng engine) SearchEvent {
		t.Helper()
		s.engineFor = func(bool) engine { return eng }
		if err := s.Start(bg, id, proj, "q", false, log.add); err != nil {
			t.Fatal(err)
		}
		got := log.waitDone(t, id)
		return got[len(got)-1]
	}
	if f := run("a", func(context.Context, searchJob, func(SearchFile) bool) (string, error) {
		return "output", nil
	}); f.Truncated != "output" {
		t.Errorf("final = %+v; want output", f)
	}
	if f := run("b", func(context.Context, searchJob, func(SearchFile) bool) (string, error) {
		return "", workspace.NewCoded("git.missing", "git is not installed")
	}); f.ErrorCode != "git.missing" || f.Error == "" {
		t.Errorf("final = %+v; want git.missing", f)
	}
	f := run("c", func(context.Context, searchJob, func(SearchFile) bool) (string, error) {
		return "output", errors.New("boom")
	})
	if f.Truncated != "output" || f.Error != "boom" || f.ErrorCode != "search.failed" || f.Params["detail"] != "boom" {
		t.Errorf("final = %+v; want output kept, search.failed with detail", f)
	}
}

func TestSearchPicksEngineByGitEntry(t *testing.T) {
	if funcName(defaultEngine(true)) != funcName(grepEngine) {
		t.Errorf("with .git: %s; want grepEngine", funcName(defaultEngine(true)))
	}
	if funcName(defaultEngine(false)) != funcName(walkEngine) {
		t.Errorf("without .git: %s; want walkEngine", funcName(defaultEngine(false)))
	}
	_, withGit, _ := worktreeFixture(t)
	plain := t.TempDir() // an added folder with no .git
	s := newTestSearch(fixedRoots([]string{withGit}, []string{plain}))
	log := newEvLog()
	t.Cleanup(s.wg.Wait)
	var mu sync.Mutex
	var picked []bool
	s.engineFor = func(hasGit bool) engine {
		mu.Lock()
		picked = append(picked, hasGit)
		mu.Unlock()
		return nopEngine
	}
	for _, c := range []struct{ id, root string }{{"git", withGit}, {"plain", plain}} {
		if err := s.Start(bg, c.id, c.root, "q", false, log.add); err != nil {
			t.Fatal(err)
		}
		log.waitDone(t, c.id)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(picked, []bool{true, false}) {
		t.Errorf("picked = %v; want [true false] (with .git, without)", picked)
	}
}
