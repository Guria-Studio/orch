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

	for _, rel := range []string{"../secret.txt", "src/../../secret.txt"} {
		if _, err := f.Read(plain, rel); err == nil {
			t.Errorf("Read(%q) escaped the folder", rel)
		}
	}
	if _, err := f.List(dir, ""); err == nil || !strings.Contains(err.Error(), "not one of") {
		t.Errorf("List of a folder nobody added: %v", err)
	}
}
