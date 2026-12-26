package worktree

import (
	"path/filepath"
	"strings"
	"testing"
)

// The base of a local run is what orch read and landed: a sibling's work
// merged in is not the task's change, and a ref an agent moved is not the base.
func TestTheLocalBaseFollowsOnlyOrchsOwnLands(t *testing.T) {
	repo := newTestRepo(t)
	m := NewManager(repo, false)
	first := strings.TrimSpace(runGit(t, repo, "rev-parse", "main"))
	a, _, err := m.Create("A", "main")
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := m.Create("B", "main")
	if err != nil {
		t.Fatal(err)
	}
	sh(t, b, "echo b > b; git add b; git commit -qm B")
	sh(t, a, "echo a > a; git add a; git commit -qm A")
	landed, err := m.LandLocally("A", "main", "A")
	if err != nil {
		t.Fatal(err)
	}
	if base, _ := m.Commits("B"); base != first {
		t.Errorf("before the merge, B's base = %s, want %s", base, first)
	}
	if _, err := m.MergeBase("B", "main"); err != nil {
		t.Fatal(err)
	}
	base, _ := m.Commits("B")
	if base != landed.Commit {
		t.Errorf("after the merge, B's base = %s, want %s", base, landed.Commit)
	}
	if got := strings.TrimSpace(runGit(t, b, "diff", "--name-only", "--merge-base", base)); got != "b" {
		t.Errorf("B's change = %q, want b alone", got)
	}

	// An agent points main at its own work: a later task is still compared
	// against what orch landed.
	sh(t, b, "git update-ref refs/heads/main HEAD")
	if _, _, err := m.Create("C", "main"); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Commits("C"); got != landed.Commit {
		t.Errorf("C's base = %s, want %s", got, landed.Commit)
	}
}

// With a remote, the base is what the remote says, not the tracking ref.
func TestTheRemoteBaseIsAskedOfTheRemote(t *testing.T) {
	repo := newTestRepo(t)
	origin := filepath.Join(t.TempDir(), "origin.git")
	runGit(t, repo, "init", "-q", "--bare", origin)
	runGit(t, repo, "remote", "add", "origin", origin)
	runGit(t, repo, "push", "-q", "origin", "main")
	want := strings.TrimSpace(runGit(t, repo, "rev-parse", "main"))
	m := NewManager(repo, true)
	wt, _, err := m.Create("T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	sh(t, wt, "echo x > x; git add x; git commit -qm X; git update-ref refs/remotes/origin/main HEAD; git update-ref refs/heads/main HEAD")
	m.RestoreCommits("T2", "", "")
	m.ResolveBase("T2", "main")
	for _, id := range []string{"T1", "T2"} {
		if got, _ := m.Commits(id); got != want {
			t.Errorf("%s's base = %s, want %s", id, got, want)
		}
	}
	if got := m.Published("T1"); len(got) != 1 || got[0] != want {
		t.Errorf("Published = %v, want %s", got, want)
	}
}
