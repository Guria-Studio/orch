package worktree

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	// Moved over the land before B takes it in, which changes nothing: B's
	// change is measured from what it shares with the base.
	early, _ := m.Commits("B")
	if got := strings.TrimSpace(runGit(t, b, "diff", "--name-only", "--merge-base", early)); early == first || got != "b" {
		t.Errorf("before the merge, B's base = %s and its change = %q, want the land and b alone", early, got)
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

// A network that is down is asked once a minute, not at every question.
func TestAnUnreachableOriginIsNotAskedForAMinute(t *testing.T) {
	repo := newTestRepo(t)
	origin := filepath.Join(t.TempDir(), "origin.git")
	runGit(t, repo, "remote", "add", "origin", origin)
	m := NewManager(repo, true)
	now := time.Now()
	m.now = func() time.Time { return now }
	if got := m.Published("T1"); got != nil {
		t.Fatalf("Published = %v", got)
	}
	runGit(t, repo, "init", "-q", "--bare", origin)
	runGit(t, repo, "push", "-q", "origin", "main")
	if got := m.Published("T1"); got != nil {
		t.Errorf("asked again at once: %v", got)
	}
	now = now.Add(time.Minute)
	if got := m.Published("T1"); len(got) != 1 {
		t.Errorf("after a minute: Published = %v", got)
	}
}

// originRepo is a repo with a pushed origin.
func originRepo(t *testing.T) (repo, origin string) {
	t.Helper()
	repo = newTestRepo(t)
	origin = filepath.Join(t.TempDir(), "origin.git")
	runGit(t, repo, "init", "-q", "--bare", origin)
	runGit(t, repo, "remote", "add", "origin", origin)
	runGit(t, repo, "push", "-q", "origin", "main")
	return repo, origin
}

// A person's insteadOf keeps working, one added after the run started is not
// followed, and an origin changed in the middle of a run blocks nothing.
func TestOriginIsAskedAtTheAddressOfTheStart(t *testing.T) {
	repo, origin := originRepo(t)
	want := strings.TrimSpace(runGit(t, repo, "rev-parse", "main"))
	runGit(t, repo, "config", "url."+filepath.Dir(origin)+"/.insteadOf", "mine:")
	runGit(t, repo, "remote", "set-url", "origin", "mine:origin.git")
	m := NewManager(repo, true)
	if got := m.Published("T1"); len(got) != 1 || got[0] != want {
		t.Fatalf("through insteadOf: Published = %v", got)
	}
	runGit(t, repo, "remote", "set-url", "origin", t.TempDir())
	if got := m.Published("T1"); len(got) != 1 || got[0] != want {
		t.Errorf("after origin changed: Published = %v, want the address of the start", got)
	}
	other, _ := originRepo(t)
	commit(t, other, "o", "o")
	runGit(t, other, "push", "-q", "origin", "main")
	theirs := strings.TrimSpace(runGit(t, other, "remote", "get-url", "origin"))
	runGit(t, repo, "config", "url."+theirs+".insteadOf", origin)
	if got := m.Published("T1"); got != nil {
		t.Errorf("a rewrite added during the run was followed: %v", got)
	}
}

// An origin that became a local path is not asked, unless a person approved it;
// one that is this repository never.
func TestAnOriginTurnedLocalIsNotAsked(t *testing.T) {
	repo, origin := originRepo(t)
	m := NewManager(repo, true)
	m.KnownOrigin(true, "another")
	if got := m.Published("T1"); got != nil {
		t.Errorf("Published = %v", got)
	}
	_, id, self := m.Origin()
	if self || !id.Local {
		t.Errorf("origin = %+v, self %v", id, self)
	}
	m.ApprovedOrigin = id.ID
	m.KnownOrigin(true, "another")
	if got := m.Published("T1"); len(got) != 1 {
		t.Errorf("approved: %v", got)
	}

	wt := filepath.Join(t.TempDir(), "wt")
	runGit(t, repo, "worktree", "add", "-q", "--detach", wt)
	for _, here := range []string{repo, wt, "file://" + repo, "."} {
		runGit(t, repo, "remote", "set-url", "origin", here)
		if got := NewManager(repo, true).Published("T1"); got != nil {
			t.Errorf("origin %s: Published = %v", here, got)
		}
	}
	runGit(t, repo, "remote", "set-url", "origin", origin)

	// A helper is a program on this machine: not asked without the approval,
	// history or none.
	runGit(t, repo, "remote", "set-url", "origin", "ext::git %s "+origin)
	runGit(t, repo, "config", "protocol.ext.allow", "always")
	helper := NewManager(repo, true)
	if got := helper.Published("T1"); got != nil {
		t.Errorf("a helper was asked: %v", got)
	}
	_, id, _ = helper.Origin()
	helper.ApprovedOrigin = id.ID
	if got := helper.Published("T1"); len(got) != 1 {
		t.Errorf("an approved helper: %v", got)
	}
	// file:// with a host that leads here is this repository too.
	runGit(t, repo, "remote", "set-url", "origin", "file://localhost"+repo)
	if _, _, self := NewManager(repo, true).Origin(); !self {
		t.Error("file://localhost to this repository is not seen as itself")
	}
	runGit(t, repo, "remote", "set-url", "origin", origin)

	for url, want := range map[string]bool{"ext::sh -c x": true, "codecommit::eu://r": true, "ssh://[::1]/r": false, "/a/b": true, "../b": true, "file:///a": true, "./a:b": true,
		"git@host:o/r": false, "https://host/o/r": false, "ssh://host/r": false} {
		if isLocalAddress(url) != want {
			t.Errorf("isLocalAddress(%q) = %v", url, !want)
		}
	}
}

// A land a person takes off the branch moves no base any more, so what a
// sibling had already merged of it is that sibling's change again.
func TestASiblingThatMergedARemovedLandIsChargedWithIt(t *testing.T) {
	repo := newTestRepo(t)
	first := strings.TrimSpace(runGit(t, repo, "rev-parse", "main"))
	m := NewManager(repo, false)
	a, _, err := m.Create("A", "main")
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := m.Create("B", "main")
	if err != nil {
		t.Fatal(err)
	}
	sh(t, a, "echo a > a; git add a; git commit -qm A")
	sh(t, b, "echo b > b; git add b; git commit -qm B")
	landed, err := m.LandLocally("A", "main", "A")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.MergeBase("B", "main"); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "reset", "-q", "--hard", first) // the person removes it
	m.Lands("main", []string{landed.Commit})
	base, _ := m.Commits("B")
	got := strings.Fields(runGit(t, b, "diff", "--name-only", "--merge-base", base))
	if strings.Join(got, " ") != "a b" {
		t.Errorf("B's change = %v, want a and b", got)
	}
}

// A land a person takes off the branch moves no base any more.
func TestALandTakenOffTheBranchIsNotFollowed(t *testing.T) {
	repo := newTestRepo(t)
	first := strings.TrimSpace(runGit(t, repo, "rev-parse", "main"))
	commit(t, repo, "a", "a")
	land := strings.TrimSpace(runGit(t, repo, "rev-parse", "main"))
	m := NewManager(repo, false)
	m.RestoreCommits("B", first, "")
	m.RestoreCommits("C", land, "") // recorded while the land stood
	m.Lands("main", []string{land})
	if got, _ := m.Commits("B"); got != land {
		t.Fatalf("B's base = %s, want %s", got, land)
	}
	runGit(t, repo, "reset", "-q", "--hard", first)
	m.Lands("main", []string{land})
	for _, id := range []string{"B", "C"} {
		if got, _ := m.Commits(id); got != first {
			t.Errorf("%s's base = %s, want %s", id, got, first)
		}
	}
}

// Where the dependencies' merges left the branch is kept through the retries
// and the run that takes it over, as the start is not (#1068).
func TestTheDependenciesCommitOutlivesTheWorktree(t *testing.T) {
	repo := newTestRepo(t)
	m := NewManager(repo, false)
	dep, _, err := m.Create("A", "main")
	if err != nil {
		t.Fatal(err)
	}
	sh(t, dep, "echo a > a; git add a; git commit -qm A")
	wt, _, err := m.Create("B", "main", "A")
	if err != nil {
		t.Fatal(err)
	}
	merged := strings.TrimSpace(runGit(t, wt, "rev-parse", "HEAD"))
	sh(t, wt, "echo b > b; git add b; git commit -qm B")
	if _, found, err := m.Continue("B", "main", nil); err != nil || !found {
		t.Fatalf("Continue: %v %v", found, err)
	}
	if got := m.DepsCommit("B"); got != merged {
		t.Errorf("after going on: DepsCommit = %q, want %q", got, merged)
	}
	if got := m.DepsCommit("A"); got != "" {
		t.Errorf("a task with no dependency: DepsCommit = %q", got)
	}

	next := NewManager(repo, false)
	next.RestoreDepsCommit("B", merged)
	if got := next.DepsCommit("B"); got != merged {
		t.Errorf("restored DepsCommit = %q, want %q", got, merged)
	}
	next.Forget("B")
	if got := next.DepsCommit("B"); got != "" {
		t.Errorf("after a reset: DepsCommit = %q", got)
	}

	// Made again from a base that has the dependency: nothing is merged.
	runGit(t, repo, "merge", "-q", "--ff-only", "orch/A")
	if _, _, err := m.Create("B", "main", "A"); err != nil {
		t.Fatal(err)
	}
	if got := m.DepsCommit("B"); got != "" {
		t.Errorf("nothing merged: DepsCommit = %q", got)
	}
}
