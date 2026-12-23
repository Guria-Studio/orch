package local

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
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
// injected EXDEV proves nothing moves), the plain rename of its fallback into
// a fresh directory, the volume resolver (a fake second volume under a temp
// dir) and the second resolution of the item's parent.
var (
	trashRename       = renameNoReplace
	trashRenameInto   = os.Rename
	trashVolumeFor    = newTrashVolume
	trashEvalSymlinks = filepath.EvalSymlinks
)

// trashMu serializes the volume's checks, the free-name check and the rename
// of every trash move in this process, so two moves of one name never pick
// the same destination. Against another process the rename itself refuses a
// taken name (moveToTrash).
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
	realRoot, err := trashEvalSymlinks(root)
	if err != nil {
		return err
	}
	realParent, err := trashEvalSymlinks(filepath.Join(realRoot, filepath.FromSlash(path.Dir(src))))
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
	_, err = moveToTrash(ctx, tdir, from, info.IsDir(), func(string, string) error { return nil })
	if errors.Is(err, syscall.EXDEV) {
		return errors.New("cannot move to the Trash: the project is on another volume than your home folder")
	}
	return err
}

// trashPerVolume is the server's Trash of the absolute item from (D18).
func (f Files) trashPerVolume(ctx context.Context, from string, isDir bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	home := f.opts.TrashDir
	trashMu.Lock()
	defer trashMu.Unlock()
	d, err := trashVolumeFor(home).dest(from)
	if err != nil {
		return err
	}
	// ~/.orch, or a volume's root, can be an added folder: the index and what
	// is already in a trash stay where the index says they are.
	for _, dir := range []string{home, d.shared()} {
		if touchesTrash(from, dir) {
			return workspace.NewCoded("trash.is_trash", from+" is part of the trash itself; delete it from a terminal on the server", "path", from)
		}
	}
	// The index is there before a name is chosen, so an item called like it
	// finds the name taken instead of being renamed over it.
	index := filepath.Join(home, trashIndexName)
	if err := appendTrashIndex(index, nil); err != nil {
		return err
	}
	mark := func(to, state string) error {
		return appendTrashIndex(index, &trashRecord{From: from, To: to, Volume: d.Volume, Dev: d.Dev, At: f.trashNow(), State: state})
	}
	to, err := moveToTrash(ctx, d.Dir, from, isDir, mark)
	if errors.Is(err, syscall.EXDEV) {
		return errVolumeNotWritable(d.Volume)
	}
	if err != nil {
		return err
	}
	if err := mark(to, "done"); err != nil {
		// The item is whole in the trash and its "moving" line already names
		// it, so Trashed lists it: an error here would say it did not move.
		f.logf("trash: %s is in %s but its index line could not be marked done: %v", from, to, err)
	}
	return nil
}

func (f Files) logf(format string, args ...any) {
	if f.opts.Logf != nil {
		f.opts.Logf(format, args...)
		return
	}
	log.Printf(format, args...)
}

// touchesTrash: item is the trash directory dir, inside it, or holds it. The
// comparison is by file identity, so a case-insensitive filesystem or a home
// behind a symlink spells no way around it.
func touchesTrash(item, dir string) bool {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false // not there: nothing of it to protect
	}
	return isUnder(item, real) || isUnder(real, item)
}

// isUnder: p is dir or below it. Both are absolute with resolved parents.
func isUnder(p, dir string) bool {
	want, err := os.Lstat(dir)
	if err != nil {
		return false
	}
	for {
		if fi, err := os.Lstat(p); err == nil && os.SameFile(fi, want) {
			return true
		}
		up := filepath.Dir(p)
		if up == p {
			return false
		}
		p = up
	}
}

// moveToTrash renames the absolute item from into the trash directory dir
// under a free name and says where it went. The rename never replaces: a name
// another process took since it was chosen is left alone and the next one is
// tried. mark is told each destination as "moving" before its rename, where an
// error stops the move, and as "failed" after one that did not happen. The
// caller holds trashMu.
func moveToTrash(ctx context.Context, dir, from string, isDir bool, mark func(to, state string) error) (string, error) {
	name := filepath.Base(from)
	try := func(to string, rename func(from, to string) error) error {
		if err := ctx.Err(); err != nil {
			return err // past here the item moves, and the answer says so
		}
		if err := mark(to, "moving"); err != nil {
			return err
		}
		if err := rename(from, to); err != nil {
			_ = mark(to, "failed")
			return err
		}
		return nil
	}
	for range 100 {
		to, err := freeTrashName(dir, name, isDir)
		if err != nil {
			return "", err
		}
		err = try(to, trashRename)
		if err == nil {
			return to, nil
		}
		if errors.Is(err, syscall.EEXIST) {
			continue
		}
		if !noReplaceUnsupported(err) {
			return "", err
		}
		// No such flag on this filesystem. A plain rename replaces what is at
		// its destination, so it goes into a directory made here and now
		// under a random name, where there is nothing to replace.
		fresh, err := os.MkdirTemp(dir, "item-*")
		if err != nil {
			return "", err
		}
		to = filepath.Join(fresh, name)
		if err := try(to, trashRenameInto); err != nil {
			_ = syscall.Rmdir(fresh) // only ever an empty directory
			return "", err
		}
		return to, nil
	}
	return "", fmt.Errorf("no free name in the Trash for %s", name)
}

// noReplaceUnsupported: the rename was refused for its no-replace flag, not
// for the item. EINVAL also means a folder moved into itself; the plain
// rename that follows gives the same answer to that.
func noReplaceUnsupported(err error) bool {
	return errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOSYS) ||
		errors.Is(err, syscall.ENOTSUP) || errors.Is(err, syscall.EOPNOTSUPP)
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
