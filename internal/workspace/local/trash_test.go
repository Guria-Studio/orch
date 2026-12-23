package local

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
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
