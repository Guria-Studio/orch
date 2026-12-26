package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// attemptOn leaves orch/T1 with first.txt, pushed, and no worktree.
func attemptOn(t *testing.T) (root, remote string, m *Manager) {
	t.Helper()
	root = newTestRepo(t)
	remote = newBareRemote(t, root)
	runGit(t, root, "push", "-q", "origin", "main")
	m = NewManager(root, true)
	wt, _, err := m.Create("T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "first.txt"), []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CommitPending("T1", "first"); err != nil {
		t.Fatal(err)
	}
	if err := m.Push("T1"); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove("T1"); err != nil {
		t.Fatal(err)
	}
	return root, remote, m
}

// commitOn makes a commit on top of ref in dir, moving ref, without a
// checkout: it has ref's files.
func commitOn(t *testing.T, dir, ref, msg string) string {
	t.Helper()
	c := strings.TrimSpace(runGit(t, dir, "-c", "user.email=o@o", "-c", "user.name=o", "commit-tree", ref+"^{tree}", "-p", ref, "-m", msg))
	runGit(t, dir, "update-ref", ref, c)
	return c
}

func TestContinue(t *testing.T) {
	const branch = "refs/heads/orch/T1"
	head := func(t *testing.T, dir, ref string) string { return strings.TrimSpace(runGit(t, dir, "rev-parse", ref)) }
	continued := func(t *testing.T, m *Manager) string {
		t.Helper()
		wt, ok, err := m.Continue("T1", "main", nil)
		if err != nil || !ok {
			t.Fatalf("Continue = %v, %v", ok, err)
		}
		if _, err := os.Stat(filepath.Join(wt, "first.txt")); err != nil {
			t.Fatalf("the earlier work is not there: %v", err)
		}
		// The guard reads the whole branch, and nothing of the base.
		diff, err := m.Diff("T1")
		if err != nil || !strings.Contains(diff, "first.txt") || strings.Contains(diff, "base.txt") {
			t.Errorf("Diff = %q, %v", diff, err)
		}
		return wt
	}
	t.Run("the base moved meanwhile", func(t *testing.T) {
		root, _, m := attemptOn(t)
		if err := os.WriteFile(filepath.Join(root, "base.txt"), []byte("b"), 0o600); err != nil {
			t.Fatal(err)
		}
		runGit(t, root, "add", "base.txt")
		runGit(t, root, "-c", "user.email=o@o", "-c", "user.name=o", "commit", "-q", "-m", "base")
		runGit(t, root, "push", "-q", "origin", "main")
		continued(t, m)
	})
	t.Run("origin is newer", func(t *testing.T) {
		root, remote, m := attemptOn(t)
		theirs := commitOn(t, remote, branch, "theirs")
		if got := head(t, continued(t, m), "HEAD"); got != theirs {
			t.Errorf("HEAD = %s, want origin's %s (%s)", got, theirs, root)
		}
		if err := m.Push("T1"); err != nil {
			t.Errorf("Push: %v", err)
		}
	})
	t.Run("the branch here is newer", func(t *testing.T) {
		root, _, m := attemptOn(t)
		mine := commitOn(t, root, branch, "mine")
		if got := head(t, continued(t, m), "HEAD"); got != mine {
			t.Errorf("HEAD = %s, want %s", got, mine)
		}
	})
	t.Run("only on origin", func(t *testing.T) {
		root, _, m := attemptOn(t)
		runGit(t, root, "branch", "-D", "orch/T1")
		runGit(t, root, "update-ref", "-d", "refs/remotes/origin/orch/T1")
		if has, err := m.HasBranch("T1"); err != nil || !has {
			t.Fatalf("HasBranch = %v, %v", has, err)
		}
		continued(t, m)
	})
	t.Run("diverged", func(t *testing.T) {
		root, remote, m := attemptOn(t)
		mine, theirs := commitOn(t, root, branch, "mine"), commitOn(t, remote, branch, "theirs")
		_, _, err := m.Continue("T1", "main", nil)
		if err == nil || !strings.Contains(err.Error(), "diverged") {
			t.Fatalf("Continue = %v, want a refusal that says they diverged", err)
		}
		if head(t, root, branch) != mine || head(t, remote, branch) != theirs {
			t.Error("a branch moved")
		}
	})
	t.Run("no branch left", func(t *testing.T) {
		root, remote, m := attemptOn(t)
		runGit(t, root, "branch", "-D", "orch/T1")
		runGit(t, remote, "update-ref", "-d", branch)
		if has, err := m.HasBranch("T1"); err != nil || has {
			t.Errorf("HasBranch = %v, %v", has, err)
		}
		if _, ok, err := m.Continue("T1", "main", nil); ok || err != nil {
			t.Errorf("Continue = %v, %v", ok, err)
		}
	})
}

// F30.4.T6 review: a leftover branch can hold commits that change nothing when
// merged, and they are still the only copy of an attempt.
func TestCreateKeepsTheOnlyCopyOfUnpushedCommits(t *testing.T) {
	commit := func(t *testing.T, dir, file, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		runGit(t, dir, "add", "-A")
		runGit(t, dir, "-c", "user.email=o@o", "-c", "user.name=o", "commit", "-q", "-m", file)
	}
	for name, attempt := range map[string]func(t *testing.T, root, wt string){
		"a commit and its revert": func(t *testing.T, _, wt string) {
			commit(t, wt, "a.txt", "tried")
			runGit(t, wt, "-c", "user.email=o@o", "-c", "user.name=o", "revert", "--no-edit", "HEAD")
		},
		"a file the base keeps its own side of": func(t *testing.T, root, wt string) {
			commit(t, wt, "f.txt", "the task's")
			commit(t, root, "f.txt", "the base's")
			runGit(t, root, "push", "-q", "origin", "main")
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := newTestRepo(t)
			newBareRemote(t, root)
			runGit(t, root, "config", "merge.ours.driver", "true")
			commit(t, root, ".gitattributes", "f.txt merge=ours\n")
			commit(t, root, "f.txt", "first")
			runGit(t, root, "push", "-q", "origin", "main")
			m := NewManager(root, true)
			wt, _, err := m.Create("T1", "main")
			if err != nil {
				t.Fatal(err)
			}
			attempt(t, root, wt)
			tip := strings.TrimSpace(runGit(t, wt, "rev-parse", "HEAD"))
			if err := m.Remove("T1"); err != nil {
				t.Fatal(err)
			}
			_, salvage, err := m.Create("T1", "main")
			if err != nil {
				t.Fatal(err)
			}
			if at := runGit(t, root, "branch", "--contains", tip); salvage == "" || strings.TrimSpace(at) == "" {
				t.Errorf("salvage = %q, the tip is on %q", salvage, at)
			}
		})
	}
}

// A remote that never answers does not hold a dispatch, and git is told it
// may not ask anyone.
func TestASilentRemoteDoesNotHang(t *testing.T) {
	root := newTestRepo(t)
	seen := filepath.Join(t.TempDir(), "env")
	ssh := filepath.Join(t.TempDir(), "ssh.sh")
	if err := os.WriteFile(ssh, []byte("#!/bin/sh\nenv > '"+seen+"'\nsleep 40\n"), 0o700); err != nil { // #nosec G306 -- a script has to be executable
		t.Fatal(err)
	}
	runGit(t, root, "remote", "add", "origin", "ssh://host.invalid/repo")
	runGit(t, root, "config", "core.sshCommand", ssh)
	m := NewManager(root, true)
	m.timeout = 3 * time.Second
	began := time.Now()
	has, err := m.HasBranch("T1")
	if err == nil || has {
		t.Errorf("HasBranch = %v, %v, want an error", has, err)
	}
	if took := time.Since(began); took > 20*time.Second {
		t.Errorf("HasBranch took %s", took)
	}
	env, err := os.ReadFile(seen) // #nosec G304 -- this test's own file
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(env), "GIT_TERMINAL_PROMPT=0") {
		t.Error("git's children can prompt on a terminal")
	}
	// A window the person set up to unlock a key stays theirs to use.
	if strings.Contains(string(env), "SSH_ASKPASS_REQUIRE=never") {
		t.Error("git's children cannot open the person's askpass window")
	}
}

// A hook that leaves a process behind, holding git's pipes, is not a failure
// of the git command that ran it.
func TestAHookThatLeavesAProcessBehind(t *testing.T) {
	root := newTestRepo(t)
	hook := filepath.Join(root, ".git", "hooks", "post-checkout")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nsleep 20 &\n"), 0o700); err != nil { // #nosec G306 -- a hook has to be executable
		t.Fatal(err)
	}
	wt, _, err := NewManager(root, false).Create("T1", "main")
	if err != nil || wt == "" {
		t.Fatalf("Create = %q, %v", wt, err)
	}
}
