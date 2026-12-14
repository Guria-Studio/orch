package main

import (
	"context"
	"os"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// Search is the bound service behind quick open (Paths) and project search
// (Start, Cancel). It only routes: a remote root goes to its server's Search,
// anything else to local.SearchService (internal/workspace/local/search.go),
// which reaches a folder through the local host's admission, so it works in
// an added folder and in a task worktree and refuses anything else with that
// admission's coded error. The caps, the engines and the batching live there
// (and on the server, for a remote root: search.batch notifications that
// leave through the same "search" event).
//
// One search runs at a time across every host: a Start on any host cancels
// the running one, wherever it runs, and the old search emits nothing more.
type Search struct {
	files *Files
	git   *Git
	// emit sends the "search" event; main wires it like Terminals.emit.
	emit func(name string, data any)

	core *local.SearchService

	mu  sync.Mutex
	cur *activeSearch // the search whose events still reach the page
	// cancels counts the cancels still on their way to a host; tests wait on
	// it instead of sleeping.
	cancels sync.WaitGroup
}

// activeSearch is the search the page is waiting on and how to stop it on
// the host that runs it.
type activeSearch struct {
	id     string
	cancel func()
}

func newSearch(f *Files, g *Git) *Search {
	s := &Search{files: f, git: g}
	var roots local.Roots
	if f.projects != nil {
		roots = f.projects.roots
	}
	s.core = local.NewSearch(local.SearchOptions{
		Admit: func(ctx context.Context, root string) (*os.Root, error) { return local.Admit(ctx, roots, root) },
		Git:   g.core,
	})
	return s
}

// Registered so `wails3 generate bindings` types the page's listener.
func init() { application.RegisterEvent[SearchEvent]("search") }

// send is the emit the search events leave through, read at each event so
// main can wire s.emit after newSearch.
func (s *Search) send(ev SearchEvent) {
	if s.emit != nil {
		s.emit("search", ev)
	}
}

// Paths is bound: the files of root (an added folder or a task worktree),
// relative and slash-separated. Any other folder gets the admission's coded
// refusal before anything is read.
func (s *Search) Paths(root string) (PathList, error) {
	if h, p, remote, err := s.files.router.folder(root); err != nil {
		return PathList{}, err
	} else if remote {
		return h.Search().Paths(callCtx(), p)
	}
	return s.core.Paths(callCtx(), root)
}

// Start is bound: it searches root (an added folder or a task worktree) for
// query and streams "search" events under id, then one with Done. It returns
// at once; a search already running, on any host, is cancelled first and
// emits nothing more.
func (s *Search) Start(id, root, query string, matchCase bool) error {
	h, p, remote, err := s.files.router.folder(root)
	if err != nil {
		return err
	}
	// Events pass through only while this search is the current one; the
	// lock is never held across a call into a host (its emit would then
	// wait on this lock while the host holds its own).
	emit := func(ev SearchEvent) {
		s.mu.Lock()
		current := s.cur != nil && s.cur.id == id
		if current && ev.Done {
			s.cur = nil
		}
		s.mu.Unlock()
		if current {
			s.send(ev)
		}
	}
	next := &activeSearch{id: id}
	if remote {
		search := h.Search()
		next.cancel = func() { search.Cancel(callCtx(), id) }
	} else {
		next.cancel = func() { s.core.Cancel(callCtx(), id) }
	}

	s.mu.Lock()
	prev := s.cur
	s.cur = next
	s.mu.Unlock()
	s.stop(prev)

	var startErr error
	if remote {
		startErr = h.Search().Start(callCtx(), id, p, query, matchCase, emit)
	} else {
		startErr = s.core.Start(callCtx(), id, root, query, matchCase, emit)
	}
	if startErr != nil {
		s.mu.Lock()
		if s.cur == next {
			s.cur = nil
		}
		s.mu.Unlock()
	}
	return startErr
}

// Cancel is bound: it stops the search id when it is the one running, on
// whichever host, and does nothing for any other id.
func (s *Search) Cancel(id string) {
	s.mu.Lock()
	cur := s.cur
	if cur != nil && cur.id == id {
		s.cur = nil
	} else {
		cur = nil
	}
	s.mu.Unlock()
	s.stop(cur)
}

// stop tells the host that runs a its cancel, off the caller's goroutine: a
// search stops reaching the page the moment it is no longer current (the
// gate in Start), and a server that is slow to answer must not hold up the
// next search or the page (NFR-14).
func (s *Search) stop(a *activeSearch) {
	if a == nil {
		return
	}
	s.cancels.Add(1)
	go func() {
		defer s.cancels.Done()
		a.cancel()
	}()
}
