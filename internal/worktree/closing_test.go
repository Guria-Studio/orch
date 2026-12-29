package worktree

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/guard"
)

// markRepo makes dir a repository of its own with one tracked file changed,
// whose settings name a program that leaves mark behind.
func markRepo(t *testing.T, dir, mark string) {
	t.Helper()
	put(t, filepath.Join(dir, "f.txt"), "one\n")
	runGit(t, dir, "init", "-q")
	runGit(t, dir, "add", "f.txt")
	runGit(t, dir, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "-m", "x")
	runGit(t, dir, "config", "filter.x.clean", "touch "+mark+"; cat")
	put(t, filepath.Join(dir, ".git", "info", "attributes"), "* filter=x\n")
	put(t, filepath.Join(dir, "f.txt"), "two\n")
}

// A worktree's files say where it is, so with the sandbox on the preflight
// looks for uncommitted changes only in the project's own checkout.
func TestSandboxedDirtyCheckoutAsksOnlyTheProjectsFolder(t *testing.T) {
	_, root, wt := confinedRepo(t, true)
	mark := filepath.Join(t.TempDir(), "ran")
	runGit(t, root, "switch", "-q", "-c", "feature")
	dir := filepath.Join(wt, "deep")
	markRepo(t, dir, mark)
	own := filepath.Join(root, ".git", "worktrees", "T1")
	put(t, filepath.Join(own, "HEAD"), "ref: refs/heads/main\n")
	put(t, filepath.Join(own, "gitdir"), filepath.Join(dir, ".git")+"\n")
	if at := DirtyCheckout(context.Background(), root, "main", true); at != "" {
		t.Errorf("DirtyCheckout = %q", at)
	}
	notThere(t, mark)
}

// Git follows a link at .gitmodules, so one that is not a plain file stops
// orch's git; a missing one does not reopen the nested repository.
func TestConfinedNestedRepositoryWhateverGitmodulesIs(t *testing.T) {
	for _, how := range []string{"present", "deleted", "link"} {
		t.Run(how, func(t *testing.T) {
			m, _, wt := confinedRepo(t, true)
			mark := filepath.Join(t.TempDir(), "ran")
			markRepo(t, filepath.Join(wt, "sub"), mark)
			put(t, filepath.Join(wt, ".gitmodules"), "[submodule \"s\"]\n\tpath = sub\n\turl = ./x\n\tignore = none\n")
			runGit(t, wt, "-c", "advice.addEmbeddedRepo=false", "add", ".gitmodules", "sub")
			_ = os.Remove(mark)
			switch how {
			case "deleted":
				if err := os.Remove(filepath.Join(wt, ".gitmodules")); err != nil {
					t.Fatal(err)
				}
			case "link":
				if err := os.Rename(filepath.Join(wt, ".gitmodules"), filepath.Join(wt, "gm")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("gm", filepath.Join(wt, ".gitmodules")); err != nil {
					t.Fatal(err)
				}
			}
			put(t, filepath.Join(wt, "work.txt"), "w\n")
			err := m.ClearFinished("T1")
			if (err != nil) != (how == "link") {
				t.Errorf("ClearFinished = %v", err)
			}
			_, _ = m.CommitPending("T1", "m")
			_, _ = m.Uncommitted("T1")
			_, _ = m.Preview("T1")
			notThere(t, mark)
		})
	}
}

// The block message names a folder to delete only when that folder is this
// worktree's.
func TestConfinedBlockNamesOnlyItsOwnFolder(t *testing.T) {
	m, root, wt := confinedRepo(t, true)
	if _, _, err := m.Create("T2", "main"); err != nil {
		t.Fatal(err)
	}
	common := realPath(filepath.Join(root, ".git"))
	put(t, filepath.Join(wt, ".git"), "gitdir: "+filepath.Join(common, "worktrees", "T2")+"\n")
	err := m.ClearFinished("T1")
	if err == nil || strings.Contains(err.Error(), "delete "+filepath.Join(common, "worktrees", "T2")) ||
		!strings.Contains(err.Error(), "delete "+filepath.Join(common, "worktrees", "T1")) {
		t.Errorf("err = %v", err)
	}
	put(t, filepath.Join(common, "worktrees", "T1", "gitdir"), filepath.Join(t.TempDir(), ".git")+"\n")
	if err := m.ClearFinished("T1"); err == nil || strings.Contains(err.Error(), ", delete ") {
		t.Errorf("with no folder of its own: %v", err)
	}
}

// A pointer is a short file: a long one is not read to its end.
func TestConfinedPointerIsASmallFile(t *testing.T) {
	m, root, _ := confinedRepo(t, true)
	file := filepath.Join(root, ".git", "worktrees", "T1", "commondir")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	put(t, file, string(data)+strings.Repeat("\n", 1<<17))
	if err := m.ClearFinished("T1"); err == nil {
		t.Error("a pointer of 128 KiB was read")
	}
}

// With the sandbox on orch reads objects as stored, so what lands is what a
// person was shown, whatever replace refs the agent wrote.
func TestSandboxedLandTakesTheStoredObjects(t *testing.T) {
	t.Setenv("GIT_NO_REPLACE_OBJECTS", "")
	guard.Sandbox(true) // what `orch` does when it loads a sandboxed project
	t.Cleanup(func() { guard.Sandbox(false) })
	m, root, wt := confinedRepo(t, true)
	put(t, filepath.Join(wt, "work.txt"), "shown\n")
	if _, err := m.CommitPending("T1", "T1: work"); err != nil {
		t.Fatal(err)
	}
	real := strings.TrimSpace(runGit(t, wt, "rev-parse", "HEAD:work.txt"))
	put(t, filepath.Join(wt, "other"), "swapped\n")
	other := strings.TrimSpace(runGit(t, wt, "hash-object", "-w", "other"))
	if err := os.Remove(filepath.Join(wt, "other")); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "replace", real, other)
	if _, err := m.LandLocally("T1", "main", "T1: land"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, "work.txt"))
	if err != nil || string(got) != "shown\n" {
		t.Errorf("landed %q (%v)", got, err)
	}
}

// A submodule's new commit is not staged under the sandbox, and the task is
// told so instead of being left dirty without a word.
func TestSandboxedMovedSubmoduleIsSaid(t *testing.T) {
	m, _, wt := confinedRepo(t, true)
	sub := filepath.Join(wt, "lib")
	put(t, filepath.Join(sub, "a"), "a\n")
	runGit(t, sub, "init", "-q")
	runGit(t, sub, "add", "a")
	runGit(t, sub, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "-m", "a")
	put(t, filepath.Join(wt, ".gitmodules"), "[submodule \"lib\"]\n\tpath = lib\n\turl = ./x\n")
	runGit(t, wt, "-c", "advice.addEmbeddedRepo=false", "add", ".gitmodules", "lib")
	runGit(t, wt, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "-m", "sub")
	runGit(t, sub, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "moved")
	if _, err := m.CommitPending("T1", "m"); err == nil || !strings.Contains(err.Error(), "`git add`") || !strings.Contains(err.Error(), "`git submodule update`") {
		t.Errorf("CommitPending = %v", err)
	}
	// The agent can record it itself.
	runGit(t, wt, "add", "lib")
	if ok, err := m.CommitPending("T1", "m"); err != nil || !ok {
		t.Errorf("once staged: %v %v", ok, err)
	}
}

// Only a submodule's entry blocks: a file written again while orch commits is
// left unstaged, and what was staged is committed.
func TestSandboxedFileLeftUnstagedDoesNotBlock(t *testing.T) {
	m, _, wt := confinedRepo(t, true)
	work := filepath.Join(wt, "work.txt")
	put(t, work, "one\n")
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	shim := t.TempDir()
	script := "#!/bin/sh\ncase \"$*\" in *diff*--raw*) echo more >> " + work + ";; esac\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(shim, "git"), []byte(script), 0o700); err != nil { // #nosec G306 -- a test's script
		t.Fatal(err)
	}
	t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))
	ok, err := m.CommitPending("T1", "m")
	if err != nil || !ok {
		t.Fatalf("CommitPending = %v %v", ok, err)
	}
	if left := runGit(t, wt, "status", "--porcelain", "work.txt"); !strings.Contains(left, "work.txt") {
		t.Errorf("nothing was left unstaged: %q", left)
	}
}

// Marked's diff says on its command line not to look inside a submodule.
func TestSandboxedMarkedStaysOutOfSubmodules(t *testing.T) {
	m, _, _ := confinedRepo(t, true)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	shim, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	script := "#!/bin/sh\necho \"$*\" >> " + log + "\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(shim, "git"), []byte(script), 0o700); err != nil { // #nosec G306 -- a test's script
		t.Fatal(err)
	}
	t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))
	if _, err := m.Marked("T1", "main"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(log) // #nosec G304 -- the test's own log
	if err != nil || !strings.Contains(string(got), "--diff-filter=d --ignore-submodules=dirty") {
		t.Errorf("git ran: %s (%v)", got, err)
	}
}
