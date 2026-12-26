package worktree

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// midMerge is a task's worktree with the base merged into it, conflicted.
func midMerge(t *testing.T, eol string) (*Manager, string) {
	t.Helper()
	repo := newTestRepo(t)
	put := func(dir, file, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(repo, "c.txt", "port=80"+eol)
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-qm", "c")
	m := NewManager(repo, false)
	wt, _, err := m.Create("T-1", "main")
	if err != nil {
		t.Fatal(err)
	}
	put(wt, "c.txt", "port=82"+eol)
	runGit(t, wt, "commit", "-qam", "task")
	put(repo, "c.txt", "port=81"+eol)
	put(repo, "extra.txt", "base"+eol)
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-qm", "base")
	if res, err := m.MergeBase("T-1", "main"); err != nil || len(res.Conflicts) == 0 {
		t.Fatalf("no conflict: %v", err)
	}
	return m, wt
}

func TestMarkedReadsAFileWithCRLF(t *testing.T) {
	m, wt := midMerge(t, "\r\n")
	runGit(t, wt, "add", "-A")
	runGit(t, wt, "commit", "-qm", "markers")
	if got, err := m.Marked("T-1", "main"); err != nil || !slices.Equal(got, []string{"c.txt"}) {
		t.Errorf("marked = %q, %v", got, err)
	}
}

func TestMarkedFollowsNoLink(t *testing.T) {
	m, wt := midMerge(t, "\n")
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("<<<<<<< HEAD\n=======\n>>>>>>> main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, wt, "merge", "--abort")
	if err := os.Symlink(outside, filepath.Join(wt, "link")); err != nil {
		t.Fatal(err)
	}
	runGit(t, wt, "add", "-A")
	runGit(t, wt, "commit", "-qm", "link")
	if got, err := m.Marked("T-1", "main"); err != nil || len(got) != 0 {
		t.Errorf("marked = %q, %v", got, err)
	}
}

// The agent edited a file the merge brought in: git will not abort over it.
func TestAbortMergeThatGitRefusesKeepsTheWorkAndResets(t *testing.T) {
	m, wt := midMerge(t, "\n")
	if err := os.WriteFile(filepath.Join(wt, "extra.txt"), []byte("base\nmine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if aborted, err := m.AbortMerge("T-1"); err != nil || !aborted {
		t.Fatalf("aborted = %v, %v", aborted, err)
	}
	if got := runGit(t, wt, "status", "--porcelain"); got != "" {
		t.Errorf("status = %q", got)
	}
	if got := runGit(t, wt, "log", "--all", "--format=", "-p", "-m"); !strings.Contains(got, "+mine") {
		t.Error("the agent's edit is gone")
	}
	if _, _, err := m.Create("T-1", "main"); err != nil {
		t.Errorf("the next dispatch: %v", err)
	}
}
