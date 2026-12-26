package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// remote.origin.push renames what a bare `git push origin <branch>` writes;
// the lease and the read are for refs/heads/orch/<id>.
func TestPushWritesTheTasksBranchWhateverThePushSettingSays(t *testing.T) {
	project := newTestRepo(t)
	remote := newBareRemote(t, project)
	runGit(t, project, "config", "remote.origin.push", "refs/heads/*:refs/heads/review/*")
	m := NewManager(project, true)
	wt, _, err := m.Create("T-1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "a"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, wt, "add", "-A")
	runGit(t, wt, "commit", "-qm", "a")
	if err := m.Push("T-1"); err != nil {
		t.Fatal(err)
	}
	runGit(t, wt, "commit", "--amend", "-qm", "rewritten")
	if err := m.Push("T-1"); err != nil {
		t.Fatalf("pushing a rewrite: %v", err)
	}

	want := strings.TrimSpace(runGit(t, wt, "rev-parse", "HEAD"))
	if got := strings.TrimSpace(runGit(t, remote, "rev-parse", "refs/heads/orch/T-1")); got != want {
		t.Errorf("origin's orch/T-1 is at %s, want %s", got, want)
	}
	if got := strings.TrimSpace(runGit(t, wt, "rev-parse", "--abbrev-ref", "@{upstream}")); got != "origin/orch/T-1" {
		t.Errorf("upstream = %q", got)
	}
}

// A textconv driver changes what a diff shows; the guard reads what is
// committed.
func TestDiffIgnoresTextconv(t *testing.T) {
	project := newTestRepo(t)
	runGit(t, project, "config", "diff.hide.textconv", "true")
	m := NewManager(project, false)
	wt, _, err := m.Create("T-1", "main")
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{".gitattributes": "*.txt diff=hide\n", "a.txt": "the line\n"} {
		if err := os.WriteFile(filepath.Join(wt, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, wt, "add", "-A")
	runGit(t, wt, "commit", "-qm", "a")

	diff, err := m.Diff("T-1")
	if err != nil || !strings.Contains(diff, "+the line") {
		t.Errorf("Diff = %q, %v", diff, err)
	}
}

// A replace ref shows a diff other content than a push sends.
func TestDiffIgnoresReplacedObjects(t *testing.T) {
	project := newTestRepo(t)
	m := NewManager(project, false)
	wt, _, err := m.Create("T-1", "main")
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"a.txt": "the line\n", "b.txt": "another\n"} {
		if err := os.WriteFile(filepath.Join(wt, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, wt, "add", "-A")
	runGit(t, wt, "commit", "-qm", "a")
	runGit(t, wt, "replace", strings.TrimSpace(runGit(t, wt, "rev-parse", "HEAD:a.txt")), strings.TrimSpace(runGit(t, wt, "rev-parse", "HEAD:b.txt")))

	diff, err := m.Diff("T-1")
	if err != nil || !strings.Contains(diff, "+the line") {
		t.Errorf("Diff = %q, %v", diff, err)
	}
}
