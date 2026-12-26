package worktree

import (
	"path/filepath"
	"strings"
	"testing"
)

// The local base of a task is what the branch was at its first dispatch, moved
// by orch's own lands: a sibling's work merged in is not the task's change.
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

	// What someone else puts on the branch: a later task starts from it, and B,
	// dispatched before, keeps its base and is charged with what it takes in.
	commit(t, repo, "person", "p")
	person := strings.TrimSpace(runGit(t, repo, "rev-parse", "main"))
	if _, _, err := m.Create("C", "main"); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Commits("C"); got != person {
		t.Errorf("C's base = %s, want %s", got, person)
	}
	if _, err := m.MergeBase("B", "main"); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Commits("B"); got != landed.Commit {
		t.Errorf("B's base moved past a commit orch did not make: %s, want %s", got, landed.Commit)
	}
}

// commit is a person's commit on the branch checked out in repo.
func commit(t *testing.T, repo, file, body string) {
	t.Helper()
	sh(t, repo, "echo "+body+" > "+file)
	runGit(t, repo, "add", file)
	runGit(t, repo, "commit", "-qm", file)
}

// An origin that cannot be reached stops nothing: the task is compared with
// what orch knows.
func TestWorkGoesOnWithoutTheOrigin(t *testing.T) {
	repo := newTestRepo(t)
	runGit(t, repo, "remote", "add", "origin", filepath.Join(t.TempDir(), "gone.git"))
	want := strings.TrimSpace(runGit(t, repo, "rev-parse", "main"))
	m := NewManager(repo, true)
	if _, _, err := m.Create("T1", "main"); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Commits("T1"); got != want {
		t.Errorf("base = %s, want %s", got, want)
	}
	if got := m.Published("T1"); got != nil {
		t.Errorf("Published = %v, want none", got)
	}
}

// A tracking ref is not the remote: an agent can make one, and the only copy
// of an attempt's commits must not be deleted on its word.
func TestATrackingRefDoesNotMakeWorkPublished(t *testing.T) {
	repo := newTestRepo(t)
	m := NewManager(repo, false)
	wt, _, err := m.Create("T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	sh(t, wt, "echo x > x; git add x; git commit -qm X; git update-ref refs/remotes/origin/zz HEAD")
	if err := m.Remove("T1"); err != nil {
		t.Fatal(err)
	}
	_, salvaged, err := m.Create("T1", "main")
	if err != nil || salvaged == "" {
		t.Errorf("salvaged = %q, %v; want the commit kept", salvaged, err)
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
