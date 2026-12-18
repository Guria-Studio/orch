package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The dev app installs the build in bin/server on a server it connects to,
// under a key that carries the build's sha256 (installKey). A bin/server that
// nothing rebuilds keeps the key, so a server keeps the daemon of the day the
// directory was first written, whatever the daemon code says since. These
// tests pin the two halves of the fix: `wails3 dev` runs build:server on every
// cycle, and build:server skips itself only while the orch sources it
// compiles are unchanged.

type taskfileTask struct {
	Label     string `yaml:"label"`
	Sources   []any  `yaml:"sources"`
	Generates []any  `yaml:"generates"`
}

func readYAML(t *testing.T, path string, into any) {
	t.Helper()
	b, err := os.ReadFile(path) // #nosec G304 -- the repo's own build files
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(b, into); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// globs splits a task's sources into what it includes and what it excludes.
func globs(entries []any) (include, exclude []string) {
	for _, e := range entries {
		switch v := e.(type) {
		case string:
			include = append(include, v)
		case map[string]any:
			if s, ok := v["exclude"].(string); ok {
				exclude = append(exclude, s)
			}
		}
	}
	return include, exclude
}

func TestBuildServerIsFingerprintedOnTheOrchSources(t *testing.T) {
	var tf struct {
		Tasks map[string]taskfileTask `yaml:"tasks"`
	}
	readYAML(t, "Taskfile.yml", &tf)
	task, ok := tf.Tasks["build:server"]
	if !ok {
		t.Fatal("Taskfile.yml has no build:server task")
	}
	include, exclude := globs(task.Sources)
	// What `go build ./cmd/orch` at the repo root reads: its packages (and
	// what they embed, all under internal/) and the module files.
	for _, want := range []string{"../cmd/**/*", "../internal/**/*", "../go.mod", "../go.sum"} {
		if !contains(include, want) {
			t.Errorf("build:server sources %v lack %q: a change there would not rebuild the server", include, want)
		}
	}
	for _, e := range exclude {
		if !strings.HasSuffix(e, "_test.go") && !strings.Contains(e, "testdata") {
			t.Errorf("build:server excludes %q, which a server build may read", e)
		}
	}
	// Task's checksum file is named after the label: without SERVER_DIR and
	// SERVER_VERSION in it, a dev build would mark the packaging build (other
	// directory, other version) as up to date.
	if !strings.Contains(task.Label, "{{.SERVER_DIR}}") || !strings.Contains(task.Label, "{{.SERVER_VERSION}}") {
		t.Errorf("build:server label = %q, want one naming {{.SERVER_DIR}} and {{.SERVER_VERSION}}", task.Label)
	}
	// Up to date also needs the outputs to be there: a deleted bin/server is
	// rebuilt even when no source changed.
	gen, _ := globs(task.Generates)
	if !contains(gen, "{{.OUT}}/SHA256SUMS") {
		t.Errorf("build:server generates %v, want {{.OUT}}/SHA256SUMS", gen)
	}
}

func TestDevModeRebuildsTheServerBinariesBeforeTheApp(t *testing.T) {
	var cfg struct {
		DevMode struct {
			Executes []struct {
				Cmd  string `yaml:"cmd"`
				Type string `yaml:"type"`
			} `yaml:"executes"`
		} `yaml:"dev_mode"`
	}
	readYAML(t, filepath.Join("build", "config.yml"), &cfg)
	server, primary := -1, -1
	for i, e := range cfg.DevMode.Executes {
		if strings.Contains(e.Cmd, "wails3 task build:server") && e.Type == "blocking" && server < 0 {
			server = i
		}
		if e.Type == "primary" && primary < 0 {
			primary = i
		}
	}
	if server < 0 {
		t.Fatal("dev_mode.executes runs no blocking `wails3 task build:server`: a dev app keeps installing the bin/server of its first launch")
	}
	if primary >= 0 && server > primary {
		t.Errorf("build:server (step %d) runs after the app starts (step %d): the app would read the old SHA256SUMS", server, primary)
	}
}

// desktop/go.mod replaces github.com/Guria-Studio/orch with ../, so the app
// and the server builds both link the root module's internal/ packages (the
// daemon among them). A watcher rooted at desktop/ never sees a change there:
// neither the app nor the server builds would follow it.
func TestDevModeWatchesTheRootModule(t *testing.T) {
	type execute struct {
		Cmd string `yaml:"cmd"`
		Dir string `yaml:"dir"`
	}
	var cfg struct {
		DevMode struct {
			RootPath string `yaml:"root_path"`
			Ignore   struct {
				Dir     []string `yaml:"dir"`
				File    []string `yaml:"file"`
				Watched []string `yaml:"watched_extension"`
			} `yaml:"ignore"`
			Executes []execute `yaml:"executes"`
		} `yaml:"dev_mode"`
	}
	readYAML(t, filepath.Join("build", "config.yml"), &cfg)
	dm := cfg.DevMode

	// root_path is resolved against wails3 dev's working directory, desktop/.
	root, err := filepath.Abs(dm.RootPath)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	if root != repo {
		t.Fatalf("dev_mode.root_path = %q (%s), want the repo root %s: changes to ../internal and ../go.mod go unseen", dm.RootPath, root, repo)
	}
	// The commands are written for desktop/ (wails3 build, task run).
	for _, e := range dm.Executes {
		if filepath.Clean(e.Dir) != "desktop" {
			t.Errorf("dev_mode command %q runs in %q, want desktop", e.Cmd, e.Dir)
		}
	}
	for _, want := range []string{".git", "node_modules", "web", "testdata", "frontend", "bin", ".claude", ".orchestrator"} {
		if !contains(dm.Ignore.Dir, want) {
			t.Errorf("dev_mode.ignore.dir %v lacks %q", dm.Ignore.Dir, want)
		}
	}
	for _, want := range []string{"*.go", "*go.mod", "*go.sum"} {
		if !contains(dm.Ignore.Watched, want) {
			t.Errorf("dev_mode.ignore.watched_extension %v lacks %q", dm.Ignore.Watched, want)
		}
	}
	// Ignored dirs match by name at any depth: one named like a package dir
	// the builds compile would hide its changes.
	for _, d := range dm.Ignore.Dir {
		for _, pkg := range []string{"cmd", "internal", "desktop"} {
			if hasGoDirNamed(t, filepath.Join(repo, pkg), d) {
				t.Errorf("dev_mode.ignore.dir %q also hides Go code under ../%s", d, pkg)
			}
		}
	}
	if !contains(dm.Ignore.File, "*_test.go") {
		t.Errorf("dev_mode.ignore.file %v lacks *_test.go", dm.Ignore.File)
	}
}

// hasGoDirNamed reports whether a directory called name under root holds a
// non-test .go file directly. node_modules is skipped (no Go there, and big).
func hasGoDirNamed(t *testing.T, root, name string) bool {
	t.Helper()
	found := false
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || found {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if d.Name() == "node_modules" || d.Name() == "testdata" {
			return filepath.SkipDir
		}
		if d.Name() != name {
			return nil
		}
		entries, rerr := os.ReadDir(path)
		if rerr != nil {
			return rerr
		}
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go") {
				found = true
				return filepath.SkipAll
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}
