package worktree

import (
	"os/exec"
	"strings"
	"testing"
)

const zzIdent = "export GIT_EDITOR=true GIT_AUTHOR_NAME=a GIT_AUTHOR_EMAIL=a@b GIT_COMMITTER_NAME=a GIT_COMMITTER_EMAIL=a@b\n"

func sh(t *testing.T, dir, script string) string {
	t.Helper()
	c := exec.Command("sh", "-c", zzIdent+script)
	c.Dir = dir
	out, _ := c.CombinedOutput()
	return string(out)
}

// openTask is a task worktree on a repository with a branch "other" whose
// first commit conflicts with what the task does to f, and ignored *.local.
func openTask(t *testing.T) (*Manager, string, string) {
	t.Helper()
	repo := newTestRepo(t)
	sh(t, repo, "echo 0 > f; echo '*.local' > .gitignore; git add -A; git commit -qm f; git checkout -qb other; echo other > f; git commit -qam o1; echo g > g; git add g; git commit -qm o2; git checkout -q main")
	m := NewManager(repo, false)
	wt, _, err := m.Create("T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	sh(t, wt, "echo mine > f; git commit -qam TASKWORK")
	return m, repo, wt
}

// Whatever was left open, everything is on a salvage branch and the next
// worktree starts from the base.
func TestAnOpenOperationIsSetAsideWhole(t *testing.T) {
	for name, c := range map[string]struct {
		script string
		want   []string // subjects or lines some branch must hold
	}{
		"rebase at edit":          {"echo 2 > two; git add two; git commit -qm two; GIT_SEQUENCE_EDITOR=\"perl -pi -e 's/^pick/edit/ if \\$. == 1'\" git rebase -q -i HEAD~2", []string{"two", "TASKWORK"}},
		"picks on another branch": {"git checkout -qb tmp main; echo m > f; git commit -qam ONTMP; git cherry-pick other~1 other", []string{"ONTMP", "TASKWORK"}},
		"half of a sequence":      {"git cherry-pick other~1 other; echo res > f; git add f; git commit -qm RESOLVED; echo b > b; git add b; git commit -qm LATER", []string{"RESOLVED", "LATER"}},
		"half an am":              {"git checkout -qb p main; echo p > p; git add p; git commit -qm PATCH1; echo pp > f; git commit -qam PATCH2; git checkout -q orch/T1; git format-patch --stdout main..p | git am; git branch -qD p", []string{"PATCH1", "TASKWORK"}},
		"a file added with -f":    {"git cherry-pick other~1; echo precious > keep.local; git add -f keep.local", []string{"+precious"}},
		"ignored only at HEAD":    {"git checkout -qb tmp main; echo notes >> .gitignore; echo m > f; git commit -qam ig; git checkout -q orch/T1; git rebase tmp; echo precious > notes; git branch -qD tmp", []string{"+precious"}},
		"bisect":                  {"git bisect start; git bisect bad HEAD; git bisect good HEAD~2; echo precious > untracked", []string{"+precious", "TASKWORK"}},
		"revert conflict":         {"echo 3 > f; git commit -qam three; git revert --no-edit HEAD~1", []string{"three"}},
		"rebase with autostash":   {"echo k > k; git add k; git commit -qm K; echo PRECIOUS > k; git rebase -q --autostash other", []string{"+PRECIOUS"}},
		"apply with autostash":    {"echo k > k; git add k; git commit -qm K; echo PRECIOUS > k; git rebase -q --apply --autostash other", []string{"+PRECIOUS"}},
		"merge with autostash":    {"echo k > k; git add k; git commit -qm K; echo PRECIOUS > k; git merge --autostash other; git bisect start", []string{"+PRECIOUS"}},
		"rebase of a detached":    {"git checkout -q --detach; echo x > x; git add x; git commit -qm DETX; echo y > y; git add y; git commit -qm DETY; GIT_SEQUENCE_EDITOR=\"perl -pi -e 's/^pick/edit/ if \\$. == 1'\" git rebase -q -i HEAD~2", []string{"DETX", "DETY"}},
		"bisect of a detached":    {"git checkout -q --detach; echo x > x; git add x; git commit -qm BISX; echo y > y; git add y; git commit -qm BISY; git bisect start; git bisect bad HEAD; git bisect good HEAD~2", []string{"BISX", "BISY"}},
	} {
		t.Run(name, func(t *testing.T) {
			m, repo, wt := openTask(t)
			out := sh(t, wt, c.script)
			op, kept, err := m.SetAsideOpen("T1", "main")
			if err != nil || op == "" || len(kept) == 0 {
				t.Fatalf("op = %q, kept %v, err %v\n%s", op, kept, err, out)
			}
			if pathExists(wt) {
				t.Error("the worktree is still there")
			}
			held := sh(t, repo, "git log --format=%s -p -m --branches='orch/T1-salvage*'")
			for _, want := range c.want {
				if !strings.Contains(held, want) {
					t.Errorf("no salvage branch holds %q", want)
				}
			}
			next, _, err := m.Create("T1", "main")
			if err != nil {
				t.Fatal(err)
			}
			if got := runGit(t, next, "log", "--format=%s", "main..HEAD"); got != "" {
				t.Errorf("the next attempt starts with %q", got)
			}
		})
	}
}

// State git leaves once an agent has finished by hand is not an operation.
func TestAStaleLeftoverIsNotOpen(t *testing.T) {
	for name, script := range map[string]string{
		"last pick resolved by hand": "git cherry-pick other~1; echo res > f; git add f; git commit -qm RESOLVED",
		"sequence down to its last":  "git cherry-pick other~1; echo res > f; git add f; git commit -qm R; git cherry-pick --quit; mkdir -p \"$(git rev-parse --git-dir)/sequencer\"; echo 'pick abc done' > \"$(git rev-parse --git-dir)/sequencer/todo\"",
		"bisect abandoned on branch": "git bisect start; git checkout -q orch/T1",
	} {
		t.Run(name, func(t *testing.T) {
			m, _, wt := openTask(t)
			out := sh(t, wt, script)
			if op, err := m.OpenOperation("T1"); err != nil || op != "" {
				t.Errorf("op = %q, %v\n%s", op, err, out)
			}
		})
	}
}

// A person's own, or a dead run's: a run refuses it and leaves it as it is.
func TestALeftoverOpenOperationIsNotTouched(t *testing.T) {
	m, _, wt := openTask(t)
	sh(t, wt, "git cherry-pick other~1")
	if _, _, err := m.Create("T1", "main"); err == nil || !strings.Contains(err.Error(), "a cherry-pick is open") || !strings.Contains(err.Error(), "finish or abort it") {
		t.Errorf("err = %v", err)
	}
	if op, _ := m.OpenOperation("T1"); op != "cherry-pick" {
		t.Errorf("op = %q, want it as it was", op)
	}
}

// Stopped on a commit with other ignore rules, or older ones, what the task's
// own rules ignore stays off the salvage branch.
func TestASetAsideKeepsTheTasksIgnoreRules(t *testing.T) {
	for name, c := range map[string]struct {
		script        string
		held, notHeld []string
	}{
		"other rules": {
			"git checkout -qb tmp main; printf 'config/\\nlogs/\\nmine/\\nnode_modules/\\n' >> .gitignore; git commit -qam gi; git checkout -q --detach; git bisect start; " +
				"mkdir -p node_modules/p config logs mine; echo SECRET > .env; echo SECRET > config/.env; echo NOISE > node_modules/p/i.js; echo NOISE > logs/a.local; echo KEEP > 'mine/real one.txt'",
			[]string{"+KEEP"}, []string{"SECRET", "NOISE"},
		},
		"older rules": {
			"git checkout -q --detach HEAD~1; git bisect start; echo SECRET > .env; mkdir config; echo SECRET > config/.env; echo KEEP > real",
			[]string{"+KEEP"}, []string{"SECRET"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, repo, wt := openTask(t)
			sh(t, wt, "printf '.env\\nnode_modules/\\n' >> .gitignore; git commit -qam rules")
			out := sh(t, wt, c.script)
			if _, _, err := m.SetAsideOpen("T1", "main"); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			held := sh(t, repo, "git log -p -m --branches='orch/T1-salvage*'")
			for _, want := range c.held {
				if !strings.Contains(held, want) {
					t.Errorf("no salvage branch holds %q\n%s", want, out)
				}
			}
			for _, not := range c.notHeld {
				if strings.Contains(held, "+"+not) {
					t.Errorf("a salvage branch holds %q", not)
				}
			}
		})
	}
}
