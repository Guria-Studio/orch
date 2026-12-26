package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// A folder that is not an orch project can be made one from the window: the
// app runs `orch init` there and serves it as a project from then on.
func TestInitOrch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(os.Getenv("HOME"), ".config"))
	fixture, err := filepath.Abs("testdata/project")
	if err != nil {
		t.Fatal(err)
	}
	// A fake orch: `init <dir> --project-name <name>` lays the fixture project
	// down in <dir> and records its arguments.
	bin := t.TempDir()
	args := filepath.Join(bin, "args")
	fake := filepath.Join(bin, "orch")
	script := "#!/bin/sh\necho \"$@\" > " + args + "\ncp -R " + fixture + "/. \"$2\"\necho 'orch project initialized'\n"
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil { // #nosec G306 -- a test binary that must run
		t.Fatal(err)
	}
	defer func(c string) { orchCommand = c }(orchCommand)
	orchCommand = fake

	dir := t.TempDir()
	plain := filepath.Join(dir, "landing")
	if err := os.MkdirAll(plain, 0o750); err != nil {
		t.Fatal(err)
	}
	p := newProjects(Settings{})
	defer func() { _ = p.ServiceShutdown() }()
	if err := p.Add(plain); err != nil {
		t.Fatal(err)
	}

	other := filepath.Join(dir, "other")
	_, err = p.InitOrch(other)
	if code, params := codeOf(err); code != "files.not_added" || params["root"] != other {
		t.Errorf("InitOrch of a folder nobody added: %v (code %q, params %v), want files.not_added", err, code, params)
	}

	out, err := p.InitOrch(plain)
	if err != nil || !strings.Contains(out, "initialized") {
		t.Fatalf("InitOrch = %q, %v", out, err)
	}
	if b, _ := os.ReadFile(args); strings.TrimSpace(string(b)) != "init "+plain+" --project-name landing" { // #nosec G304 -- the test's own file
		t.Errorf("orch ran with %q", b)
	}
	rows, err := readPortfolio(p)
	if err != nil || !slices.ContainsFunc(rows, func(r portfolioRow) bool { return r.ID == "landing" }) {
		t.Errorf("after init the portfolio = %+v, %v; want landing served as a project", rows, err)
	}

	if _, err := p.InitOrch(plain); err == nil || !strings.Contains(err.Error(), "already") {
		t.Errorf("InitOrch twice: %v", err)
	}
}

// F31.1.T4: init with a recipe, from the window.
func TestInitOrchWithRecipe(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(os.Getenv("HOME"), ".config"))
	bin := t.TempDir()
	args := filepath.Join(bin, "args")
	fake := filepath.Join(bin, "orch")
	script := "#!/bin/sh\necho \"$@\" > '" + args + "'\necho '{\"opencode\":[\"openrouter/a/b\"],\"errors\":[]}'\n"
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil { // #nosec G306 -- a test binary that must run
		t.Fatal(err)
	}
	defer func(c string) { orchCommand = c }(orchCommand)
	orchCommand = fake

	dir := t.TempDir()
	plain := filepath.Join(dir, "landing")
	if err := os.MkdirAll(plain, 0o750); err != nil {
		t.Fatal(err)
	}
	p := newProjects(Settings{})
	defer func() { _ = p.ServiceShutdown() }()
	if err := p.Add(plain); err != nil {
		t.Fatal(err)
	}

	other := filepath.Join(dir, "other")
	_, err := p.InitOrchWithRecipe(other, workspace.RecipeOptions{Recipe: "simple"})
	if code, params := codeOf(err); code != "files.not_added" || params["root"] != other {
		t.Errorf("a folder nobody added: %v (code %q)", err, code)
	}
	if _, err := os.Stat(args); err == nil {
		t.Fatal("orch ran")
	}

	if _, err := p.InitOrchWithRecipe(plain, workspace.RecipeOptions{Recipe: "economic", Exec: "openrouter/a/b"}); err != nil {
		t.Fatal(err)
	}
	want := "init " + plain + " --project-name landing --recipe economic --exec openrouter/a/b"
	if b, _ := os.ReadFile(args); strings.TrimSpace(string(b)) != want { // #nosec G304 -- the test's own file
		t.Errorf("orch ran with %q", b)
	}

	got, err := p.RecipeModels(plain)
	if err != nil || !slices.Equal(got.Opencode, []string{"openrouter/a/b"}) {
		t.Errorf("models = %+v, %v", got, err)
	}
}
