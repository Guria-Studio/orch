package local

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// fakeVolume is a trashVolume whose second "volume" is the directory vol: the
// statDev seam says 2 for vol and everything under it, the real lstat's
// answer (must exist) mapped to 1 elsewhere.
func fakeVolume(t *testing.T, home, vol string) trashVolume {
	t.Helper()
	v := newTrashVolume(home)
	v.statDev = func(p string) (uint64, error) {
		if _, err := os.Lstat(p); err != nil {
			return 0, err
		}
		if p == vol || strings.HasPrefix(p, vol+string(filepath.Separator)) {
			return 2, nil
		}
		return 1, nil
	}
	return v
}

func mustFile(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func wantNotWritable(t *testing.T, err error, volume string) {
	t.Helper()
	code, params := workspace.CodeOf(err)
	if code != "trash.volume_not_writable" || params["volume"] != volume {
		t.Fatalf("err = %v (code %q, params %v), want trash.volume_not_writable {volume: %s}", err, code, params, volume)
	}
}

func TestTrashVolumeSameDeviceUsesHomeTrash(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home", ".orch", "trash")
	item := filepath.Join(base, "proj", "a.txt")
	mustFile(t, item)
	v := fakeVolume(t, home, filepath.Join(base, "vol"))

	d, err := v.dest(item)
	if err != nil {
		t.Fatal(err)
	}
	if d.Dir != home {
		t.Fatalf("Dir = %s, want %s", d.Dir, home)
	}
	fi, err := os.Lstat(home)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o700 {
		t.Errorf("~/.orch/trash mode = %o, want 0700", fi.Mode().Perm())
	}
	if _, err := os.Lstat(filepath.Join(base, ".orch-trash")); !os.IsNotExist(err) {
		t.Errorf("a .orch-trash was created on the home volume: %v", err)
	}
}

func TestTrashVolumeOtherDeviceCreatesVolumeTrash(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home", ".orch", "trash")
	vol := filepath.Join(base, "vol")
	item := filepath.Join(vol, "srv", "proj", "a.txt")
	mustFile(t, item)
	v := fakeVolume(t, home, vol)

	d, err := v.dest(item)
	if err != nil {
		t.Fatal(err)
	}
	shared := filepath.Join(vol, ".orch-trash")
	own := filepath.Join(shared, strconv.Itoa(os.Getuid()))
	if d.Dir != own || d.Volume != vol || d.Dev != 2 {
		t.Fatalf("dest = %+v, want Dir %s Volume %s Dev 2", d, own, vol)
	}
	fi, err := os.Lstat(shared)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSticky == 0 || fi.Mode().Perm() != 0o777 {
		t.Errorf(".orch-trash mode = %v, want 01777", fi.Mode())
	}
	fi, err = os.Lstat(own)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o700 || fi.Mode()&os.ModeSticky != 0 {
		t.Errorf("<uid> mode = %v, want 0700", fi.Mode())
	}
	// A second call reuses what the first one made.
	if d2, err := v.dest(item); err != nil || d2.Dir != own {
		t.Fatalf("second dest = %+v, %v", d2, err)
	}
}

func TestTrashVolumeRootStopsAtDeviceBoundary(t *testing.T) {
	base := t.TempDir()
	vol := filepath.Join(base, "vol")
	item := filepath.Join(vol, "a", "b", "c.txt")
	mustFile(t, item)
	v := fakeVolume(t, filepath.Join(base, "trash"), vol)
	if got := v.volumeRoot(item, 2); got != vol {
		t.Fatalf("volumeRoot = %s, want %s", got, vol)
	}
}

func TestTrashVolumeRootStopsAtSlash(t *testing.T) {
	v := newTrashVolume("unused")
	v.statDev = func(string) (uint64, error) { return 7, nil }
	if got := v.volumeRoot(filepath.Join("/", "a", "b", "c"), 7); got != "/" {
		t.Fatalf("volumeRoot = %s, want /", got)
	}
}

func TestTrashVolumeRefusesSymlinkedSharedDir(t *testing.T) {
	base := t.TempDir()
	vol := filepath.Join(base, "vol")
	item := filepath.Join(vol, "a.txt")
	mustFile(t, item)
	elsewhere := filepath.Join(base, "elsewhere")
	if err := os.Mkdir(elsewhere, 0o777); err != nil { // #nosec G301 -- a world-writable dir like /tmp is the case under test
		t.Fatal(err)
	}
	if err := os.Chmod(elsewhere, 0o1777); err != nil { // #nosec G302 -- a world-writable sticky dir like /tmp is the case under test
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(vol, ".orch-trash")); err != nil {
		t.Fatal(err)
	}
	v := fakeVolume(t, filepath.Join(base, "home", "trash"), vol)

	_, err := v.dest(item)
	wantNotWritable(t, err, vol)
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 {
		t.Errorf("something was created through the symlink: %v", entries)
	}
}

func TestTrashVolumeRefusesSharedDirOfAnotherUidNotSticky(t *testing.T) {
	base := t.TempDir()
	vol := filepath.Join(base, "vol")
	item := filepath.Join(vol, "a.txt")
	mustFile(t, item)
	shared := filepath.Join(vol, ".orch-trash")
	if err := os.Mkdir(shared, 0o755); err != nil { // #nosec G301 -- a shared dir without the sticky bit is the case under test
		t.Fatal(err)
	}
	v := fakeVolume(t, filepath.Join(base, "home", "trash"), vol)
	// The directory is the test user's; to the resolver it belongs to another uid.
	v.uid = os.Getuid() + 1

	_, err := v.dest(item)
	wantNotWritable(t, err, vol)
	if entries, _ := os.ReadDir(shared); len(entries) != 0 {
		t.Errorf("a <uid> dir was created in a foreign .orch-trash: %v", entries)
	}
}

func TestTrashVolumeRefusesUidDirWithMode0755(t *testing.T) {
	base := t.TempDir()
	vol := filepath.Join(base, "vol")
	item := filepath.Join(vol, "a.txt")
	mustFile(t, item)
	own := filepath.Join(vol, ".orch-trash", strconv.Itoa(os.Getuid()))
	if err := os.MkdirAll(own, 0o755); err != nil { // #nosec G301 -- mode 0755 is the case under test
		t.Fatal(err)
	}
	if err := os.Chmod(own, 0o755); err != nil { // #nosec G302 -- mode 0755 is the case under test
		t.Fatal(err)
	}
	v := fakeVolume(t, filepath.Join(base, "home", "trash"), vol)

	_, err := v.dest(item)
	wantNotWritable(t, err, vol)
}

func TestTrashVolumeRefusesSymlinkedUidDir(t *testing.T) {
	base := t.TempDir()
	vol := filepath.Join(base, "vol")
	item := filepath.Join(vol, "a.txt")
	mustFile(t, item)
	shared := filepath.Join(vol, ".orch-trash")
	if err := os.Mkdir(shared, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(base, "mine")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(shared, strconv.Itoa(os.Getuid()))); err != nil {
		t.Fatal(err)
	}
	v := fakeVolume(t, filepath.Join(base, "home", "trash"), vol)

	_, err := v.dest(item)
	wantNotWritable(t, err, vol)
}

func TestTrashVolumeRefusesReadOnlyRoot(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes through a read-only mode")
	}
	base := t.TempDir()
	vol := filepath.Join(base, "vol")
	item := filepath.Join(vol, "a.txt")
	mustFile(t, item)
	if err := os.Chmod(vol, 0o555); err != nil { // #nosec G302 -- a read-only dir is the case under test
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(vol, 0o755) }) // #nosec G302 -- a directory needs its x bit back for t.TempDir's cleanup
	v := fakeVolume(t, filepath.Join(base, "home", "trash"), vol)

	_, err := v.dest(item)
	wantNotWritable(t, err, vol)
	if _, err := os.Lstat(filepath.Join(vol, ".orch-trash")); !os.IsNotExist(err) {
		t.Errorf(".orch-trash exists on a read-only root: %v", err)
	}
}
