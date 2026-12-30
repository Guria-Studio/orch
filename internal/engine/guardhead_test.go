package engine

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// guardedWork runs the pre-PR guard over what an agent committed in its
// worktree, and pushes it when the guard lets it through. It returns the
// outcome and what origin then holds of the task's branch.
func guardedWork(t *testing.T, sandboxed bool, agent func(wt string, git func(...string))) (Outcome, string) {
	t.Helper()
	base := t.TempDir()
	root, origin := filepath.Join(base, "app"), filepath.Join(base, "origin.git")
	run := func(dir string, args ...string) string {
		c := exec.Command("git", args...)
		c.Dir = dir
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return string(out)
	}
	run(base, "init", "-q", "--bare", "-b", "main", origin)
	run(base, "init", "-q", "-b", "main", root)
	run(root, "config", "user.email", "t@example.com")
	run(root, "config", "user.name", "t")
	put(t, filepath.Join(root, "a"), "a\n")
	run(root, "add", "-A")
	run(root, "commit", "-qm", "i")
	run(root, "remote", "add", "origin", origin)
	run(root, "push", "-q", "origin", "main")

	m := worktree.NewManager(root, true)
	m.Sandboxed = sandboxed
	w := NewWorktreeManager(m)
	f, _, _, _ := prFixture(t)
	f.s.Worktree = w
	f.s.Opts.WorktreeMode = true
	f.s.Opts.Cfg.Guard = config.Guard{Secrets: "block"}
	f.s.Opts.Cfg.Dispatch.Sandbox = sandboxed
	wt, _, err := m.Create("T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	agent(wt, func(args ...string) { run(wt, args...) })

	var out Outcome
	out.Result.Success = true
	var d Dispatch
	d.Req.TaskID, d.Cwd = "T1", wt
	f.s.guardOutcome(d, &out)
	if out.NotCommitted != "" || out.GuardBlock != "" {
		return out, ""
	}
	if err := f.s.push(context.Background(), w, "T1", "claude"); err != nil {
		t.Fatal(err)
	}
	return out, run(origin, "log", "-p", "--text", "orch/T1")
}

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The guard reads HEAD and the push sends the branch, so a worktree left at an
// earlier commit of its branch is not published.
func TestTheGuardReadsWhatIsPushed(t *testing.T) {
	for _, tc := range []struct {
		name    string
		then    []string // the agent's last git command
		blocked bool     // by the guard; else orch refuses the worktree
	}{
		{"on the branch", nil, true},
		{"detached at the tip", []string{"checkout", "-q", "--detach"}, true},
		{"detached at an earlier commit", []string{"checkout", "-q", "--detach", "HEAD~1"}, false},
	} {
		for _, sandboxed := range []bool{false, true} {
			out, pushed := guardedWork(t, sandboxed, func(wt string, git func(...string)) {
				put(t, filepath.Join(wt, "leak.txt"), "token="+guardFakeToken+"\n")
				git("add", "-A")
				git("commit", "-qm", "work")
				if tc.then != nil {
					git(tc.then...)
				}
			})
			if strings.Contains(pushed, guardFakeToken) {
				t.Errorf("%s, sandbox %v: the token was pushed", tc.name, sandboxed)
			}
			if tc.blocked && out.GuardBlock == "" {
				t.Errorf("%s, sandbox %v: not blocked by the guard, NotCommitted %q", tc.name, sandboxed, out.NotCommitted)
			}
			if !tc.blocked && !strings.Contains(out.NotCommitted, "git switch orch/T1") {
				t.Errorf("%s, sandbox %v: NotCommitted = %q, want it to say what to do", tc.name, sandboxed, out.NotCommitted)
			}
		}
	}
}
