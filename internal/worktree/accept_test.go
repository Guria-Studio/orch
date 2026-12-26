package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLandCommitLandsOnlyThatCommit: what reached the branch after it was
// read is neither merged nor deleted.
func TestLandCommitLandsOnlyThatCommit(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, false)
	wt, _, err := m.Create("T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	commit := func(file string) string {
		if err := os.WriteFile(filepath.Join(wt, file), []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := m.CommitPending("T1", file); err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(runGit(t, root, "rev-parse", "orch/T1"))
	}
	checked := commit("a.txt")
	commit("late.txt")
	got, err := m.LandCommit("T1", "main", checked, "msg")
	if err != nil || got.Commit == "" || !got.Kept {
		t.Fatalf("LandCommit = %+v, %v; want a commit, the branch kept", got, err)
	}
	if files := runGit(t, root, "ls-tree", "--name-only", "main"); strings.Contains(files, "late.txt") || !strings.Contains(files, "a.txt") {
		t.Errorf("main holds %q", files)
	}
	if !branchExists(t, root, "orch/T1") || !m.Exists("T1") {
		t.Error("the branch or worktree with the later commit is gone")
	}
}

// orch's notes to the agent are not part of what Accept would commit.
func TestPreviewLeavesOutOrchsFiles(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, false)
	wt, _, err := m.Create("T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"work.txt", FeedbackFile, PackageDiffFile} {
		if err := os.WriteFile(filepath.Join(wt, name), []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	preview, err := m.Preview("T1")
	if err != nil {
		t.Fatal(err)
	}
	files := runGit(t, root, "ls-tree", "--name-only", preview)
	if !strings.Contains(files, "work.txt") || strings.Contains(files, FeedbackFile) || strings.Contains(files, PackageDiffFile) {
		t.Errorf("the preview holds %q, want work.txt and neither of orch's files", files)
	}
}
