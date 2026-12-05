package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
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
	// Version is what the file was when read (a hash of its bytes), for
	// Write to tell whether it changed on disk since; "" when truncated.
	Version string `json:"version"`
}

// maxRead is how much of a file the window is sent.
const maxRead = 1 << 20

// WriteResult is what a save did.
type WriteResult struct {
	// Version is the file's version now: the one written, or on a conflict
	// the one on disk ("" when the file is gone).
	Version string `json:"version"`
	// Conflict: the file changed on disk since it was read, so nothing was
	// written.
	Conflict bool `json:"conflict"`
}

// fileVersion is a file's version for the conflict check: a hash of its bytes.
// A hash, not mtime+size: an edit that keeps the size within the clock's
// resolution (a formatter, a quick agent) still changes it, and the file is
// at most maxRead, which hashes in about a millisecond.
func fileVersion(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Write is bound: saves text as rel in root, unless the file changed on disk
// since the version expected ("" expects no file: a new one). A conflict is
// not an error: nothing is written and the result carries the disk's version,
// which a deliberate overwrite then passes. The text goes to a temp file in
// the same folder, renamed over the file, so a crash never leaves it half
// written; its mode is kept. A symlink inside the folder is written through
// in place (renaming over it would replace the link with a file). Text over
// maxRead, a file that is larger, the folder itself and any path out of it
// are refused.
// ponytail: the check and the rename are not one step; a write landing
// between them is lost. flock does not bind other editors, so no fix here.
func (f *Files) Write(root, rel, text, expected string) (WriteResult, error) {
	p, err := cleanRel(rel, false)
	if err != nil {
		return WriteResult{}, err
	}
	if len(text) > maxRead {
		return WriteResult{}, fmt.Errorf("%s: %d bytes is more than the editor saves (%d)", rel, len(text), maxRead)
	}
	r, err := f.open(root)
	if err != nil {
		return WriteResult{}, err
	}
	defer func() { _ = r.Close() }()

	now, mode, link := "", os.FileMode(0), false
	switch info, err := r.Stat(p); {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return WriteResult{}, err
	case info.IsDir():
		return WriteResult{}, fmt.Errorf("%s is a folder", rel)
	case info.Size() > maxRead:
		return WriteResult{}, fmt.Errorf("%s is larger than the editor saves (%d bytes)", rel, maxRead)
	default:
		b, err := r.ReadFile(p)
		if err != nil {
			return WriteResult{}, err
		}
		now, mode = fileVersion(b), info.Mode().Perm()
		l, err := r.Lstat(p)
		if err != nil {
			return WriteResult{}, err
		}
		link = l.Mode()&os.ModeSymlink != 0
	}
	if now != expected {
		return WriteResult{Version: now, Conflict: true}, nil
	}
	if link {
		err = writeInPlace(r, p, text)
	} else {
		err = writeAtomic(r, p, text, mode)
	}
	if err != nil {
		return WriteResult{}, err
	}
	return WriteResult{Version: fileVersion([]byte(text))}, nil
}

// writeInPlace truncates and writes p (a symlink, followed inside r).
func writeInPlace(r *os.Root, p, text string) error {
	out, err := r.OpenFile(p, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	if _, err := out.WriteString(text); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// writeAtomic writes text to a temp file beside p and renames it over p.
// mode 0 is a new file: 0644 less the umask; else that mode exactly.
func writeAtomic(r *os.Root, p, text string, mode os.FileMode) error {
	tmp := path.Join(path.Dir(p), "."+path.Base(p)+"."+rand.Text()[:8]+".tmp")
	perm := mode
	if perm == 0 {
		perm = 0o644
	}
	out, err := r.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	done := false
	defer func() {
		if !done {
			_ = r.Remove(tmp)
		}
	}()
	if _, err := out.WriteString(text); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if mode != 0 {
		if err := r.Chmod(tmp, mode); err != nil { // the umask took bits off at create
			return err
		}
	}
	if err := r.Rename(tmp, p); err != nil {
		return err
	}
	done = true
	return nil
}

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
	if !c.Truncated {
		c.Version = fileVersion(b)
	}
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

// ImportItem is what became of one dropped file or folder.
type ImportItem struct {
	Source  string   `json:"source"`
	Dest    string   `json:"dest"`              // where it landed, relative to the folder; "" on error
	Renamed bool     `json:"renamed"`           // the name was taken, so the copy got another
	Skipped []string `json:"skipped,omitempty"` // symlinks inside a copied folder, left out
	Error   string   `json:"error,omitempty"`
}

// ImportResult has one item per source, in order, so a partial failure shows.
type ImportResult struct {
	Items []ImportItem `json:"items"`
}

// Import is bound: copies each of srcPaths (absolute paths of files or
// folders, as dropped from the Finder) into rel of root. Nothing is
// overwritten: a name already there gets " (1)", " (2)"... before its
// extension, and the item says so. Symlinks are never followed or copied (one
// inside a folder is listed in Skipped; one dropped itself is an error). A
// folder cannot be copied into itself. One failing item does not stop the
// others. An error is returned only when root or rel are not usable.
func (f *Files) Import(root, rel string, srcPaths []string) (ImportResult, error) {
	r, err := f.open(root)
	if err != nil {
		return ImportResult{}, err
	}
	defer func() { _ = r.Close() }()
	rel = path.Clean(filepath.ToSlash(clean(rel)))
	if info, err := r.Stat(rel); err != nil {
		return ImportResult{}, err
	} else if !info.IsDir() {
		return ImportResult{}, fmt.Errorf("%s is not a folder", rel)
	}
	destDir, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return ImportResult{}, err
	}
	res := ImportResult{Items: make([]ImportItem, 0, len(srcPaths))}
	for _, src := range srcPaths {
		item := ImportItem{Source: src}
		item.Dest, item.Renamed, item.Skipped, err = importOne(r, rel, destDir, src)
		if err != nil {
			item.Dest, item.Error = "", err.Error()
		}
		res.Items = append(res.Items, item)
	}
	return res, nil
}

func importOne(r *os.Root, rel, destDir, src string) (dest string, renamed bool, skipped []string, err error) {
	if !filepath.IsAbs(src) {
		return "", false, nil, fmt.Errorf("%s is not an absolute path", src)
	}
	info, err := os.Lstat(src)
	if err != nil {
		return "", false, nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", false, nil, fmt.Errorf("%s is a symlink; not copied", src)
	}
	if info.IsDir() {
		srcReal, err := filepath.EvalSymlinks(src)
		if err != nil {
			return "", false, nil, err
		}
		if within, _ := filepath.Rel(srcReal, destDir); within != ".." && !strings.HasPrefix(within, ".."+string(filepath.Separator)) {
			return "", false, nil, fmt.Errorf("cannot copy %s into itself", filepath.Base(src))
		}
	} else if !info.Mode().IsRegular() {
		return "", false, nil, fmt.Errorf("%s is not a regular file or folder", src)
	}
	dest, renamed, err = freeName(r, rel, filepath.Base(src), info.IsDir())
	if err != nil {
		return "", false, nil, err
	}
	if !info.IsDir() {
		return dest, renamed, nil, copyFile(r, src, dest, info.Mode())
	}
	err = copyTree(r, src, dest, info.Mode(), &skipped)
	for i, s := range skipped {
		skipped[i] = path.Join(dest, s)
	}
	return dest, renamed, skipped, err
}

// freeName is dir/name, or dir/name (1)... when that exists (a dangling
// symlink counts as existing), and whether it had to change.
func freeName(r *os.Root, dir, name string, isDir bool) (string, bool, error) {
	stem, ext := name, ""
	if !isDir {
		if ext = filepath.Ext(name); ext == name { // ".env" is a name, not an extension
			ext = ""
		}
		stem = strings.TrimSuffix(name, ext)
	}
	for i := 0; i < 10000; i++ {
		cand := name
		if i > 0 {
			cand = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		p := path.Join(dir, cand)
		if _, err := r.Lstat(p); os.IsNotExist(err) {
			return p, i > 0, nil
		} else if err != nil {
			return "", false, err
		}
	}
	return "", false, fmt.Errorf("no free name for %s", name)
}

// copyFile writes src to dest (inside r) with src's permissions, failing
// rather than overwriting.
func copyFile(r *os.Root, src, dest string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := r.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode.Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return r.Chmod(dest, mode.Perm()) // the umask took bits off at create
}

// copyTree copies the folder src to dest (inside r); symlinks are left out
// and their paths, relative to src, appended to skipped.
func copyTree(r *os.Root, src, dest string, mode os.FileMode, skipped *[]string) error {
	if err := r.Mkdir(dest, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		from, to := filepath.Join(src, e.Name()), path.Join(dest, e.Name())
		info, err := os.Lstat(from)
		if err != nil {
			return err
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			*skipped = append(*skipped, e.Name())
		case info.IsDir():
			var sub []string
			err = copyTree(r, from, to, info.Mode(), &sub)
			for _, s := range sub {
				*skipped = append(*skipped, path.Join(e.Name(), s))
			}
			if err != nil {
				return err
			}
		case info.Mode().IsRegular():
			if err := copyFile(r, from, to, info.Mode()); err != nil {
				return err
			}
		}
	}
	return r.Chmod(dest, mode.Perm()|0o700) // writable by its owner, as it was while copying
}

// open is root as an os.Root, which refuses any path that leaves it (.., an
// absolute path, a symlink out), once root is known to be a folder the
// person added.
func (f *Files) open(root string) (*os.Root, error) {
	if slices.Contains(f.projects.folders(), root) {
		return os.OpenRoot(root)
	}
	return f.projects.taskWorktree(root)
}

// openAdded is open with the strict rule: only a folder the person added,
// never a task worktree. The browser's local-file route uses it.
func (f *Files) openAdded(root string) (*os.Root, error) {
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
