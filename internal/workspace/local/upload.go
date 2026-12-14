package local

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// An upload is the server half of a drop into a remote folder (FR-28, C9):
// BeginUpload admits the folder and opens a hidden temporary name beside the
// final one, the bytes are Written to it in order, and Commit checks the
// sha256 and gives it its final name. Nothing partial is ever under the final
// name: it appears only by a hard link of a complete, verified temporary, and
// that link fails rather than replace what is there, so the name gets " (1)",
// " (2)"... as an import does. Cancel, a failed Commit and the owner's
// connection ending (the daemon's job) remove the temporary.

// MaxUploadBytes is the most one upload may carry: the 100 MiB a drop is
// capped at (the desktop refuses a bigger drop before sending anything).
const MaxUploadBytes int64 = 100 << 20

// uploadTempPrefix starts the hidden temporary name of an upload.
const uploadTempPrefix = ".orch-upload-"

// ErrUploadClosed is what an upload answers once it was committed, canceled
// or failed.
var ErrUploadClosed = errors.New("the upload is closed")

// Upload is one upload in progress.
type Upload struct {
	mu      sync.Mutex
	root    *os.Root
	dir     string // the folder of the final name, a clean rel path inside root
	name    string // the final name, as asked
	tmp     string // the temporary's rel path
	f       *os.File
	h       hash.Hash
	size    int64
	written int64
	closed  bool
}

// BeginUpload admits root (Admit over roots) and opens a hidden temporary in
// the folder of rel, for a file of size bytes that will be named rel (or its
// " (1)" form). The folder must exist: an upload creates no folders. A size
// over MaxUploadBytes is remote.too_large {cap}.
func BeginUpload(ctx context.Context, roots Roots, root, rel string, size int64) (*Upload, error) {
	if size < 0 {
		return nil, errors.New("the upload's size is negative")
	}
	if size > MaxUploadBytes {
		return nil, workspace.NewCoded("remote.too_large", "an upload is at most "+sizeText(MaxUploadBytes),
			"cap", strconv.FormatInt(MaxUploadBytes, 10))
	}
	clean, err := CleanRel(rel, false)
	if err != nil {
		return nil, err
	}
	r, err := Admit(ctx, roots, root)
	if err != nil {
		return nil, err
	}
	dir, name := path.Split(clean)
	dir = path.Clean(dir) // "" -> "."
	if info, err := r.Stat(dir); err != nil {
		_ = r.Close()
		return nil, err
	} else if !info.IsDir() {
		_ = r.Close()
		return nil, fmt.Errorf("%s is not a folder", dir)
	}
	var id [8]byte
	if _, err := rand.Read(id[:]); err != nil {
		_ = r.Close()
		return nil, err
	}
	tmp := path.Join(dir, uploadTempPrefix+hex.EncodeToString(id[:]))
	f, err := r.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		_ = r.Close()
		return nil, err
	}
	return &Upload{root: r, dir: dir, name: name, tmp: tmp, f: f, h: sha256.New(), size: size}, nil
}

func sizeText(n int64) string { return strconv.FormatInt(n>>20, 10) + " MiB" }

// Write appends p to the temporary. It fails, and closes the upload (the
// temporary is removed), when the bytes would pass the size begun with or the
// disk refuses them; a disk without room is remote.no_space.
func (u *Upload) Write(p []byte) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.closed {
		return ErrUploadClosed
	}
	if u.written+int64(len(p)) > u.size {
		u.dropLocked()
		return workspace.NewCoded("remote.checksum", "the upload carries more bytes than it began with",
			"size", strconv.FormatInt(u.size, 10))
	}
	if _, err := u.f.Write(p); err != nil {
		u.dropLocked()
		if errors.Is(err, syscall.ENOSPC) {
			return workspace.NewCoded("remote.no_space", "the server has no room for the upload")
		}
		return err
	}
	u.h.Write(p) // never fails
	u.written += int64(len(p))
	return nil
}

// Commit ends the upload: every byte begun with must have arrived and their
// sha256 (hex) must be sum, or the temporary is removed and nothing is left
// (remote.checksum). It returns the final rel path, and
// whether the name was taken so it got a " (n)".
func (u *Upload) Commit(sum string) (string, bool, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.closed {
		return "", false, ErrUploadClosed
	}
	defer u.dropLocked()
	if u.written != u.size {
		return "", false, workspace.NewCoded("remote.checksum", "the upload ended before all its bytes arrived",
			"size", strconv.FormatInt(u.size, 10), "got", strconv.FormatInt(u.written, 10))
	}
	if !strings.EqualFold(hex.EncodeToString(u.h.Sum(nil)), strings.TrimSpace(sum)) {
		return "", false, workspace.NewCoded("remote.checksum", "the uploaded file did not match its sha256")
	}
	if err := u.f.Close(); err != nil {
		if errors.Is(err, syscall.ENOSPC) {
			return "", false, workspace.NewCoded("remote.no_space", "the server has no room for the upload")
		}
		return "", false, err
	}
	return u.publishLocked()
}

// publishLocked links the finished temporary under the first free name. A
// hard link either creates the name or fails because it exists, so a file
// that appears meanwhile is never replaced.
func (u *Upload) publishLocked() (string, bool, error) {
	stem, ext := u.name, ""
	if e := path.Ext(u.name); e != u.name { // ".env" is a name, not an extension
		ext = e
		stem = strings.TrimSuffix(u.name, ext)
	}
	for i := 0; i < 10000; i++ {
		cand := u.name
		if i > 0 {
			cand = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		dest := path.Join(u.dir, cand)
		err := u.root.Link(u.tmp, dest)
		if err == nil {
			return dest, i > 0, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", false, err
		}
	}
	return "", false, fmt.Errorf("no free name for %s", u.name)
}

// Cancel removes the temporary and closes the upload; it is safe at any time
// and more than once.
func (u *Upload) Cancel() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.dropLocked()
}

// dropLocked closes the file and the root and removes the temporary.
func (u *Upload) dropLocked() {
	if u.closed {
		return
	}
	u.closed = true
	_ = u.f.Close() // a second Close after Commit's own is harmless
	_ = u.root.Remove(u.tmp)
	_ = u.root.Close()
}
