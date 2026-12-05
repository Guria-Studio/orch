package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Search is the bound service behind quick open (Paths) and project search
// (Start, Cancel). Both reach a folder only through Files.open, so they work
// in an added folder and in a task worktree and refuse anything else with
// Files.open's coded error.
type Search struct {
	files *Files
	git   *Git
	// emit sends the "search" event; main wires it like Terminals.emit.
	emit func(name string, data any)

	// engineFor picks the engine for a root (hasGit: it has a .git entry); nil
	// means defaultEngine. Tests replace it. timeout 0 means searchTimeout.
	engineFor func(hasGit bool) engine
	timeout   time.Duration

	mu      sync.Mutex
	running *runningSearch // one at a time
	// wg counts search goroutines still alive; tests wait on it instead of
	// sleeping.
	wg sync.WaitGroup
}

// runningSearch is the search in flight: its page-made id and how to stop it.
type runningSearch struct {
	id     string
	ctx    context.Context // done when cancelled or superseded (not on timeout)
	cancel context.CancelFunc
}

func newSearch(f *Files, g *Git) *Search { return &Search{files: f, git: g} }

// PathList is every file of a folder, for quick open.
type PathList struct {
	Paths     []string `json:"paths"`     // slash, relative to root, files only
	Truncated bool     `json:"truncated"` // stopped at maxPaths or pathsTimeout
	Source    string   `json:"source"`    // "git" | "walk"
}

// SearchMatch is one matching line of a file.
type SearchMatch struct {
	Line   int      `json:"line"`   // 1-based
	Column int      `json:"column"` // 1-based, UTF-16 units, first match
	Text   string   `json:"text"`   // snippet, <= maxSnippet chars
	Ranges [][2]int `json:"ranges"` // [start, end) in Text, UTF-16 units
}

// SearchFile is a file with its matches.
type SearchFile struct {
	Path    string        `json:"path"`
	Matches []SearchMatch `json:"matches"`
}

// SearchEvent is what the window receives, event "search".
type SearchEvent struct {
	ID        string            `json:"id"`
	Files     []SearchFile      `json:"files"` // this batch only
	Done      bool              `json:"done"`
	Truncated string            `json:"truncated"` // "" | "results" | "time" | "output"
	Error     string            `json:"error,omitempty"`
	ErrorCode string            `json:"errorCode,omitempty"`
	Params    map[string]string `json:"params,omitempty"`
}

// Registered so `wails3 generate bindings` types the page's listener.
func init() { application.RegisterEvent[SearchEvent]("search") }

// Paths is bound: the files of root (an added folder or a task worktree),
// relative and slash-separated. Any other folder gets Files.open's coded
// refusal before anything is read.
func (s *Search) Paths(root string) (PathList, error) {
	r, err := s.files.open(root)
	if err != nil {
		return PathList{}, err
	}
	if err := r.Close(); err != nil { // proof only: listPaths opens its own
		return PathList{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), pathsTimeout)
	defer cancel()
	return listPaths(ctx, s.files, s.git, root)
}

// Search limits (arch 001, Named caps).
const (
	maxQuery       = 1000                   // bytes of a query
	searchTimeout  = 20 * time.Second       // one search
	maxSearchLines = 2000                   // matching lines across files
	batchEvery     = 100 * time.Millisecond // events leave at most this late...
	batchMatches   = 200                    // ...or as soon as this many lines wait
)

// searchJob is what an engine is given.
type searchJob struct {
	Path      string   // the root as the person added it
	Root      *os.Root // the same folder, opened through Files.open; Start closes it
	Query     string   // literal text, never a pattern
	MatchCase bool
	Git       *Git
}

// engine is one way to search a root (grepEngine, walkEngine). It calls emit
// once per file with matches, in any order, from one goroutine. emit returns
// false once the search must stop (line cap reached, cancelled, superseded,
// timed out); the engine then returns at once. It returns the reason its
// results are partial ("" or "output"; Start adds "results" and "time"
// itself) and an error: a *Coded for what a person should read (e.g.
// git.missing), anything else is shown as text. ctx is done on cancel, on
// supersede and at searchTimeout: stop every process and walk then.
type engine func(ctx context.Context, job searchJob, emit func(SearchFile) bool) (truncated string, err error)

// snippet (F3.2, desktop/snippet.go) cuts a matching line to the text the
// window shows: snippet(line, q string, matchCase bool) (text string, col
// int, ranges [][2]int), with col 1-based and ranges [start, end) in text,
// both in UTF-16 code units. Engines call it for every matching line.

// defaultEngine is D10: git grep inside a repository, a confined walk outside.
func defaultEngine(hasGit bool) engine {
	if hasGit {
		return grepEngine
	}
	return walkEngine
}

func validSearchID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

func validSearchQuery(q string) bool {
	return q != "" && len(q) <= maxQuery && !strings.ContainsAny(q, "\n\x00")
}

// Start is bound: it searches root (an added folder or a task worktree) for
// query and streams "search" events under id, then one with Done. It returns
// at once; a search already running is cancelled first and emits nothing more.
func (s *Search) Start(id, root, query string, matchCase bool) error {
	if !validSearchID(id) || !validSearchQuery(query) {
		return codedErr("search.bad_query", "The search text must be 1 to 1000 bytes on a single line.")
	}
	r, err := s.files.open(root)
	if err != nil {
		return err
	}
	_, gitErr := r.Lstat(".git")
	pick := s.engineFor
	if pick == nil {
		pick = defaultEngine
	}
	eng := pick(gitErr == nil)
	timeout := s.timeout
	if timeout <= 0 {
		timeout = searchTimeout
	}

	run := &runningSearch{id: id}
	run.ctx, run.cancel = context.WithCancel(context.Background())

	s.mu.Lock()
	if s.running != nil {
		s.running.cancel()
	}
	s.running = run
	s.mu.Unlock()

	job := searchJob{Path: root, Root: r, Query: query, MatchCase: matchCase, Git: s.git}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.run(run, timeout, eng, job)
	}()
	return nil
}

// send emits ev while run is still the search the window wants; false when it
// was cancelled or superseded. Holding s.mu makes "no event of the old search
// after the next Start returned" hold.
func (s *Search) send(run *runningSearch, ev SearchEvent) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running != run || run.ctx.Err() != nil {
		return false
	}
	if s.emit != nil {
		s.emit("search", ev)
	}
	if ev.Done {
		s.running = nil
	}
	return true
}

func (s *Search) run(run *runningSearch, timeout time.Duration, eng engine, job searchJob) {
	defer run.cancel()
	defer func() { _ = job.Root.Close() }()
	ctx, cancel := context.WithTimeout(run.ctx, timeout)
	defer cancel()

	var (
		mu      sync.Mutex
		sendMu  sync.Mutex // keeps batches in the order they were taken
		pending []SearchFile
		waiting int // lines in pending
		total   int // lines taken so far
		capped  bool
	)
	flush := func() {
		sendMu.Lock()
		defer sendMu.Unlock()
		mu.Lock()
		files := pending
		pending, waiting = nil, 0
		mu.Unlock()
		if len(files) > 0 {
			s.send(run, SearchEvent{ID: run.id, Files: files})
		}
	}
	// add takes one chunk of lines (never more than a batch) and reports
	// whether a batch is due and whether the line cap was reached.
	add := func(path string, ms []SearchMatch) (full, stop, ok bool) {
		mu.Lock()
		defer mu.Unlock()
		if capped || ctx.Err() != nil {
			return false, false, false
		}
		pending = append(pending, SearchFile{Path: path, Matches: ms})
		waiting += len(ms)
		total += len(ms)
		capped = total >= maxSearchLines
		return waiting >= batchMatches || capped, capped, true
	}
	emit := func(f SearchFile) bool {
		ms := f.Matches
		for len(ms) > 0 {
			mu.Lock()
			n := min(len(ms), batchMatches-waiting, maxSearchLines-total)
			mu.Unlock()
			if n <= 0 {
				n = 1 // waiting is flushed below before the next chunk
			}
			full, stop, ok := add(f.Path, ms[:n])
			if !ok {
				return false
			}
			ms = ms[n:]
			if full {
				flush()
			}
			if stop {
				cancel()
				return false
			}
		}
		return ctx.Err() == nil
	}

	quit := make(chan struct{})
	ticked := make(chan struct{})
	go func() {
		defer close(ticked)
		t := time.NewTicker(batchEvery)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				flush()
			case <-quit:
				return
			}
		}
	}()

	truncated, err := eng(ctx, job, emit)
	close(quit)
	<-ticked
	flush()

	mu.Lock()
	hitCap := capped
	mu.Unlock()
	final := SearchEvent{ID: run.id, Done: true, Files: []SearchFile{}, Truncated: truncated}
	switch {
	case hitCap:
		final.Truncated = "results"
	case run.ctx.Err() != nil:
		return // cancelled or superseded: nothing more
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		final.Truncated = "time"
	case err != nil:
		final.Error = err.Error()
		final.ErrorCode, final.Params = codeOf(err)
		if final.ErrorCode == "" { // no sentence of its own: the page translates this one
			final.ErrorCode = "search.failed"
			final.Params = map[string]string{"detail": err.Error()}
		}
	}
	s.send(run, final)
}

// Cancel is bound: it stops the search id when it is the one running, and
// does nothing for any other id.
func (s *Search) Cancel(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running != nil && s.running.id == id {
		s.running.cancel()
		s.running = nil
	}
}
