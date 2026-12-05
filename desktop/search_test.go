package main

import (
	"slices"
	"testing"
)

func newTestSearch(p *Projects) *Search {
	return &Search{files: &Files{projects: p}, git: newGit(p)}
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

func TestSearchStartAndCancelAreStubs(t *testing.T) {
	s := newTestSearch(newProjects(Settings{}))
	if err := s.Start("a", "/x", "q", false); err != nil {
		t.Errorf("Start = %v; want nil", err)
	}
	s.Cancel("a")
}
