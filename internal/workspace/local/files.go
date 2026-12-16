package local

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// MaxRead is how much of a file a read returns, and the most a write saves.
const MaxRead = 1 << 20

// maxImage is the largest image a read sends.
const maxImage = 20 << 20

// maxFind is how many matches Find returns.
const maxFind = 200

// skipFind are the folders Find does not walk into: history and installs.
var skipFind = map[string]bool{".git": true, "node_modules": true}

// Files is the local host's Files (arch 002, C2): every method admits root
// through Admit over Options.Roots, then works inside the os.Root it got, so
// nothing leaves the folder (.., an absolute path, a symlink out). The
// methods the seam has not filled yet are in host.go.
type Files struct{ opts Options }

// NewFiles is the local Files for opts (Roots, TrashDir).
func NewFiles(opts Options) Files { return Files{opts: opts} }

var _ workspace.Files = Files{}

// Importer is what the Mac's drag-and-drop needs on top of workspace.Files:
// absolute source paths exist on this machine only, so Import is not part of
// the seam.
type Importer interface {
	Import(ctx context.Context, root, rel string, srcPaths []string) (workspace.ImportResult, error)
}

var _ Importer = Files{}

// Admit is root as an os.Root, or the refusal.
func (f Files) Admit(ctx context.Context, root string) (*os.Root, error) {
	return Admit(ctx, f.opts.Roots, root)
}

// FileVersion is a file's version for the conflict check: a hash of its bytes.
// A hash, not mtime+size: an edit that keeps the size within the clock's
// resolution (a formatter, a quick agent) still changes it, and the file is
// at most MaxRead, which hashes in about a millisecond.
func FileVersion(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Write saves text as rel in root, unless the file changed on disk since the
// version expected ("" expects no file: a new one). A conflict is not an
// error: nothing is written and the result carries the disk's version, which
// a deliberate overwrite then passes. The text goes to a temp file in the
// same folder, renamed over the file, so a crash never leaves it half
// written; its mode is kept. A symlink inside the folder is written through
// in place (renaming over it would replace the link with a file). Text over
// MaxRead, a file that is larger, the folder itself and any path out of it
// are refused.
// ponytail: the check and the rename are not one step; a write landing
// between them is lost. flock does not bind other editors, so no fix here.
func (f Files) Write(ctx context.Context, root, rel, text, expected string) (workspace.WriteResult, error) {
	p, err := CleanRel(rel, false)
	if err != nil {
		return workspace.WriteResult{}, err
	}
	if len(text) > MaxRead {
		return workspace.WriteResult{}, fmt.Errorf("%s: %d bytes is more than the editor saves (%d)", rel, len(text), MaxRead)
	}
	r, err := f.Admit(ctx, root)
	if err != nil {
		return workspace.WriteResult{}, err
	}
	defer func() { _ = r.Close() }()

	now, mode, link := "", os.FileMode(0), false
	switch info, err := r.Stat(p); {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return workspace.WriteResult{}, err
	case info.IsDir():
		return workspace.WriteResult{}, fmt.Errorf("%s is a folder", rel)
	case info.Size() > MaxRead:
		return workspace.WriteResult{}, fmt.Errorf("%s is larger than the editor saves (%d bytes)", rel, MaxRead)
	default:
		b, err := r.ReadFile(p)
		if err != nil {
			return workspace.WriteResult{}, err
		}
		now, mode = FileVersion(b), info.Mode().Perm()
		l, err := r.Lstat(p)
		if err != nil {
			return workspace.WriteResult{}, err
		}
		link = l.Mode()&os.ModeSymlink != 0
	}
	if now != expected {
		return workspace.WriteResult{Version: now, Conflict: true}, nil
	}
	if link {
		err = writeInPlace(r, p, text)
	} else {
		err = writeAtomic(r, p, text, mode)
	}
	if err != nil {
		return workspace.WriteResult{}, err
	}
	return workspace.WriteResult{Version: FileVersion([]byte(text))}, ctx.Err()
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

// List is the entries of rel ("" is the folder itself) in root, folders
// first; .git is left out.
func (f Files) List(ctx context.Context, root, rel string) ([]workspace.Entry, error) {
	r, err := f.Admit(ctx, root)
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
	out := make([]workspace.Entry, 0, len(items))
	for _, it := range items {
		if it.Name() == ".git" {
			continue
		}
		out = append(out, workspace.Entry{Name: it.Name(), Path: path.Join(rel, it.Name()), Dir: it.IsDir()})
	}
	slices.SortFunc(out, func(a, b workspace.Entry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, ctx.Err()
}

// Find is the files below root whose name contains query, ignoring case, in
// walk order, up to 200; .git and node_modules are skipped.
// ponytail: walks the tree on every call; an index if large repos feel slow.
func (f Files) Find(ctx context.Context, root, query string) ([]workspace.Entry, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil, nil
	}
	r, err := f.Admit(ctx, root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	var out []workspace.Entry
	err = fs.WalkDir(r.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return nil // an unreadable folder is passed over, not fatal
		}
		if ctx.Err() != nil {
			return fs.SkipAll
		}
		if d.IsDir() && skipFind[d.Name()] {
			return fs.SkipDir
		}
		if !d.IsDir() && strings.Contains(strings.ToLower(d.Name()), q) {
			out = append(out, workspace.Entry{Name: d.Name(), Path: p, Dir: d.IsDir()})
			if len(out) >= maxFind {
				return fs.SkipAll
			}
		}
		return nil
	})
	if err == nil {
		err = ctx.Err()
	}
	return out, err
}

// Read is rel in root, its first megabyte; a file with a NUL byte in its
// first 8 KiB is binary and sent without its text.
func (f Files) Read(ctx context.Context, root, rel string) (workspace.FileContent, error) {
	r, err := f.Admit(ctx, root)
	if err != nil {
		return workspace.FileContent{}, err
	}
	defer func() { _ = r.Close() }()
	file, err := r.Open(clean(rel))
	if err != nil {
		return workspace.FileContent{}, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return workspace.FileContent{}, err
	}
	if info.IsDir() {
		return workspace.FileContent{}, fmt.Errorf("%s is a folder", rel)
	}
	b, err := io.ReadAll(io.LimitReader(file, MaxRead))
	if err != nil {
		return workspace.FileContent{}, err
	}
	c := workspace.FileContent{Size: info.Size(), Truncated: info.Size() > MaxRead}
	if !c.Truncated {
		c.Version = FileVersion(b)
	}
	if slices.Contains(b[:min(len(b), 8<<10)], 0) {
		c.Binary = true
		return c, ctx.Err()
	}
	c.Text = string(b)
	return c, ctx.Err()
}

// imageTypes are the images the window previews, by extension.
var imageTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".webp": "image/webp", ".ico": "image/x-icon", ".svg": "image/svg+xml", ".bmp": "image/bmp",
	".pdf": "application/pdf", // for the webview's own PDF viewer
}

// Image is rel in root as a data URL for an <img> (where an SVG's scripts
// never run), or for a PDF the window's viewer. Only the types above, up to
// 20 MB.
func (f Files) Image(ctx context.Context, root, rel string) (string, error) {
	mime, ok := imageTypes[strings.ToLower(path.Ext(rel))]
	if !ok {
		return "", fmt.Errorf("%s is not an image", rel)
	}
	r, err := f.Admit(ctx, root)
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
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b), ctx.Err()
}

// Import copies each of srcPaths (absolute paths of files or folders on this
// machine, as dropped from the Finder) into rel of root. Nothing is
// overwritten: a name already there gets " (1)", " (2)"... before its
// extension, and the item says so. Symlinks are never followed or copied (one
// inside a folder is listed in Skipped; one dropped itself is an error). A
// folder cannot be copied into itself. One failing item does not stop the
// others. An error is returned only when root or rel are not usable.
func (f Files) Import(ctx context.Context, root, rel string, srcPaths []string) (workspace.ImportResult, error) {
	r, err := f.Admit(ctx, root)
	if err != nil {
		return workspace.ImportResult{}, err
	}
	defer func() { _ = r.Close() }()
	rel = path.Clean(filepath.ToSlash(clean(rel)))
	if info, err := r.Stat(rel); err != nil {
		return workspace.ImportResult{}, err
	} else if !info.IsDir() {
		return workspace.ImportResult{}, fmt.Errorf("%s is not a folder", rel)
	}
	destDir, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return workspace.ImportResult{}, err
	}
	res := workspace.ImportResult{Items: make([]workspace.ImportItem, 0, len(srcPaths))}
	for _, src := range srcPaths {
		item := workspace.ImportItem{Source: src}
		item.Dest, item.Renamed, item.Skipped, err = importOne(r, rel, destDir, src)
		if err != nil {
			item.Dest, item.Error = "", err.Error()
		}
		res.Items = append(res.Items, item)
	}
	return res, ctx.Err()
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

// copyFile writes src (outside r) to dest (inside r) with src's permissions,
// failing rather than overwriting.
func copyFile(r *os.Root, src, dest string, mode os.FileMode) error {
	in, err := os.Open(src) // #nosec G304 -- src is the file the user chose to upload: absolute and not a symlink (importOne)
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

// copyTree copies the folder src (outside r) to dest (inside r); symlinks are
// left out and their paths, relative to src, appended to skipped.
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

func clean(rel string) string {
	if rel == "" {
		return "."
	}
	return rel
}
