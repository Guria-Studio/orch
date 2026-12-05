package main

import (
	"context"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func newTestSearch(p *Projects) *Search {
	return &Search{files: &Files{projects: p}, git: newGit(p)}
}

func TestSearchPathsOnAddedFolder(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	s := newTestSearch(p)
	list, err := s.Paths(proj)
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
	p, _, wt := worktreeFixture(t)
	s := newTestSearch(p)
	list, err := s.Paths(wt)
	if err != nil {
		t.Fatalf("Paths on a task worktree: %v", err)
	}
	if len(list.Paths) == 0 || list.Source == "" {
		t.Errorf("Paths = %+v; want some paths and a Source", list)
	}
}

func TestSearchPathsRefusesAFolderNotAdded(t *testing.T) {
	p, _, _ := worktreeFixture(t)
	s := newTestSearch(p)
	_, err := s.Paths(t.TempDir())
	if code, _ := codeOf(err); code != "files.not_added" {
		t.Errorf("Paths on a stranger = %v; want files.not_added", err)
	}
}

// ---- Start / Cancel ----

type evLog struct {
	mu  sync.Mutex
	evs []SearchEvent
}

func (l *evLog) add(name string, data any) {
	if e, ok := data.(SearchEvent); ok && name == "search" {
		l.mu.Lock()
		l.evs = append(l.evs, e)
		l.mu.Unlock()
	}
}

func (l *evLog) forID(id string) []SearchEvent {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []SearchEvent
	for _, e := range l.evs {
		if e.ID == id {
			out = append(out, e)
		}
	}
	return out
}

func (l *evLog) waitDone(t *testing.T, id string) []SearchEvent {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		evs := l.forID(id)
		if n := len(evs); n > 0 && evs[n-1].Done {
			return evs
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no Done event for %s; got %+v", id, l.forID(id))
	return nil
}

func oneFile(n int) SearchFile {
	return SearchFile{Path: "f.txt", Matches: make([]SearchMatch, n)}
}

func nopEngine(context.Context, searchJob, func(SearchFile) bool) (string, error) { return "", nil }

func startFixture(t *testing.T, eng engine) (*Search, *evLog, string) {
	t.Helper()
	p, proj, _ := worktreeFixture(t)
	s := newTestSearch(p)
	log := &evLog{}
	s.emit = log.add
	s.engineFor = func(bool) engine { return eng }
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
	start := time.Now()
	if err := s.Start("a", proj, "q", false); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > time.Second || len(log.forID("a")) != 0 {
		t.Fatalf("Start blocked or emitted early: %v %v", time.Since(start), log.forID("a"))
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
	if err := s.Start("run-1", proj, "q", false); err != nil {
		t.Fatal(err)
	}
	log.waitDone(t, "run-1")
	time.Sleep(50 * time.Millisecond)
	evs := log.forID("run-1")
	dones, files := 0, 0
	for _, e := range evs {
		if e.ID != "run-1" {
			t.Errorf("event id = %q", e.ID)
		}
		if e.Done {
			dones++
		}
		files += len(e.Files)
	}
	if dones != 1 || !evs[len(evs)-1].Done {
		t.Errorf("Done events = %d (last done %v); want exactly one, last", dones, evs[len(evs)-1].Done)
	}
	if files != 5 {
		t.Errorf("files delivered = %d; want 5", files)
	}
	if len(evs) < 3 {
		t.Errorf("events = %d; want batches (>= 2 data + Done)", len(evs))
	}
}

func TestSearchSecondStartCancelsFirst(t *testing.T) {
	seen := make(chan struct{})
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
		emit(oneFile(1))
		<-ctx.Done()
		close(seen)
		emit(oneFile(1))
		return "", ctx.Err()
	})
	if err := s.Start("one", proj, "q", false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	if err := s.Start("two", proj, "q", false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-seen:
	case <-time.After(time.Second):
		t.Fatal("first engine did not see ctx.Done within 1 s")
	}
	log.waitDone(t, "two")
	n := len(log.forID("one"))
	time.Sleep(100 * time.Millisecond)
	if got := len(log.forID("one")); got != n {
		t.Errorf("events of the first id grew after the second Start: %d -> %d", n, got)
	}
	for _, e := range log.forID("one") {
		if e.Done {
			t.Errorf("a superseded search emitted Done: %+v", e)
		}
	}
}

func TestSearchCancel(t *testing.T) {
	stopped := make(chan struct{})
	s, log, proj := startFixture(t, func(ctx context.Context, _ searchJob, _ func(SearchFile) bool) (string, error) {
		<-ctx.Done()
		close(stopped)
		return "", ctx.Err()
	})
	if err := s.Start("a", proj, "q", false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	s.Cancel("other")
	select {
	case <-stopped:
		t.Fatal("Cancel of another id stopped the search")
	case <-time.After(100 * time.Millisecond):
	}
	s.Cancel("a")
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("Cancel of the running id did not stop it")
	}
	time.Sleep(50 * time.Millisecond)
	if evs := log.forID("a"); len(evs) != 0 {
		t.Errorf("a cancelled search emitted %+v", evs)
	}
}

func TestSearchBadQueryAndNotAdded(t *testing.T) {
	s, _, proj := startFixture(t, nopEngine)
	for name, q := range map[string]string{
		"empty": "", "newline": "a\nb", "nul": "a\x00b", "too long": strings.Repeat("a", 1001),
	} {
		err := s.Start("a", proj, q, false)
		if code, _ := codeOf(err); code != "search.bad_query" {
			t.Errorf("%s: Start = %v; want search.bad_query", name, err)
		}
	}
	if err := s.Start("a", proj, strings.Repeat("a", 1000), false); err != nil {
		t.Errorf("1000-byte query refused: %v", err)
	}
	if code, _ := codeOf(s.Start("a", t.TempDir(), "q", false)); code != "files.not_added" {
		t.Errorf("stranger root code = %q; want files.not_added", code)
	}
	for _, id := range []string{"", strings.Repeat("a", 65), "a b", "a/b"} {
		if err := s.Start(id, proj, "q", false); err == nil {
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
	if err := s.Start("a", proj, "q", false); err != nil {
		t.Fatal(err)
	}
	evs := log.waitDone(t, "a")
	if got := evs[len(evs)-1].Truncated; got != "results" {
		t.Errorf("Truncated = %q; want results", got)
	}
	lines := 0
	for _, e := range evs {
		for _, f := range e.Files {
			lines += len(f.Matches)
		}
	}
	if lines < maxSearchLines || lines > maxSearchLines+50 {
		t.Errorf("lines delivered = %d; want about %d", lines, maxSearchLines)
	}
}

func TestSearchTimeoutReportsTime(t *testing.T) {
	s, log, proj := startFixture(t, func(ctx context.Context, _ searchJob, _ func(SearchFile) bool) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	})
	s.timeout = 50 * time.Millisecond
	if err := s.Start("a", proj, "q", false); err != nil {
		t.Fatal(err)
	}
	evs := log.waitDone(t, "a")
	if got := evs[len(evs)-1]; got.Truncated != "time" || got.Error != "" {
		t.Errorf("final = %+v; want Truncated time and no error", got)
	}
}

func TestSearchPassesOutputAndCodedErrors(t *testing.T) {
	s, log, proj := startFixture(t, func(context.Context, searchJob, func(SearchFile) bool) (string, error) {
		return "output", nil
	})
	if err := s.Start("a", proj, "q", false); err != nil {
		t.Fatal(err)
	}
	if got := log.waitDone(t, "a"); got[len(got)-1].Truncated != "output" {
		t.Errorf("final = %+v; want output", got[len(got)-1])
	}
	s.engineFor = func(bool) engine {
		return func(context.Context, searchJob, func(SearchFile) bool) (string, error) {
			return "", newCoded("git.missing", "git is not installed")
		}
	}
	if err := s.Start("b", proj, "q", false); err != nil {
		t.Fatal(err)
	}
	got := log.waitDone(t, "b")
	if f := got[len(got)-1]; f.ErrorCode != "git.missing" || f.Error == "" {
		t.Errorf("final = %+v; want git.missing", f)
	}
}

func TestSearchPicksEngineByGitEntry(t *testing.T) {
	if funcName(defaultEngine(true)) != funcName(grepEngine) {
		t.Errorf("with .git: %s; want grepEngine", funcName(defaultEngine(true)))
	}
	if funcName(defaultEngine(false)) != funcName(walkEngine) {
		t.Errorf("without .git: %s; want walkEngine", funcName(defaultEngine(false)))
	}
	p, proj, _ := worktreeFixture(t)
	s := newTestSearch(p)
	log := &evLog{}
	s.emit = log.add
	var mu sync.Mutex
	var picked []bool
	s.engineFor = func(hasGit bool) engine {
		mu.Lock()
		picked = append(picked, hasGit)
		mu.Unlock()
		return nopEngine
	}
	if err := s.Start("a", proj, "q", false); err != nil {
		t.Fatal(err)
	}
	log.waitDone(t, "a")
	mu.Lock()
	defer mu.Unlock()
	if len(picked) != 1 || !picked[0] {
		t.Errorf("picked = %v; want [true] for a root with .git", picked)
	}
}
