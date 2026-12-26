package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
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
