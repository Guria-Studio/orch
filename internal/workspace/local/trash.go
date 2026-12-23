package local

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// Seams for the tests: the rename that moves an item into the trash (an
// injected EXDEV proves nothing moves) and the volume resolver (a fake second
// volume under a temp dir).
var (
	trashRename    = os.Rename
	trashVolumeFor = newTrashVolume
)

// trashMu serializes the free-name check and the rename of every trash move in
// this process, so two moves of one name never pick the same destination and
// the second rename never replaces the first item (never an erase).
var trashMu sync.Mutex

// trashIndexName is the index of the per-volume trash, in Options.TrashDir
// (~/.orch/trash on a server).
const trashIndexName = "index.jsonl"

// trashRecord is one line of index.jsonl. A move writes it with State
// "moving" before the rename and again with "done" (or "failed") after it;
// the last line for a To is the one that counts.
type trashRecord struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Volume string `json:"volume"`
	Dev    uint64 `json:"dev"`
	At     string `json:"at"`
	State  string `json:"state"`
}

// Trash moves rel to Options.TrashDir (the Mac passes ~/.Trash; a taken name
// gets " (1)"...), so it can be put back by hand. It refuses the project's
// folder, and a host with no TrashDir cannot trash at all.
//
// With Options.PerVolumeTrash (the daemon, D18 of
// docs/arch/002-remote-workspace.md) the item is renamed into ~/.orch/trash
// when it is on the home filesystem, else into <volume root>/.orch-trash/<uid>,
// and every move is recorded in TrashDir/index.jsonl before the rename and
// marked done after it. Always a rename, never a copy: an EXDEV or a volume
// that fails its checks is trash.volume_not_writable and nothing moves.
// ponytail: on the Mac, a plain rename, so no "Put Back" in the Finder and a
// project on another volume than the home folder is refused; NSFileManager's
// trashItem (cgo) would fix both.
func (f Files) Trash(ctx context.Context, root, rel string) error {
	src, err := CleanRel(rel, false)
	if err != nil {
		return err
	}
	r, err := f.Admit(ctx, root)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	info, err := r.Lstat(src)
	if err != nil {
		return err
	}
	tdir := f.opts.TrashDir
	if tdir == "" {
		return errors.New("moving to the Trash is not supported here")
	}
	// The parent resolved through the Root above; resolve it again for the
	// absolute rename so a swapped symlink cannot point it elsewhere.
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	realParent, err := filepath.EvalSymlinks(filepath.Join(realRoot, filepath.FromSlash(path.Dir(src))))
	if err != nil {
		return err
	}
	if p, err := filepath.Rel(realRoot, realParent); err != nil || p == ".." || strings.HasPrefix(p, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s is outside the folder", rel)
	}
	from := filepath.Join(realParent, path.Base(src))
	if f.opts.PerVolumeTrash {
		return f.trashPerVolume(ctx, from, info.IsDir())
	}
	if err := os.MkdirAll(tdir, 0o700); err != nil {
		return err
	}
	trashMu.Lock()
	defer trashMu.Unlock()
	to, err := freeTrashName(tdir, path.Base(src), info.IsDir())
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err // past here the item moves, and the answer says so
	}
	if err := trashRename(from, to); err != nil {
		if errors.Is(err, syscall.EXDEV) {
			return errors.New("cannot move to the Trash: the project is on another volume than your home folder")
		}
		return err
	}
	return nil
}

// trashPerVolume is the server's Trash of the absolute item from (D18).
func (f Files) trashPerVolume(ctx context.Context, from string, isDir bool) error {
	if err := ctx.Err(); err != nil {
		return err // past here the item moves, and the answer says so
	}
	home := f.opts.TrashDir
	d, err := trashVolumeFor(home).dest(from)
	if err != nil {
		return err
	}
	trashMu.Lock()
	defer trashMu.Unlock()
	// The index is there before a name is chosen, so an item called like it
	// finds the name taken instead of being renamed over it.
	index := filepath.Join(home, trashIndexName)
	if err := appendTrashIndex(index, nil); err != nil {
		return err
	}
	to, err := freeTrashName(d.Dir, filepath.Base(from), isDir)
	if err != nil {
		return err
	}
	rec := trashRecord{From: from, To: to, Volume: d.Volume, Dev: d.Dev, At: f.trashNow(), State: "moving"}
	if err := appendTrashIndex(index, &rec); err != nil {
		return err
	}
	if err := trashRename(from, to); err != nil {
		rec.State = "failed"
		_ = appendTrashIndex(index, &rec)
		if errors.Is(err, syscall.EXDEV) {
			return errVolumeNotWritable(d.Volume)
		}
		return err
	}
	rec.State = "done"
	if err := appendTrashIndex(index, &rec); err != nil {
		// The item is whole in the trash and its "moving" line already
		// names it, so Trashed still lists it.
		return err
	}
	return nil
}

// freeTrashName is the first of name, "stem (1)ext", "stem (2)ext"... not taken
// in dir, as an absolute path. A folder keeps its whole name as the stem.
func freeTrashName(dir, name string, isDir bool) (string, error) {
	stem, ext := name, ""
	if !isDir {
		if ext = filepath.Ext(name); ext == name {
			ext = ""
		}
		stem = strings.TrimSuffix(name, ext)
	}
	for i := 0; i < 10000; i++ {
		cand := name
		if i > 0 {
			cand = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		to := filepath.Join(dir, cand)
		if _, err := os.Lstat(to); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		return to, nil
	}
	return "", fmt.Errorf("no free name in the Trash for %s", name)
}

func (f Files) trashNow() string {
	now := time.Now
	if f.opts.Clock != nil {
		now = f.opts.Clock
	}
	return now().UTC().Format(time.RFC3339)
}

// appendTrashIndex appends rec as one line to index (created 0600, never
// through a symlink) and syncs it, so the line is on disk before the rename.
// A nil rec only makes sure the index exists and can be written.
func appendTrashIndex(index string, rec *trashRecord) error {
	var line []byte
	if rec != nil {
		b, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		line = append(b, '\n')
	}
	fh, err := os.OpenFile(index, os.O_WRONLY|os.O_APPEND|os.O_CREATE|syscall.O_NOFOLLOW, 0o600) // #nosec G304 -- the trash index path, opened O_NOFOLLOW
	if err != nil {
		return err
	}
	if _, err := fh.Write(line); err != nil {
		_ = fh.Close()
		return err
	}
	if err := fh.Sync(); err != nil {
		_ = fh.Close()
		return err
	}
	return fh.Close()
}

// Trashed lists the per-volume trash from TrashDir/index.jsonl, oldest first:
// one item per trash location, skipping a move that failed and a line whose
// To no longer exists (restored or deleted by hand). A restore is a rename
// back from To to From. Only a host with PerVolumeTrash keeps an index.
func (f Files) Trashed(ctx context.Context) ([]workspace.TrashItem, error) {
	if !f.opts.PerVolumeTrash || f.opts.TrashDir == "" {
		return nil, ErrNotImplemented()
	}
	fh, err := os.OpenFile(filepath.Join(f.opts.TrashDir, trashIndexName), os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return []workspace.TrashItem{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = fh.Close() }()
	var order []string
	last := map[string]trashRecord{}
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		var rec trashRecord
		if err := json.Unmarshal(sc.Bytes(), &rec); err != nil || rec.To == "" {
			continue // a torn or foreign line: the rest of the index still counts
		}
		if _, seen := last[rec.To]; !seen {
			order = append(order, rec.To)
		}
		last[rec.To] = rec
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	items := []workspace.TrashItem{}
	for _, to := range order {
		rec := last[to]
		if rec.State == "failed" {
			continue
		}
		// "moving" with To present is a move whose done mark was lost: the
		// item is in the trash all the same.
		if _, err := os.Lstat(rec.To); err != nil {
			continue
		}
		items = append(items, workspace.TrashItem{From: rec.From, To: rec.To, Volume: rec.Volume, At: rec.At})
	}
	return items, ctx.Err()
}
