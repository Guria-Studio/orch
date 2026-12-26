package project_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/vcs"
	"github.com/Guria-Studio/orch/internal/worktree"
)

func liveDispatch(t *testing.T, b state.Backend) {
	t.Helper()
	ctx := context.Background()
	if err := b.StartRun(ctx, "r", "auto"); err != nil {
		t.Fatal(err)
	}
	if err := b.RecordDispatch(ctx, state.Dispatch{TaskID: "T-1", RunID: "r", PID: os.Getpid(), Backend: "claude",
		StartedAt: state.FormatTS(time.Now())}); err != nil {
		t.Fatal(err)
	}
}

func hook(t *testing.T, root, name, script string) {
	t.Helper()
	// #nosec G306 -- a git hook of the test repo has to be executable.
	if err := os.WriteFile(filepath.Join(root, ".git", "hooks", name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
}

// advised returns the command sequences a refusal prints: each indented run of
// lines that starts with a command and goes on while a line ends in &&.
func advised(err error) []string {
	var blocks []string
	open := false
	for _, line := range strings.Split(err.Error(), "\n") {
		cmd, indented := strings.CutPrefix(line, "    ")
		switch {
		case open && indented:
			blocks[len(blocks)-1] += "\n" + cmd
		case indented && (strings.HasPrefix(cmd, "git ") || strings.HasPrefix(cmd, "rm ")):
			blocks = append(blocks, cmd)
		default:
			open = false
			continue
		}
		open = strings.HasSuffix(cmd, "&&")
	}
	return blocks
}

// paste runs one printed sequence as a person pasting it would, from a folder
// that is not the project's. orch is a stand-in that notes its arguments.
func paste(t *testing.T, block string) (string, error) {
	t.Helper()
	log := filepath.Join(t.TempDir(), "orch.log")
	// #nosec G204 -- the command under test, on the test repo.
	sh := exec.Command("sh", "-c", `orch() { echo "$*" >> "$ORCHLOG"; }`+"\n"+block)
	sh.Dir = t.TempDir()
	sh.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.test",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.test", "GIT_EDITOR=true", "ORCHLOG="+log)
	out, err := sh.CombinedOutput()
	ran, _ := os.ReadFile(log) // #nosec G304 -- this test's own file
	if err != nil {
		return string(ran), fmt.Errorf("%w\n%s", err, out)
	}
	return string(ran), nil
}

// block is the n-th sequence of a refusal.
func block(t *testing.T, err error, n int) string {
	t.Helper()
	if err == nil || len(advised(err)) <= n {
		t.Fatalf("no sequence %d in %v", n, err)
	}
	return advised(err)[n]
}

// spaced makes the test's repository live under a path with a space.
func spaced(t *testing.T) {
	t.Helper()
	dir, err := os.MkdirTemp("", "my projects ")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("TMPDIR", dir)
}

// TestAcceptLocallyRefusesALiveAgent: a task that blocked itself can still
// have its agent at work.
func TestAcceptLocallyRefusesALiveAgent(t *testing.T) {
	steer, root := localSteer(t, "flag.go")
	liveDispatch(t, steer.Backend)
	main := gitOut(t, root, "rev-parse", "main")
	_, err := steer.Accept(context.Background(), "T-1")
	if err == nil || !strings.Contains(err.Error(), "running") {
		t.Fatalf("Accept = %v, want the running refusal", err)
	}
	if gitOut(t, root, "rev-parse", "main") != main || !worktree.NewManager(root, false).Exists("T-1") {
		t.Error("a refused Accept moved main or dropped the worktree")
	}
}

// TestAcceptLocallyGuardsWhatAHookCommits: the guard reads the commit that is
// merged, not what it expected the commit to be.
func TestAcceptLocallyGuardsWhatAHookCommits(t *testing.T) {
	steer, root := localSteer(t, "flag.go")
	hook(t, root, "pre-commit", "echo "+fakeKey+" > key.txt; git add key.txt")
	main := gitOut(t, root, "rev-parse", "main")
	_, err := steer.Accept(context.Background(), "T-1")
	if err == nil || !strings.Contains(err.Error(), "key.txt") || !strings.Contains(err.Error(), "nothing was merged") {
		t.Fatalf("Accept = %v, want the guard on the hook's commit", err)
	}
	if strings.Contains(err.Error(), fakeKey) || gitOut(t, root, "rev-parse", "main") != main {
		t.Error("the secret was shown or merged")
	}
}

// TestAcceptLocallyKeepsWhatCameAfterTheCheck: what appears in the worktree
// after the commit is not thrown away with it.
func TestAcceptLocallyKeepsWhatCameAfterTheCheck(t *testing.T) {
	steer, root := localSteer(t, "flag.go")
	hook(t, root, "post-commit", "echo late > late.txt")
	msg, err := steer.Accept(context.Background(), "T-1")
	if err != nil || !strings.Contains(msg, "kept") {
		t.Fatalf("Accept = %q, %v; want merged, saying the worktree is kept", msg, err)
	}
	m := worktree.NewManager(root, false)
	if _, err := os.Stat(filepath.Join(m.WorktreePath("T-1"), "late.txt")); err != nil {
		t.Errorf("the later file is gone: %v", err)
	}
}

// TestAcceptGuardRefusalGivesAWayOut: rotate a secret; for work a person
// wants anyway, commands that merge it, and delete nothing until it is merged.
func TestAcceptGuardRefusalGivesAWayOut(t *testing.T) {
	setup := func(t *testing.T) (root, wt string, err error) {
		spaced(t)
		steer, root := localSteer(t, "flag.go")
		m := worktree.NewManager(root, false)
		wt = m.WorktreePath("T-1")
		steer.Guard.ProtectedPaths = []string{"locked.txt"}
		writeIn(t, wt, "locked.txt", "A=1\n")
		writeIn(t, wt, worktree.FeedbackFile, "CI logs\n")
		_, err = steer.Accept(context.Background(), "T-1")
		if err == nil {
			t.Fatal("Accept merged a .env")
		}
		for _, w := range []string{"guard.*", "orch task set --id T-1 --status done"} {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("error lacks %q: %v", w, err)
			}
		}
		if strings.Contains(err.Error(), "--force") {
			t.Errorf("the advice forces: %v", err)
		}
		return root, wt, err
	}
	t.Run("it works, and twice does no harm", func(t *testing.T) {
		root, wt, refusal := setup(t)
		ran, err := paste(t, block(t, refusal, 0))
		if err != nil || !strings.Contains(ran, "task set --id T-1 --status done --project-root "+root) {
			t.Fatalf("orch ran %q, %v", ran, err)
		}
		gitOut(t, root, "cat-file", "-e", "main:locked.txt")
		gitOut(t, root, "cat-file", "-e", "main:flag.go")
		if files := gitOut(t, root, "ls-tree", "--name-only", "main"); strings.Contains(files, worktree.FeedbackFile) {
			t.Error("the CI logs were committed")
		}
		if _, err := os.Stat(wt); err == nil || gitOut(t, root, "branch", "--list", "orch/T-1") != "" {
			t.Error("the advised commands left the task's worktree or branch")
		}
		head := gitOut(t, root, "rev-parse", "main")
		if ran, err := paste(t, block(t, refusal, 0)); err == nil || ran != "" || gitOut(t, root, "rev-parse", "main") != head {
			t.Errorf("the second time: orch ran %q, %v", ran, err)
		}
	})
	t.Run("a conflict stops it", func(t *testing.T) {
		root, wt, refusal := setup(t)
		writeIn(t, root, "flag.go", "other\n")
		gitOut(t, root, "add", "flag.go")
		gitOut(t, root, "commit", "-q", "-m", "other")
		ran, err := paste(t, block(t, refusal, 0))
		if err == nil || ran != "" {
			t.Fatalf("orch ran %q, %v; want the sequence to stop at the merge", ran, err)
		}
		if _, err := os.Stat(wt); err != nil || gitOut(t, root, "branch", "--list", "orch/T-1") == "" {
			t.Fatal("the worktree or the branch is gone")
		}
		gitOut(t, root, "cat-file", "-e", "orch/T-1:locked.txt")
	})
}

func commitIn(t *testing.T, wt, file string) {
	t.Helper()
	writeIn(t, wt, file, file+"\n")
	gitOut(t, wt, "add", "-A")
	gitOut(t, wt, "commit", "-q", "-m", file)
}

// rewritten makes the PR's head an amended copy of the pushed commit, as a
// person's amend and force push leave it.
func rewritten(t *testing.T, root string, change func(wt string)) string {
	t.Helper()
	other := filepath.Join(t.TempDir(), "other")
	gitOut(t, root, "worktree", "add", "-q", "--detach", other, "orch/T-1")
	change(other)
	head := gitOut(t, other, "rev-parse", "HEAD")
	gitOut(t, root, "worktree", "remove", "--force", other)
	return head
}

func TestAcceptARewrittenPRBranch(t *testing.T) {
	t.Run("only the message changed", func(t *testing.T) {
		steer, fake, root, _ := forgeSteer(t)
		fake.head = rewritten(t, root, func(wt string) { gitOut(t, wt, "commit", "-q", "--amend", "-m", "reworded") })
		if _, err := steer.Accept(context.Background(), "T-1"); err != nil || len(fake.merged) != 1 {
			t.Fatalf("Accept = %v, merges %v; want it merged", err, fake.merged)
		}
		if len(fake.shas) != 1 || fake.shas[0] != fake.head {
			t.Errorf("merged head %v, want the one that was checked", fake.shas)
		}
	})
	diverged := func(t *testing.T, theirs, mine string) (steer project.Steer, root, wt, remote string, err error) {
		spaced(t)
		steer, fake, root, wt := forgeSteer(t)
		fake.head = rewritten(t, root, func(o string) {
			gitOut(t, o, "commit", "-q", "--amend", "-m", "reworded")
			commitIn(t, o, theirs)
		})
		remote = filepath.Join(t.TempDir(), "remote.git")
		gitOut(t, root, "init", "-q", "--bare", remote)
		gitOut(t, root, "remote", "add", "origin", remote)
		gitOut(t, root, "push", "-q", "origin", fake.head+":refs/heads/orch/T-1")
		writeIn(t, wt, mine, "mine\n")
		gitOut(t, wt, "add", "-A")
		gitOut(t, wt, "commit", "-q", "-m", "mine")
		_, err = steer.Accept(context.Background(), "T-1")
		if err == nil || !strings.Contains(err.Error(), "diverged") || strings.Contains(err.Error(), "--force") {
			t.Fatalf("Accept = %v, want the diverged refusal, with no force", err)
		}
		return steer, root, wt, remote, err
	}
	t.Run("diverged, sent", func(t *testing.T) {
		_, _, wt, remote, refusal := diverged(t, "theirs.go", "mine.go")
		gitOut(t, wt, "switch", "-q", "-c", "elsewhere")
		for range 2 {
			if _, err := paste(t, block(t, refusal, 0)); err != nil {
				t.Fatal(err)
			}
		}
		gitOut(t, remote, "cat-file", "-e", "orch/T-1:mine.go")
		gitOut(t, remote, "cat-file", "-e", "orch/T-1:theirs.go")
	})
	t.Run("diverged, a conflict stops the send", func(t *testing.T) {
		_, _, _, remote, refusal := diverged(t, "same.go", "same.go")
		before := gitOut(t, remote, "rev-parse", "orch/T-1")
		if _, err := paste(t, block(t, refusal, 0)); err == nil {
			t.Fatal("a conflicting replay succeeded")
		}
		if gitOut(t, remote, "rev-parse", "orch/T-1") != before {
			t.Error("it pushed after the replay failed")
		}
	})
	t.Run("diverged, dropped, and the advice pasted again", func(t *testing.T) {
		steer, root, wt, _, refusal := diverged(t, "theirs.go", "mine.go")
		gitOut(t, wt, "switch", "-q", "-c", "elsewhere")
		if _, err := paste(t, block(t, refusal, 1)); err != nil {
			t.Fatal(err)
		}
		kept := gitOut(t, root, "branch", "--list", "--format=%(refname:short)", "orch-left/*")
		gitOut(t, root, "cat-file", "-e", kept+":mine.go")
		if _, err := steer.Accept(context.Background(), "T-1"); err != nil {
			t.Fatalf("Accept after dropping them: %v", err)
		}
		commitIn(t, wt, "newer.go")
		if _, err := paste(t, block(t, refusal, 1)); err == nil {
			t.Error("the second paste succeeded")
		}
		gitOut(t, root, "cat-file", "-e", "orch/T-1:newer.go")
	})
}

// TestAcceptDivergedWithAGuardFinding: one way out, whose push is accepted.
func TestAcceptDivergedWithAGuardFinding(t *testing.T) {
	steer, fake, root, wt := forgeSteer(t)
	fake.head = rewritten(t, root, func(o string) { commitIn(t, o, "theirs.go") })
	remote := filepath.Join(t.TempDir(), "remote.git")
	gitOut(t, root, "init", "-q", "--bare", remote)
	gitOut(t, root, "remote", "add", "origin", remote)
	gitOut(t, root, "push", "-q", "origin", fake.head+":refs/heads/orch/T-1")
	steer.Guard.ProtectedPaths = []string{"locked.txt"}
	commitIn(t, wt, "locked.txt")
	_, err := steer.Accept(context.Background(), "T-1")
	if err == nil || !strings.Contains(err.Error(), "locked.txt") || !strings.Contains(err.Error(), "rotate") {
		t.Fatalf("Accept = %v, want the guard's refusal", err)
	}
	if _, err := paste(t, block(t, err, 0)); err != nil {
		t.Fatal(err)
	}
	gitOut(t, remote, "cat-file", "-e", "orch/T-1:locked.txt")
}

// TestAcceptTheSameContent: a head with the branch's very content, squashed or
// rebased over a merge, leaves nothing out.
func TestAcceptTheSameContent(t *testing.T) {
	steer, fake, root, wt := forgeSteer(t)
	commitIn(t, wt, "two.go")
	fake.head = gitOut(t, root, "commit-tree", "orch/T-1^{tree}", "-p", "main", "-m", "squashed")
	if _, err := steer.Accept(context.Background(), "T-1"); err != nil || len(fake.merged) != 1 {
		t.Fatalf("Accept = %v, merges %v; want it merged", err, fake.merged)
	}
}

// TestAcceptAMergedPRWithCommitsLeftOut: the advice ends with the task done.
func TestAcceptAMergedPRWithCommitsLeftOut(t *testing.T) {
	ctx := context.Background()
	spaced(t)
	steer, fake, root, wt := forgeSteer(t)
	commitIn(t, wt, "mine.go")
	fake.state = vcs.PRMerged
	_, refusal := steer.Accept(ctx, "T-1")
	if _, err := paste(t, block(t, refusal, 0)); err != nil {
		t.Fatal(err)
	}
	commitsAside := gitOut(t, root, "branch", "--list", "--format=%(refname:short)", "orch-left/*")
	gitOut(t, root, "cat-file", "-e", commitsAside+":mine.go")
	if _, err := paste(t, block(t, refusal, 0)); err == nil {
		t.Error("the second paste succeeded")
	}
	if _, err := steer.Accept(ctx, "T-1"); err != nil {
		t.Fatalf("Accept after the advice: %v", err)
	}
	if taskRow(t, steer.Backend).Status != model.StatusDone {
		t.Error("the task is not done")
	}
}

// TestAcceptWarnsOfUncommittedWork: with a forge it merges, and says so.
func TestAcceptWarnsOfUncommittedWork(t *testing.T) {
	steer, _, _, wt := forgeSteer(t)
	writeIn(t, wt, "half.go", "x\n")
	msg, err := steer.Accept(context.Background(), "T-1")
	if err != nil || !strings.Contains(msg, "uncommitted") || !strings.Contains(msg, wt) {
		t.Fatalf("Accept = %q, %v; want merged, warning of the uncommitted work", msg, err)
	}
}

// TestAcceptAReopenedTask: the note of an earlier merge does not keep a
// reopened task unfinished.
func TestAcceptAReopenedTask(t *testing.T) {
	ctx := context.Background()
	steer, _, _, _ := forgeSteer(t)
	url := taskRow(t, steer.Backend).PRURL
	if _, err := steer.Accept(ctx, "T-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := steer.Move(ctx, "T-1", model.StatusBlocked, "again"); err != nil {
		t.Fatal(err)
	}
	if err := steer.Backend.SetTaskPR(ctx, "T-1", url); err != nil {
		t.Fatal(err)
	}
	if _, err := steer.Accept(ctx, "T-1"); err != nil {
		t.Fatal(err)
	}
	if got := taskRow(t, steer.Backend); got.Status != model.StatusDone {
		t.Errorf("status = %s, want done", got.Status)
	}
	if n := eventCount(t, steer.Backend, project.EventPRMerged); n < 1 {
		t.Errorf("pr_merged events = %d", n)
	}
}

// TestAcceptNeverPrintsAPushForASecret: a pasted push publishes it.
func TestAcceptNeverPrintsAPushForASecret(t *testing.T) {
	steer, _, _, wt := forgeSteer(t)
	writeIn(t, wt, "key.txt", fakeKey+"\n")
	gitOut(t, wt, "add", "-A")
	gitOut(t, wt, "commit", "-q", "-m", "key")
	_, err := steer.Accept(context.Background(), "T-1")
	if err == nil || !strings.Contains(err.Error(), "rotate") || strings.Contains(err.Error(), "push origin") ||
		strings.Contains(err.Error(), fakeKey) {
		t.Fatalf("Accept = %v, want the refusal with no push", err)
	}
}

// TestAcceptSendsAMergeOfTheBase: sending a diverged branch keeps its merge
// commits and what they hold, and uncommitted work stays where it is.
func TestAcceptSendsAMergeOfTheBase(t *testing.T) {
	steer, fake, root, wt := forgeSteer(t)
	fake.head = rewritten(t, root, func(o string) { commitIn(t, o, "theirs.go") })
	remote := filepath.Join(t.TempDir(), "remote.git")
	gitOut(t, root, "init", "-q", "--bare", remote)
	gitOut(t, root, "remote", "add", "origin", remote)
	gitOut(t, root, "push", "-q", "origin", fake.head+":refs/heads/orch/T-1")
	commitIn(t, root, "base.go")
	gitOut(t, wt, "merge", "-q", "--no-commit", "--no-ff", "main")
	writeIn(t, wt, "inmerge.go", "kept\n")
	gitOut(t, wt, "add", "-A")
	gitOut(t, wt, "commit", "-q", "-m", "merge main")
	writeIn(t, wt, "draft.go", "not committed\n")

	_, err := steer.Accept(context.Background(), "T-1")
	if _, pasteErr := paste(t, block(t, err, 0)); pasteErr != nil {
		t.Fatal(pasteErr)
	}
	gitOut(t, remote, "cat-file", "-e", "orch/T-1:inmerge.go")
	gitOut(t, remote, "cat-file", "-e", "orch/T-1:theirs.go")
	if _, err := os.Stat(filepath.Join(wt, "draft.go")); err != nil {
		t.Errorf("the uncommitted work is gone: %v", err)
	}
	fake.head = gitOut(t, remote, "rev-parse", "orch/T-1")
	if _, err := steer.Accept(context.Background(), "T-1"); err != nil || len(fake.merged) != 1 {
		t.Fatalf("Accept = %v, merges %v; want it merged", err, fake.merged)
	}
}

// TestAcceptNeverPrintsAMergeForASecret: pasted, it puts the secret on main.
func TestAcceptNeverPrintsAMergeForASecret(t *testing.T) {
	for name, c := range map[string]struct{ secret, protected bool }{
		"a secret":                     {secret: true},
		"a secret and a protected one": {secret: true, protected: true},
		"a protected file":             {protected: true},
	} {
		t.Run(name, func(t *testing.T) {
			steer, root := localSteer(t, "flag.go")
			steer.Guard.ProtectedPaths = []string{"locked.txt"}
			wt := worktree.NewManager(root, false).WorktreePath("T-1")
			if c.secret {
				writeIn(t, wt, "key.txt", fakeKey+"\n")
			}
			if c.protected {
				writeIn(t, wt, "locked.txt", "x\n")
			}
			_, err := steer.Accept(context.Background(), "T-1")
			if err == nil || strings.Contains(err.Error(), fakeKey) {
				t.Fatalf("Accept = %v", err)
			}
			msg := err.Error()
			if got := len(advised(err)) > 0; got == c.secret {
				t.Errorf("commands printed = %v: %s", got, msg)
			}
			if got := strings.Contains(msg, "rotate"); got != c.secret {
				t.Errorf("says to rotate = %v: %s", got, msg)
			}
			if got := strings.Contains(msg, "change guard.*"); got == c.secret {
				t.Errorf("offers to change guard.* = %v: %s", got, msg)
			}
		})
	}
}
