package local

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// These are the cases of desktop/files_test.go that moved here with the
// bodies of Files (F6.2.T1); the desktop's own tests still pass over its
// bound methods. The harness differs: tf drops the context and admits the
// folders a test names, where the desktop admits its portfolio.

// tf is Files with the signatures the moved cases were written against.
type tf struct{ f Files }

func newTF(trashTo string, roots ...string) tf {
	return tf{NewFiles(Options{
		Roots:    func(context.Context) ([]string, []string, error) { return roots, nil, nil },
		TrashDir: trashTo,
	})}
}

var bg = context.Background()

func (t tf) List(root, rel string) ([]workspace.Entry, error)   { return t.f.List(bg, root, rel) }
func (t tf) Find(root, q string) ([]workspace.Entry, error)     { return t.f.Find(bg, root, q) }
func (t tf) Read(root, rel string) (workspace.FileContent, error) { return t.f.Read(bg, root, rel) }
func (t tf) Image(root, rel string) (string, error)             { return t.f.Image(bg, root, rel) }
func (t tf) Write(root, rel, text, expected string) (workspace.WriteResult, error) {
	return t.f.Write(bg, root, rel, text, expected)
}
func (t tf) Import(root, rel string, src []string) (workspace.ImportResult, error) {
	return t.f.Import(bg, root, rel, src)
}
func (t tf) Create(root, rel, name string, isDir bool) (string, error) {
	return t.f.Create(bg, root, rel, name, isDir)
}
func (t tf) Rename(root, rel, newName string) (string, error) {
	return t.f.Rename(bg, root, rel, newName)
}
func (t tf) Duplicate(root, rel string) (workspace.CopyResult, error) {
	return t.f.Duplicate(bg, root, rel)
}
func (t tf) Paste(root, src, dir string) (workspace.CopyResult, error) {
	return t.f.Paste(bg, root, src, dir)
}
func (t tf) Trash(root, rel string) error { return t.f.Trash(bg, root, rel) }

const maxRead = MaxRead

func mustWrite(t *testing.T, p, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

// The Files tab browses any folder the person added — an orch project or
// not — and nothing outside them.
func TestFiles(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain") // a code repo, not an orch project
	for path, body := range map[string]string{
		"src/main.go":  "package main\n",
		"README.md":    "# hi\n",
		".git/HEAD":    "ref\n",
		"bin/blob.bin": "a\x00b",
	} {
		mustWrite(t, filepath.Join(plain, path), body, 0o600)
	}
	if err := os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("no"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := newTF("", plain)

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

// Find stops at the cap and says nothing else: a tree of more matches than
// maxFind returns exactly maxFind.
func TestFilesFindCap(t *testing.T) {
	root := t.TempDir()
	for i := range maxFind + 5 {
		mustWrite(t, filepath.Join(root, "d", "hit"+string(rune('a'+i%26))+strings.Repeat("x", i)+".txt"), "", 0o600)
	}
	got, err := newTF("", root).Find(root, "hit")
	if err != nil || len(got) != maxFind {
		t.Errorf("Find = %d entries, %v; want %d", len(got), err, maxFind)
	}
}

// Read caps what it sends, and says the file was cut.
func TestFilesReadTruncates(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "big.txt"), strings.Repeat("x", maxRead+10), 0o600)
	c, err := newTF("", root).Read(root, "big.txt")
	if err != nil || !c.Truncated || len(c.Text) != maxRead || c.Version != "" || c.Size != maxRead+10 {
		t.Errorf("Read = truncated %v, %d bytes, version %q, size %d, %v", c.Truncated, len(c.Text), c.Version, c.Size, err)
	}
}

// Import copies what was dropped from the Finder into a folder of the
// project, never outside it and never over something that is already there.
func TestFilesImport(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "proj")
	outside := filepath.Join(dir, "outside")
	src := filepath.Join(dir, "dropped")
	write := func(p, body string, mode os.FileMode) {
		t.Helper()
		mustWrite(t, p, body, mode)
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

	f := newTF("", root)
	read := func(rel string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, rel)) // #nosec G304 -- t.TempDir()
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
// next to it, and Files over it; trash is the TrashDir it was given.
func filesFixture(t *testing.T) (f tf, root, outside, trash string) {
	t.Helper()
	dir := t.TempDir()
	root, outside, trash = filepath.Join(dir, "proj"), filepath.Join(dir, "outside"), filepath.Join(dir, "trash")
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
		mode := os.FileMode(0o600)
		if p == "proj/script.sh" {
			mode = 0o755
		}
		mustWrite(t, filepath.Join(dir, p), body, mode)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "docs", "sub", "link")); err != nil {
		t.Fatal(err)
	}
	return newTF(trash, root), root, outside, trash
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
	f, root, outside, _ := filesFixture(t)
	read := func(rel string) workspace.FileContent {
		t.Helper()
		c, err := f.Read(root, rel)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	disk := func(rel string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) // #nosec G304 -- t.TempDir()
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
	if b, _ := os.ReadFile(filepath.Join(outside, "x.txt")); string(b) != "x" { // #nosec G304 -- t.TempDir()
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
	f, root, outside, _ := filesFixture(t)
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
	if b, _ := os.ReadFile(filepath.Join(root, "docs", "a.txt")); string(b) != "a" { // #nosec G304 -- t.TempDir()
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

func TestFilesRename(t *testing.T) {
	f, root, outside, _ := filesFixture(t)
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
	if b, _ := os.ReadFile(filepath.Join(root, "docs", "Makefile")); string(b) != "m" { // #nosec G304 -- t.TempDir()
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
	f, root, outside, _ := filesFixture(t)
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(root, rel)) // #nosec G304 -- t.TempDir()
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
	f, root, outside, _ := filesFixture(t)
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

// Trash moves into Options.TrashDir, on any OS: the desktop passes ~/.Trash
// on the Mac, a test passes a temp folder.
func TestFilesTrash(t *testing.T) {
	f, root, outside, trash := filesFixture(t)
	if err := f.Trash(root, "docs/a.txt"); err != nil {
		t.Fatal(err)
	}
	mustExist(t, filepath.Join(root, "docs", "a.txt"), false)
	if b, err := os.ReadFile(filepath.Join(trash, "a.txt")); err != nil || string(b) != "a" { // #nosec G304 -- t.TempDir()
		t.Errorf("trashed file = %q, %v", b, err)
	}
	// The same name again does not replace what is in the Trash.
	if err := os.WriteFile(filepath.Join(root, "docs", "a.txt"), []byte("again"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := f.Trash(root, "docs/a.txt"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(trash, "a.txt")); string(b) != "a" { // #nosec G304 -- t.TempDir()
		t.Error("the first trashed file was overwritten")
	}
	if b, err := os.ReadFile(filepath.Join(trash, "a (1).txt")); err != nil || string(b) != "again" { // #nosec G304 -- t.TempDir()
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

// A host with no TrashDir cannot trash, and nothing is moved.
func TestFilesTrashWithoutDir(t *testing.T) {
	_, root, _, _ := filesFixture(t)
	f := newTF("", root)
	if err := f.Trash(root, "docs/a.txt"); err == nil {
		t.Error("Trash without a TrashDir was accepted")
	}
	mustExist(t, filepath.Join(root, "docs", "a.txt"), true)
}

// Every method refuses a folder nobody added with files.not_added, before
// touching anything.
func TestFilesRefuseStrangers(t *testing.T) {
	f, root, _, _ := filesFixture(t)
	stranger := filepath.Dir(root)
	calls := map[string]func() error{
		"List":   func() error { _, err := f.List(stranger, ""); return err },
		"Find":   func() error { _, err := f.Find(stranger, "a"); return err },
		"Read":   func() error { _, err := f.Read(stranger, "proj/docs/a.txt"); return err },
		"Image":  func() error { _, err := f.Image(stranger, "x.png"); return err },
		"Write":  func() error { _, err := f.Write(stranger, "x.txt", "x", ""); return err },
		"Create": func() error { _, err := f.Create(stranger, "", "x.txt", false); return err },
		"Rename": func() error { _, err := f.Rename(stranger, "proj", "q"); return err },
		"Dup":    func() error { _, err := f.Duplicate(stranger, "proj"); return err },
		"Paste":  func() error { _, err := f.Paste(stranger, "proj", ""); return err },
		"Trash":  func() error { return f.Trash(stranger, "proj") },
		"Import": func() error { _, err := f.Import(stranger, "", nil); return err },
	}
	for name, call := range calls {
		err := call()
		if code, params := workspace.CodeOf(err); code != "files.not_added" || params["root"] != stranger {
			t.Errorf("%s(stranger) = %v (%q %v); want files.not_added {root}", name, err, code, params)
		}
	}
	mustExist(t, filepath.Join(root, "docs", "a.txt"), true)
}
