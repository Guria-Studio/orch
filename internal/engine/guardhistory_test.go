package engine

// The pre-PR guard reads what a push would publish: every commit no remote
// has, not only the net diff.

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/worktree"
)

const historyCommit = "git -c user.email=t@t.test -c user.name=t commit -qm"

// agentRun is one dispatch of C-1, on a pushed repository, whose agent runs
// script; baseOnRemote leaves the clone with no local main.
func agentRun(t *testing.T, script string, baseOnRemote bool) (f *reapFixture, remote string) {
	t.Helper()
	f, remote = verifyFixture(t, &scriptedVerifier{answers: []string{""}}, 2)
	f.s.Opts.Cfg.Guard = config.Guard{Secrets: "block"}
	if baseOnRemote {
		gitRun(t, f.s.Opts.Cwd, "checkout", "-q", "-b", "work")
		gitRun(t, f.s.Opts.Cwd, "branch", "-q", "-D", "main")
	}
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), script)
	f.runOnce(t)
	return f, remote
}

func published(t *testing.T, remote string) string {
	t.Helper()
	// #nosec G204 -- fixed git subcommand on a temp repo this test made.
	out, err := exec.Command("git", "-C", remote, "log", "-p", "--all").CombinedOutput()
	if err != nil {
		t.Fatalf("git log: %v\n%s", err, out)
	}
	return string(out)
}

func TestASecretACommitLaterDeletesIsNotPublished(t *testing.T) {
	script := "echo 'const t = \"" + guardFakeToken + "\"' > secret.ts; git add -A; " + historyCommit +
		" one; rm secret.ts; echo ok > done.txt; git add -A; " + historyCommit + " two"
	for _, baseOnRemote := range []bool{false, true} {
		f, remote := agentRun(t, script, baseOnRemote)

		if strings.Contains(published(t, remote), guardFakeToken) {
			t.Errorf("base only on the remote %v: the secret was pushed", baseOnRemote)
		}
		if got, _ := f.s.Queue.Status("C-1"); got != model.StatusBlocked {
			t.Errorf("base only on the remote %v: status = %q, want blocked", baseOnRemote, got)
		}
		notes := strings.Join(f.backend.notes, "\n")
		if !strings.Contains(notes, "secret.ts") || !strings.Contains(notes, "rewrite the commit") || strings.Contains(notes, guardFakeToken) {
			t.Errorf("reason = %q, want the file, what to do and no secret", notes)
		}
	}
}

func TestCleanCommitsArePushedAsBefore(t *testing.T) {
	for _, baseOnRemote := range []bool{false, true} {
		f, remote := agentRun(t, "echo ok > done.txt", baseOnRemote)

		if got, _ := f.s.Queue.Status("C-1"); got == model.StatusBlocked || !strings.Contains(published(t, remote), "done.txt") {
			t.Errorf("base only on the remote %v: status = %q, notes %q", baseOnRemote, got, f.backend.notes)
		}
	}
}

// What scanWork reads: the commits no remote has, whatever the repository.
func TestTheGuardReadsOnlyTheCommitsNoRemoteHas(t *testing.T) {
	secret := "const t = \"" + guardFakeToken + "\"\n"
	repo := func(t *testing.T) (root, remote string) {
		t.Helper()
		root, remote = t.TempDir(), filepath.Join(t.TempDir(), "remote.git")
		gitRun(t, "", "init", "-q", "--bare", remote)
		gitRun(t, root, "init", "-q")
		gitRun(t, root, "symbolic-ref", "HEAD", "refs/heads/main")
		add(t, root, "README.md", "initial\n")
		add(t, root, "README.md", "second\n")
		gitRun(t, root, "remote", "add", "origin", remote)
		gitRun(t, root, "push", "-q", "origin", "main")
		gitRun(t, root, "checkout", "-q", "-b", "orch/C-1")
		return root, remote
	}
	drop := func(t *testing.T, root, file string) {
		t.Helper()
		gitRun(t, root, "rm", "-q", file)
		gitRun(t, root, "commit", "-q", "-m", "drop")
	}
	found := func(t *testing.T, dir, diff string) int {
		t.Helper()
		s := &Scheduler{Opts: SchedulerOptions{BaseBranch: "main", Cfg: config.Config{Guard: config.Guard{Secrets: "block"}}}}
		m := worktree.NewManager(dir, true) // the base and origin, as orch reads them
		m.ResolveBase("C-1", "main")
		s.Worktree = NewWorktreeManager(m)
		got, err := s.scanWork(context.Background(), "C-1", dir, diff)
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}
	for name, c := range map[string]struct {
		setup func(t *testing.T) (dir, diff string)
		want  int
	}{
		"an earlier attempt already pushed": {func(t *testing.T) (string, string) {
			root, _ := repo(t)
			add(t, root, "secret.ts", secret)
			drop(t, root, "secret.ts")
			gitRun(t, root, "push", "-q", "origin", "orch/C-1")
			add(t, root, "more.txt", "ok\n")
			return root, ""
		}, 0},
		"a merged dependency that is pushed": {func(t *testing.T) (string, string) {
			root, _ := repo(t)
			gitRun(t, root, "checkout", "-q", "-b", "orch/D-1", "main")
			add(t, root, "secret.ts", secret)
			drop(t, root, "secret.ts")
			gitRun(t, root, "push", "-q", "origin", "orch/D-1")
			gitRun(t, root, "checkout", "-q", "orch/C-1")
			gitRun(t, root, "merge", "-q", "--no-ff", "-m", "dep", "orch/D-1")
			return root, ""
		}, 0},
		"a merged dependency that is not": {func(t *testing.T) (string, string) {
			root, _ := repo(t)
			gitRun(t, root, "checkout", "-q", "-b", "orch/D-1", "main")
			add(t, root, "secret.ts", secret)
			drop(t, root, "secret.ts")
			gitRun(t, root, "checkout", "-q", "orch/C-1")
			gitRun(t, root, "merge", "-q", "--no-ff", "-m", "dep", "orch/D-1")
			return root, ""
		}, 1},
		"added by a merge commit, then deleted": {func(t *testing.T) (string, string) {
			root, _ := repo(t)
			gitRun(t, root, "checkout", "-q", "-b", "side", "main")
			add(t, root, "side.txt", "side\n")
			gitRun(t, root, "checkout", "-q", "orch/C-1")
			add(t, root, "own.txt", "own\n")
			gitRun(t, root, "merge", "-q", "--no-ff", "--no-commit", "side")
			write(t, filepath.Join(root, "secret.ts"), secret)
			gitRun(t, root, "add", "-A")
			gitRun(t, root, "commit", "-q", "-m", "merge")
			drop(t, root, "secret.ts")
			return root, ""
		}, 1},
		"no remote": {func(t *testing.T) (string, string) {
			root, _ := repo(t)
			gitRun(t, root, "remote", "remove", "origin")
			add(t, root, "secret.ts", secret)
			drop(t, root, "secret.ts")
			return root, ""
		}, 1},
		"a shallow clone": {func(t *testing.T) (string, string) {
			_, remote := repo(t)
			clone := filepath.Join(t.TempDir(), "clone")
			gitRun(t, "", "clone", "-q", "--depth", "1", "--branch", "main", "file://"+remote, clone)
			gitRun(t, clone, "checkout", "-q", "-b", "orch/C-1")
			add(t, clone, "done.txt", "ok\n")
			return clone, ""
		}, 0},
		"in the diff and in the history, said once": {func(t *testing.T) (string, string) {
			root, _ := repo(t)
			add(t, root, "src.ts", secret)
			// #nosec G204 -- fixed git subcommand on a temp repo this test made.
			diff, err := exec.Command("git", "-C", root, "diff", "main...HEAD").Output()
			if err != nil {
				t.Fatal(err)
			}
			return root, string(diff)
		}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			dir, diff := c.setup(t)
			if got := found(t, dir, diff); got != c.want {
				t.Errorf("findings = %d, want %d", got, c.want)
			}
		})
	}
}

// add commits body in file.
func add(t *testing.T, dir, file, body string) {
	t.Helper()
	write(t, filepath.Join(dir, file), body)
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", file)
}

// TestACommitReadThatFailsKeepsTheWorkHome: the push would publish commits
// nobody read, so the task blocks and says why.
func TestACommitReadThatFailsKeepsTheWorkHome(t *testing.T) {
	f, _, _, _ := prFixture(t)
	f.s.Opts.Cfg.Guard = config.Guard{Secrets: "block"}
	cwd := t.TempDir()
	write(t, filepath.Join(cwd, ".git"), "gitdir: /nowhere\n")
	out := Outcome{}
	out.Result.Success = true

	f.s.guardOutcome(Dispatch{Cwd: cwd, Req: providers.Request{TaskID: "C-1"}}, &out)

	if !strings.Contains(out.GuardBlock, "could not read the task's commits") {
		t.Errorf("GuardBlock = %q", out.GuardBlock)
	}
}
