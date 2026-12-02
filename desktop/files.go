package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"slices"
	"strings"
)

// Files lets the window browse the folders the person added (bound as a
// service): any folder, an orch project or not, and nothing outside them.
type Files struct {
	projects *Projects
}

// Entry is one file or folder in a listing.
type Entry struct {
	Name string `json:"name"`
	Path string `json:"path"` // relative to the folder, slash-separated
	Dir  bool   `json:"dir"`
}

// FileContent is a file as the window shows it.
type FileContent struct {
	Text      string `json:"text"`
	Binary    bool   `json:"binary"`
	Truncated bool   `json:"truncated"`
	Size      int64  `json:"size"`
}

// maxRead is how much of a file the window is sent.
const maxRead = 1 << 20

// List is bound: the entries of rel ("" is the folder itself) in root,
// folders first; .git is left out.
func (f *Files) List(root, rel string) ([]Entry, error) {
	r, err := f.open(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	dir, err := r.Open(clean(rel))
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	items, err := dir.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(items))
	for _, it := range items {
		if it.Name() == ".git" {
			continue
		}
		out = append(out, Entry{Name: it.Name(), Path: path.Join(rel, it.Name()), Dir: it.IsDir()})
	}
	slices.SortFunc(out, func(a, b Entry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, nil
}

// skipFind are the folders Find does not walk into: history and installs.
var skipFind = map[string]bool{".git": true, "node_modules": true}

// maxFind is how many matches Find returns.
const maxFind = 200

// Find is bound: the files below root whose name contains query, ignoring
// case, in walk order, up to 200; .git and node_modules are skipped.
// ponytail: walks the tree on every call; an index if large repos feel slow.
func (f *Files) Find(root, query string) ([]Entry, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil, nil
	}
	r, err := f.open(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	var out []Entry
	err = fs.WalkDir(r.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return nil // an unreadable folder is passed over, not fatal
		}
		if d.IsDir() && skipFind[d.Name()] {
			return fs.SkipDir
		}
		if !d.IsDir() && strings.Contains(strings.ToLower(d.Name()), q) {
			out = append(out, Entry{Name: d.Name(), Path: p, Dir: d.IsDir()})
			if len(out) >= maxFind {
				return fs.SkipAll
			}
		}
		return nil
	})
	return out, err
}

// Read is bound: rel in root, its first megabyte; a file with a NUL byte in
// its first 8 KiB is binary and sent without its text.
func (f *Files) Read(root, rel string) (FileContent, error) {
	r, err := f.open(root)
	if err != nil {
		return FileContent{}, err
	}
	defer func() { _ = r.Close() }()
	file, err := r.Open(clean(rel))
	if err != nil {
		return FileContent{}, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return FileContent{}, err
	}
	if info.IsDir() {
		return FileContent{}, fmt.Errorf("%s is a folder", rel)
	}
	b, err := io.ReadAll(io.LimitReader(file, maxRead))
	if err != nil {
		return FileContent{}, err
	}
	c := FileContent{Size: info.Size(), Truncated: info.Size() > maxRead}
	if slices.Contains(b[:min(len(b), 8<<10)], 0) {
		c.Binary = true
		return c, nil
	}
	c.Text = string(b)
	return c, nil
}

// imageTypes are the images the window previews, by extension.
var imageTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".webp": "image/webp", ".ico": "image/x-icon", ".svg": "image/svg+xml", ".bmp": "image/bmp",
	".pdf": "application/pdf", // for the webview's own PDF viewer
}

// maxImage is the largest image the window is sent.
const maxImage = 20 << 20

// Image is bound: rel in root as a data URL for an <img> (where an SVG's
// scripts never run), or for a PDF the window's viewer. Only the types above,
// up to 20 MB.
func (f *Files) Image(root, rel string) (string, error) {
	mime, ok := imageTypes[strings.ToLower(path.Ext(rel))]
	if !ok {
		return "", fmt.Errorf("%s is not an image", rel)
	}
	r, err := f.open(root)
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }()
	file, err := r.Open(clean(rel))
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	b, err := io.ReadAll(io.LimitReader(file, maxImage+1))
	if err != nil {
		return "", err
	}
	if len(b) > maxImage {
		return "", fmt.Errorf("%s is larger than 20 MB", rel)
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b), nil
}

// open is root as an os.Root, which refuses any path that leaves it (.., an
// absolute path, a symlink out), once root is known to be a folder the
// person added.
func (f *Files) open(root string) (*os.Root, error) {
	if !slices.Contains(f.projects.folders(), root) {
		return nil, fmt.Errorf("%s is not one of the folders added to orch", root)
	}
	return os.OpenRoot(root)
}

func clean(rel string) string {
	if rel == "" {
		return "."
	}
	return rel
}

// folders is every folder the portfolio matched, orch project or not.
func (p *Projects) folders() []string {
	projects, others := p.portfolioRoots()
	return append(projects, others...)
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

