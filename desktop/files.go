package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"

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

// CancelImport is bound: stops the upload of root's folder that Import or
// Upload began. It is declared so the page can call it; the upload it
// cancels arrives with F6.3.T2, so until then it answers remote.protocol.
func (f *Files) CancelImport(root string) error {
	if _, _, _, err := f.router.folder(root); err != nil {
		return err
	}
	return codedErr("remote.protocol", "Files.CancelImport is not available in this build of orch", "part", "files.CancelImport")
}

// Import is bound: copies each of srcPaths (absolute paths of files or
// folders, as dropped from the Finder) into rel of root, never overwriting
// (local.Files.Import). Dropped paths are this Mac's, so a remote folder
// waits for the upload of F6.3.
func (f *Files) Import(root, rel string, srcPaths []string) (ImportResult, error) {
	if _, _, remote, err := f.router.folder(root); err != nil {
		return ImportResult{}, err
	} else if remote {
		return ImportResult{}, codedErr("remote.protocol", "Files.Import does not serve a remote folder yet", "part", "files.Import")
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
		return nil, fmt.Errorf("%s is not one of the folders added to orch", root)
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
// and the others (not a project, or one that would not open).
func (p *Projects) portfolioRoots() (projects, others []string) {
	p.mu.RLock()
	h := p.handler
	p.mu.RUnlock()
	if h == nil {
		return nil, nil
	}
	req := httptest.NewRequest(http.MethodGet, "/api/portfolio", nil)
	req.Host = "localhost"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var body struct {
		Projects    []struct{ Root string } `json:"projects"`
		Unavailable []struct{ Root string } `json:"unavailable"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &body) != nil {
		return nil, nil
	}
	for _, r := range body.Projects {
		projects = append(projects, r.Root)
	}
	for _, r := range body.Unavailable {
		others = append(others, r.Root)
	}
	return projects, others
}
