package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// The Files tab browses any folder the person added — an orch project or
// not — and nothing outside them.
func TestFiles(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(os.Getenv("HOME"), ".config"))
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain") // a code repo, not an orch project
	for path, body := range map[string]string{
		"src/main.go":  "package main\n",
		"README.md":    "# hi\n",
		".git/HEAD":    "ref\n",
		"bin/blob.bin": "a\x00b",
	} {
		full := filepath.Join(plain, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("no"), 0o600); err != nil {
		t.Fatal(err)
	}

	p := newProjects(Settings{})
	defer func() { _ = p.ServiceShutdown() }()
	if err := p.Add(plain); err != nil {
		t.Fatal(err)
	}
	f := &Files{projects: p}

	entries, err := f.List(plain, "")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name)
	}
	if !slices.Equal(names, []string{"bin", "src", "README.md"}) {
		t.Errorf("List = %v; want dirs first, .git left out", names)
	}
	if sub, err := f.List(plain, "src"); err != nil || len(sub) != 1 || sub[0].Path != "src/main.go" {
		t.Errorf("List src = %+v, %v", sub, err)
	}

	if c, err := f.Read(plain, "README.md"); err != nil || c.Text != "# hi\n" || c.Binary {
		t.Errorf("Read README = %+v, %v", c, err)
	}
	if c, err := f.Read(plain, "bin/blob.bin"); err != nil || !c.Binary || c.Text != "" {
		t.Errorf("Read a binary = %+v, %v; want it flagged, no text", c, err)
	}

	// Images come as data URLs the window shows in an <img>.
	png := "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"
	if err := os.WriteFile(filepath.Join(plain, "logo.png"), []byte(png), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plain, "icon.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), 0o600); err != nil {
		t.Fatal(err)
	}
	if u, err := f.Image(plain, "logo.png"); err != nil || !strings.HasPrefix(u, "data:image/png;base64,") {
		t.Errorf("Image png = %.40q, %v", u, err)
	}
	if u, err := f.Image(plain, "icon.svg"); err != nil || !strings.HasPrefix(u, "data:image/svg+xml;base64,") {
		t.Errorf("Image svg = %.40q, %v", u, err)
	}
	// Find matches file names anywhere below, case-insensitive; .git and
	// node_modules are not searched.
	if err := os.MkdirAll(filepath.Join(plain, "node_modules", "main-pkg"), 0o750); err != nil {
		t.Fatal(err)
	}
	found, err := f.Find(plain, "MAIN")
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, e := range found {
		paths = append(paths, e.Path)
	}
	if !slices.Equal(paths, []string{"src/main.go"}) {
		t.Errorf("Find MAIN = %v; want src/main.go only", paths)
	}
	if found, _ := f.Find(plain, "head"); len(found) != 0 {
		t.Errorf("Find searched .git: %v", found)
	}
	if found, _ := f.Find(plain, "sr"); len(found) != 0 {
		t.Errorf("Find sr = %v; want no folders, only files", found)
	}

	// A PDF comes the same way, for the webview's own PDF viewer.
	if err := os.WriteFile(filepath.Join(plain, "doc.pdf"), []byte("%PDF-1.4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if u, err := f.Image(plain, "doc.pdf"); err != nil || !strings.HasPrefix(u, "data:application/pdf;base64,") {
		t.Errorf("Image pdf = %.40q, %v", u, err)
	}
	if _, err := f.Image(plain, "README.md"); err == nil {
		t.Error("Image of a markdown file was accepted")
	}
	if _, err := f.Image(plain, "../secret.txt"); err == nil {
		t.Error("Image escaped the folder")
	}

	for _, rel := range []string{"../secret.txt", "src/../../secret.txt"} {
		if _, err := f.Read(plain, rel); err == nil {
			t.Errorf("Read(%q) escaped the folder", rel)
		}
	}
	if _, err := f.List(dir, ""); err == nil || !strings.Contains(err.Error(), "not one of") {
		t.Errorf("List of a folder nobody added: %v", err)
	}
}

// Import copies what was dropped from the Finder into a folder of the
// project, never outside it and never over something that is already there.
func TestFilesImport(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(os.Getenv("HOME"), ".config"))
	dir := t.TempDir()
	root := filepath.Join(dir, "proj")
	outside := filepath.Join(dir, "outside")
	src := filepath.Join(dir, "dropped")
	write := func(p, body string, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "docs", "keep.txt"), "mine", 0o600)
	write(filepath.Join(outside, "x"), "x", 0o600)
	write(filepath.Join(src, "note.txt"), "hello", 0o640)
	write(filepath.Join(src, "run.sh"), "#!/bin/sh\n", 0o755)
	write(filepath.Join(src, "tree", "a.txt"), "a", 0o600)
	write(filepath.Join(src, "tree", "sub", "b.txt"), "b", 0o600)
	if err := os.Symlink(outside, filepath.Join(src, "tree", "link")); err != nil {
		t.Fatal(err)
	}

	p := newProjects(Settings{})
	defer func() { _ = p.ServiceShutdown() }()
	if err := p.Add(root); err != nil {
		t.Fatal(err)
	}
	f := &Files{projects: p}
	read := func(rel string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	// A file lands in the folder with its mode.
	res, err := f.Import(root, "docs", []string{filepath.Join(src, "run.sh")})
	if err != nil || len(res.Items) != 1 || res.Items[0].Dest != "docs/run.sh" || res.Items[0].Error != "" {
		t.Fatalf("Import file = %+v, %v", res, err)
	}
	if st, err := os.Stat(filepath.Join(root, "docs", "run.sh")); err != nil || st.Mode().Perm() != 0o755 {
		t.Errorf("mode = %v, %v; want 0755", st, err)
	}

	// A folder is copied whole; the symlink inside is skipped, not followed.
	res, err = f.Import(root, "", []string{filepath.Join(src, "tree")})
	if err != nil || res.Items[0].Dest != "tree" || res.Items[0].Error != "" {
		t.Fatalf("Import dir = %+v, %v", res, err)
	}
	if read("tree/a.txt") != "a" || read("tree/sub/b.txt") != "b" {
		t.Error("the folder was not copied recursively")
	}
	if _, err := os.Lstat(filepath.Join(root, "tree", "link")); err == nil {
		t.Error("a symlink was copied or followed")
	}
	if !slices.Equal(res.Items[0].Skipped, []string{"tree/link"}) {
		t.Errorf("Skipped = %v; want tree/link", res.Items[0].Skipped)
	}

	// A name already taken is never overwritten: the copy is renamed.
	write(filepath.Join(root, "docs", "note.txt"), "mine", 0o600)
	for i, want := range []string{"docs/note (1).txt", "docs/note (2).txt"} {
		res, err = f.Import(root, "docs", []string{filepath.Join(src, "note.txt")})
		if err != nil || res.Items[0].Dest != want || !res.Items[0].Renamed {
			t.Fatalf("collision %d = %+v, %v; want %s", i, res, err, want)
		}
	}
	if read("docs/note.txt") != "mine" || read("docs/note (1).txt") != "hello" {
		t.Error("the existing file was overwritten")
	}
	res, _ = f.Import(root, "", []string{filepath.Join(src, "tree")})
	if res.Items[0].Dest != "tree (1)" {
		t.Errorf("folder collision = %q; want tree (1)", res.Items[0].Dest)
	}

	// Nothing leaves the folder.
	for _, rel := range []string{"..", "../outside", "docs/../..", filepath.Join(dir, "outside")} {
		if _, err := f.Import(root, rel, []string{filepath.Join(src, "note.txt")}); err == nil {
			t.Errorf("Import into %q escaped", rel)
		}
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Import(root, "escape", []string{filepath.Join(src, "note.txt")}); err == nil {
		t.Error("Import through a symlink escaped")
	}
	if _, err := os.Stat(filepath.Join(outside, "note.txt")); err == nil {
		t.Error("a file was written outside the folder")
	}
	if _, err := f.Import(dir, "", []string{filepath.Join(src, "note.txt")}); err == nil || !strings.Contains(err.Error(), "not one of") {
		t.Errorf("Import into a folder nobody added: %v", err)
	}

	// A missing source, or a relative one, is that item's error; the rest go on.
	res, err = f.Import(root, "docs", []string{filepath.Join(src, "gone"), "relative.txt", filepath.Join(src, "note.txt")})
	if err != nil || len(res.Items) != 3 || res.Items[0].Error == "" || res.Items[1].Error == "" || res.Items[2].Error != "" {
		t.Errorf("partial failure = %+v, %v", res, err)
	}

	// A folder never goes into itself.
	res, err = f.Import(root, "docs", []string{filepath.Join(root, "docs")})
	if err != nil || res.Items[0].Error == "" {
		t.Errorf("a folder into itself = %+v, %v", res, err)
	}
	res, _ = f.Import(root, "tree/sub", []string{filepath.Join(root, "tree")})
	if res.Items[0].Error == "" {
		t.Errorf("a folder into its own subfolder = %+v", res)
	}
	if _, err := os.Stat(filepath.Join(root, "tree", "sub", "tree")); err == nil {
		t.Error("a folder was copied into itself")
	}
}

// filesFixture is a project folder the person added, with an outside folder
// next to it, and Files over it.
func filesFixture(t *testing.T) (f *Files, root, outside string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(os.Getenv("HOME"), ".config"))
	dir := t.TempDir()
	root, outside = filepath.Join(dir, "proj"), filepath.Join(dir, "outside")
	for p, body := range map[string]string{
		"proj/docs/a.txt":        "a",
		"proj/docs/sub/b.txt":    "b",
		"proj/docs/.env":         "secret",
		"proj/script.sh":         "#!/bin/sh\n",
		"outside/x.txt":          "x",
		"proj/docs/a copy.txt":   "taken",
		"proj/docs/Makefile":     "m",
		"proj/docs/sub/c.tar.gz": "z",
	} {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		mode := os.FileMode(0o600)
		if p == "proj/script.sh" {
			mode = 0o755
		}
		if err := os.WriteFile(full, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "docs", "sub", "link")); err != nil {
		t.Fatal(err)
	}
	p := newProjects(Settings{})
	t.Cleanup(func() { _ = p.ServiceShutdown() })
	if err := p.Add(root); err != nil {
		t.Fatal(err)
	}
	return &Files{projects: p}, root, outside
}

func mustExist(t *testing.T, p string, want bool) {
	t.Helper()
	if _, err := os.Lstat(p); (err == nil) != want {
		t.Errorf("%s exists = %v; want %v", p, err == nil, want)
	}
}

// Write saves what the editor holds: in place of the file (a temp file
// renamed over it, its mode kept), only when the file is still the version
// the editor read, never outside the folder.
func TestFilesWrite(t *testing.T) {
	f, root, outside := filesFixture(t)
	read := func(rel string) FileContent {
		t.Helper()
		c, err := f.Read(root, rel)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	disk := func(rel string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	a := read("docs/a.txt")
	if a.Version == "" {
		t.Fatal("Read gave no version")
	}
	res, err := f.Write(root, "docs/a.txt", "edited\n", a.Version)
	if err != nil || res.Conflict {
		t.Fatalf("Write = %+v, %v", res, err)
	}
	if got := disk("docs/a.txt"); got != "edited\n" {
		t.Errorf("a.txt = %q", got)
	}
	if again := read("docs/a.txt"); again.Version != res.Version || again.Version == a.Version {
		t.Errorf("version after Write = %q, Read now says %q (was %q)", res.Version, again.Version, a.Version)
	}

	// The mode is kept (an executable stays one).
	sh := read("script.sh")
	if _, err := f.Write(root, "script.sh", "#!/bin/sh\necho hi\n", sh.Version); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(filepath.Join(root, "script.sh")); st.Mode().Perm() != 0o755 {
		t.Errorf("script.sh mode = %v; want 0755 kept", st.Mode().Perm())
	}

	// Changed on disk since it was read: nothing written, and the result
	// carries the disk's version, which an overwrite then passes.
	b := read("docs/sub/b.txt")
	if err := os.WriteFile(filepath.Join(root, "docs", "sub", "b.txt"), []byte("theirs"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err = f.Write(root, "docs/sub/b.txt", "mine", b.Version)
	if err != nil || !res.Conflict {
		t.Fatalf("stale Write = %+v, %v; want a conflict", res, err)
	}
	if got := disk("docs/sub/b.txt"); got != "theirs" {
		t.Errorf("a conflict wrote anyway: %q", got)
	}
	if res.Version != read("docs/sub/b.txt").Version {
		t.Errorf("conflict version %q is not the disk's", res.Version)
	}
	if res, err = f.Write(root, "docs/sub/b.txt", "mine", res.Version); err != nil || res.Conflict || disk("docs/sub/b.txt") != "mine" {
		t.Errorf("overwrite = %+v, %v", res, err)
	}

	// A file removed since it was read is a conflict whose version is "".
	gone := read("docs/Makefile")
	if err := os.Remove(filepath.Join(root, "docs", "Makefile")); err != nil {
		t.Fatal(err)
	}
	if res, err := f.Write(root, "docs/Makefile", "m2", gone.Version); err != nil || !res.Conflict || res.Version != "" {
		t.Errorf("Write of a removed file = %+v, %v", res, err)
	}
	mustExist(t, filepath.Join(root, "docs", "Makefile"), false)

	// "" expects no file: it creates one, and refuses one that exists.
	if res, err := f.Write(root, "docs/new.txt", "fresh", ""); err != nil || res.Conflict || disk("docs/new.txt") != "fresh" {
		t.Errorf("new file = %+v, %v", res, err)
	}
	if res, err := f.Write(root, "docs/.env", "x", ""); err != nil || !res.Conflict || disk("docs/.env") != "secret" {
		t.Errorf("\"\" over an existing file = %+v, %v; want a conflict", res, err)
	}

	// A symlink inside the folder is written through, and stays a symlink.
	if err := os.Symlink("docs/a.txt", filepath.Join(root, "alias.txt")); err != nil {
		t.Fatal(err)
	}
	al := read("alias.txt")
	if _, err := f.Write(root, "alias.txt", "via link", al.Version); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Lstat(filepath.Join(root, "alias.txt")); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Errorf("alias.txt is no longer a symlink: %v, %v", st, err)
	}
	if got := disk("docs/a.txt"); got != "via link" {
		t.Errorf("target = %q", got)
	}

	// Never outside the folder, never the folder or a folder in it.
	for _, rel := range []string{"../outside/x.txt", "docs/../../outside/x.txt", "escape/x.txt", filepath.Join(outside, "x.txt"), "", ".", "docs"} {
		if res, err := f.Write(root, rel, "pwned", ""); err == nil && !res.Conflict {
			t.Errorf("Write(%q) was accepted", rel)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(outside, "x.txt")); string(b) != "x" {
		t.Error("a file outside the folder was written")
	}
	if _, err := f.Write(filepath.Dir(root), "proj/docs/a.txt", "x", ""); err == nil || !strings.Contains(err.Error(), "not one of") {
		t.Errorf("Write in a folder nobody added: %v", err)
	}

	// More than the editor is sent is refused, and so is a missing folder.
	if _, err := f.Write(root, "docs/big.txt", strings.Repeat("x", maxRead+1), ""); err == nil {
		t.Error("text over the cap was written")
	}
	if _, err := f.Write(root, "nope/x.txt", "x", ""); err == nil {
		t.Error("Write into a missing folder was accepted")
	}

	// No temp file is left behind.
	entries, _ := os.ReadDir(filepath.Join(root, "docs"))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("temp file left: %s", e.Name())
		}
	}
}

func TestFilesCreate(t *testing.T) {
	f, root, outside := filesFixture(t)
	if got, err := f.Create(root, "docs", "new.md", false); err != nil || got != "docs/new.md" {
		t.Fatalf("Create file = %q, %v", got, err)
	}
	if got, err := f.Create(root, "", "  pkg  ", true); err != nil || got != "pkg" {
		t.Fatalf("Create dir = %q, %v; want the trimmed name", got, err)
	}
	if st, err := os.Stat(filepath.Join(root, "pkg")); err != nil || !st.IsDir() {
		t.Errorf("pkg = %v, %v", st, err)
	}
	// Never over what exists, and the file is not touched.
	if _, err := f.Create(root, "docs", "a.txt", false); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("collision = %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "docs", "a.txt")); string(b) != "a" {
		t.Error("an existing file was overwritten")
	}
	if _, err := f.Create(root, "docs", "sub", true); err == nil {
		t.Error("a folder over a folder was accepted")
	}
	for _, name := range []string{"", "   ", ".", "..", "a/b", "../x", `a\b`, "a\x00b"} {
		if _, err := f.Create(root, "docs", name, false); err == nil {
			t.Errorf("name %q was accepted", name)
		}
	}
	for _, rel := range []string{"..", "../outside", "docs/../..", "/tmp", outside, "escape"} {
		if _, err := f.Create(root, rel, "p.txt", false); err == nil {
			t.Errorf("Create in %q escaped", rel)
		}
	}
	if _, err := f.Create(root, "docs/a.txt", "p.txt", false); err == nil {
		t.Error("Create inside a file was accepted")
	}
	mustExist(t, filepath.Join(outside, "p.txt"), false)
	if _, err := f.Create(filepath.Dir(root), "", "p.txt", false); err == nil || !strings.Contains(err.Error(), "not one of") {
		t.Errorf("Create in a folder nobody added: %v", err)
	}
}

// F19.1.T1: the bound Transfer on a local root moves the file.
func TestFilesTransfer(t *testing.T) {
	f, root, _ := filesFixture(t)
	// trashDir refuses off macOS; a move never touches it, so stub it.
	trash := t.TempDir()
	prev := trashDir
	trashDir = func() (string, error) { return trash, nil }
	t.Cleanup(func() { trashDir = prev })
	res, err := f.Transfer(root, workspace.TransferRequest{Items: []string{"script.sh"}, Dir: "docs/sub"})
	if err != nil || len(res.Items) != 1 || res.Items[0].To != "docs/sub/script.sh" || res.Items[0].Status != "moved" {
		t.Fatalf("Transfer = %+v, %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(root, "docs", "sub", "script.sh")); err != nil {
		t.Errorf("the file did not arrive: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "script.sh")); !os.IsNotExist(err) {
		t.Errorf("script.sh is still at the root: %v", err)
	}
}

// F27.2.T1: the bound Fresh answers for a folder of this Mac and for one of a
// server alike, and refuses a folder nobody added.
func TestFilesFresh(t *testing.T) {
	check := func(t *testing.T, f *Files, root, disk string) {
		t.Helper()
		write := func(body string, age time.Duration) {
			t.Helper()
			p, at := filepath.Join(disk, "a.txt"), time.Now().Add(-age)
			if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(p, at, at); err != nil {
				t.Fatal(err)
			}
		}
		write("one", time.Hour)
		first, err := f.Fresh(root, workspace.FreshRequest{Files: []workspace.FreshFile{{Path: "a.txt"}}, Dirs: []workspace.FreshDir{{}}})
		if err != nil || len(first.Files) != 1 || first.Files[0].Version == "" || len(first.Dirs) != 1 || first.Dirs[0].Stamp == "" {
			t.Fatalf("Fresh with no stamps = %+v, %v; want the file and the folder", first, err)
		}
		known := workspace.FreshRequest{
			Files: []workspace.FreshFile{{Path: "a.txt", Version: first.Files[0].Version, Stamp: first.Files[0].Stamp}},
			Dirs:  []workspace.FreshDir{{Stamp: first.Dirs[0].Stamp}},
		}
		if res, err := f.Fresh(root, known); err != nil || res.Files == nil || len(res.Files) != 0 || res.Dirs == nil || len(res.Dirs) != 0 || res.FilesSeen != 1 || res.DirsSeen != 1 {
			t.Errorf("Fresh with the stamps sent back = %#v, %v; want two empty lists, and one file and one folder seen", res, err)
		}
		write("two", time.Minute)
		now, err := f.Read(root, "a.txt")
		if err != nil {
			t.Fatal(err)
		}
		if res, err := f.Fresh(root, known); err != nil || len(res.Files) != 1 || res.Files[0].Version != now.Version || res.Files[0].Version == first.Files[0].Version || len(res.Dirs) != 0 {
			t.Errorf("Fresh after an edit = %+v, %v; want a.txt alone at version %s", res, err, now.Version)
		}
		_, err = f.Fresh(root+"-not-added", known)
		if code, _ := codeOf(err); code != "files.not_added" {
			t.Errorf("Fresh of a folder nobody added = %v, want files.not_added", err)
		}
	}
	t.Run("a local folder", func(t *testing.T) {
		f, root, _ := filesFixture(t)
		check(t, f, root, root)
	})
	t.Run("a server's folder", func(t *testing.T) {
		_, s, f, id := folderServer(t)
		dir := seededDir(t)
		root, err := s.AddFolder(id, dir)
		if err != nil {
			t.Fatal(err)
		}
		check(t, f, root, dir)
	})
}

func TestFilesRename(t *testing.T) {
	f, root, outside := filesFixture(t)
	if got, err := f.Rename(root, "docs/a.txt", "z.txt"); err != nil || got != "docs/z.txt" {
		t.Fatalf("Rename = %q, %v", got, err)
	}
	mustExist(t, filepath.Join(root, "docs", "a.txt"), false)
	mustExist(t, filepath.Join(root, "docs", "z.txt"), true)
	if got, err := f.Rename(root, "docs/sub", "deep"); err != nil || got != "docs/deep" {
		t.Fatalf("Rename dir = %q, %v", got, err)
	}
	mustExist(t, filepath.Join(root, "docs", "deep", "b.txt"), true)
	if got, err := f.Rename(root, "docs/z.txt", "z.txt"); err != nil || got != "docs/z.txt" {
		t.Errorf("Rename to the same name = %q, %v; want a no-op", got, err)
	}
	// A taken name is refused and nothing is lost.
	if _, err := f.Rename(root, "docs/z.txt", "Makefile"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("collision = %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "docs", "Makefile")); string(b) != "m" {
		t.Error("the file with the taken name was overwritten")
	}
	for _, name := range []string{"", "..", "a/b", "../../outside/y"} {
		if _, err := f.Rename(root, "docs/z.txt", name); err == nil {
			t.Errorf("new name %q was accepted", name)
		}
	}
	// The root itself, and anything that leaves it.
	for _, rel := range []string{"", ".", "docs/..", "..", "../outside/x.txt", "/etc/hosts", filepath.Join(outside, "x.txt")} {
		if _, err := f.Rename(root, rel, "new"); err == nil {
			t.Errorf("Rename(%q) was accepted", rel)
		}
	}
	// Through a symlink that points out.
	if _, err := f.Rename(root, "escape/x.txt", "y.txt"); err == nil {
		t.Error("Rename through a symlink escaped")
	}
	mustExist(t, filepath.Join(outside, "x.txt"), true)
	// A symlink itself can be renamed (the link, not its target).
	if _, err := f.Rename(root, "escape", "out-link"); err != nil {
		t.Errorf("Rename of a symlink = %v", err)
	}
	mustExist(t, filepath.Join(outside, "x.txt"), true)
}

func TestFilesDuplicate(t *testing.T) {
	f, root, outside := filesFixture(t)
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	// "a copy.txt" is taken, so the first copy is the second.
	res, err := f.Duplicate(root, "docs/a.txt")
	if err != nil || res.Path != "docs/a copy 2.txt" || read(res.Path) != "a" {
		t.Fatalf("Duplicate = %+v, %v", res, err)
	}
	if read("docs/a copy.txt") != "taken" {
		t.Error("an existing copy was overwritten")
	}
	if res, _ = f.Duplicate(root, "docs/a.txt"); res.Path != "docs/a copy 3.txt" {
		t.Errorf("third = %q", res.Path)
	}
	for src, want := range map[string]string{
		"docs/.env":         "docs/.env copy",
		"docs/Makefile":     "docs/Makefile copy",
		"docs/sub/c.tar.gz": "docs/sub/c.tar copy.gz",
	} {
		if res, err := f.Duplicate(root, src); err != nil || res.Path != want {
			t.Errorf("Duplicate(%s) = %+v, %v; want %s", src, res, err, want)
		}
	}
	if _, err := f.Duplicate(root, "script.sh"); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(filepath.Join(root, "script copy.sh")); err != nil || st.Mode().Perm() != 0o755 {
		t.Errorf("mode = %v, %v; want 0755", st, err)
	}
	// A folder is copied whole; the symlink inside is left out and said so.
	res, err = f.Duplicate(root, "docs/sub")
	if err != nil || res.Path != "docs/sub copy" || read("docs/sub copy/b.txt") != "b" {
		t.Fatalf("Duplicate dir = %+v, %v", res, err)
	}
	if !slices.Equal(res.Skipped, []string{"docs/sub copy/link"}) {
		t.Errorf("Skipped = %v", res.Skipped)
	}
	mustExist(t, filepath.Join(root, "docs", "sub copy", "link"), false)
	// Not the root, not a symlink, nothing outside.
	for _, rel := range []string{"", ".", "..", "../outside/x.txt", "/etc/hosts", "escape", "escape/x.txt", "gone"} {
		if _, err := f.Duplicate(root, rel); err == nil {
			t.Errorf("Duplicate(%q) was accepted", rel)
		}
	}
	mustExist(t, filepath.Join(outside, "x copy.txt"), false)
}

func TestFilesPaste(t *testing.T) {
	f, root, outside := filesFixture(t)
	if res, err := f.Paste(root, "docs/a.txt", ""); err != nil || res.Path != "a.txt" {
		t.Fatalf("Paste to root = %+v, %v; want its own name", res, err)
	}
	if res, err := f.Paste(root, "docs/a.txt", "docs"); err != nil || res.Path != "docs/a copy 2.txt" {
		t.Errorf("Paste onto itself's folder = %+v, %v", res, err)
	}
	if res, err := f.Paste(root, "docs/sub", ""); err != nil || res.Path != "sub" {
		t.Errorf("Paste dir = %+v, %v", res, err)
	}
	for _, c := range [][2]string{
		{"docs", "docs"}, {"docs", "docs/sub"}, {"docs/a.txt", "docs/a.txt"}, {"docs/a.txt", ".."},
		{"docs/a.txt", "escape"}, {"escape", ""}, {"", ""}, {"..", ""}, {"docs/a.txt", "/tmp"},
	} {
		if _, err := f.Paste(root, c[0], c[1]); err == nil {
			t.Errorf("Paste(%q into %q) was accepted", c[0], c[1])
		}
	}
	mustExist(t, filepath.Join(root, "docs", "sub", "docs"), false)
	mustExist(t, filepath.Join(outside, "a.txt"), false)
}

func TestFilesTrash(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the Trash is macOS only")
	}
	f, root, outside := filesFixture(t)
	trash := filepath.Join(os.Getenv("HOME"), ".Trash")
	if err := f.Trash(root, "docs/a.txt"); err != nil {
		t.Fatal(err)
	}
	mustExist(t, filepath.Join(root, "docs", "a.txt"), false)
	if b, err := os.ReadFile(filepath.Join(trash, "a.txt")); err != nil || string(b) != "a" {
		t.Errorf("trashed file = %q, %v", b, err)
	}
	// The same name again does not replace what is in the Trash.
	if err := os.WriteFile(filepath.Join(root, "docs", "a.txt"), []byte("again"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := f.Trash(root, "docs/a.txt"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(trash, "a.txt")); string(b) != "a" {
		t.Error("the first trashed file was overwritten")
	}
	if b, err := os.ReadFile(filepath.Join(trash, "a (1).txt")); err != nil || string(b) != "again" {
		t.Errorf("second trashed file = %q, %v", b, err)
	}
	// A folder goes whole.
	if err := f.Trash(root, "docs/sub"); err != nil {
		t.Fatal(err)
	}
	mustExist(t, filepath.Join(trash, "sub", "b.txt"), true)
	// A symlink is moved as a link; its target stays.
	if err := f.Trash(root, "escape"); err != nil {
		t.Fatal(err)
	}
	mustExist(t, filepath.Join(outside, "x.txt"), true)
	// Never the root, never outside it.
	for _, rel := range []string{"", ".", "docs/..", "..", "../outside/x.txt", "/etc/hosts", "gone"} {
		if err := f.Trash(root, rel); err == nil {
			t.Errorf("Trash(%q) was accepted", rel)
		}
	}
	mustExist(t, root, true)
	mustExist(t, filepath.Join(outside, "x.txt"), true)
	if err := os.Symlink(outside, filepath.Join(root, "again")); err != nil {
		t.Fatal(err)
	}
	if err := f.Trash(root, "again/x.txt"); err == nil {
		t.Error("Trash through a symlink escaped")
	}
	mustExist(t, filepath.Join(outside, "x.txt"), true)
}

func TestFilesRevealAndOpenWith(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	f, root, outside := filesFixture(t)
	var calls [][]string
	oldRun, oldDirs := runCommand, appDirs
	t.Cleanup(func() { runCommand, appDirs = oldRun, oldDirs })
	runCommand = func(name string, args ...string) error {
		calls = append(calls, append([]string{name}, args...))
		return nil
	}
	apps := t.TempDir()
	appDirs = func() []string { return []string{apps} }
	if err := os.MkdirAll(filepath.Join(apps, "Terminal.app"), 0o750); err != nil {
		t.Fatal(err)
	}

	// The path is one argv element, even with spaces and shell characters.
	odd := "we ird; $(x) 'q'.txt"
	if err := os.WriteFile(filepath.Join(root, odd), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := f.Reveal(root, odd); err != nil {
		t.Fatal(err)
	}
	if err := f.Reveal(root, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.OpenWith(root, "docs/a.txt", "default"); err != nil {
		t.Fatal(err)
	}
	if err := f.OpenWith(root, "docs/a.txt", "terminal"); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"open", "-R", filepath.Join(root, odd)},
		{"open", "-R", root},
		{"open", filepath.Join(root, "docs", "a.txt")},
		{"open", "-a", "Terminal", filepath.Join(root, "docs")}, // a terminal gets the folder
	}
	if !slices.EqualFunc(calls, want, slices.Equal) {
		t.Errorf("commands = %q; want %q", calls, want)
	}

	calls = nil
	if err := f.OpenWith(root, "docs/a.txt", "vscode"); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Errorf("an app that is not installed: %v", err)
	}
	if err := f.OpenWith(root, "docs/a.txt", "rm -rf"); err == nil {
		t.Error("an unknown app was accepted")
	}
	for _, rel := range []string{"..", "../outside", "/etc/hosts", "escape/x.txt", "gone"} {
		if f.Reveal(root, rel) == nil || f.OpenWith(root, rel, "default") == nil {
			t.Errorf("%q was accepted", rel)
		}
	}
	if len(calls) != 0 {
		t.Errorf("commands ran for refused paths: %q", calls)
	}
	_ = outside

	caps := f.Capabilities()
	ids := []string{}
	for _, a := range caps.Apps {
		ids = append(ids, a.ID)
	}
	if !caps.Reveal || !slices.Equal(ids, []string{"default", "terminal"}) {
		t.Errorf("Capabilities = %+v; want reveal and only the installed apps", caps)
	}
}

// NFR-1: inside an opened task worktree, a symlink that points outside it is
// refused by Read, Write and List, and Git.Status does not follow it.
func TestWorktreeSymlinkOutIsRefused(t *testing.T) {
	p, _, wt := worktreeFixture(t)
	f := &Files{projects: p}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(wt, "out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(wt, "leak.txt")); err != nil {
		t.Fatal(err)
	}

	for _, rel := range []string{"leak.txt", "out/secret.txt"} {
		if c, err := f.Read(wt, rel); err == nil || strings.Contains(c.Text, "secret") {
			t.Errorf("Read %s through a symlink out = %+v, %v", rel, c, err)
		}
	}
	if _, err := f.Write(wt, "out/new.txt", "x\n", ""); err == nil {
		t.Error("Write through a symlink out was allowed")
	}
	if _, err := os.Stat(filepath.Join(outside, "new.txt")); err == nil {
		t.Error("a file was written outside the worktree")
	}
	if entries, err := f.List(wt, "out"); err == nil {
		t.Errorf("List through a symlink out = %+v", entries)
	}

	st := newGit(p).Status(wt)
	if st.Error != "" || !st.IsRepo {
		t.Fatalf("Status worktree = %+v", st)
	}
	for _, c := range slices.Concat(st.Staged, st.Changes, st.Untracked, st.Conflicted) {
		if strings.Contains(c.Path, "secret") {
			t.Errorf("Status followed the symlink out: %+v", c)
		}
	}
}

// fakePortfolio answers /api/portfolio with one project and one other folder,
// both named after name, and counts the requests.
type fakePortfolio struct {
	name  string
	calls atomic.Int32
	// failFirst makes the first answer a 500.
	failFirst bool
	// entered, when set, gets a value as each request arrives; block, when
	// set, holds each answer until it is closed.
	entered chan struct{}
	block   chan struct{}
}

func (h *fakePortfolio) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	n := h.calls.Add(1)
	if h.entered != nil {
		h.entered <- struct{}{}
	}
	if h.block != nil {
		<-h.block
	}
	if h.failFirst && n == 1 {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	row := func(root string) []map[string]string { return []map[string]string{{"root": root}} }
	_ = json.NewEncoder(w).Encode(map[string]any{
		"projects": row("/" + h.name + "/project"), "unavailable": row("/" + h.name + "/other"),
	})
}

func fakeServed(h http.Handler) *Projects {
	p := &Projects{}
	p.install(h, nil, nil)
	return p
}

func TestPortfolioRootsAsksOnce(t *testing.T) {
	h := &fakePortfolio{name: "a"}
	p := fakeServed(h)
	for range 25 {
		if _, _, err := p.roots(context.Background()); err != nil {
			t.Fatal(err)
		}
		p.folders()
	}
	if got := h.calls.Load(); got != 1 {
		t.Errorf("requests = %d, want 1", got)
	}
}

func TestPortfolioRootsConcurrentFirstCalls(t *testing.T) {
	const callers = 20
	h := &fakePortfolio{name: "a", entered: make(chan struct{}, callers), block: make(chan struct{})}
	p := fakeServed(h)
	var started, done sync.WaitGroup
	var got [callers][]string
	started.Add(callers)
	for i := range callers {
		done.Go(func() {
			started.Done()
			got[i] = p.folders()
		})
	}
	started.Wait()
	<-h.entered
	close(h.block)
	done.Wait()
	if n := h.calls.Load(); n != 1 {
		t.Errorf("requests = %d, want 1", n)
	}
	for i := range got {
		if !slices.Equal(got[i], []string{"/a/project", "/a/other"}) {
			t.Errorf("caller %d got %v", i, got[i])
		}
	}
}

func TestPortfolioRootsReturnsCopies(t *testing.T) {
	p := fakeServed(&fakePortfolio{name: "a"})
	projects, others, _ := p.roots(context.Background())
	_ = append(projects[:0], "/mine")
	_ = append(others[:0], "/mine")
	_ = append(p.folders()[:0], "/mine")
	if got := p.folders(); !slices.Equal(got, []string{"/a/project", "/a/other"}) {
		t.Errorf("folders after changing a returned list = %v", got)
	}
}

func TestPortfolioRootsDoesNotKeepAFailure(t *testing.T) {
	h := &fakePortfolio{name: "a", failFirst: true}
	p := fakeServed(h)
	if got := p.folders(); len(got) != 0 {
		t.Errorf("folders on a 500 = %v, want none", got)
	}
	if got := p.folders(); !slices.Equal(got, []string{"/a/project", "/a/other"}) {
		t.Errorf("folders on the next call = %v", got)
	}
	p.folders()
	if n := h.calls.Load(); n != 2 {
		t.Errorf("requests = %d, want 2", n)
	}
}

// A request that began under the old handler and ends after the change is
// not what later calls get.
func TestPortfolioRootsLateAnswerIsNotKept(t *testing.T) {
	old := &fakePortfolio{name: "old", entered: make(chan struct{}, 1), block: make(chan struct{})}
	p := fakeServed(old)
	done := make(chan []string)
	go func() { done <- p.folders() }()
	<-old.entered
	p.install(&fakePortfolio{name: "new"}, nil, nil)
	want := []string{"/new/project", "/new/other"}
	if got := p.folders(); !slices.Equal(got, want) {
		t.Errorf("folders while the old request runs = %v, want %v", got, want)
	}
	close(old.block)
	<-done
	if got := p.folders(); !slices.Equal(got, want) {
		t.Errorf("folders after the old request ended = %v, want %v", got, want)
	}
}

// The kept list never outlives the folders it names (real folders).
func TestAdmittedFoldersFollowEveryChange(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(os.Getenv("HOME"), ".config"))
	dir := t.TempDir()
	alpha, beta, stranger := filepath.Join(dir, "alpha"), filepath.Join(dir, "beta"), filepath.Join(dir, "stranger")
	for _, d := range []string{alpha, beta, stranger} {
		if err := os.Mkdir(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	p := newProjects(Settings{})
	defer func() { _ = p.ServiceShutdown() }()
	f := &Files{projects: p}
	listed := func(root string) {
		t.Helper()
		if _, err := f.List(root, ""); err != nil {
			t.Errorf("List %s = %v, want it admitted", filepath.Base(root), err)
		}
	}
	refused := func(root string) {
		t.Helper()
		_, err := f.List(root, "")
		if code, _ := codeOf(err); code != "files.not_added" {
			t.Errorf("List %s = %v, want files.not_added", filepath.Base(root), err)
		}
	}

	if err := p.Add(alpha); err != nil {
		t.Fatal(err)
	}
	listed(alpha)
	refused(stranger)
	refused(beta)
	if err := p.Add(beta); err != nil {
		t.Fatal(err)
	}
	listed(beta)
	if err := p.Remove(alpha); err != nil {
		t.Fatal(err)
	}
	refused(alpha)
	listed(beta)

	h, closeAll, err := open([]string{alpha})
	p.install(h, closeAll, err)
	listed(alpha)
	refused(beta)
}
