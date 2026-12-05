package main

import (
	"context"
	"sync"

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

	mu      sync.Mutex
	running *runningSearch // one at a time
}

// runningSearch is the search in flight: its page-made id and how to stop it.
type runningSearch struct {
	id     string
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

// Start is bound: it will search root for query and stream "search" events
// under id (F3 fills it). For now it does nothing.
func (s *Search) Start(id, root, query string, matchCase bool) error { return nil }

// Cancel is bound: it will stop the search id (F3 fills it).
func (s *Search) Cancel(id string) {}
