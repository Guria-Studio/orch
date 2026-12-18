package main

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
)

// uploadEvents collects the "upload" events a Files emits.
type uploadEvents struct {
	mu   sync.Mutex
	list []uploadProgress
	// after runs on each event, in the upload's goroutine.
	after func(uploadProgress)
}

func (u *uploadEvents) emit(name string, data any) {
	if name != "upload" {
		return
	}
	p := data.(uploadProgress)
	u.mu.Lock()
	u.list = append(u.list, p)
	after := u.after
	u.mu.Unlock()
	if after != nil {
		after(p)
	}
}

func (u *uploadEvents) all() []uploadProgress {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.list)
}

func writeFile(t *testing.T, path string, data []byte) [32]byte {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(data)
}

func patterned(n int, seed byte) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*7) + seed
	}
	return b
}

func uploadEnv(t *testing.T) (f *Files, root, dir string, ev *uploadEvents, begins *[]string) {
	t.Helper()
	_, s, f, id := folderServer(t)
	dir = seededDir(t)
	root, err := s.AddFolder(id, dir)
	if err != nil {
		t.Fatal(err)
	}
	ev = &uploadEvents{}
	f.emit = ev.emit
	begins = new([]string)
	f.uploads.onBegin = func(rel string) { *begins = append(*begins, rel) }
	return f, root, dir, ev, begins
}

func TestImportToARemoteRootUploadsWithTheSameChecksums(t *testing.T) {
	f, root, dir, ev, _ := uploadEnv(t)
	src := t.TempDir()
	big := patterned(600<<10, 1) // past one chunk: several progress events
	small := patterned(1000, 2)
	sumBig := writeFile(t, filepath.Join(src, "big.bin"), big)
	sumSmall := writeFile(t, filepath.Join(src, "small.txt"), small)

	res, err := f.Import(root, "sub", []string{filepath.Join(src, "big.bin"), filepath.Join(src, "small.txt")})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 2 || res.Items[0].Dest != "sub/big.bin" || res.Items[1].Dest != "sub/small.txt" ||
		res.Items[0].Error != "" || res.Items[1].Error != "" {
		t.Fatalf("Import = %+v", res)
	}
	for name, want := range map[string][32]byte{"big.bin": sumBig, "small.txt": sumSmall} {
		got, err := os.ReadFile(filepath.Join(dir, "sub", name))
		if err != nil || sha256.Sum256(got) != want {
			t.Errorf("%s on the server differs from what was dropped (%v)", name, err)
		}
	}

	events := ev.all()
	total := int64(len(big) + len(small))
	if len(events) < 3 {
		t.Fatalf("events = %v, want one per chunk", events)
	}
	var prev int64
	for _, e := range events {
		if e.Root != root || e.Total != total || e.Done < prev || e.Done > total {
			t.Fatalf("event %+v out of order (prev done %d, total %d)", e, prev, total)
		}
		prev = e.Done
	}
	if last := events[len(events)-1]; last.Done != total || last.Rel != "sub/small.txt" {
		t.Errorf("last event = %+v, want done == total on the last file", last)
	}
}

func TestImportOver100MiBIsRefusedBeforeAnythingIsSent(t *testing.T) {
	f, root, dir, ev, begins := uploadEnv(t)
	src := t.TempDir()
	huge := filepath.Join(src, "huge.bin")
	fh, err := os.Create(huge)
	if err != nil {
		t.Fatal(err)
	}
	if err := fh.Truncate(101 << 20); err != nil { // sparse: nothing is written
		t.Fatal(err)
	}
	_ = fh.Close()
	small := filepath.Join(src, "small.txt")
	writeFile(t, small, []byte("x"))
	before := dirNamesOf(t, dir)

	_, err = f.Import(root, "", []string{small, huge})
	wantFolderCode(t, err, "remote.too_large")
	if _, params := codeOf(err); params["cap"] == "" {
		t.Errorf("remote.too_large carries no cap: %v", params)
	}
	if len(*begins) != 0 || len(ev.all()) != 0 {
		t.Errorf("a refused drop sent upload.begin for %v and %d events", *begins, len(ev.all()))
	}
	if got := dirNamesOf(t, dir); !slices.Equal(got, before) {
		t.Errorf("server folder = %v, want %v", got, before)
	}
}

func TestCancelImportMidwayLeavesNoFileOnTheServer(t *testing.T) {
	f, root, dir, ev, _ := uploadEnv(t)
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "big.bin"), patterned(2<<20, 3))
	writeFile(t, filepath.Join(src, "after.txt"), []byte("never sent"))
	before := dirNamesOf(t, dir)

	var once sync.Once
	ev.after = func(p uploadProgress) {
		once.Do(func() {
			if err := f.CancelImport(root); err != nil {
				t.Errorf("CancelImport: %v", err)
			}
		})
	}
	res, err := f.Import(root, "", []string{filepath.Join(src, "big.bin"), filepath.Join(src, "after.txt")})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range res.Items {
		if it.Dest != "" || it.Error == "" {
			t.Errorf("item %+v of a cancelled import, want an error and no dest", it)
		}
	}
	if got := dirNamesOf(t, dir); !slices.Equal(got, before) {
		t.Errorf("server folder = %v after a cancel, want %v", got, before)
	}
	if err := f.CancelImport(root); err != nil {
		t.Errorf("CancelImport with nothing running = %v, want nil", err)
	}
}

func TestLocalImportIsUnchanged(t *testing.T) {
	root, src := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(src, "note.txt"), []byte("n"))
	p := newProjects(Settings{})
	defer func() { _ = p.ServiceShutdown() }()
	if err := p.Add(root); err != nil {
		t.Fatal(err)
	}
	f := &Files{projects: p}
	res, err := f.Import(root, "", []string{filepath.Join(src, "note.txt")})
	if err != nil || len(res.Items) != 1 || res.Items[0].Dest != "note.txt" {
		t.Fatalf("Import = %+v, %v", res, err)
	}
	if b, err := os.ReadFile(filepath.Join(root, "note.txt")); err != nil || string(b) != "n" {
		t.Errorf("file = %q, %v", b, err)
	}
}

func dirNamesOf(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}
