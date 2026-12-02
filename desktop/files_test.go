package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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
