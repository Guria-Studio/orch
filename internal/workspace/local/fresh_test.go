package local

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// F27.2.T1: Fresh over temp folders, with the clock and every modification
// time set by the test.

// freshAt is the clock of a new freshBed.
var freshAt = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

// freshBed is an added folder with a clock the test moves by hand.
type freshBed struct {
	t     *testing.T
	f     Files
	root  string
	now   time.Time
	asked int // how often Options.Roots was called
}

func newFreshBed(t *testing.T) *freshBed {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := &freshBed{t: t, root: filepath.Join(base, "added"), now: freshAt}
	if err := os.Mkdir(b.root, 0o750); err != nil {
		t.Fatal(err)
	}
	b.f = NewFiles(Options{
		Roots: func(context.Context) ([]string, []string, error) {
			b.asked++
			return nil, []string{b.root}, nil
		},
		Clock: func() time.Time { return b.now },
	})
	return b
}

func (b *freshBed) path(rel string) string { return filepath.Join(b.root, filepath.FromSlash(rel)) }

// write puts body in rel, modified age before the clock's time.
func (b *freshBed) write(rel, body string, age time.Duration) {
	b.t.Helper()
	mustWrite(b.t, b.path(rel), body, 0o600)
	b.touch(rel, age)
}

// touch sets rel's modification time to age before the clock's time.
func (b *freshBed) touch(rel string, age time.Duration) {
	b.t.Helper()
	at := b.now.Add(-age)
	if err := os.Chtimes(b.path(rel), at, at); err != nil {
		b.t.Fatal(err)
	}
}

func (b *freshBed) fresh(req workspace.FreshRequest) workspace.FreshResult {
	b.t.Helper()
	res, err := b.f.Fresh(bg, b.root, req)
	if err != nil {
		b.t.Fatalf("Fresh = %v", err)
	}
	if res.Files == nil || res.Dirs == nil {
		b.t.Fatalf("Fresh = %#v; want lists that are never null", res)
	}
	if !res.Truncated && (res.FilesSeen != len(req.Files) || res.DirsSeen != len(req.Dirs)) {
		b.t.Fatalf("Fresh saw %d files and %d folders; want all of them, %d and %d", res.FilesSeen, res.DirsSeen, len(req.Files), len(req.Dirs))
	}
	return res
}

// file is the answer for one file sent with stamp; ok is false when the call
// says nothing of it.
func (b *freshBed) file(rel, stamp string) (c workspace.FreshFileChange, ok bool) {
	b.t.Helper()
	res := b.fresh(workspace.FreshRequest{Files: []workspace.FreshFile{{Path: rel, Stamp: stamp}}})
	if res.Truncated || len(res.Dirs) != 0 || len(res.Files) > 1 {
		b.t.Fatalf("Fresh of the file %s = %+v", rel, res)
	}
	if len(res.Files) == 0 {
		return c, false
	}
	if res.Files[0].Path != rel {
		b.t.Fatalf("Fresh of the file %s answers for %s", rel, res.Files[0].Path)
	}
	return res.Files[0], true
}

// dir is file for a folder.
func (b *freshBed) dir(rel, stamp string) (c workspace.FreshDirChange, ok bool) {
	b.t.Helper()
	res := b.fresh(workspace.FreshRequest{Dirs: []workspace.FreshDir{{Path: rel, Stamp: stamp}}})
	if res.Truncated || len(res.Files) != 0 || len(res.Dirs) > 1 {
		b.t.Fatalf("Fresh of the folder %q = %+v", rel, res)
	}
	if len(res.Dirs) == 0 {
		return c, false
	}
	if res.Dirs[0].Path != rel {
		b.t.Fatalf("Fresh of the folder %q answers for %q", rel, res.Dirs[0].Path)
	}
	return res.Dirs[0], true
}

// readVersion is the version Read gives, which every answer must agree with.
func (b *freshBed) readVersion(rel string) string {
	b.t.Helper()
	c, err := b.f.Read(bg, b.root, rel)
	if err != nil {
		b.t.Fatal(err)
	}
	return c.Version
}

func TestFreshAnswersAFileOncePerChange(t *testing.T) {
	b := newFreshBed(t)
	b.write("src/a.txt", "one\n", time.Hour)

	first, ok := b.file("src/a.txt", "")
	if !ok || first.Gone || first.Version == "" || first.Version != b.readVersion("src/a.txt") {
		t.Fatalf("a file sent with no stamp = %+v, %v; want the version Read gives", first, ok)
	}
	if first.Stamp == "" || strings.HasSuffix(first.Stamp, "~") {
		t.Fatalf("stamp = %q; want a settled one for a file an hour old", first.Stamp)
	}
	if got, ok := b.file("src/a.txt", first.Stamp); ok {
		t.Errorf("sent back with its stamp = %+v; want no answer", got)
	}

	b.write("src/a.txt", "two, longer\n", time.Minute)
	second, ok := b.file("src/a.txt", first.Stamp)
	if !ok || second.Gone || second.Stamp == first.Stamp || second.Version == first.Version || second.Version != b.readVersion("src/a.txt") {
		t.Errorf("after a change = %+v, %v; want a new stamp and the version Read gives", second, ok)
	}

	// A touch is a new stamp over the same bytes.
	b.touch("src/a.txt", 30*time.Second)
	touched, ok := b.file("src/a.txt", second.Stamp)
	if !ok || touched.Stamp == second.Stamp || touched.Version != second.Version {
		t.Errorf("after a touch = %+v, %v; want a new stamp and the version %s", touched, ok, second.Version)
	}

	if err := os.Remove(b.path("src/a.txt")); err != nil {
		t.Fatal(err)
	}
	gone, ok := b.file("src/a.txt", touched.Stamp)
	if want := (workspace.FreshFileChange{Path: "src/a.txt", Gone: true}); !ok || gone != want {
		t.Errorf("after a delete = %+v, %v; want %+v", gone, ok, want)
	}
}

// The version the caller holds does not decide the answer: a stamp that
// differs is answered even when the bytes are the ones it shows.
func TestFreshGoesByTheStampAndNotTheVersionSent(t *testing.T) {
	b := newFreshBed(t)
	b.write("a.txt", "one\n", time.Hour)
	first, _ := b.file("a.txt", "")
	for _, version := range []string{first.Version, "", "other"} {
		res := b.fresh(workspace.FreshRequest{Files: []workspace.FreshFile{
			{Path: "a.txt", Version: version, Stamp: "old"},
			{Path: "a.txt", Version: version, Stamp: first.Stamp},
		}})
		if len(res.Files) != 1 || res.Files[0] != first {
			t.Errorf("version %q: %+v; want only %+v, for the old stamp", version, res.Files, first)
		}
	}
}

// Two edits of one size inside the clock's resolution share a modification
// time. The first one's stamp is unsettled, so the second is reported too.
func TestFreshReportsTwoEditsOfTheSameSizeAndTime(t *testing.T) {
	b := newFreshBed(t)
	b.write("a.txt", "aaaa", time.Second)
	first, ok := b.file("a.txt", "")
	if !ok || !strings.HasSuffix(first.Stamp, "~") || first.Version != b.readVersion("a.txt") {
		t.Fatalf("a file one second old = %+v, %v; want its version and an unsettled stamp", first, ok)
	}

	b.write("a.txt", "bbbb", time.Second) // the same size and the same time
	b.now = b.now.Add(time.Second)        // now exactly freshSettle old
	second, ok := b.file("a.txt", first.Stamp)
	if !ok || second.Version == first.Version || second.Version != b.readVersion("a.txt") {
		t.Fatalf("the second edit = %+v, %v; want it reported with its own version", second, ok)
	}
	if second.Stamp != strings.TrimSuffix(first.Stamp, "~") {
		t.Errorf("stamp = %q; want %q settled", second.Stamp, first.Stamp)
	}
	if got, ok := b.file("a.txt", second.Stamp); ok {
		t.Errorf("after it settled = %+v; want no answer", got)
	}
}

// The edge of freshSettle, and a file whose time is ahead of this side's
// clock (a server with another clock wrote it): it cannot be told settled.
func TestFreshStampSettles(t *testing.T) {
	b := newFreshBed(t)
	for _, c := range []struct {
		age       time.Duration
		unsettled bool
	}{
		{-time.Hour, true},
		{0, true},
		{freshSettle - time.Millisecond, true},
		{freshSettle, false},
		{time.Hour, false},
	} {
		b.write("a.txt", "x", c.age)
		got, ok := b.file("a.txt", "")
		if !ok || strings.HasSuffix(got.Stamp, "~") != c.unsettled {
			t.Errorf("modified %v ago: stamp %q, %v; want unsettled %v", c.age, got.Stamp, ok, c.unsettled)
		}
	}
	if freshSettle != 2*time.Second {
		t.Errorf("freshSettle = %v; the contract says 2s", freshSettle)
	}
}

// The clock is read before the file's time: read after it, a slow call could
// settle a time that was still young. Here the edit lands as the clock is read.
func TestFreshReadsItsClockBeforeTheFilesTime(t *testing.T) {
	b := newFreshBed(t)
	b.write("a.txt", "early", time.Hour)
	b.write("d/1", "", time.Hour)
	b.f.opts.Clock = func() time.Time {
		b.write("a.txt", "later", 0)
		return b.now
	}
	got, ok := b.file("a.txt", "")
	if !ok || !strings.HasSuffix(got.Stamp, "~") || got.Version != b.readVersion("a.txt") {
		t.Errorf("Fresh = %+v, %v; want the edit's version under an unsettled stamp", got, ok)
	}

	defer func(n int) { maxFreshEntries = n }(maxFreshEntries)
	maxFreshEntries = 0
	b.touch("d", time.Hour)
	b.f.opts.Clock = func() time.Time {
		b.touch("d", 0)
		return b.now
	}
	if got, ok := b.dir("d", ""); !ok || !strings.HasSuffix(got.Stamp, "~") {
		t.Errorf("Fresh of a large folder = %+v, %v; want an unsettled stamp", got, ok)
	}
}

func TestFreshOfALargeFileHasNoVersion(t *testing.T) {
	b := newFreshBed(t)
	b.write("full.txt", strings.Repeat("x", MaxRead), time.Hour)
	if got, ok := b.file("full.txt", ""); !ok || got.Version == "" || got.Version != b.readVersion("full.txt") {
		t.Errorf("a file of MaxRead = %+v, %v; want the version Read gives", got, ok)
	}

	b.write("big.log", strings.Repeat("x", MaxRead+1), time.Hour)
	first, ok := b.file("big.log", "")
	if !ok || first.Version != "" || first.Stamp == "" || first.Gone {
		t.Fatalf("a file over MaxRead = %+v, %v; want a stamp and no version", first, ok)
	}
	if got, ok := b.file("big.log", first.Stamp); ok {
		t.Errorf("sent back with its stamp = %+v; want no answer", got)
	}
	b.write("big.log", strings.Repeat("x", MaxRead+2), time.Hour)
	grown, ok := b.file("big.log", first.Stamp)
	if !ok || grown.Version != "" || grown.Stamp == first.Stamp {
		t.Errorf("after it grew = %+v, %v; want another stamp and no version", grown, ok)
	}
	b.touch("big.log", time.Minute)
	if got, ok := b.file("big.log", grown.Stamp); !ok || got.Stamp == grown.Stamp {
		t.Errorf("rewritten at the same size = %+v, %v; want another stamp", got, ok)
	}
}

func TestFreshFolderStampFollowsItsListing(t *testing.T) {
	b := newFreshBed(t)
	b.write("src/a.txt", "a", time.Hour)
	b.write("src/sub/deep.txt", "d", time.Hour)
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	last, ok := b.dir("src", "")
	if !ok || last.Gone || last.Stamp == "" {
		t.Fatalf("a folder sent with no stamp = %+v, %v", last, ok)
	}
	for _, step := range []struct {
		name    string
		do      func()
		changed bool
	}{
		{"nothing happened", func() {}, false},
		{"a file inside was written", func() { b.write("src/a.txt", "another text", 0) }, false},
		{"something changed two levels down", func() { b.write("src/sub/new.txt", "n", 0) }, false},
		{"only the folder's time changed", func() { b.touch("src", time.Minute) }, false},
		{"a file was added", func() { b.write("src/b.txt", "b", time.Hour) }, true},
		{"a file was renamed", func() { do(os.Rename(b.path("src/b.txt"), b.path("src/c.txt"))) }, true},
		{"a file was removed", func() { do(os.Remove(b.path("src/c.txt"))) }, true},
		{".git was added", func() { do(os.Mkdir(b.path("src/.git"), 0o750)) }, false},
		{"a file became a folder", func() {
			do(os.Remove(b.path("src/a.txt")))
			do(os.Mkdir(b.path("src/a.txt"), 0o750))
		}, true},
	} {
		step.do()
		got, ok := b.dir("src", last.Stamp)
		if ok != step.changed || got.Gone || (ok && got.Stamp == last.Stamp) {
			t.Fatalf("%s: %+v, %v; want an answer: %v", step.name, got, ok, step.changed)
		}
		if ok {
			last = got
		}
	}

	do(os.RemoveAll(b.path("src")))
	gone, ok := b.dir("src", last.Stamp)
	if want := (workspace.FreshDirChange{Path: "src", Gone: true}); !ok || gone != want {
		t.Errorf("after the folder was deleted = %+v, %v; want %+v", gone, ok, want)
	}
}

// "" is the folder itself, and an empty folder has a stamp like any other.
func TestFreshOfTheFolderItself(t *testing.T) {
	b := newFreshBed(t)
	empty, ok := b.dir("", "")
	if !ok || empty.Gone || empty.Stamp == "" {
		t.Fatalf("the empty folder itself = %+v, %v; want a stamp", empty, ok)
	}
	if got, ok := b.dir("", empty.Stamp); ok {
		t.Errorf("sent back with its stamp = %+v; want no answer", got)
	}
	b.write("a.txt", "a", time.Hour)
	if got, ok := b.dir("", empty.Stamp); !ok || got.Stamp == empty.Stamp {
		t.Errorf("after a file was added = %+v, %v; want another stamp", got, ok)
	}
}

// A folder over maxFreshEntries goes by its modification time: the same names
// give another stamp when it moves, and other names give the same when not.
func TestFreshOfALargeFolderGoesByItsTime(t *testing.T) {
	if maxFreshEntries != 5000 {
		t.Errorf("maxFreshEntries = %d; the contract says 5000", maxFreshEntries)
	}
	defer func(n int) { maxFreshEntries = n }(maxFreshEntries)
	maxFreshEntries = 3
	b := newFreshBed(t)
	for _, name := range []string{"1", "2", "3"} {
		b.write("d/"+name, "", time.Hour)
	}

	// At the limit it is still the listing, and .git does not count.
	b.touch("d", time.Hour)
	listed, _ := b.dir("d", "")
	if err := os.Mkdir(b.path("d/.git"), 0o750); err != nil {
		t.Fatal(err)
	}
	b.touch("d", time.Minute)
	if got, ok := b.dir("d", listed.Stamp); ok {
		t.Errorf("at the limit, with .git and another time = %+v; want no answer", got)
	}

	b.write("d/4", "", time.Hour)
	b.touch("d", time.Hour)
	first, ok := b.dir("d", listed.Stamp)
	if !ok || first.Stamp == listed.Stamp || strings.HasSuffix(first.Stamp, "~") {
		t.Fatalf("over the limit = %+v, %v; want a settled stamp of its time", first, ok)
	}
	if err := os.Rename(b.path("d/4"), b.path("d/5")); err != nil {
		t.Fatal(err)
	}
	b.touch("d", time.Hour)
	if got, ok := b.dir("d", first.Stamp); ok {
		t.Errorf("other names at the same time = %+v; want no answer", got)
	}
	b.touch("d", time.Second)
	second, ok := b.dir("d", first.Stamp)
	if !ok || second.Stamp == first.Stamp || !strings.HasSuffix(second.Stamp, "~") {
		t.Fatalf("changed a second ago = %+v, %v; want an unsettled stamp", second, ok)
	}
	b.now = b.now.Add(time.Second)
	if got, ok := b.dir("d", second.Stamp); !ok || got.Stamp != strings.TrimSuffix(second.Stamp, "~") {
		t.Errorf("once settled = %+v, %v; want %q without its ~", got, ok, second.Stamp)
	}
}

// What a path that is not the kind asked for answers, and what never does.
// Each row is asked between two good items, which are answered whatever it is.
func TestFreshOneBadItemNeverFailsTheCall(t *testing.T) {
	b := newFreshBed(t)
	b.write("a.txt", "a", time.Hour)
	b.write("dir/in.txt", "in", time.Hour)
	b.write("locked.txt", "no", time.Hour)
	outside := filepath.Join(filepath.Dir(b.root), "outside")
	mustWrite(t, filepath.Join(outside, "secret.txt"), "s", 0o600)
	for link, to := range map[string]string{
		"out.txt":  filepath.Join(outside, "secret.txt"),
		"outdir":   outside,
		"in.txt":   "a.txt",
		"dangling": "nowhere",
	} {
		if err := os.Symlink(to, b.path(link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := syscall.Mkfifo(b.path("pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(b.path("locked.txt"), 0); err != nil {
		t.Fatal(err)
	}

	const leftOut, gone, answered = "left out", "gone", "answered"
	rows := []struct {
		name, path, file, dir string
	}{
		{"a file", "a.txt", answered, gone},
		{"a folder", "dir", gone, answered},
		{"a path that cleans to a file", "dir/../a.txt", answered, gone},
		{"the folder itself", "", leftOut, answered},
		{"the folder itself by another name", "dir/..", leftOut, answered},
		{"a missing path", "nope/deeper", gone, gone},
		{"a path under a file", "a.txt/x", gone, gone},
		{"a link inside the folder", "in.txt", answered, gone},
		{"a link to nothing", "dangling", gone, gone},
		{"dot dot", "../outside", leftOut, leftOut},
		{"dot dot to a file", "../outside/secret.txt", leftOut, leftOut},
		{"dot dot past a folder", "dir/../../outside/secret.txt", leftOut, leftOut},
		{"an absolute path", filepath.Join(outside, "secret.txt"), leftOut, leftOut},
		{"an absolute path inside the folder", b.path("a.txt"), leftOut, leftOut},
		{"a link out to a file", "out.txt", leftOut, leftOut},
		{"a link out to a folder", "outdir", leftOut, leftOut},
		{"a path through a link out", "outdir/secret.txt", leftOut, leftOut},
		{"a NUL in the path", "a\x00.txt", leftOut, leftOut},
		{"a pipe", "pipe", leftOut, gone},
	}
	if os.Getuid() != 0 { // root reads it anyway
		rows = append(rows, struct{ name, path, file, dir string }{"a file nobody may read", "locked.txt", leftOut, gone})
	}
	is := func(n int, isGone bool) string {
		switch {
		case n == 0:
			return leftOut
		case isGone:
			return gone
		}
		return answered
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			b.t = t
			res := b.fresh(workspace.FreshRequest{
				Files: []workspace.FreshFile{{Path: "a.txt"}, {Path: row.path}, {Path: "dir/in.txt"}},
				Dirs:  []workspace.FreshDir{{Path: "dir"}, {Path: row.path}, {Path: ""}},
			})
			if res.Truncated {
				t.Error("Truncated; nothing was past a cap")
			}
			nf, nd := len(res.Files), len(res.Dirs)
			if nf < 2 || res.Files[0].Path != "a.txt" || res.Files[nf-1].Path != "dir/in.txt" || res.Files[0].Version == "" || res.Files[nf-1].Version == "" {
				t.Fatalf("Files = %+v; want the two good files answered around it", res.Files)
			}
			if nd < 2 || res.Dirs[0].Path != "dir" || res.Dirs[nd-1].Path != "" || res.Dirs[0].Stamp == "" || res.Dirs[nd-1].Stamp == "" {
				t.Fatalf("Dirs = %+v; want the two good folders answered around it", res.Dirs)
			}
			file, dir := res.Files[1:nf-1], res.Dirs[1:nd-1]
			if got := is(len(file), len(file) > 0 && file[0].Gone); got != row.file {
				t.Errorf("as a file: %s (%+v); want %s", got, file, row.file)
			}
			if got := is(len(dir), len(dir) > 0 && dir[0].Gone); got != row.dir {
				t.Errorf("as a folder: %s (%+v); want %s", got, dir, row.dir)
			}
			// The caller finds its item by the path it sent, whatever that cleans to.
			if len(file) > 0 && file[0].Path != row.path || len(dir) > 0 && dir[0].Path != row.path {
				t.Errorf("answered as %+v and %+v; want the path sent, %q", file, dir, row.path)
			}
		})
	}
}

func TestFreshCaps(t *testing.T) {
	if MaxFreshFiles != 32 || MaxFreshDirs != 256 {
		t.Errorf("caps = %d files, %d folders; the contract says 32 and 256", MaxFreshFiles, MaxFreshDirs)
	}
	b := newFreshBed(t)
	var files []workspace.FreshFile
	for i := range MaxFreshFiles + 1 {
		rel := fmt.Sprintf("f%02d.txt", i)
		b.write(rel, rel, time.Hour)
		files = append(files, workspace.FreshFile{Path: rel})
	}
	var dirs []workspace.FreshDir
	for i := range MaxFreshDirs + 1 {
		rel := fmt.Sprintf("d%03d", i)
		if err := os.Mkdir(b.path(rel), 0o750); err != nil {
			t.Fatal(err)
		}
		dirs = append(dirs, workspace.FreshDir{Path: rel})
	}
	for _, c := range []struct {
		name                string
		files, dirs         int
		wantFiles, wantDirs int
		truncated           bool
	}{
		{"nothing asked", 0, 0, 0, 0, false},
		{"at both caps", 32, 256, 32, 256, false},
		{"33 files", 33, 1, 32, 1, true}, // the folders are still looked at
		{"257 folders", 1, 257, 1, 256, true},
	} {
		b.asked = 0
		res := b.fresh(workspace.FreshRequest{Files: files[:c.files], Dirs: dirs[:c.dirs]})
		if res.FilesSeen != c.wantFiles || res.DirsSeen != c.wantDirs {
			t.Errorf("%s: saw %d files and %d folders; want %d and %d", c.name, res.FilesSeen, res.DirsSeen, c.wantFiles, c.wantDirs)
		}
		if len(res.Files) != c.wantFiles || len(res.Dirs) != c.wantDirs || res.Truncated != c.truncated {
			t.Errorf("%s: %d files, %d folders, truncated %v; want %d, %d, %v", c.name, len(res.Files), len(res.Dirs), res.Truncated, c.wantFiles, c.wantDirs, c.truncated)
		}
		if slices.ContainsFunc(res.Files, func(f workspace.FreshFileChange) bool { return f.Path == files[MaxFreshFiles].Path }) {
			t.Errorf("%s: the file past the cap was answered", c.name)
		}
		if b.asked != 1 {
			t.Errorf("%s: the folder was admitted %d times; want once a call", c.name, b.asked)
		}
	}
}

func TestFreshStopsWhenItsTimeIsUp(t *testing.T) {
	b := newFreshBed(t)
	b.write("a.txt", "a", time.Hour)
	req := workspace.FreshRequest{Files: []workspace.FreshFile{{Path: "a.txt"}}, Dirs: []workspace.FreshDir{{Path: ""}}}
	want := func(name string, ctx context.Context) {
		t.Helper()
		res, err := b.f.Fresh(ctx, b.root, req)
		if err != nil || !res.Truncated || res.Files == nil || len(res.Files) != 0 || res.Dirs == nil || len(res.Dirs) != 0 || res.FilesSeen != 0 || res.DirsSeen != 0 {
			t.Errorf("%s: %#v, %v; want Truncated, two empty lists and nothing seen", name, res, err)
		}
	}

	done, cancel := context.WithCancel(bg)
	cancel()
	want("a context that is already done", done)

	if freshTimeout != 5*time.Second {
		t.Errorf("freshTimeout = %v; the contract says 5s", freshTimeout)
	}
	defer func(d time.Duration) { freshTimeout = d }(freshTimeout)
	freshTimeout = 0
	want("past freshTimeout", bg)
}

// The time can run out between two items: what was looked at is answered, and
// the counts say where the call stopped, whatever became of each item.
func TestFreshSaysHowFarItGot(t *testing.T) {
	b := newFreshBed(t)
	b.write("a.txt", "a", time.Hour)
	b.write("b.txt", "b", time.Hour)
	b.write("d/1", "", time.Hour)
	known, _ := b.file("a.txt", "")
	req := workspace.FreshRequest{
		// unchanged, left out (the clock is not read for it), gone, changed
		Files: []workspace.FreshFile{{Path: "a.txt", Stamp: known.Stamp}, {Path: "../x"}, {Path: "nope"}, {Path: "b.txt"}},
		Dirs:  []workspace.FreshDir{{Path: "d"}, {Path: "nope"}, {Path: ""}},
	}
	for _, c := range []struct {
		clocks              int // the call's time ends as the clock is read for the nth time
		filesSeen, dirsSeen int
		files, dirs         int
	}{
		{1, 1, 0, 0, 0},
		{2, 3, 0, 1, 0},
		{3, 4, 0, 2, 0},
		{4, 4, 1, 2, 1},
		{5, 4, 2, 2, 2},
	} {
		ctx, cancel := context.WithCancel(bg)
		left := c.clocks
		b.f.opts.Clock = func() time.Time {
			if left--; left == 0 {
				cancel()
			}
			return b.now
		}
		res, err := b.f.Fresh(ctx, b.root, req)
		cancel()
		if err != nil || !res.Truncated || res.FilesSeen != c.filesSeen || res.DirsSeen != c.dirsSeen || len(res.Files) != c.files || len(res.Dirs) != c.dirs {
			t.Errorf("stopped at clock %d: %+v, %v; want %d files and %d folders seen, %d and %d answered", c.clocks, res, err, c.filesSeen, c.dirsSeen, c.files, c.dirs)
		}
	}
}

// touchedReader fails the test that reads it.
type touchedReader struct{ t *testing.T }

func (r touchedReader) Read([]byte) (int, error) {
	r.t.Error("a file over MaxRead was read")
	return 0, io.EOF
}

// A file that was over MaxRead when it was stat'ed is not read at all: a log
// that grows on screen would cost a megabyte at every call. One that grew over
// it since is read no further than it takes to know.
func TestFreshVersionReadsNoMoreThanItNeeds(t *testing.T) {
	if v, err := freshVersion(touchedReader{t}, MaxRead+1); v != "" || err != nil {
		t.Errorf("over MaxRead = %q, %v; want no version", v, err)
	}
	grew := strings.NewReader(strings.Repeat("x", MaxRead+100))
	if v, err := freshVersion(grew, 10); v != "" || err != nil || grew.Len() != 99 {
		t.Errorf("grown since the stat = %q, %v with %d bytes unread; want no version and 99", v, err, grew.Len())
	}
	full := strings.Repeat("x", MaxRead)
	if v, err := freshVersion(strings.NewReader(full), MaxRead); v != FileVersion([]byte(full)) || err != nil {
		t.Errorf("exactly MaxRead = %q, %v; want its version", v, err)
	}
}

func TestFreshRefusesAFolderNobodyAdded(t *testing.T) {
	b := newFreshBed(t)
	other := filepath.Dir(b.root)
	mustWrite(t, filepath.Join(other, "a.txt"), "a", 0o600)
	res, err := b.f.Fresh(bg, other, workspace.FreshRequest{Files: []workspace.FreshFile{{Path: "a.txt"}}})
	if code, params := workspace.CodeOf(err); code != "files.not_added" || params["root"] != other {
		t.Errorf("Fresh = %+v, %v (%q %v); want files.not_added {root}", res, err, code, params)
	}
	if len(res.Files) != 0 || len(res.Dirs) != 0 || res.Truncated {
		t.Errorf("a refused call answered %+v", res)
	}
}
