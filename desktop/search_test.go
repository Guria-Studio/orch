package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The engines, caps and batching are tested where they live, in
// internal/workspace/local; these tests are the desktop's part: the bound
// methods reach the local side through the added folders and emit "search".

func newTestSearch(p *Projects) *Search {
	return newSearch(&Files{projects: p}, newGit(p))
}

func TestSearchPathsOnAddedFolder(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	s := newTestSearch(p)
	list, err := s.Paths(proj)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Paths) == 0 || list.Source == "" {
		t.Fatalf("Paths = %+v; want some paths and a Source", list)
	}
	if !slices.Contains(list.Paths, "tasks.json") {
		t.Errorf("Paths = %v; want tasks.json in it", list.Paths)
	}
}

func TestSearchPathsOnTaskWorktree(t *testing.T) {
	p, _, wt := worktreeFixture(t)
	s := newTestSearch(p)
	list, err := s.Paths(wt)
	if err != nil {
		t.Fatalf("Paths on a task worktree: %v", err)
	}
	if len(list.Paths) == 0 || list.Source == "" {
		t.Errorf("Paths = %+v; want some paths and a Source", list)
	}
}

func TestSearchPathsRefusesAFolderNotAdded(t *testing.T) {
	p, _, _ := worktreeFixture(t)
	s := newTestSearch(p)
	_, err := s.Paths(t.TempDir())
	if code, _ := codeOf(err); code != "files.not_added" {
		t.Errorf("Paths on a stranger = %v; want files.not_added", err)
	}
}

func TestSearchStartEmitsSearchEventsUntilDone(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	s := newTestSearch(p)
	events := make(chan SearchEvent, 64)
	s.emit = func(name string, data any) {
		if ev, ok := data.(SearchEvent); ok && name == "search" {
			events <- ev
		}
	}
	if err := s.Start("run-1", proj, "tasks", false); err != nil {
		t.Fatal(err)
	}
	var files []SearchFile
	for ev := range events {
		if ev.ID != "run-1" {
			t.Fatalf("event id = %q; want run-1", ev.ID)
		}
		files = append(files, ev.Files...)
		if ev.Done {
			if ev.Error != "" {
				t.Fatalf("final event = %+v; want no error", ev)
			}
			break
		}
	}
	if !slices.ContainsFunc(files, func(f SearchFile) bool { return f.Path == "tasks.json" }) {
		t.Errorf("files = %+v; want tasks.json among the matches", files)
	}
}

func TestSearchStartRefusesBadQueryAndStranger(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	s := newTestSearch(p)
	if code, _ := codeOf(s.Start("a", proj, "", false)); code != "search.bad_query" {
		t.Errorf("empty query code = %q; want search.bad_query", code)
	}
	if code, _ := codeOf(s.Start("a", t.TempDir(), "q", false)); code != "files.not_added" {
		t.Errorf("stranger root code = %q; want files.not_added", code)
	}
	s.Cancel("nothing-running") // a no-op, not a panic
}

// addedFolder is a plain folder (no git) the person added, with files made.
func addedFolder(t *testing.T, files map[string]string) (*Projects, string) {
	t.Helper()
	isolateGit(t)
	root := t.TempDir()
	for rel, body := range files {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p := newProjects(Settings{})
	t.Cleanup(func() { _ = p.ServiceShutdown() })
	if err := p.Add(root); err != nil {
		t.Fatal(err)
	}
	return p, root
}
