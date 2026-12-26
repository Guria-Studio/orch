package project_test

import (
	"context"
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

// runAdvice runs the indented git commands of a refusal, as a person would.
func runAdvice(t *testing.T, root string, err error) {
	t.Helper()
	n := 0
	for _, line := range strings.Split(err.Error(), "\n") {
		cmd, ok := strings.CutPrefix(line, "    ")
		if !ok || !strings.HasPrefix(cmd, "git ") {
			continue
		}
		n++
		// #nosec G204 -- the command under test, on the test repo.
		sh := exec.Command("sh", "-c", cmd)
		sh.Dir = root
		sh.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.test",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.test", "GIT_EDITOR=true")
		if out, runErr := sh.CombinedOutput(); runErr != nil {
			t.Fatalf("the advised %q failed: %v\n%s", cmd, runErr, out)
		}
	}
	if n == 0 {
		t.Fatalf("no command to run in %q", err)
	}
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
// wants anyway, commands that merge it.
func TestAcceptGuardRefusalGivesAWayOut(t *testing.T) {
	steer, root := localSteer(t, "flag.go")
	m := worktree.NewManager(root, false)
	writeIn(t, m.WorktreePath("T-1"), ".env", "A=1\n")
	_, err := steer.Accept(context.Background(), "T-1")
	if err == nil {
		t.Fatal("Accept merged a .env")
	}
	for _, w := range []string{"rotate", "guard.*", "orch task set --id T-1 --status done"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error lacks %q: %v", w, err)
		}
	}
	runAdvice(t, root, err)
	gitOut(t, root, "cat-file", "-e", "main:.env")
	gitOut(t, root, "cat-file", "-e", "main:flag.go")
	if m.Exists("T-1") || gitOut(t, root, "branch", "--list", "orch/T-1") != "" {
		t.Error("the advised commands left the task's worktree or branch")
	}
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
	t.Run("diverged", func(t *testing.T) {
		steer, fake, root, wt := forgeSteer(t)
		fake.head = rewritten(t, root, func(o string) {
			gitOut(t, o, "commit", "-q", "--amend", "-m", "reworded")
			commitIn(t, o, "theirs.go")
		})
		remote := filepath.Join(t.TempDir(), "remote.git")
		gitOut(t, root, "init", "-q", "--bare", remote)
		gitOut(t, root, "remote", "add", "origin", remote)
		gitOut(t, root, "push", "-q", "origin", fake.head+":refs/heads/orch/T-1")
		commitIn(t, wt, "mine.go")
		_, err := steer.Accept(context.Background(), "T-1")
		if err == nil || !strings.Contains(err.Error(), "diverged") || !strings.Contains(err.Error(), "1 commit(s)") ||
			strings.Contains(err.Error(), "--force") {
			t.Fatalf("Accept = %v, want the diverged refusal, with no force", err)
		}
		// The first way, to send them: replay and push.
		send, _, _ := strings.Cut(err.Error(), "To drop them")
		runAdvice(t, root, errString(send))
		gitOut(t, remote, "cat-file", "-e", "orch/T-1:mine.go")
		gitOut(t, remote, "cat-file", "-e", "orch/T-1:theirs.go")
	})
	t.Run("diverged, dropped", func(t *testing.T) {
		steer, fake, root, wt := forgeSteer(t)
		fake.head = rewritten(t, root, func(o string) { commitIn(t, o, "theirs.go") })
		commitIn(t, wt, "mine.go")
		_, err := steer.Accept(context.Background(), "T-1")
		if err == nil {
			t.Fatal("Accept merged over a diverged branch")
		}
		_, drop, _ := strings.Cut(err.Error(), "To drop them")
		runAdvice(t, root, errString(drop))
		if _, err := steer.Accept(context.Background(), "T-1"); err != nil {
			t.Fatalf("Accept after dropping them: %v", err)
		}
		gitOut(t, root, "cat-file", "-e", "orch-left/T-1:mine.go")
	})
}

type errString string

func (e errString) Error() string { return string(e) }

// TestAcceptAMergedPRWithCommitsLeftOut: the advice ends with the task done.
func TestAcceptAMergedPRWithCommitsLeftOut(t *testing.T) {
	ctx := context.Background()
	steer, fake, root, wt := forgeSteer(t)
	commitIn(t, wt, "mine.go")
	fake.state = vcs.PRMerged
	_, err := steer.Accept(ctx, "T-1")
	if err == nil {
		t.Fatal("Accept marked done with commits left out")
	}
	runAdvice(t, root, err)
	if _, err := steer.Accept(ctx, "T-1"); err != nil {
		t.Fatalf("Accept after the advice: %v", err)
	}
	if taskRow(t, steer.Backend).Status != model.StatusDone {
		t.Error("the task is not done")
	}
	gitOut(t, root, "cat-file", "-e", "orch-left/T-1:mine.go")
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
