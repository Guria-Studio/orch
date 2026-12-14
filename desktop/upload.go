package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	pathpkg "path"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/remote"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// The desktop half of an upload (arch 002 C9, FR-28): Files.Import on a remote
// root reads the dropped Mac files itself and streams each one up
// (upload.begin, DATA, upload.commit), telling the page how far it got with
// "upload" events. The server's half is internal/workspace/daemon.

const (
	// uploadChunk is how many bytes one DATA write carries, and so how often
	// the page hears of progress.
	uploadChunk = 256 << 10
	// maxUploadFiles caps the files one drop may name, so a dropped folder
	// cannot make the walk unbounded; over it the drop is remote.too_large.
	maxUploadFiles = 5000
)

// uploadProgress is the payload of the "upload" event.
type uploadProgress struct {
	Root  string `json:"root"`
	Rel   string `json:"rel"`
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
}

// uploadSource is one regular file of a drop: where it is on this Mac and
// where it goes, relative to the destination folder.
type uploadSource struct {
	abs  string
	rel  string
	size int64
	item int // index in the drop's ImportItems
}

// uploadHost is the part of a server's client an upload uses.
type uploadHost interface {
	Files() workspace.Files
	UploadStream(workspace.Upload) (*wire.Stream, error)
	CommitUpload(ctx context.Context, id, sha256 string) (remote.UploadResult, error)
	CancelUpload(ctx context.Context, id string) error
}

// uploads tracks the imports in flight, so CancelImport can stop them.
type uploads struct {
	mu     sync.Mutex
	next   int
	active map[string]map[int]context.CancelFunc // root -> id -> cancel
	// test seams, nil in production.
	onBegin func(rel string)
}

func (u *uploads) register(root string, cancel context.CancelFunc) (done func()) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.active == nil {
		u.active = map[string]map[int]context.CancelFunc{}
	}
	if u.active[root] == nil {
		u.active[root] = map[int]context.CancelFunc{}
	}
	u.next++
	id := u.next
	u.active[root][id] = cancel
	return func() {
		u.mu.Lock()
		defer u.mu.Unlock()
		delete(u.active[root], id)
		if len(u.active[root]) == 0 {
			delete(u.active, root)
		}
	}
}

func (u *uploads) cancel(root string) {
	u.mu.Lock()
	var fns []context.CancelFunc
	for _, c := range u.active[root] {
		fns = append(fns, c)
	}
	u.mu.Unlock()
	for _, c := range fns {
		c()
	}
}

func tooLarge() error {
	return codedErr("remote.too_large",
		"What you dropped is over the "+strconv.FormatInt(local.MaxUploadBytes>>20, 10)+" MiB limit for uploads to a server",
		"cap", strconv.FormatInt(local.MaxUploadBytes>>20, 10)+" MiB")
}

// planUpload is the regular files below srcPaths (a dropped folder is walked,
// symlinks are left out) and the ImportItems that say how each source fared.
// A drop over the cap in bytes or files is remote.too_large, before anything
// is sent.
func planUpload(srcPaths []string, rel string) (files []uploadSource, items []ImportItem, total int64, err error) {
	for i, src := range srcPaths {
		items = append(items, ImportItem{Source: src})
		info, lerr := os.Lstat(src)
		if lerr != nil {
			items[i].Error = lerr.Error()
			continue
		}
		base := filepath.Base(src)
		switch {
		case info.Mode().IsRegular():
			files = append(files, uploadSource{abs: src, rel: pathpkg.Join(rel, base), size: info.Size(), item: i})
			total += info.Size()
		case info.IsDir():
			werr := filepath.WalkDir(src, func(p string, d fs.DirEntry, werr error) error {
				if werr != nil {
					return nil // unreadable entries are left out
				}
				if d.IsDir() && (d.Name() == ".git" || d.Name() == "node_modules") {
					return filepath.SkipDir
				}
				if !d.Type().IsRegular() {
					return nil
				}
				fi, ierr := d.Info()
				if ierr != nil {
					return nil
				}
				sub, _ := filepath.Rel(src, p)
				files = append(files, uploadSource{abs: p, rel: pathpkg.Join(rel, base, filepath.ToSlash(sub)), size: fi.Size(), item: i})
				total += fi.Size()
				if total > local.MaxUploadBytes || len(files) > maxUploadFiles {
					return errTooLarge
				}
				return nil
			})
			if errors.Is(werr, errTooLarge) {
				return nil, nil, 0, tooLarge()
			}
		default:
			items[i].Error = "not a regular file"
		}
		if total > local.MaxUploadBytes || len(files) > maxUploadFiles {
			return nil, nil, 0, tooLarge()
		}
	}
	return files, items, total, nil
}

var errTooLarge = errors.New("too large")

// importRemote uploads srcPaths into rel of the remote folder root (path on its
// server), one file at a time. A source that fails is its item's Error; the
// rest go on. CancelImport(root) stops it between chunks: the file in flight is
// cancelled on the server (which removes its temporary) and the sources not
// finished say so.
func (f *Files) importRemote(root string, h workspace.Host, path, rel string, srcPaths []string) (ImportResult, error) {
	up, ok := h.(uploadHost)
	if !ok {
		return ImportResult{}, codedErr("remote.protocol", "this server cannot take uploads", "part", "files.Import")
	}
	files, items, total, err := planUpload(srcPaths, rel)
	if err != nil {
		return ImportResult{}, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer f.uploads.register(root, cancel)()

	var done int64
	for _, src := range files {
		if ctx.Err() != nil {
			break
		}
		landed, renamed, err := f.uploadOne(ctx, up, root, path, src, &done, total)
		it := &items[src.item]
		switch {
		case err != nil:
			if it.Error == "" {
				it.Error = err.Error()
			}
		case it.Dest == "":
			it.Dest, it.Renamed = landed, renamed
			if base := pathpkg.Join(rel, filepath.Base(it.Source)); landed != base && !renamed {
				it.Dest = base // a dropped folder: where it landed, not its first file
			}
		}
	}
	if ctx.Err() != nil {
		for i := range items {
			if items[i].Dest == "" && items[i].Error == "" {
				items[i].Error = "canceled"
			}
		}
	}
	return ImportResult{Items: items}, nil
}

// uploadOne sends one file and says where it landed.
func (f *Files) uploadOne(ctx context.Context, up uploadHost, root, path string, src uploadSource, done *int64, total int64) (landed string, renamed bool, err error) {
	in, err := os.Open(src.abs)
	if err != nil {
		return "", false, err
	}
	defer in.Close()
	if fi, serr := in.Stat(); serr != nil || !fi.Mode().IsRegular() {
		return "", false, errors.New("not a regular file")
	}

	if f.uploads.onBegin != nil {
		f.uploads.onBegin(src.rel)
	}
	u, err := up.Files().Upload(ctx, path, src.rel, src.size)
	if err != nil {
		return "", false, err
	}
	abandon := func(cause error) (string, bool, error) {
		// ctx may be the cancelled one: the server still has to drop the temporary.
		cctx, stop := context.WithCancel(context.WithoutCancel(ctx))
		defer stop()
		_ = up.CancelUpload(cctx, u.ID)
		return "", false, cause
	}
	st, err := up.UploadStream(u)
	if err != nil {
		return abandon(err)
	}

	h := sha256.New()
	buf := make([]byte, uploadChunk)
	var sent int64
	for sent < src.size {
		if err := ctx.Err(); err != nil {
			return abandon(err)
		}
		n, rerr := in.Read(buf[:min(int64(len(buf)), src.size-sent)])
		if n > 0 {
			h.Write(buf[:n])
			if _, werr := st.WriteCtx(ctx, buf[:n]); werr != nil {
				return abandon(werr)
			}
			sent += int64(n)
			*done += int64(n)
			f.emitUpload(root, src.rel, *done, total)
		}
		if rerr != nil {
			if rerr == io.EOF && sent < src.size {
				return abandon(fmt.Errorf("%s changed while it was read", src.abs))
			}
			if rerr != io.EOF {
				return abandon(rerr)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return abandon(err)
	}
	res, err := up.CommitUpload(ctx, u.ID, hex.EncodeToString(h.Sum(nil)))
	if err != nil {
		return abandon(err)
	}
	if src.size == 0 {
		f.emitUpload(root, src.rel, *done, total)
	}
	return res.Path, res.Renamed, nil
}

func (f *Files) emitUpload(root, rel string, done, total int64) {
	if f.emit != nil {
		f.emit("upload", uploadProgress{Root: root, Rel: rel, Done: done, Total: total})
	}
}
