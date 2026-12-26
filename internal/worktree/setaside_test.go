package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// SetAside keeps a branch's work on a salvage branch and takes the branch back
// to what was pushed, or to what the attempt was handed.
func TestSetAsideTakesTheBranchBack(t *testing.T) {
	root := newTestRepo(t)
	m := NewManager(root, false)
	commit := func(wt, file string) {
		if err := os.WriteFile(filepath.Join(wt, file), []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := m.CommitPending("T1", file); err != nil {
			t.Fatal(err)
		}
	}
	wt, _, err := m.Create("T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	commit(wt, "earlier.txt")
	if err := m.Remove("T1"); err != nil {
		t.Fatal(err)
	}
	wt, _, err = m.Continue("T1", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	commit(wt, "bad.txt")

	// Another process, or orch after a restart, knows what was handed out.
	m = NewManager(root, false)
	if _, err := m.SetAside("T1"); err != nil {
		t.Fatalf("SetAside: %v", err)
	}
	if got := runGit(t, root, "ls-tree", "--name-only", "orch/T1"); !strings.Contains(got, "earlier.txt") || strings.Contains(got, "bad.txt") {
		t.Errorf("branch holds %q", got)
	}
	salvage := strings.Fields(runGit(t, root, "for-each-ref", "--format=%(refname:short)", "refs/heads/orch/T1*"+SalvageMarker+"*", "refs/heads/orch/"))
	found := false
	for _, b := range salvage {
		if id, ok := SalvageTaskID(b); ok && id == "T1" {
			found = strings.Contains(runGit(t, root, "ls-tree", "--name-only", b), "bad.txt")
		}
	}
	if !found {
		t.Errorf("no salvage branch with the work: %v", salvage)
	}
	// A branch made afresh forgets it.
	runGit(t, root, "branch", "-D", "orch/T1")
	if _, _, err := m.Create("T1", "main"); err != nil {
		t.Fatal(err)
	}
	if out := runGit(t, root, "for-each-ref", "refs/orch/"); strings.TrimSpace(out) != "" {
		t.Errorf("left behind: %s", out)
	}
}
