package appupdate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func plainWrite(path string, b []byte) error {
	if err := os.WriteFile(path+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func testStore(dir string) *Store {
	return &Store{Dir: func() (string, error) { return dir, nil }, Write: plainWrite}
}

func testKeep(t *testing.T) *Keep {
	t.Helper()
	return &Keep{Store: testStore(filepath.Join(t.TempDir(), "updates")), Beside: t.TempDir(), Current: "v0.30.0"}
}

func (k *Keep) dir(t *testing.T) string {
	t.Helper()
	d, err := k.Store.Dir()
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func mkdir(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// adopted runs a download's way from pkg/updater's folder to the ready one.
func adopted(t *testing.T, k *Keep, version string) {
	t.Helper()
	unlock, err := k.Lock()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	before, err := k.Stagings()
	if err != nil {
		t.Fatal(err)
	}
	staging := mkdir(t, filepath.Join(k.Beside, "wails-update-"+version))
	if err := k.RecordStaging(before); err != nil {
		t.Fatal(err)
	}
	if got := k.Store.Read().Staging; got != staging {
		t.Fatalf("recorded %q, want %q", got, staging)
	}
	unpacked := mkdir(t, filepath.Join(staging, AppName))
	partial, err := k.Partial()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.Adopt(context.Background(), unpacked, partial, nil); err != nil {
		t.Fatal(err)
	}
	if exists(staging) || k.Store.Read().Staging != "" {
		t.Error("the staging folder outlived the move")
	}
	if err := k.Promote(partial, ReadyUpdate{Version: version, SHA256: "aa"}); err != nil {
		t.Fatal(err)
	}
}

func TestKeepReadyAndReplaced(t *testing.T) {
	k := testKeep(t)
	adopted(t, k, "v0.31.0")
	version, app, ok := k.Ready()
	if !ok || version != "v0.31.0" || app != filepath.Join(k.dir(t), "v0.31.0", AppName) {
		t.Fatalf("Ready = %q %q %v", version, app, ok)
	}
	info, err := os.Stat(k.dir(t))
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("updates folder %v, %v", info.Mode(), err)
	}
	adopted(t, k, "v0.32.0")
	if exists(filepath.Join(k.dir(t), "v0.31.0")) {
		t.Error("the replaced version is still there")
	}
	if err := k.Discard(); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := k.Ready(); ok || exists(filepath.Join(k.dir(t), "v0.32.0")) {
		t.Error("discarded and still there")
	}
}

func TestKeepClean(t *testing.T) {
	k := testKeep(t)
	if err := k.Clean(); err != nil || exists(k.dir(t)) {
		t.Fatalf("cleaning nothing made the folder: %v", err)
	}
	adopted(t, k, "v0.31.0")
	dir := k.dir(t)
	ours := mkdir(t, filepath.Join(k.Beside, "wails-update-1"))
	mkdir(t, filepath.Join(ours, ".payload-2"))
	theirs := mkdir(t, filepath.Join(k.Beside, "wails-update-x"))
	partial := mkdir(t, filepath.Join(dir, "partial-3"))
	stray := mkdir(t, filepath.Join(dir, "v0.29.0"))
	foreign := mkdir(t, filepath.Join(dir, "notes"))
	if err := os.WriteFile(filepath.Join(dir, "swap.log"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	k.save(func(s *State) { s.Staging = ours })

	// While a download holds the folder, nothing is touched.
	unlock, err := k.Lock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := k.Lock(); !errors.Is(err, ErrBusy) {
		t.Errorf("a second download got in: %v", err)
	}
	if err := k.Clean(); err != nil || !exists(partial) || !exists(ours) {
		t.Errorf("cleaned under a download: %v", err)
	}
	if err := k.Discard(); !errors.Is(err, ErrBusy) {
		t.Errorf("discarded under a download: %v", err)
	}
	unlock()

	if err := k.Clean(); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{
		ours: false, partial: false, stray: false, theirs: true, foreign: true,
		filepath.Join(dir, "swap.log"): true, filepath.Join(dir, "v0.31.0", AppName): true,
	} {
		if exists(path) != want {
			t.Errorf("%s: there = %v, want %v", path, !want, want)
		}
	}
	// Installed: the running app is that version now.
	k.Current = "v0.31.0"
	if err := k.Clean(); err != nil || exists(filepath.Join(dir, "v0.31.0")) || k.Store.Read().Ready != nil {
		t.Errorf("an update not newer than the app stays: %v", err)
	}
}

// What the state file says cannot make the app delete something else.
func TestKeepTrustsNoState(t *testing.T) {
	k := testKeep(t)
	outside := mkdir(t, filepath.Join(t.TempDir(), "wails-update-9"))
	full := mkdir(t, filepath.Join(k.Beside, "wails-update-8"))
	mkdir(t, filepath.Join(full, "Other.app"))
	link := filepath.Join(k.Beside, "wails-update-7")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{outside, full, link, k.Beside, k.Beside + "/wails-update-8/../wails-update-8"} {
		k.save(func(s *State) { s.Staging = path })
		k.RemoveStaging()
		if !exists(path) {
			t.Errorf("removed %s", path)
		}
	}
	k.save(func(s *State) { s.Ready = &ReadyUpdate{Version: "../../x"} })
	if k.Store.Read().Ready != nil {
		t.Error("a path was taken for a version")
	}
}

// Two new folders at once: which is ours is unknown, so none is recorded.
func TestRecordStagingAmbiguous(t *testing.T) {
	k := testKeep(t)
	before, _ := k.Stagings()
	mkdir(t, filepath.Join(k.Beside, "wails-update-a"))
	mkdir(t, filepath.Join(k.Beside, "wails-update-b"))
	if err := k.RecordStaging(before); err != nil || k.Store.Read().Staging != "" {
		t.Errorf("recorded %q, %v", k.Store.Read().Staging, err)
	}
}

func TestAdoptTakesOnlyItsOwn(t *testing.T) {
	k := testKeep(t)
	unlock, err := k.Lock()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	partial, _ := k.Partial()
	elsewhere := mkdir(t, filepath.Join(t.TempDir(), "wails-update-1", AppName))
	if _, err := k.Adopt(context.Background(), elsewhere, partial, nil); err == nil || !exists(elsewhere) {
		t.Errorf("took an app from elsewhere: %v", err)
	}
	wrong := mkdir(t, filepath.Join(k.Beside, "wails-update-2", "Other.app"))
	if _, err := k.Adopt(context.Background(), wrong, partial, nil); err == nil || !exists(wrong) {
		t.Errorf("took another app: %v", err)
	}
}

func TestStoreSharedAndUnreadable(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "updates")
	a, b := testStore(dir), testStore(dir)
	now := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 50 {
			_ = a.Update(func(s *State) { s.CheckedAt = now })
		}
	}()
	for range 50 {
		_ = b.Update(func(s *State) { s.Staging = "/x/wails-update-1" })
	}
	<-done
	if got := a.Read(); !got.CheckedAt.Equal(now) || got.Staging == "" {
		t.Errorf("one writer undid the other: %+v", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := a.Read(); !got.CheckedAt.IsZero() || got.Staging != "" {
		t.Errorf("an unreadable state: %+v", got)
	}
}

func TestStoreKeepsWhatItCannotSave(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := testStore(filepath.Join(file, "updates"))
	if err := s.Update(func(st *State) { st.CheckError = "x" }); err == nil || s.Err() == nil {
		t.Fatal("saved inside a file")
	}
	if s.Read().CheckError != "x" {
		t.Error("the change was lost")
	}
}

// The same version built again is not the one kept.
func TestKeepHas(t *testing.T) {
	k := testKeep(t)
	adopted(t, k, "v0.31.0")
	ready := k.Store.Read().Ready
	if !k.Has("v0.31.0", ready.SHA256) {
		t.Error("the kept update is not there")
	}
	if k.Has("v0.31.0", "other") || k.Has("v0.32.0", ready.SHA256) {
		t.Error("another build passes for the kept one")
	}
}

// Discard looks at what is ready only once the folder is its own: a download
// may be replacing it.
func TestKeepDiscardReadsUnderTheLock(t *testing.T) {
	k := testKeep(t)
	mkdir(t, k.dir(t))
	unlock, err := k.Lock()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err := k.Discard(); !errors.Is(err, ErrBusy) {
		t.Errorf("Discard during a download = %v, want busy", err)
	}
}

// A link where the updates folder should be is not followed: nothing is
// written, or locked, where it points.
func TestUpdatesFolderThatIsALink(t *testing.T) {
	elsewhere := t.TempDir()
	link := filepath.Join(t.TempDir(), "updates")
	if err := os.Symlink(elsewhere, link); err != nil {
		t.Fatal(err)
	}
	k := &Keep{Store: testStore(link), Beside: t.TempDir(), Current: "v0.30.0"}
	if err := k.Store.Update(func(*State) {}); err == nil {
		t.Error("the state was written through a link")
	}
	if unlock, err := k.Lock(); err == nil {
		unlock()
		t.Error("the folder was locked through a link")
	}
	if entries, err := os.ReadDir(elsewhere); err != nil || len(entries) != 0 {
		t.Errorf("behind the link: %v %v", entries, err)
	}
}
