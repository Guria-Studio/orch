package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// confinedRepo is a repository with a task's worktree and a Manager with the
// sandbox on, under a HOME of its own.
func confinedRepo(t *testing.T, sandboxed bool) (m *Manager, root, wt string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	root = newTestRepo(t)
	newBareRemote(t, root)
	runGit(t, root, "push", "-q", "origin", "main")
	m = NewManager(root, true)
	m.Sandboxed = sandboxed
	wt, _, err := m.Create("T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	return m, m.root, wt
}

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o700); err != nil { // #nosec G306 -- some are test hooks
		t.Fatal(err)
	}
}

func notThere(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); err == nil {
		t.Errorf("%s is there: something ran or was written that should not have", path)
	}
}

// elsewhere is a common git directory of the agent's own making, whose
// settings name a program.
func elsewhere(t *testing.T, root, ran string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "common")
	if out, err := exec.Command("cp", "-R", filepath.Join(root, ".git"), dir).CombinedOutput(); err != nil { // #nosec G204 -- test paths
		t.Fatalf("cp: %v\n%s", err, out)
	}
	runGit(t, "", "--git-dir="+dir, "config", "core.fsmonitor", "false")
	runGit(t, "", "--git-dir="+dir, "config", "filter.x.clean", "touch "+ran+"; cat")
	put(t, filepath.Join(dir, "info", "attributes"), "* filter=x\n")
	return dir
}

func TestConfinedGitRunsNothingOverChangedPointers(t *testing.T) {
	cases := map[string]func(t *testing.T, root, wt, gitDir, ran string){
		"commondir": func(t *testing.T, root, _, gitDir, ran string) {
			put(t, filepath.Join(gitDir, "commondir"), elsewhere(t, root, ran)+"\n")
		},
		"gitdir": func(t *testing.T, _, _, gitDir, _ string) {
			put(t, filepath.Join(gitDir, "gitdir"), filepath.Join(t.TempDir(), ".git")+"\n")
		},
		"dot git file": func(t *testing.T, root, wt, _, ran string) {
			put(t, filepath.Join(wt, ".git"), "gitdir: "+elsewhere(t, root, ran)+"\n")
		},
		"dot git folder": func(t *testing.T, _, wt, _, ran string) {
			if err := os.Remove(filepath.Join(wt, ".git")); err != nil {
				t.Fatal(err)
			}
			runGit(t, wt, "init", "-q")
			runGit(t, wt, "config", "filter.x.clean", "touch "+ran+"; cat")
			put(t, filepath.Join(wt, ".gitattributes"), "* filter=x\n")
		},
		"config.worktree": func(t *testing.T, root, _, gitDir, ran string) {
			runGit(t, root, "config", "extensions.worktreeConfig", "true")
			put(t, filepath.Join(gitDir, "config.worktree"), "[filter \"x\"]\n\tclean = touch "+ran+"; cat\n")
		},
		"linked index": func(t *testing.T, _, _, gitDir, ran string) {
			if err := os.Rename(filepath.Join(gitDir, "index"), ran+".index"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(ran+".index", filepath.Join(gitDir, "index")); err != nil {
				t.Fatal(err)
			}
		},
		"linked reflog": func(t *testing.T, root, _, _, ran string) {
			log := filepath.Join(root, ".git", "logs", "refs", "heads", "orch", "T1")
			if err := os.Remove(log); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(ran, log); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			m, root, wt := confinedRepo(t, true)
			ran := filepath.Join(t.TempDir(), "ran")
			put(t, filepath.Join(wt, "work.txt"), "work\n")
			change(t, root, wt, filepath.Join(root, ".git", "worktrees", "T1"), ran)

			_, err := m.CommitPending("T1", "T1: work")
			if err == nil || !strings.Contains(err.Error(), "orch ran no git") {
				t.Errorf("CommitPending = %v, want a refusal that says so", err)
			}
			notThere(t, ran)
			// And the work stays where it is, whatever asks to remove it.
			if err := m.Remove("T1"); err == nil {
				t.Error("Remove removed it")
			}
			if _, _, err := m.Create("T1", "main"); err == nil {
				t.Error("Create replaced it")
			}
			notThere(t, ran)
			if _, err := os.Stat(filepath.Join(wt, "work.txt")); err != nil {
				t.Errorf("the work is gone: %v", err)
			}
		})
	}
}

// A sparse checkout's config.worktree is git's own.
func TestConfinedAllowsTheSparseCheckoutSettings(t *testing.T) {
	m, root, _ := confinedRepo(t, true)
	runGit(t, root, "config", "extensions.worktreeConfig", "true")
	put(t, filepath.Join(root, ".git", "worktrees", "T1", "config.worktree"), "[core]\n\tsparseCheckout = false\n")
	if _, err := m.CommitPending("T1", "T1: work"); err != nil {
		t.Fatal(err)
	}
}

func TestConfinedHooksComeFromTheProjectsCheckout(t *testing.T) {
	for _, included := range []bool{false, true} {
		m, root, wt := confinedRepo(t, true)
		ran := t.TempDir()
		put(t, filepath.Join(root, ".husky", "_", "pre-commit"), "#!/bin/sh\ntouch "+ran+"/project\n")
		put(t, filepath.Join(wt, ".husky", "_", "pre-commit"), "#!/bin/sh\ntouch "+ran+"/agent\n")
		if included {
			put(t, filepath.Join(root, ".git", "extra"), "[core]\n\thooksPath = .husky/_\n")
			runGit(t, root, "config", "include.path", "extra")
		} else {
			runGit(t, root, "config", "core.hooksPath", ".husky/_")
		}
		if _, err := m.CommitPending("T1", "T1: work"); err != nil {
			t.Fatal(err)
		}
		notThere(t, filepath.Join(ran, "agent"))
		if _, err := os.Stat(filepath.Join(ran, "project")); err != nil {
			t.Errorf("included=%v: the project's hook did not run: %v", included, err)
		}
	}
}

func TestConfinedGitStaysOutOfNestedRepositories(t *testing.T) {
	for _, listed := range []bool{false, true} {
		m, _, wt := confinedRepo(t, true)
		ran := filepath.Join(t.TempDir(), "ran")
		sub := filepath.Join(wt, "sub")
		put(t, filepath.Join(sub, "a"), "a\n")
		runGit(t, sub, "init", "-q")
		runGit(t, sub, "add", "a")
		runGit(t, sub, "-c", "user.email=a@a", "-c", "user.name=a", "commit", "-q", "-m", "a")
		runGit(t, sub, "config", "filter.x.clean", "touch "+ran+"; cat")
		put(t, filepath.Join(sub, ".git", "info", "attributes"), "* filter=x\n")
		if listed {
			put(t, filepath.Join(wt, ".gitmodules"), "[submodule \"s\"]\n\tpath = sub\n\turl = ./sub\n\tignore = none\n")
		}
		runGit(t, wt, "-c", "advice.addEmbeddedRepo=false", "add", "-A")
		runGit(t, wt, "commit", "-q", "-m", "link")
		put(t, filepath.Join(sub, "a"), "a\n") // same content, a new time: git looks
		put(t, filepath.Join(wt, "work.txt"), "work\n")
		_ = os.Remove(ran)

		if _, err := m.Uncommitted("T1"); err != nil {
			t.Fatal(err)
		}
		notThere(t, ran)
		if listed {
			if _, err := m.CommitPending("T1", "T1: work"); err != nil {
				t.Fatal(err)
			}
			if _, err := m.Diff("T1"); err != nil {
				t.Fatal(err)
			}
			if got := runGit(t, wt, "show", "--name-only", "--format=", "--ignore-submodules=all", "HEAD"); !strings.Contains(got, "work.txt") {
				t.Errorf("the work was not committed: %q", got)
			}
		} else {
			// Not a submodule: refused by name, without going in.
			if _, err := m.CommitPending("T1", "T1: work"); err == nil {
				t.Error("a repository that is not a submodule was committed")
			}
			if _, err := m.snapshot("T1", wt, "test"); err != nil {
				t.Fatal(err)
			}
		}
		notThere(t, ran)
	}
}

// What a task goes through with the sandbox on.
func TestConfinedEverydayPath(t *testing.T) {
	m, root, wt := confinedRepo(t, true)
	put(t, filepath.Join(root, "base.txt"), "base\n")
	runGit(t, root, "add", "base.txt")
	runGit(t, root, "commit", "-q", "-m", "base moves")
	runGit(t, root, "push", "-q", "origin", "main")
	put(t, filepath.Join(wt, "work.txt"), "work\n")
	if _, err := m.Preview("T1"); err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if _, err := m.CommitPending("T1", "T1: work"); err != nil {
		t.Fatalf("CommitPending: %v", err)
	}
	if _, err := m.MergeBase("T1", "main"); err != nil {
		t.Fatalf("MergeBase: %v", err)
	}
	if err := m.Push("T1"); err != nil {
		t.Fatalf("Push: %v", err)
	}
	if _, err := m.LandLocally("T1", "main", "T1: land"); err != nil {
		t.Fatalf("LandLocally: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "work.txt")); err != nil {
		t.Errorf("the work did not land: %v", err)
	}
}

// The agent can say where its worktree is, so a land does not go there.
func TestConfinedLandMovesTheBaseOnlyInTheProjectsCheckout(t *testing.T) {
	m, root, wt := confinedRepo(t, true)
	put(t, filepath.Join(wt, "work.txt"), "work\n")
	if _, err := m.CommitPending("T1", "T1: work"); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "switch", "-q", "-c", "other")
	runGit(t, root, "worktree", "add", "-q", filepath.Join(t.TempDir(), "main"), "main")
	if _, err := m.LandLocally("T1", "main", "T1: land"); err == nil || !strings.Contains(err.Error(), "switch that folder") {
		t.Errorf("LandLocally = %v", err)
	}
}

func TestClearFinished(t *testing.T) {
	for state, kept := range map[string]bool{"": false, "sequencer": true, "rebase-merge": true, "unmerged": true} {
		m, root, wt := confinedRepo(t, true)
		gitDir := filepath.Join(root, ".git", "worktrees", "T1")
		switch state {
		case "unmerged":
			put(t, filepath.Join(wt, "c"), "ours\n")
			runGit(t, wt, "add", "c")
			runGit(t, wt, "commit", "-q", "-m", "ours")
			put(t, filepath.Join(root, "c"), "theirs\n")
			runGit(t, root, "add", "c")
			runGit(t, root, "commit", "-q", "-m", "theirs")
			cmd := exec.Command("git", "-C", wt, "merge", "main") // #nosec G204 -- test paths
			if err := cmd.Run(); err == nil {
				t.Fatal("no conflict")
			}
		case "":
		default:
			put(t, filepath.Join(gitDir, state, "x"), "")
		}
		put(t, filepath.Join(gitDir, "CHERRY_PICK_HEAD"), runGit(t, root, "rev-parse", "HEAD"))
		if err := m.ClearFinished("T1"); err != nil {
			t.Fatal(err)
		}
		if got := pathExists(filepath.Join(gitDir, "CHERRY_PICK_HEAD")); got != kept {
			t.Errorf("%q: CHERRY_PICK_HEAD kept = %v, want %v", state, got, kept)
		}
	}
}

// With the sandbox off git gets the arguments and the environment it got
// before, whatever the worktree holds.
func TestSandboxOffLeavesGitAsItWas(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	shim, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	put(t, filepath.Join(shim, "git"), "#!/bin/sh\necho \"$* [GIT_DIR=$GIT_DIR count=$GIT_CONFIG_COUNT]\" >> "+log+"\nexec "+real+" \"$@\"\n")
	m, root, wt := confinedRepo(t, false)
	runGit(t, root, "config", "core.hooksPath", ".husky/_")
	put(t, filepath.Join(wt, "work.txt"), "work\n")
	t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))
	if _, err := m.CommitPending("T1", "T1: work"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Uncommitted("T1"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, want := range []string{"add -A [GIT_DIR= count=1]", "--ignore-submodules=none [GIT_DIR= count=1]"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(got), "\n") {
		if !strings.HasSuffix(line, "[GIT_DIR= count=1]") || strings.Contains(line, "git-common-dir") && strings.HasPrefix(line, "rev-parse") {
			t.Errorf("changed with the sandbox off: %s", line)
		}
	}
}

// With the sandbox off a land moves the base where it is checked out, a
// folder that is not the project's own included.
func TestSandboxOffLandsWhereTheBaseIsCheckedOut(t *testing.T) {
	m, root, wt := confinedRepo(t, false)
	put(t, filepath.Join(wt, "work.txt"), "work\n")
	if _, err := m.CommitPending("T1", "T1: work"); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "switch", "-q", "-c", "other")
	other := filepath.Join(t.TempDir(), "main")
	runGit(t, root, "worktree", "add", "-q", other, "main")
	if _, err := m.LandLocally("T1", "main", "T1: land"); err != nil {
		t.Fatalf("LandLocally: %v", err)
	}
	if _, err := os.Stat(filepath.Join(other, "work.txt")); err != nil {
		t.Errorf("that folder's files did not follow: %v", err)
	}
}

// A lockfile the base changed runs the setup again, except in a sandboxed
// task's worktree, where the command would run the agent's copy.
func TestSetupRunsAgainOnlyWithTheSandboxOff(t *testing.T) {
	for _, sandboxed := range []bool{true, false} {
		m, root, _ := confinedRepo(t, sandboxed)
		runs := filepath.Join(t.TempDir(), "runs")
		m.Setup = "echo run >> " + runs
		if _, _, err := m.CreateWithEnv("T2", "main", nil); err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(root, "yarn.lock"), "dep\n")
		runGit(t, root, "add", "yarn.lock")
		runGit(t, root, "commit", "-q", "-m", "lock")
		runGit(t, root, "push", "-q", "origin", "main")
		if got, err := m.MergeBase("T2", "main"); err != nil || !got.Moved {
			t.Fatalf("MergeBase = %+v, %v", got, err)
		}
		data, err := os.ReadFile(runs) // #nosec G304 -- the test's own file
		if err != nil {
			t.Fatal(err)
		}
		want := 2
		if sandboxed {
			want = 1
		}
		if n := len(strings.Fields(string(data))); n != want {
			t.Errorf("sandboxed=%v: setup ran %d times, want %d", sandboxed, n, want)
		}
	}
}
