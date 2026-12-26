package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// orch never makes commits of a task's branch on the remote disappear without
// keeping them.

func pushRepo(t *testing.T) (root, remote string, m *Manager) {
	t.Helper()
	root = newTestRepo(t)
	remote = newBareRemote(t, root)
	runGit(t, root, "push", "-q", "origin", "main")
	return root, remote, NewManager(root, true)
}

// attempt is a fresh attempt from the base that commits file.
func attempt(t *testing.T, m *Manager, file string) string {
	t.Helper()
	wt, _, err := m.Create("T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, file), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CommitPending("T1", file); err != nil {
		t.Fatal(err)
	}
	return wt
}

func pushed(t *testing.T, m *Manager) {
	t.Helper()
	if err := m.Push("T1"); err != nil {
		t.Fatalf("Push: %v", err)
	}
}

// theirs is a commit somebody else pushed to the branch: orch never fetched it.
func theirs(t *testing.T, remote string) string {
	t.Helper()
	c := strings.TrimSpace(runGit(t, remote, "-c", "user.email=o@o", "-c", "user.name=o",
		"commit-tree", "orch/T1^{tree}", "-p", "orch/T1", "-m", "theirs"))
	runGit(t, remote, "update-ref", "refs/heads/orch/T1", c)
	return c
}

func salvaged(t *testing.T, root string) []string {
	t.Helper()
	return strings.Fields(runGit(t, root, "for-each-ref", "--format=%(objectname)", "refs/heads/orch/T1-salvage-*"))
}

func tip(t *testing.T, dir string) string {
	t.Helper()
	return strings.TrimSpace(runGit(t, dir, "rev-parse", "refs/heads/orch/T1"))
}

func TestPushKeepsTheCommitsItReplaces(t *testing.T) {
	for name, extra := range map[string]bool{"an earlier attempt's": false, "a person's, never fetched": true} {
		t.Run(name, func(t *testing.T) {
			root, remote, m := pushRepo(t)
			attempt(t, m, "first.txt")
			pushed(t, m)
			old := tip(t, remote)
			if err := m.Remove("T1"); err != nil {
				t.Fatal(err)
			}
			attempt(t, m, "second.txt")
			if extra {
				old = theirs(t, remote)
			}
			pushed(t, m)
			if got := salvaged(t, root); len(got) != 1 || got[0] != old {
				t.Errorf("salvage branches = %v, want one at %s", got, old)
			}
			if tip(t, remote) != tip(t, root) {
				t.Error("the new work is not on the remote")
			}
		})
	}
}

func TestPushThatReplacesNothingKeepsNothing(t *testing.T) {
	root, _, m := pushRepo(t)
	wt := attempt(t, m, "first.txt")
	pushed(t, m)
	pushed(t, m)
	runGit(t, wt, "-c", "user.email=o@o", "-c", "user.name=o", "commit", "-q", "--allow-empty", "-m", "more")
	pushed(t, m)
	if got := salvaged(t, root); len(got) != 0 {
		t.Errorf("salvage branches = %v", got)
	}
}

// A push the remote refuses is tried again: the same tip is kept once.
func TestPushKeepsATipOnce(t *testing.T) {
	root, remote, m := pushRepo(t)
	attempt(t, m, "first.txt")
	pushed(t, m)
	if err := m.Remove("T1"); err != nil {
		t.Fatal(err)
	}
	attempt(t, m, "second.txt")
	hook := filepath.Join(remote, "hooks", "pre-receive")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil { // #nosec G306 -- a hook has to be executable
		t.Fatal(err)
	}
	for range 3 {
		if err := m.Push("T1"); err == nil {
			t.Fatal("the hook did not refuse the push")
		}
	}
	if got := salvaged(t, root); len(got) != 1 {
		t.Errorf("salvage branches = %v, want one", got)
	}
}

// The tip moves after orch read it: the push is refused.
func TestPushRefusesATipThatMoved(t *testing.T) {
	root, remote, m := pushRepo(t)
	attempt(t, m, "first.txt")
	pushed(t, m)
	if err := m.Remove("T1"); err != nil {
		t.Fatal(err)
	}
	attempt(t, m, "second.txt")
	hook := filepath.Join(root, ".git", "hooks", "pre-push")
	move := "#!/bin/sh\ncd '" + remote + "' && unset GIT_DIR && c=$(git -c user.email=o@o -c user.name=o commit-tree 'orch/T1^{tree}' -p orch/T1 -m late) && git update-ref refs/heads/orch/T1 $c\n"
	if err := os.WriteFile(hook, []byte(move), 0o700); err != nil { // #nosec G306 -- a hook has to be executable
		t.Fatal(err)
	}
	if err := m.Push("T1"); err == nil {
		t.Fatal("pushed over a commit that arrived in between")
	}
	if got := runGit(t, remote, "log", "-1", "--format=%s", "orch/T1"); strings.TrimSpace(got) != "late" {
		t.Errorf("the remote's tip is %q", got)
	}
}

// When the old tip cannot be kept nothing is pushed.
func TestPushWaitsForTheOldTipToBeKept(t *testing.T) {
	root, remote, m := pushRepo(t)
	attempt(t, m, "first.txt")
	pushed(t, m)
	old := tip(t, remote)
	if err := m.Remove("T1"); err != nil {
		t.Fatal(err)
	}
	attempt(t, m, "second.txt")
	refs := filepath.Join(root, ".git", "refs", "heads", "orch")
	if err := os.Chmod(refs, 0o500); err != nil { // #nosec G302 -- a directory nothing can be created in
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(refs, 0o700) }) // #nosec G302 -- as it was
	if err := m.Push("T1"); err == nil {
		t.Fatal("pushed without keeping the old tip")
	}
	if got := tip(t, remote); got != old {
		t.Errorf("the remote moved to %s", got)
	}
}
