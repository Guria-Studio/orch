package engine

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// A commit a person pushed to the PR while the attempt ran stays on it: with
// line comments pending the push is a plain fast-forward, or nothing.
func TestLineCommentsDoNotPushOverAPerson(t *testing.T) {
	f, v := commented(t)
	other := filepath.Join(t.TempDir(), "person")
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "printf 'more\\n' > second.txt\n"+
		"git clone -q -b orch/C-1 '"+f.remote+"' '"+other+"' && cd '"+other+"' && echo p > person.txt && git add -A && "+
		"git -c user.name=p -c user.email=p@t.test commit -qm person && git push -q origin orch/C-1\n")

	runPR(t, f, v, config.Guard{})

	row, review := reviewOf(t, f)
	if files, _ := remoteBranchFiles(t, f.remote, "orch/C-1"); !strings.Contains(files, "person.txt") {
		t.Errorf("the person's commit left the PR: %s", files)
	}
	if row.Status != model.StatusBlocked || !review.Pending {
		t.Errorf("status = %s, pending = %v; want blocked with the comments waiting", row.Status, review.Pending)
	}
}

// With --no-push nothing reaches the PR, so the comments still wait and
// nothing may merge what it has.
func TestLineCommentsWithNoPushStayPending(t *testing.T) {
	f, v := commented(t)
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "printf 'more\\n' > second.txt\n")

	runPR(t, f, v, config.Guard{}, func(s *Scheduler) {
		s.Worktree = NewWorktreeManager(worktree.NewManager(f.s.Opts.Cwd, false))
	})

	row, review := reviewOf(t, f)
	if !review.Pending || row.CIStatus != "" || row.Status != model.StatusBlocked || len(v.merged) != 0 {
		t.Errorf("status = %s, ci = %q, pending = %v, merged = %v", row.Status, row.CIStatus, review.Pending, v.merged)
	}
}

// Work set aside over a secret is not gone on over: the next attempt starts
// from the last pushed tip, with the comments pending or not.
func TestASetAsideAttemptIsNotGoneOnOver(t *testing.T) {
	f, v := commented(t)
	mark, seen := filepath.Join(f.fakeDir, "cut"), filepath.Join(f.fakeDir, "seen")
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "if [ -e '"+mark+"' ]; then ls > '"+seen+"'; printf 'more\\n' > second.txt; else touch '"+mark+"'; "+
		"printf 'AKIA"+strings.Repeat("Q", 16)+"\\n' > key.txt; while true; do echo tick; sleep 0.05; done; fi\n")

	runPR(t, f, v, config.Guard{Secrets: "block"}, func(s *Scheduler) { s.Opts.TimeoutMultiplier = 3.0 / 3600 })

	saw, err := os.ReadFile(seen)
	if err != nil {
		t.Fatalf("no second attempt: %v", err)
	}
	if strings.Contains(string(saw), "key.txt") {
		t.Errorf("the second attempt saw %q", saw)
	}
	if files, _ := remoteBranchFiles(t, f.remote, "orch/C-1"); !strings.Contains(files, "second.txt") || strings.Contains(files, "key.txt") {
		t.Errorf("published: %s", files)
	}
	out, _ := exec.Command("git", "-C", f.s.Opts.Cwd, "log", "--all", "--format=%D", "--diff-filter=A", "--", "key.txt").Output() // #nosec G204
	if !strings.Contains(string(out), "salvage") {
		t.Errorf("the set-aside work is not on a salvage branch: %q", out)
	}
}

// commitByHand puts one commit on orch/C-1 here, unpushed, as a person would.
func commitByHand(t *testing.T, f *crashFixture, file, content string) {
	t.Helper()
	root := f.s.Opts.Cwd
	wt := filepath.Join(t.TempDir(), "by-hand")
	gitRun(t, root, "worktree", "add", "-q", wt, "orch/C-1")
	write(t, filepath.Join(wt, file), content)
	gitRun(t, wt, "add", "-A")
	gitRun(t, wt, "commit", "-q", "-m", "by hand: "+file)
	gitRun(t, root, "worktree", "remove", wt)
}

// A person's commit that is not pushed yet survives a set-aside attempt: the
// branch goes back to what was handed out, not to what origin has.
func TestASetAsideAttemptKeepsAnUnpushedCommit(t *testing.T) {
	f, v := commented(t)
	commitByHand(t, f, "person.txt", "p\n")
	mark := filepath.Join(f.fakeDir, "cut")
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "if [ -e '"+mark+"' ]; then printf 'more\\n' > second.txt; else touch '"+mark+"'; "+
		"printf 'AKIA"+strings.Repeat("Q", 16)+"\\n' > key.txt; while true; do echo tick; sleep 0.05; done; fi\n")

	runPR(t, f, v, config.Guard{Secrets: "block"}, func(s *Scheduler) { s.Opts.TimeoutMultiplier = 3.0 / 3600 })

	files, _ := remoteBranchFiles(t, f.remote, "orch/C-1")
	if !strings.Contains(files, "person.txt") || !strings.Contains(files, "second.txt") || strings.Contains(files, "key.txt") {
		t.Errorf("published: %s", files)
	}
	row, _ := reviewOf(t, f)
	if notes := fmt.Sprintf("%s", row.Comments); !strings.Contains(notes, "-aside") {
		t.Errorf("no note names the branch the work is on: %s", notes)
	}
}

// The block over a secret names the way out: with the commit rewritten and the
// task unblocked, the work is published.
func TestRewritingTheCommitWithTheSecretPublishes(t *testing.T) {
	f, v := commented(t)
	commitByHand(t, f, "key.txt", "AKIA"+strings.Repeat("Q", 16)+"\n")
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "printf 'more\\n' >> second.txt\n")
	g := config.Guard{Secrets: "block"}
	runPR(t, f, v, g)
	if row, _ := reviewOf(t, f); row.Status != model.StatusBlocked {
		t.Fatalf("setup: status = %s", row.Status)
	}
	root := f.s.Opts.Cwd
	wt := filepath.Join(t.TempDir(), "rewrite")
	gitRun(t, root, "worktree", "add", "-q", wt, "orch/C-1")
	gitRun(t, wt, "rebase", "-q", "--onto", "HEAD~2", "HEAD~1") // drop the commit with the key
	gitRun(t, root, "worktree", "remove", wt)
	if err := f.db.Transition(context.Background(), "C-1", model.StatusTodo, state.Note{KeepPR: true}); err != nil {
		t.Fatal(err)
	}
	f.runID = "run-after-rewrite"

	runPR(t, f, v, g)

	files, _ := remoteBranchFiles(t, f.remote, "orch/C-1")
	row, review := reviewOf(t, f)
	if !strings.Contains(files, "second.txt") || strings.Contains(files, "key.txt") || review.Pending {
		t.Errorf("status = %s, pending = %v, published: %s", row.Status, review.Pending, files)
	}
}

// What a refused push says: there is a PR, and it was the agent that rewrote
// what was published when nobody else pushed.
func TestARefusedPushSaysWhoMovedTheBranch(t *testing.T) {
	f, v := commented(t)
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "echo more >> feature.txt; git add -A; git -c user.name=a -c user.email=a@t.test commit -q --amend --no-edit\n")

	runPR(t, f, v, config.Guard{})

	row, _ := reviewOf(t, f)
	notes := fmt.Sprintf("%s", row.Comments)
	if !strings.Contains(notes, "the agent rewrote commits that were already published") ||
		strings.Contains(notes, "no PR was opened") || strings.Contains(notes, "someone pushed") {
		t.Errorf("notes: %s", notes)
	}
}

// --no-push blocks over line comments only where there is a PR to lack them.
func TestNoPushWithoutAPRDoesNotSayThePRLacksTheWork(t *testing.T) {
	f := newCrashFixture(t, nil)
	v := &fakeVCS{createdPR: commentedPR}
	root := f.s.Opts.Cwd
	nopush := func(s *Scheduler) {
		s.Worktree = NewWorktreeManager(worktree.NewManager(root, false))
		s.Opts.AutoPR = false
	}
	gitRun(t, root, "remote", "remove", "origin")
	runPR(t, f, v, config.Guard{}, nopush)
	steer := project.Steer{Backend: f.db, Root: root, StateDir: f.s.Opts.StateDir, BaseBranch: "main"}
	steer.VCS.Provider = "github"
	if _, err := steer.Comments(context.Background(), "C-1", []state.ReviewComment{{Path: "feature.txt", Line: 1, Side: "new", Text: "more"}}); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "echo more >> second.txt\n")
	f.runID = "run-np"

	runPR(t, f, v, config.Guard{}, nopush)

	row, review := reviewOf(t, f)
	if row.Status != model.StatusDone || review.Pending {
		t.Errorf("status = %s, pending = %v; a project that publishes nothing is done with the batch", row.Status, review.Pending)
	}
}
