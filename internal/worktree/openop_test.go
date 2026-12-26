package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettleUndoesAnOperationLeftOpen(t *testing.T) {
	const g = "g(){ git -c user.name=a -c user.email=a@b \"$@\"; }; "
	const two = g + "echo 1 > f; g add -A; g commit -qm one; echo 2 > f; g commit -qam two; "
	for name, script := range map[string]string{
		"rebase at edit":       two + "GIT_SEQUENCE_EDITOR=\"perl -pi -e 's/^pick/edit/ if \\$. == 1'\" g rebase -q -i HEAD~2",
		"rebase conflict":      two + "g checkout -qb side HEAD~1; echo 3 > f; g commit -qam side; g checkout -q -; g rebase side",
		"cherry-pick conflict": two + "g checkout -qb side HEAD~1; echo 3 > f; g commit -qam side; g checkout -q -; g cherry-pick side",
		"revert conflict":      two + "echo 3 > f; g commit -qam three; g revert --no-edit HEAD~1",
		"am conflict":          two + "g checkout -qb side HEAD~1; echo 3 > f; g commit -qam side; g format-patch -1 --stdout > ../p; g checkout -q -; g am -3 ../p",
		"sequence of picks":    two + "g checkout -qb side HEAD~1; echo s > s; g add s; g commit -qm s; echo 3 > f; g commit -qam side; g checkout -q -; g cherry-pick side~1 side",
		"bisect":               two + "g bisect start; g bisect bad HEAD; g bisect good HEAD~2",
	} {
		t.Run(name, func(t *testing.T) {
			m := NewManager(newTestRepo(t), false)
			wt, _, err := m.Create("T-1", "main")
			if err != nil {
				t.Fatal(err)
			}
			sh := exec.Command("sh", "-c", script+"; echo dirty > untracked")
			sh.Dir = wt
			out, _ := sh.CombinedOutput()
			if op, err := m.openOperation("T-1", wt); err != nil || op == "" {
				t.Fatalf("nothing left open: %v\n%s", err, out)
			}
			// The tip the branch had before the operation.
			before := "two"
			if name == "revert conflict" {
				before = "three"
			}
			if err := m.Settle("T-1"); err != nil {
				t.Fatal(err)
			}
			if op, _ := m.openOperation("T-1", wt); op != "" {
				t.Errorf("%s is still open", op)
			}
			if got := strings.TrimSpace(runGit(t, wt, "symbolic-ref", "--short", "HEAD")); got != m.BranchName("T-1") {
				t.Errorf("on %s", got)
			}
			if got := strings.TrimSpace(runGit(t, wt, "log", "-1", "--format=%s")); got != before {
				t.Errorf("tip = %q, want %q", got, before)
			}
			if got := runGit(t, wt, "status", "--porcelain"); got != "" {
				t.Errorf("status = %q", got)
			}
			if got := runGit(t, wt, "log", "--all", "--format=", "-p"); !strings.Contains(got, "+dirty") {
				t.Error("what the worktree held is gone")
			}
		})
	}
}

func TestAnOperationThatCannotBeUndoneIsNamed(t *testing.T) {
	m := NewManager(newTestRepo(t), false)
	wt, _, err := m.Create("T-1", "main")
	if err != nil {
		t.Fatal(err)
	}
	runGit(t, wt, "bisect", "start")
	lock := strings.TrimSpace(runGit(t, wt, "rev-parse", "--absolute-git-dir"))
	if err := os.WriteFile(filepath.Join(lock, "index.lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CommitPending("T-1", "work"); err == nil || !strings.Contains(err.Error(), "a bisect was left open") {
		t.Errorf("err = %v", err)
	}
}
