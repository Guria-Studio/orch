package main

import (
	"context"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// Search is the bound service behind quick open (Paths) and project search
// (Start, Cancel). It only routes: a remote root goes to its server's Search,
// anything else to local.SearchService (internal/workspace/local/search.go),
// which reaches a folder through the local host's admission, so it works in
// an added folder and in a task worktree and refuses anything else with that
// admission's coded error. The caps, the engines and the batching live there.
type Search struct {
	files *Files
	git   *Git
	// emit sends the "search" event; main wires it like Terminals.emit.
	emit func(name string, data any)

	core *local.SearchService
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
// at once; a search already running is cancelled first and emits nothing more.
func (s *Search) Start(id, root, query string, matchCase bool) error {
	if h, p, remote, err := s.files.router.folder(root); err != nil {
		return err
	} else if remote {
		return h.Search().Start(callCtx(), id, p, query, matchCase, s.send)
	}
	return s.core.Start(callCtx(), id, root, query, matchCase, s.send)
}

// Cancel is bound: it stops the search id when it is the one running, and
// does nothing for any other id.
func (s *Search) Cancel(id string) { s.core.Cancel(callCtx(), id) }
