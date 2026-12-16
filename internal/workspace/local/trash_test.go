package local

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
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
	fh, err := os.Open(filepath.Join(trash, trashIndexName)) // #nosec G304 -- t.TempDir()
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
