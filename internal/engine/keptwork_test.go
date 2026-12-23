package engine

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
)

func preCommit(t *testing.T, root, script string) string {
	t.Helper()
	hook := filepath.Join(root, ".git", "hooks", "pre-commit")
	write(t, hook, "#!/bin/sh\n"+script)
	if err := os.Chmod(hook, 0o700); err != nil { // #nosec G302 -- a hook has to be executable
		t.Fatal(err)
	}
	return hook
}

// TestKeptWorkOutlivesItsRun: the end of a run cleans up its worktrees, but
// not the one the block reason says the work is in. Set to todo, the task
// starts over with that work on a salvage branch.
func TestKeptWorkOutlivesItsRun(t *testing.T) {
	const app = "mkdir app && printf 'mine\\n' > app/main.txt && git init -q app && " +
		"git -C app add -A && git -C app -c user.email=t@example.com -c user.name=t commit -qm x\n"
	for _, tc := range []struct {
		name, agent, hook, file string
		out                     *fakeResponse
	}{
		{name: "the hook says no", agent: "printf 'mine\\n' > feature.txt\n", hook: "exit 1\n", file: "feature.txt"},
		{name: "the attempt failed too", agent: "printf 'mine\\n' > feature.txt\n", hook: "exit 1\n", file: "feature.txt",
			out: &fakeResponse{out: failResponse("401 Unauthorized").out + "\n", exitCode: "1"}},
		{name: "a repository inside", agent: app, hook: "exit 0\n", file: "app/main.txt"},
		{name: "a repository inside, committed as a pointer", hook: "exit 0\n", file: "app/main.txt",
			agent: app + "git add -A && git -c user.email=t@example.com -c user.name=t commit -qm x\n"},
		{name: "a repository inside, moved away", agent: app + "printf 'mine\\n' > feature.txt\n", hook: "exit 0\n", file: "feature.txt"},
		{name: "on a detached HEAD", hook: "exit 0\n", file: "feature.txt",
			agent: "git checkout -q --detach && printf 'mine\\n' > feature.txt && git add -A && git -c user.email=t@example.com -c user.name=t commit -qm x\n"},
		{name: "on a branch of its own", hook: "exit 0\n", file: "feature.txt",
			agent: "git checkout -q -b mine && printf 'mine\\n' > feature.txt && git add -A && git -c user.email=t@example.com -c user.name=t commit -qm x\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCrashFixture(t, nil)
			ctx := context.Background()
			root := f.s.Opts.Cwd
			wt := filepath.Join(root+".worktrees", "C-1")
			hook := preCommit(t, root, tc.hook)
			write(t, filepath.Join(f.fakeDir, "C-1.sh"), tc.agent)
			good, err := os.ReadFile(filepath.Join(f.fakeDir, "C-1.out"))
			if err != nil {
				t.Fatal(err)
			}
			if tc.out != nil {
				write(t, filepath.Join(f.fakeDir, "C-1.out"), tc.out.out)
				write(t, filepath.Join(f.fakeDir, "C-1.exit"), tc.out.exitCode)
			}

			s := f.nextRun(t, nil)
			if st, _ := s.Queue.Status("C-1"); st != model.StatusBlocked {
				t.Fatalf("status = %q, want blocked", st)
			}
			if _, err := os.Stat(filepath.Join(wt, tc.file)); err != nil {
				t.Fatalf("the run ended and the work is gone: %v", err)
			}
			if files, ok := remoteBranchFiles(t, f.remote, "orch/C-1"); ok {
				t.Errorf("pushed %q, want nothing", files)
			}

			// The person mends what stopped the commit.
			for _, p := range []string{hook, filepath.Join(wt, "app", ".git"), filepath.Join(f.fakeDir, "C-1.exit")} {
				if err := os.RemoveAll(p); err != nil {
					t.Fatal(err)
				}
			}
			if strings.Contains(tc.name, "moved") {
				if err := os.Rename(filepath.Join(wt, "app"), filepath.Join(t.TempDir(), "app")); err != nil {
					t.Fatal(err)
				}
			}
			if strings.Contains(tc.name, "pointer") {
				gitRun(t, wt, "rm", "-q", "--cached", "app")
			}
			write(t, filepath.Join(f.fakeDir, "C-1.out"), string(good))
			write(t, filepath.Join(f.fakeDir, "C-1.sh"), "printf 'again\\n' > other.txt\n")
			if err := f.db.Transition(ctx, "C-1", model.StatusTodo, state.Note{Author: "me"}); err != nil {
				t.Fatal(err)
			}
			f.runID = "run-3"
			s = f.nextRun(t, nil)
			if st, _ := s.Queue.Status("C-1"); st != model.StatusDone {
				t.Errorf("status = %q, want done", st)
			}
			branch := strings.Trim(gitOut(t, root, "branch", "--list", "orch/C-1-salvage-*"), " *+\n")
			if branch == "" || gitOut(t, root, "show", branch+":"+tc.file) != "mine\n" {
				t.Errorf("salvage branch %q does not hold the work", branch)
			}
		})
	}
}

// TestAFormattingHookDoesNotBlock: prettier, ruff or black in a pre-commit hook
// fail the commit they fix files in and pass the next. The task finishes, and
// the verify and the guard read what was committed, the hook's changes in it.
func TestAFormattingHookDoesNotBlock(t *testing.T) {
	const format = "test \"$(cat feature.txt)\" = raw || exit 0\nprintf '%s\\n' \"$WANT\" > feature.txt\necho reformatted >&2\nexit 1\n"
	for _, tc := range []struct {
		name, becomes string
		want          model.Status
	}{
		{"formatted", "formatted", model.StatusDone},
		{"the hook writes a secret", guardFakeToken, model.StatusBlocked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := &committedVerifier{}
			f, remote := verifyFixture(t, v, 1)
			f.s.Opts.Cfg.Guard = config.Guard{Secrets: "block"}
			write(t, filepath.Join(f.fakeDir, "C-1.sh"), "printf 'raw\\n' > feature.txt\n")
			preCommit(t, f.s.Opts.Cwd, "WANT='"+tc.becomes+"'\n"+format)
			f.runOnce(t)

			if st, _ := f.s.Queue.Status("C-1"); st != tc.want {
				t.Errorf("status = %q, want %q; notes: %v", st, tc.want, f.backend.notes)
			}
			if v.saw != tc.becomes+"\n" {
				t.Errorf("the verify saw %q, want what the hook made of it", v.saw)
			}
			files, pushed := remoteBranchFiles(t, remote, "orch/C-1")
			if pushed != (tc.want == model.StatusDone) {
				t.Errorf("pushed = %v (%q)", pushed, files)
			}
			if pushed && gitOut(t, remote, "show", "orch/C-1:feature.txt") != tc.becomes+"\n" {
				t.Error("what was pushed is not what the hook made of it")
			}
		})
	}
}

// committedVerifier passes the work and keeps what is committed of it.
type committedVerifier struct{ saw string }

func (v *committedVerifier) Verify(_ context.Context, req VerifyRequest) VerifyResult {
	out, err := gitShow(req.Dir, "HEAD:feature.txt")
	if err != nil {
		return VerifyResult{Failure: err.Error()}
	}
	v.saw = out
	return VerifyResult{}
}

// TestWorkWaitingForAFailoverIsKept: a rate limit leaves the attempt's work
// uncommitted for the next provider to go on from. A run stopped before that,
// or a retry blocked before its agent starts, does not delete it.
func TestWorkWaitingForAFailoverIsKept(t *testing.T) {
	for _, tc := range []struct {
		name  string
		agent string
		then  func(t *testing.T, s *Scheduler)
	}{
		{"the run is stopped", "", func(t *testing.T, s *Scheduler) {
			s.StartDraining()
			if _, err := NewRunner(s).Run(context.Background()); err != nil {
				t.Fatal(err)
			}
		}},
		{"its spec is gone", "rm specs/f.md\n", func(t *testing.T, s *Scheduler) {
			if _, err := s.Refill(context.Background()); err != nil {
				t.Fatal(err)
			}
			if st, _ := s.Queue.Status("C-1"); st != model.StatusBlocked {
				t.Errorf("status = %q, want blocked for its spec", st)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _ := verifyFixture(t, nil, 1)
			f.s.Verifier = nil
			tk := task("C-1", 1, "claude/opus")
			tk.SpecRef = "f.md"
			root := f.s.Opts.Cwd
			write(t, filepath.Join(root, "specs", "f.md"), "# f\n")
			gitRun(t, root, "add", "specs")
			gitRun(t, root, "commit", "-qm", "spec")
			gitRun(t, root, "push", "-q", "origin", "main")
			f.s.Sems = NewSems(1, map[string]int{"claude": 1, "codex": 1})
			q, err := NewTaskQueue([]model.Task{tk})
			if err != nil {
				t.Fatal(err)
			}
			f.s.Queue = q
			opus := f.s.Routes["claude/opus"]
			opus.Failover = []string{"codex/gpt"}
			f.s.Routes = map[string]model.RouteEntry{"claude/opus": opus, "codex/gpt": route(model.BackendCodex, "gpt", false)}
			write(t, filepath.Join(f.fakeDir, "C-1.out"), failResponse("429 rate limit exceeded").out)
			write(t, filepath.Join(f.fakeDir, "C-1.exit"), "1")
			write(t, filepath.Join(f.fakeDir, "C-1.sh"), tc.agent+"printf 'mine\\n' > feature.txt\n")
			f.runOnce(t)
			if len(f.s.RetryQueue()) != 1 {
				t.Fatalf("retries = %+v, want the failover waiting", f.s.RetryQueue())
			}
			tc.then(t, f.s)
			if got, err := gitShow(root, "orch/C-1:feature.txt"); err != nil || got != "mine\n" {
				t.Errorf("orch/C-1 holds %q (%v), want the work", got, err)
			}
		})
	}
}

// TestARunThatEndsLeavesWhatStillRuns: after the drain gives up on a verify,
// the worktree stays for the next run to take over, and no agent runs again.
func TestARunThatEndsLeavesWhatStillRuns(t *testing.T) {
	v := newBlockingVerifier()
	f := newCrashFixture(t, v)
	f.dieDuringVerify(t, v)
	f.s.CleanupWorktrees(context.Background())
	if _, err := os.Stat(filepath.Join(f.s.Opts.Cwd+".worktrees", "C-1", "feature.txt")); err != nil {
		t.Fatalf("deleted under a running verify: %v", err)
	}
	s := f.nextRun(t, &scriptedVerifier{answers: []string{""}})
	if st, _ := s.Queue.Status("C-1"); st != model.StatusDone || len(f.events(t, EventDispatch)) != 1 {
		t.Errorf("status = %q after %d dispatches, want done and the first one", st, len(f.events(t, EventDispatch)))
	}
}

// TestAStoppedTaskKeepsWhatCannotBeCommitted: stopping a task commits its work;
// when that fails, neither the stop nor the end of the run deletes it.
func TestAStoppedTaskKeepsWhatCannotBeCommitted(t *testing.T) {
	f, _ := verifyFixture(t, nil, 1)
	f.s.Verifier = nil
	preCommit(t, f.s.Opts.Cwd, "exit 1\n")
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "printf 'mine\\n' > feature.txt\nsleep 30\n")
	ctx := context.Background()
	if _, err := f.s.Refill(ctx); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(f.s.Opts.Cwd+".worktrees", "C-1", "feature.txt")
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(file); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the agent never wrote its file")
		}
	}
	f.s.StopTask(ctx, "C-1", true)
	if _, err := f.s.DrainWait(ctx, 20*time.Second); err != nil {
		t.Fatal(err)
	}
	f.s.CleanupWorktrees(ctx)
	if _, err := os.Stat(file); err != nil {
		t.Errorf("the work is gone: %v", err)
	}
}

func gitShow(dir, object string) (string, error) {
	out, err := exec.Command("git", "-C", dir, "show", object).Output() // #nosec G204 -- a test repository
	return string(out), err
}
