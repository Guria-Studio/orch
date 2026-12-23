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
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// serverTrash is a daemon-like Files (PerVolumeTrash, TrashDir ~/.orch/trash)
// over two added folders: proj on the home device and vproj on a fake second
// volume vol (dev 2 through the statDev seam). Paths are resolved, so the
// fake device matches the rename's real paths on macOS too.
type serverTrash struct {
	f           Files
	home, trash string
	vol         string
	proj, vproj string
}

func newServerTrash(t *testing.T) serverTrash {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := serverTrash{
		home: filepath.Join(base, "home"),
		vol:  filepath.Join(base, "vol"),
		proj: filepath.Join(base, "home", "proj"),
	}
	s.trash = filepath.Join(s.home, ".orch", "trash")
	s.vproj = filepath.Join(s.vol, "srv", "proj")
	for _, p := range []string{
		filepath.Join(s.proj, "a.txt"),
		filepath.Join(s.proj, "docs", "a.txt"),
		filepath.Join(s.vproj, "b.txt"),
	} {
		mustFile(t, p)
	}
	old := trashVolumeFor
	trashVolumeFor = func(home string) trashVolume { return fakeVolume(t, home, s.vol) }
	t.Cleanup(func() { trashVolumeFor = old })
	s.f = NewFiles(Options{
		Roots:          func(context.Context) ([]string, []string, error) { return []string{s.proj, s.vproj}, nil, nil },
		TrashDir:       s.trash,
		PerVolumeTrash: true,
		Clock:          func() time.Time { return time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC) },
	})
	return s
}

func inode(t *testing.T, p string) uint64 {
	t.Helper()
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Sys().(*syscall.Stat_t).Ino
}

func readIndex(t *testing.T, trash string) []trashRecord {
	t.Helper()
	fh, err := os.Open(filepath.Join(trash, trashIndexName))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fh.Close() }()
	var out []trashRecord
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		var r trashRecord
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("index line %q: %v", sc.Text(), err)
		}
		out = append(out, r)
	}
	return out
}

func TestServerTrashHomeDeviceKeepsInodeAndIndexes(t *testing.T) {
	s := newServerTrash(t)
	from := filepath.Join(s.proj, "a.txt")
	ino := inode(t, from)
	if err := s.f.Trash(bg, s.proj, "a.txt"); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(s.trash, "a.txt")
	mustExist(t, from, false)
	if got := inode(t, to); got != ino {
		t.Errorf("inode %d -> %d: the item was copied, not renamed", ino, got)
	}
	recs := readIndex(t, s.trash)
	if len(recs) != 2 || recs[0].State != "moving" || recs[1].State != "done" {
		t.Fatalf("index = %+v, want a moving line then a done line", recs)
	}
	r := recs[1]
	if r.From != from || r.To != to || r.Dev != 1 || r.At != "2026-12-14T10:00:00Z" || r.Volume == "" {
		t.Errorf("index line = %+v", r)
	}
	fi, err := os.Lstat(filepath.Join(s.trash, trashIndexName))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("index mode = %v, %v; want 0600", fi, err)
	}
}

func TestServerTrashOtherVolumeUsesItsTrash(t *testing.T) {
	s := newServerTrash(t)
	from := filepath.Join(s.vproj, "b.txt")
	ino := inode(t, from)
	if err := s.f.Trash(bg, s.vproj, "b.txt"); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(s.vol, ".orch-trash", strconv.Itoa(os.Getuid()), "b.txt")
	mustExist(t, from, false)
	if got := inode(t, to); got != ino {
		t.Errorf("inode %d -> %d", ino, got)
	}
	recs := readIndex(t, s.trash)
	if len(recs) != 2 || recs[1].To != to || recs[1].Volume != s.vol || recs[1].Dev != 2 || recs[1].State != "done" {
		t.Fatalf("index = %+v", recs)
	}
	mustExist(t, filepath.Join(s.trash, "b.txt"), false)
}

func TestServerTrashEXDEVRefusesAndMovesNothing(t *testing.T) {
	s := newServerTrash(t)
	old := trashRename
	trashRename = func(from, to string) error {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
	}
	t.Cleanup(func() { trashRename = old })

	err := s.f.Trash(bg, s.vproj, "b.txt")
	wantNotWritable(t, err, s.vol)
	mustExist(t, filepath.Join(s.vproj, "b.txt"), true)
	items, err := s.f.Trashed(bg)
	if err != nil || len(items) != 0 {
		t.Fatalf("Trashed after a refused move = %+v, %v; want none", items, err)
	}
}

func TestServerTrashVolumeCheckRefuses(t *testing.T) {
	s := newServerTrash(t)
	// A .orch-trash that is a symlink fails the volume check.
	if err := os.Symlink(s.home, filepath.Join(s.vol, ".orch-trash")); err != nil {
		t.Fatal(err)
	}
	wantNotWritable(t, s.f.Trash(bg, s.vproj, "b.txt"), s.vol)
	mustExist(t, filepath.Join(s.vproj, "b.txt"), true)
	if recs := readIndex(t, s.trash); len(recs) != 0 {
		t.Errorf("a refused move was indexed: %+v", recs)
	}
}

func TestServerTrashTakenNameGetsNumber(t *testing.T) {
	s := newServerTrash(t)
	if err := s.f.Trash(bg, s.proj, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := s.f.Trash(bg, s.proj, "docs/a.txt"); err != nil {
		t.Fatal(err)
	}
	mustExist(t, filepath.Join(s.trash, "a.txt"), true)
	mustExist(t, filepath.Join(s.trash, "a (1).txt"), true)
	items, err := s.f.Trashed(bg)
	if err != nil || len(items) != 2 || items[1].From != filepath.Join(s.proj, "docs", "a.txt") || items[1].To != filepath.Join(s.trash, "a (1).txt") {
		t.Fatalf("Trashed = %+v, %v", items, err)
	}
}

func TestServerTrashedListsBothVolumesAndRestores(t *testing.T) {
	s := newServerTrash(t)
	if err := s.f.Trash(bg, s.proj, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := s.f.Trash(bg, s.vproj, "b.txt"); err != nil {
		t.Fatal(err)
	}
	items, err := s.f.Trashed(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("Trashed = %+v, want 2 items", items)
	}
	if items[0].From != filepath.Join(s.proj, "a.txt") || items[1].From != filepath.Join(s.vproj, "b.txt") || items[1].Volume != s.vol {
		t.Fatalf("Trashed = %+v", items)
	}
	// A restore is a rename back; the restored item leaves the listing.
	if err := os.Rename(items[1].To, items[1].From); err != nil {
		t.Fatal(err)
	}
	mustExist(t, filepath.Join(s.vproj, "b.txt"), true)
	items, err = s.f.Trashed(bg)
	if err != nil || len(items) != 1 || items[0].From != filepath.Join(s.proj, "a.txt") {
		t.Fatalf("Trashed after restore = %+v, %v", items, err)
	}
}

func TestServerTrashRefusesTheFolderItself(t *testing.T) {
	s := newServerTrash(t)
	for _, rel := range []string{"", ".", "docs/..", "..", "../proj"} {
		if err := s.f.Trash(bg, s.proj, rel); err == nil {
			t.Errorf("Trash(%q) was accepted", rel)
		}
	}
	mustExist(t, filepath.Join(s.proj, "a.txt"), true)
	if recs := readIndex(t, s.trash); len(recs) != 0 {
		t.Errorf("a refusal was indexed: %+v", recs)
	}
}

// The Mac keeps no index: Trashed is not offered without PerVolumeTrash.
func TestTrashedWithoutPerVolumeTrash(t *testing.T) {
	f := NewFiles(Options{TrashDir: t.TempDir()})
	if _, err := f.Trashed(bg); err == nil {
		t.Error("Trashed without PerVolumeTrash answered")
	}
}

// An empty server trash lists nothing, without error.
func TestServerTrashedEmpty(t *testing.T) {
	s := newServerTrash(t)
	items, err := s.f.Trashed(bg)
	if err != nil || items == nil || len(items) != 0 {
		t.Fatalf("Trashed = %#v, %v; want an empty list", items, err)
	}
}

// The index lives in the home trash, so an item of its name must never land
// on it: it would be renamed over the record of where everything went.
func TestServerTrashItemNamedAsTheIndexKeepsTheIndex(t *testing.T) {
	s := newServerTrash(t)
	from := filepath.Join(s.proj, trashIndexName)
	if err := os.WriteFile(from, []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.f.Trash(bg, s.proj, trashIndexName); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(s.trash, "index (1).jsonl")
	if b, err := os.ReadFile(to); err != nil || string(b) != "mine\n" {
		t.Errorf("trashed file = %q, %v; want its content untouched", b, err)
	}
	recs := readIndex(t, s.trash)
	if len(recs) != 2 || recs[1].From != from || recs[1].To != to || recs[1].State != "done" {
		t.Errorf("index = %+v", recs)
	}
}

// A call that answers "cancelled" moved nothing.
func TestTrashOfACancelledCallMovesNothing(t *testing.T) {
	s := newServerTrash(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	mac := NewFiles(Options{Roots: s.f.opts.Roots, TrashDir: filepath.Join(s.home, ".Trash")})
	for name, f := range map[string]Files{"server": s.f, "mac": mac} {
		if err := f.Trash(ctx, s.proj, "a.txt"); !errors.Is(err, context.Canceled) {
			t.Errorf("%s: Trash = %v, want context.Canceled", name, err)
		}
		if _, err := os.Lstat(filepath.Join(s.proj, "a.txt")); err != nil {
			t.Fatalf("%s: a cancelled Trash moved the file: %v", name, err)
		}
	}
	if recs := readIndex(t, s.trash); len(recs) != 0 {
		t.Errorf("a cancelled Trash was indexed: %+v", recs)
	}
}

// Without its index line an item could not be found again, so nothing moves
// when the line cannot be written.
func TestServerTrashWithoutAnIndexMovesNothing(t *testing.T) {
	s := newServerTrash(t)
	if err := os.MkdirAll(filepath.Join(s.trash, trashIndexName), 0o700); err != nil {
		t.Fatal(err)
	}
	for root, rel := range map[string]string{s.proj: "a.txt", s.vproj: "b.txt"} {
		if err := s.f.Trash(bg, root, rel); err == nil {
			t.Errorf("Trash(%s) with an index that cannot be written succeeded", rel)
		}
		mustExist(t, filepath.Join(root, rel), true)
	}
}

// A symlink goes to the trash as a link, and what it names stays.
func TestServerTrashMovesASymlinkAsALink(t *testing.T) {
	s := newServerTrash(t)
	outside := filepath.Join(s.home, "outside")
	mustFile(t, filepath.Join(outside, "keep.txt"))
	for name, target := range map[string]string{"todir": outside, "tofile": filepath.Join(outside, "keep.txt"), "dangling": filepath.Join(outside, "none")} {
		if err := os.Symlink(target, filepath.Join(s.proj, name)); err != nil {
			t.Fatal(err)
		}
		if err := s.f.Trash(bg, s.proj, name); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got, err := os.Readlink(filepath.Join(s.trash, name)); err != nil || got != target {
			t.Errorf("%s in the trash = %q, %v; want a link to %s", name, got, err, target)
		}
	}
	mustExist(t, filepath.Join(outside, "keep.txt"), true)
	// Through the link is outside the folder.
	if err := os.Symlink(outside, filepath.Join(s.proj, "todir")); err != nil {
		t.Fatal(err)
	}
	if err := s.f.Trash(bg, s.proj, "todir/keep.txt"); err == nil {
		t.Error("Trash through a symlink out of the folder was accepted")
	}
	mustExist(t, filepath.Join(outside, "keep.txt"), true)
}

// The host's git discards an untracked file into the same trash (#818).
func TestHostGitDiscardsAnUntrackedFileIntoTheTrash(t *testing.T) {
	s := newServerTrash(t)
	isolateGit(t)
	gitIn(t, s.proj, "init", "-q")
	gitIn(t, s.proj, "add", "docs")
	gitIn(t, s.proj, "-c", "user.name=t", "-c", "user.email=t@example.test", "commit", "-q", "-m", "one")
	g := New(s.f.opts).Git()
	facts, err := g.PrepareDiscard(bg, s.proj, "a.txt")
	if err != nil {
		t.Fatalf("PrepareDiscard: %v", err)
	}
	mustExist(t, filepath.Join(s.proj, "a.txt"), true)
	if err := g.Discard(bg, s.proj, "a.txt", facts.Token); err != nil {
		t.Fatalf("Discard: %v", err)
	}
	mustExist(t, filepath.Join(s.proj, "a.txt"), false)
	mustExist(t, filepath.Join(s.trash, "a.txt"), true)
	if items, err := s.f.Trashed(bg); err != nil || len(items) != 1 || items[0].From != filepath.Join(s.proj, "a.txt") {
		t.Errorf("Trashed = %+v, %v", items, err)
	}
}

// swapSeam sets a seam for the test.
func swapSeam[T any](t *testing.T, seam *T, v T) {
	t.Helper()
	old := *seam
	*seam = v
	t.Cleanup(func() { *seam = old })
}

// trashContents reads every regular file under the trash directory dir but
// orch's own, by its content.
func trashContents(t *testing.T, dir string) map[string]string {
	t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || p == filepath.Join(dir, trashIndexName) {
			return err
		}
		b, err := os.ReadFile(p)
		got[string(b)] = p
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// Two callers trash files of one name at once and every file survives. The
// rename here is a plain one, which replaces what is there: only trashMu
// keeps two moves from choosing the same name (without it most are lost).
func TestTrashOfOneNameByTwoCallersKeepsEveryFile(t *testing.T) {
	const files = 60
	for _, server := range []bool{true, false} {
		t.Run(fmt.Sprintf("server=%v", server), func(t *testing.T) {
			s := newServerTrash(t)
			swapSeam(t, &trashRename, os.Rename)
			f, dir := s.f, s.trash
			if !server {
				dir = filepath.Join(s.home, ".Trash")
				f = NewFiles(Options{Roots: s.f.opts.Roots, TrashDir: dir})
			}
			for i := range files {
				p := filepath.Join(s.proj, "d", strconv.Itoa(i), "same.txt")
				mustFile(t, p)
				if err := os.WriteFile(p, []byte(strconv.Itoa(i)), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var wg sync.WaitGroup
			start := make(chan struct{})
			for caller := range 2 {
				wg.Go(func() {
					<-start
					for i := caller; i < files; i += 2 {
						if err := f.Trash(bg, s.proj, fmt.Sprintf("d/%d/same.txt", i)); err != nil {
							t.Errorf("Trash %d: %v", i, err)
						}
					}
				})
			}
			close(start)
			wg.Wait()
			if got := trashContents(t, dir); len(got) != files {
				t.Errorf("%d of %d files are in the trash: %d lost", len(got), files, files-len(got))
			}
			if server {
				if items, err := f.Trashed(bg); err != nil || len(items) != files {
					t.Errorf("Trashed lists %d of %d, %v", len(items), files, err)
				}
			}
		})
	}
}

// Another process takes the chosen name between the check and the rename: its
// file stays and the item gets the next name.
func TestTrashNeverReplacesANameTakenMeanwhile(t *testing.T) {
	for _, server := range []bool{true, false} {
		t.Run(fmt.Sprintf("server=%v", server), func(t *testing.T) {
			s := newServerTrash(t)
			f, dir := s.f, s.trash
			if !server {
				dir = filepath.Join(s.home, ".Trash")
				f = NewFiles(Options{Roots: s.f.opts.Roots, TrashDir: dir})
			}
			real, first := trashRename, true
			swapSeam(t, &trashRename, func(from, to string) error {
				if first {
					first = false
					if err := os.WriteFile(to, []byte("theirs"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				return real(from, to)
			})
			if err := f.Trash(bg, s.proj, "a.txt"); err != nil {
				t.Fatal(err)
			}
			got := trashContents(t, dir)
			if got["theirs"] != filepath.Join(dir, "a.txt") || got["x"] != filepath.Join(dir, "a (1).txt") {
				t.Errorf("the trash holds %v, want theirs in a.txt and ours in a (1).txt", got)
			}
			if server {
				items, err := f.Trashed(bg)
				if err != nil || len(items) != 1 || items[0].To != filepath.Join(dir, "a (1).txt") {
					t.Errorf("Trashed = %+v, %v; want only ours", items, err)
				}
			}
		})
	}
}

// A filesystem without the no-replace flag: the item goes into a directory
// made for it alone, so a plain rename has nothing to replace.
func TestTrashWithoutNoReplaceUsesAFreshDirectory(t *testing.T) {
	for _, errno := range []syscall.Errno{syscall.EINVAL, syscall.ENOSYS, syscall.ENOTSUP, syscall.EOPNOTSUPP} {
		t.Run(errno.Error(), func(t *testing.T) {
			s := newServerTrash(t)
			swapSeam(t, &trashRename, func(from, to string) error {
				return &os.LinkError{Op: "rename", Old: from, New: to, Err: errno}
			})
			from := filepath.Join(s.proj, "a.txt")
			ino := inode(t, from)
			// Taken after the name was chosen, by another process.
			swapSeam(t, &trashRenameInto, func(from, to string) error {
				if err := os.WriteFile(filepath.Join(s.trash, "a.txt"), []byte("theirs"), 0o600); err != nil {
					t.Fatal(err)
				}
				return os.Rename(from, to)
			})
			if err := s.f.Trash(bg, s.proj, "a.txt"); err != nil {
				t.Fatal(err)
			}
			mustExist(t, from, false)
			items, err := s.f.Trashed(bg)
			if err != nil || len(items) != 1 || items[0].From != from {
				t.Fatalf("Trashed = %+v, %v; want the item", items, err)
			}
			to := items[0].To
			if inode(t, to) != ino || filepath.Base(to) != "a.txt" || filepath.Dir(filepath.Dir(to)) != s.trash {
				t.Errorf("the item is at %s, want <trash>/<fresh>/a.txt", to)
			}
			if b, _ := os.ReadFile(filepath.Join(s.trash, "a.txt")); string(b) != "theirs" {
				t.Errorf("their a.txt = %q, it was replaced", b)
			}
		})
	}
}

// The fallback's rename fails: nothing moved and its directory is gone.
func TestTrashFallbackThatFailsMovesNothing(t *testing.T) {
	s := newServerTrash(t)
	swapSeam(t, &trashRename, func(from, to string) error {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.ENOTSUP}
	})
	swapSeam(t, &trashRenameInto, func(from, to string) error {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
	})
	wantNotWritable(t, s.f.Trash(bg, s.vproj, "b.txt"), s.vol)
	mustExist(t, filepath.Join(s.vproj, "b.txt"), true)
	if items, err := s.f.Trashed(bg); err != nil || len(items) != 0 {
		t.Errorf("Trashed = %+v, %v; want none", items, err)
	}
	entries, err := os.ReadDir(filepath.Join(s.vol, ".orch-trash", strconv.Itoa(os.Getuid())))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != ".gitignore" {
			t.Errorf("%s was left in the trash", e.Name())
		}
	}
}

// The item is in the trash but its "done" line cannot be written: that is a
// success, logged, and Trashed lists the item from its "moving" line.
func TestServerTrashDoneLineFailureIsLoggedNotReturned(t *testing.T) {
	s := newServerTrash(t)
	var logged []string
	s.f.opts.Logf = func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) }
	index, aside := filepath.Join(s.trash, trashIndexName), filepath.Join(s.home, "aside")
	real := trashRename
	swapSeam(t, &trashRename, func(from, to string) error {
		if err := real(from, to); err != nil {
			return err
		}
		if err := os.Rename(index, aside); err != nil {
			return err
		}
		return os.Mkdir(index, 0o700) // the next append fails
	})
	if err := s.f.Trash(bg, s.proj, "a.txt"); err != nil {
		t.Errorf("Trash = %v, want success: the file is in the trash", err)
	}
	mustExist(t, filepath.Join(s.proj, "a.txt"), false)
	mustExist(t, filepath.Join(s.trash, "a.txt"), true)
	if len(logged) != 1 || !strings.Contains(logged[0], filepath.Join(s.trash, "a.txt")) {
		t.Errorf("logged %q, want one line naming the item", logged)
	}
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(aside, index); err != nil {
		t.Fatal(err)
	}
	if items, err := s.f.Trashed(bg); err != nil || len(items) != 1 {
		t.Errorf("Trashed = %+v, %v; want the item", items, err)
	}
}

// The volume's checks run under the lock, and a call cancelled by then (while
// it waited for the lock) moves nothing and leaves no line.
func TestServerTrashCancelledUnderTheLockMovesNothing(t *testing.T) {
	s := newServerTrash(t)
	ctx, cancel := context.WithCancel(context.Background())
	resolver := trashVolumeFor
	swapSeam(t, &trashVolumeFor, func(home string) trashVolume {
		if trashMu.TryLock() {
			trashMu.Unlock()
			t.Error("the volume is checked outside the lock")
		}
		cancel()
		return resolver(home)
	})
	if err := s.f.Trash(ctx, s.proj, "a.txt"); !errors.Is(err, context.Canceled) {
		t.Errorf("Trash = %v, want context.Canceled", err)
	}
	mustExist(t, filepath.Join(s.proj, "a.txt"), true)
	if recs := readIndex(t, s.trash); len(recs) != 0 {
		t.Errorf("a cancelled Trash was indexed: %+v", recs)
	}
}

// A folder swapped for a link out of the project after the confined Lstat is
// caught by the second resolution: "outside the folder".
func TestTrashRefusesAParentSwappedForALinkOutside(t *testing.T) {
	for _, server := range []bool{true, false} {
		t.Run(fmt.Sprintf("server=%v", server), func(t *testing.T) {
			s := newServerTrash(t)
			f := s.f
			if !server {
				f = NewFiles(Options{Roots: s.f.opts.Roots, TrashDir: filepath.Join(s.home, ".Trash")})
			}
			outside := filepath.Join(s.home, "outside")
			mustFile(t, filepath.Join(outside, "a.txt"))
			docs := filepath.Join(s.proj, "docs")
			swapped := false
			swapSeam(t, &trashEvalSymlinks, func(p string) (string, error) {
				if !swapped {
					swapped = true
					if err := os.Rename(docs, docs+".old"); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(outside, docs); err != nil {
						t.Fatal(err)
					}
				}
				return filepath.EvalSymlinks(p)
			})
			err := f.Trash(bg, s.proj, "docs/a.txt")
			if err == nil || !strings.Contains(err.Error(), "outside the folder") {
				t.Errorf("Trash = %v, want outside the folder", err)
			}
			mustExist(t, filepath.Join(outside, "a.txt"), true)
		})
	}
}

// ~/.orch can be an added folder, and so can a volume's root: the trash, what
// is in it and what holds it are not trashed from there.
func TestServerTrashRefusesTheTrashItself(t *testing.T) {
	s := newServerTrash(t)
	if err := s.f.Trash(bg, s.proj, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := s.f.Trash(bg, s.vproj, "b.txt"); err != nil {
		t.Fatal(err)
	}
	uid := strconv.Itoa(os.Getuid())
	orch := filepath.Join(s.home, ".orch")
	s.f.opts.Roots = func(context.Context) ([]string, []string, error) {
		return []string{s.home, orch, s.trash, s.vol}, nil, nil
	}
	before := len(readIndex(t, s.trash))
	for _, tc := range []struct{ root, rel string }{
		{orch, "trash/index.jsonl"},
		{orch, "trash/a.txt"},
		{orch, "trash"},
		{s.trash, "a.txt"},
		{s.home, ".orch"},
		{s.vol, ".orch-trash"},
		{s.vol, ".orch-trash/" + uid},
		{s.vol, ".orch-trash/" + uid + "/b.txt"},
		{s.vol, ".orch-trash/" + uid + "/.gitignore"},
	} {
		err := s.f.Trash(bg, tc.root, tc.rel)
		code, params := workspace.CodeOf(err)
		if code != "trash.is_trash" || !strings.HasSuffix(params["path"], path.Base(tc.rel)) {
			t.Errorf("Trash(%s, %s) = %v, want a refusal", tc.root, tc.rel, err)
		}
		mustExist(t, filepath.Join(tc.root, tc.rel), true)
	}
	if after := len(readIndex(t, s.trash)); after != before {
		t.Errorf("the refusals wrote %d index lines", after-before)
	}
	// Beside the trash is an ordinary file.
	mustFile(t, filepath.Join(orch, "trash.txt"))
	if err := s.f.Trash(bg, orch, "trash.txt"); err != nil {
		t.Errorf("Trash of ~/.orch/trash.txt = %v", err)
	}
}

// A repository that is itself the mount point (a container's /workspace) holds
// its volume's trash: what is trashed there stays out of git and of Source
// Control, and the .gitignore that does it is neither listed nor replaced.
func TestServerTrashInARepositoryThatIsTheVolumeIsIgnored(t *testing.T) {
	s := newServerTrash(t)
	s.f.opts.Roots = func(context.Context) ([]string, []string, error) { return []string{s.vol}, nil, nil }
	isolateGit(t)
	gitIn(t, s.vol, "init", "-q")
	gitIn(t, s.vol, "add", "srv")
	gitIn(t, s.vol, "-c", "user.name=t", "-c", "user.email=t@example.test", "commit", "-q", "-m", "one")
	for name, body := range map[string]string{"secret.env": "KEY=1", ".gitignore": "!*\n", "sub/.gitignore": "!*\n", "sub/key.pem": "k"} {
		p := filepath.Join(s.vol, name)
		mustFile(t, p)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	g := New(s.f.opts).Git()
	facts, err := g.PrepareDiscard(bg, s.vol, "secret.env")
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Discard(bg, s.vol, "secret.env", facts.Token); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{".gitignore", "sub"} {
		if err := s.f.Trash(bg, s.vol, rel); err != nil {
			t.Fatal(err)
		}
	}
	own := filepath.Join(s.vol, ".orch-trash", strconv.Itoa(os.Getuid()))
	if b, err := os.ReadFile(filepath.Join(own, ".gitignore")); err != nil || string(b) != "*\n" {
		t.Errorf("the trash's .gitignore = %q, %v; want *", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(own, ".gitignore (1)")); err != nil || string(b) != "!*\n" {
		t.Errorf("the user's .gitignore in the trash = %q, %v", b, err)
	}
	mustExist(t, filepath.Join(own, "secret.env"), true)
	if st := g.Status(bg, s.vol); !st.IsRepo || st.Error != "" || len(st.Untracked)+len(st.Changes)+len(st.Staged) != 0 {
		t.Errorf("Source Control says %+v, want a clean repository", st)
	}
	gitIn(t, s.vol, "add", "-A")
	gitIn(t, s.vol, "diff", "--cached", "--exit-code", "--stat") // fails, naming them, when anything is staged
	items, err := s.f.Trashed(bg)
	if err != nil || len(items) != 3 {
		t.Fatalf("Trashed = %+v, %v; want the 3 items", items, err)
	}
	for _, it := range items {
		if it.To == filepath.Join(own, ".gitignore") {
			t.Errorf("Trashed lists orch's own .gitignore: %+v", it)
		}
	}
}
