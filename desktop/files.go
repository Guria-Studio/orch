package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// Files lets the window browse the folders the person added (bound as a
// service): any folder, an orch project or not, and nothing outside them.
// The bodies of the file methods live on the local side of the workspace
// seam (internal/workspace/local, arch 002 C2); these bound methods send a
// remote root to its server and serve a local one through that side.
type Files struct {
	projects *Projects
	// router sends a remote root's calls to its server (arch 002, C9); nil
	// serves local roots only.
	router *router
	// emit sends the page an event ("upload"); nil sends none (main.go sets it).
	emit    func(name string, data any)
	uploads uploads
}

// maxRead is how much of a file the window is sent.
const maxRead = local.MaxRead

// skipFind are the folders Find does not walk into: history and installs.
var skipFind = map[string]bool{".git": true, "node_modules": true}

// cleanRel is rel as a clean slash path inside the folder.
func cleanRel(rel string, allowRoot bool) (string, error) { return local.CleanRel(rel, allowRoot) }

// localFiles is this Mac's Files: it admits what the person added (the
// portfolio) and trashes into trashTo, "" when this OS has no Trash.
func (f *Files) localFiles(trashTo string) local.Files {
	var roots local.Roots
	if f.projects != nil {
		roots = f.projects.roots
	}
	return local.NewFiles(local.Options{Roots: roots, TrashDir: trashTo})
}

// Write is bound: saves text as rel in root, unless the file changed on disk
// since the version expected ("" expects no file: a new one). A conflict is
// not an error: nothing is written and the result carries the disk's version,
// which a deliberate overwrite then passes (local.Files.Write).
func (f *Files) Write(root, rel, text, expected string) (WriteResult, error) {
	if h, p, remote, err := f.router.folder(root); err != nil {
		return WriteResult{}, err
	} else if remote {
		return h.Files().Write(context.Background(), p, rel, text, expected)
	}
	return f.localFiles("").Write(context.Background(), root, rel, text, expected)
}

// List is bound: the entries of rel ("" is the folder itself) in root,
// folders first; .git is left out.
func (f *Files) List(root, rel string) ([]Entry, error) {
	if h, p, remote, err := f.router.folder(root); err != nil {
		return nil, err
	} else if remote {
		return h.Files().List(context.Background(), p, rel)
	}
	return f.localFiles("").List(context.Background(), root, rel)
}

// Find is bound: the files below root whose name contains query, ignoring
// case, in walk order, up to 200; .git and node_modules are skipped.
func (f *Files) Find(root, query string) ([]Entry, error) {
	if h, p, remote, err := f.router.folder(root); err != nil {
		return nil, err
	} else if remote {
		return h.Files().Find(context.Background(), p, query)
	}
	return f.localFiles("").Find(context.Background(), root, query)
}

// Read is bound: rel in root, its first megabyte; a file with a NUL byte in
// its first 8 KiB is binary and sent without its text.
func (f *Files) Read(root, rel string) (FileContent, error) {
	if h, p, remote, err := f.router.folder(root); err != nil {
		return FileContent{}, err
	} else if remote {
		return h.Files().Read(context.Background(), p, rel)
	}
	return f.localFiles("").Read(context.Background(), root, rel)
}

// Fresh is bound: which of the files and folders of req changed in root since
// the stamps req carries, on this Mac or on the server of a remote root. The
// answer holds only those; the page sends back the stamps it got. One call
// looks at 32 files and 256 folders at most, and starts on none after 5
// seconds; a read already started then is not interrupted (local.Files.Fresh).
func (f *Files) Fresh(root string, req workspace.FreshRequest) (workspace.FreshResult, error) {
	if h, p, remote, err := f.router.folder(root); err != nil {
		return workspace.FreshResult{}, err
	} else if remote {
		return h.Files().Fresh(context.Background(), p, req)
	}
	return f.localFiles("").Fresh(context.Background(), root, req)
}

// Image is bound: rel in root as a data URL for an <img> (where an SVG's
// scripts never run), or for a PDF the window's viewer. Only the known image
// types, up to 20 MB.
func (f *Files) Image(root, rel string) (string, error) {
	if h, p, remote, err := f.router.folder(root); err != nil {
		return "", err
	} else if remote {
		return h.Files().Image(context.Background(), p, rel)
	}
	return f.localFiles("").Image(context.Background(), root, rel)
}

// CancelImport is bound: stops the upload of root's folder that Import began.
// The file in flight is cancelled on the server, which removes its temporary.
// It does nothing when no upload is running.
func (f *Files) CancelImport(root string) error {
	if _, _, _, err := f.router.folder(root); err != nil {
		return err
	}
	f.uploads.cancel(root)
	return nil
}

// Import is bound: copies each of srcPaths (absolute paths of files or
// folders, as dropped from the Finder) into rel of root, never overwriting
// (local.Files.Import). For a remote root the files are read here and
// uploaded (upload.go), up to 100 MiB a drop.
func (f *Files) Import(root, rel string, srcPaths []string) (ImportResult, error) {
	h, p, remote, err := f.router.folder(root)
	if err != nil {
		return ImportResult{}, err
	}
	if remote {
		return f.importRemote(root, h, p, rel, srcPaths)
	}
	return f.localFiles("").Import(context.Background(), root, rel, srcPaths)
}

// open is root as an os.Root, which refuses any path that leaves it (.., an
// absolute path, a symlink out), once the local host admits root: a folder
// the person added, or the verified worktree of one of its tasks
// (internal/workspace/local/admit.go, over Projects.portfolioRoots).
func (f *Files) open(root string) (*os.Root, error) {
	return local.Admit(context.Background(), f.projects.roots, root)
}

// openAdded is open with the strict rule: only a folder the person added,
// never a task worktree. The browser's local-file route uses it.
func (f *Files) openAdded(root string) (*os.Root, error) {
	if !slices.Contains(f.projects.folders(), root) {
		return nil, errNotAdded(root)
	}
	return os.OpenRoot(root)
}

// folders is every folder the portfolio matched, orch project or not.
func (p *Projects) folders() []string {
	projects, others := p.portfolioRoots()
	return append(projects, others...)
}

// roots is portfolioRoots as the local host's Options.Roots asks for it.
func (p *Projects) roots(context.Context) (projects, others []string, err error) {
	projects, others = p.portfolioRoots()
	return projects, others, nil
}

// portfolioRoots is the folders the portfolio matched: the orch projects,
// and the others (not a project, or one that would not open). The handler
// installed now is asked once and its answer kept (servedRoots). The lists are
// the caller's own.
func (p *Projects) portfolioRoots() (projects, others []string) {
	p.mu.RLock()
	s := p.served
	p.mu.RUnlock()
	return s.roots()
}

// servedRoots keeps the folders of one portfolio handler. A handler's folders
// are fixed when it is built and every change of them installs another one
// (Projects.install) with its own servedRoots, so nothing here expires, and an
// answer that arrives late stays with the handler it came from.
type servedRoots struct {
	handler http.Handler

	mu     sync.Mutex
	answer *rootsAnswer // the kept one or the one being asked for; nil is none
}

// rootsAnswer is one request for the folders; its lists are set once done is
// closed.
type rootsAnswer struct {
	done             chan struct{}
	projects, others []string
}

// roots asks the handler unless an answer is kept or on its way. A failed
// request gives no folders, to its caller and to those waiting for it, and is
// not kept.
func (s *servedRoots) roots() (projects, others []string) {
	if s == nil || s.handler == nil {
		return nil, nil
	}
	s.mu.Lock()
	a := s.answer
	ask := a == nil
	if ask {
		a = &rootsAnswer{done: make(chan struct{})}
		s.answer = a
	}
	s.mu.Unlock()
	if ask {
		s.ask(a)
	}
	<-a.done
	return slices.Clone(a.projects), slices.Clone(a.others)
}

// ask fills a from the handler's /api/portfolio and closes it.
func (s *servedRoots) ask(a *rootsAnswer) {
	ok := false
	// Deferred so that a handler that panics leaves no caller waiting.
	defer func() {
		if !ok {
			s.mu.Lock()
			s.answer = nil
			s.mu.Unlock()
		}
		close(a.done)
	}()
	req := httptest.NewRequest(http.MethodGet, "/api/portfolio", nil)
	req.Host = "localhost"
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, req)
	var body struct {
		Projects    []struct{ Root string } `json:"projects"`
		Unavailable []struct{ Root string } `json:"unavailable"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &body) != nil {
		return
	}
	for _, r := range body.Projects {
		a.projects = append(a.projects, r.Root)
	}
	for _, r := range body.Unavailable {
		a.others = append(a.others, r.Root)
	}
	ok = true
}
