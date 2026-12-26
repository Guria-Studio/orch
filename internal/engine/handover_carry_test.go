package engine

// What a hand-over carries to the next agent, and what it must not (F29).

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
)

// answers sets what the next dispatch of C-1 says and does.
func (f *reapFixture) answers(t *testing.T, r fakeResponse, script string) {
	t.Helper()
	write(t, filepath.Join(f.fakeDir, "C-1"+fakeOutExt), r.out+"\n")
	write(t, filepath.Join(f.fakeDir, "C-1"+fakeExitExt), r.exitCode)
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), script)
}

func gitText(t *testing.T, dir string, args ...string) string {
	t.Helper()
	// #nosec G204 -- this file's own fixed git subcommands on a temp repo.
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func (f *reapFixture) status(t *testing.T) model.Status {
	t.Helper()
	s, _ := f.s.Queue.Status("C-1")
	return s
}

// conflictDispatch leaves C-1, on a small route, waiting to resolve a conflict
// of its work with main.
func conflictDispatch(t *testing.T) (*reapFixture, string) {
	t.Helper()
	f, root, _ := landFixture(t, &scriptedVerifier{answers: []string{""}}, true)
	smallRoutes(f)
	f.s.Opts.Cfg.Supervision.SmallAttempts = 1
	// Attempts share a log: each output ends its line.
	write(t, filepath.Join(f.fakeDir, "C-1"+fakeOutExt), okResponse().out+"\n")
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "echo port=82 > config.txt; echo port=81 > '"+root+
		"/config.txt'; git -C '"+root+"' -c user.email=t@t.test -c user.name=t commit -qam base")
	f.runOnce(t)
	if f.s.conflictRetry["C-1"] == nil {
		t.Fatal("no conflict to resolve")
	}
	return f, root
}

func TestNoConflictMarkersReachTheBase(t *testing.T) {
	failed := failResponse("500 internal server error")
	for name, script := range map[string]string{
		"untouched":      "true",
		"added with git": "git add -A",
	} {
		t.Run(name, func(t *testing.T) {
			f, root := conflictDispatch(t)
			f.answers(t, failed, script)
			f.later(t)
			// The target does its own work and leaves the conflict alone.
			f.answers(t, okResponse(), "echo done > other.txt")
			f.later(t)
			if got := gitText(t, root, "show", "main:config.txt"); strings.Contains(got, "<<<<<<<") {
				t.Errorf("main holds the markers:\n%s", got)
			}
		})
	}
}

func TestTheTargetOfAConflictDispatchResolvesIt(t *testing.T) {
	f, root := conflictDispatch(t)
	f.answers(t, failResponse("500 internal server error"), "true")
	f.later(t)
	f.wantHandover(t, causeFailed)
	if f.s.conflictRetry["C-1"] == nil {
		t.Fatal("the target is not given the conflict")
	}
	// Resolved by editing only, as the prompt says it may.
	f.answers(t, okResponse(), "grep -q '^<<<<<<<' config.txt && echo port=83 > config.txt")
	f.later(t)
	if got := gitText(t, root, "show", "main:config.txt"); got != "port=83\n" {
		t.Errorf("main = %q, want the target' resolution (status %s) ", got, f.status(t))
	}
}

func TestAConflictDispatchThatTimesOutIsNotCommitted(t *testing.T) {
	f, root := conflictDispatch(t)
	tasks := f.s.Queue.AllTasks()
	f.s.retryQueue[0].Task.EstimateHours, tasks[0].EstimateHours = 0.0004, 0.0004
	f.answers(t, okResponse(), "sleep 30")
	f.later(t)
	wt := f.s.retryWorktree["C-1"]
	if wt == "" || f.s.conflictRetry["C-1"] == nil {
		t.Fatalf("worktree %q, conflict %v: the next agent does not get the merge", wt, f.s.conflictRetry["C-1"])
	}
	if got := gitText(t, wt, "ls-files", "-u"); got == "" {
		t.Error("the merge was committed")
	}
	if got := gitText(t, root, "show", "main:config.txt"); got != "port=81\n" {
		t.Errorf("main = %q", got)
	}
}

// secretAttempt is a small attempt that fails leaving a secret, on a pushed
// repository.
func secretAttempt(t *testing.T) (*reapFixture, string) {
	t.Helper()
	f, remote := verifyFixture(t, &scriptedVerifier{answers: []string{""}}, 2)
	smallRoutes(f)
	f.s.Opts.Cfg.Guard = config.Guard{Secrets: "block"}
	f.answers(t, failResponse("500 internal server error"), "echo 'const t = \""+guardFakeToken+"\"' > secret.ts")
	f.runOnce(t)
	return f, remote
}

func TestAFailedAttemptWithASecretIsNotCarried(t *testing.T) {
	f, remote := secretAttempt(t)
	f.later(t)
	f.wantHandover(t, causeFailed)
	why, _ := f.handedOver()[0]["reason"].(string)
	if !strings.Contains(why, "set aside") || strings.Contains(why, guardFakeToken) {
		t.Errorf("reason = %q, want it to say the work was set aside, without the secret", why)
	}
	next := f.s.lastFailure["C-1"]
	if !strings.Contains(next, "set aside") || strings.Contains(next, guardFakeToken) {
		t.Errorf("the next agent reads %q", next)
	}
	f.answers(t, okResponse(), "test -e secret.ts && exit 1; echo ok > done.txt")
	f.later(t)
	if got := gitText(t, remote, "log", "-p", "main..orch/C-1"); strings.Contains(got, guardFakeToken) || !strings.Contains(got, "done.txt") {
		t.Errorf("pushed:\n%s", got)
	}
	root := f.s.Opts.Cwd
	if got := gitText(t, root, "branch", "--list", "orch/C-1-salvage*"); got == "" {
		t.Error("the set-aside work is on no salvage branch")
	}
	prompt, err := os.ReadFile(filepath.Join(f.s.Opts.StateDir, "prompts", f.s.Opts.RunID, "C-1.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(prompt), "salvage") || strings.Contains(string(prompt), guardFakeToken) {
		t.Errorf("the prompt points at the work set aside:\n%s", prompt)
	}
}

// An agent can commit a secret and delete it in its next commit, with no
// hand-over at all: the net diff is clean and a push publishes both.
func TestASecretInAnEarlierCommitIsNotPushed(t *testing.T) {
	f, remote := verifyFixture(t, &scriptedVerifier{answers: []string{""}}, 2)
	f.s.Opts.Cfg.Guard = config.Guard{Secrets: "block"}
	commit := "git -c user.email=t@t.test -c user.name=t commit -qm"
	f.answers(t, okResponse(), "echo 'const t = \""+guardFakeToken+"\"' > secret.ts; git add -A; "+commit+
		" one; rm secret.ts; echo ok > done.txt; git add -A; "+commit+" two")
	f.runOnce(t)
	if got := gitText(t, remote, "branch", "--list", "orch/C-1"); got != "" {
		t.Errorf("pushed: %s", gitText(t, remote, "log", "-p", "main..orch/C-1"))
	}
	if status := f.status(t); status != model.StatusBlocked {
		t.Errorf("status = %s, want blocked", status)
	}
}

// A CI redispatch numbers its attempts from 1 again.
func TestARedispatchAfterAHandoverGivesTheTargetItsAttempts(t *testing.T) {
	f := handoverFixture(t, failResponse("500 internal server error"))
	f.runOnce(t)
	f.later(t)
	f.wantHandover(t, causeFailed)
	queued := f.s.retryQueue[0]
	f.s.retryQueue = nil
	if !requeueOnPR(context.Background(), f.s, pendingRow("C-1", "https://github.com/o/r/pull/1", 0),
		queued.Task, queued.Route, "", "CI failed") {
		t.Fatal("not queued")
	}
	f.s.ciRetryPR = map[string]string{}
	n := 0
	for ; n < 6 && len(f.s.retryQueue) > 0; n++ {
		f.later(t)
	}
	if n != 2 {
		t.Errorf("the target ran %d times, want 2", n)
	}
}

func TestARouteWithAServerIsNoDefaultTarget(t *testing.T) {
	f := handoverFixture(t, okResponse())
	local := route(model.BackendCodex, "qwen3-coder", false)
	local.Server = strp("http://127.0.0.1:11434/v1")
	f.s.Routes["codex/local"] = local
	delete(f.s.Routes, sonnetKey)
	from := f.s.Routes["claude/opus"]
	if key, _, ok := f.s.handoverTarget(context.Background(), from, "claude/opus"); ok {
		t.Errorf("target = %s, want none", key)
	}
	// Written by a person, it is one.
	f.s.Opts.Cfg.Supervision.HandoverTo = []string{"codex/local"}
	if key, _, _ := f.s.handoverTarget(context.Background(), from, "claude/opus"); key != "codex/local" {
		t.Errorf("target = %q, want the written one", key)
	}
}

// A done the agent reported stands, whatever the wrapper made of it.
func TestADoneTheAgentReportedIsNotHandedOver(t *testing.T) {
	f := handoverFixture(t, okResponse())
	f.s.Opts.Cfg.Supervision.SmallAttempts = 1
	entry := &InFlight{Task: f.s.Queue.AllTasks()[0], Route: f.s.Routes["claude/opus"], Attempt: 1}
	f.backend.status["C-1"] = model.StatusDone
	var out Outcome
	out.Failure = "timeout"
	if got := f.s.handoverCause(context.Background(), entry, out, false); got != "" {
		t.Errorf("cause = %q", got)
	}
}

func TestTheVerifyLimitHandsOverBeforeSmallAttempts(t *testing.T) {
	f, _ := verifyFixture(t, &scriptedVerifier{answers: []string{"FAIL"}}, 1)
	smallRoutes(f)
	f.s.Opts.Cfg.Supervision.SmallAttempts = 5
	f.runOnce(t)
	f.wantSameRoute(t)
	f.later(t)
	f.wantHandover(t, causeVerify)
}

func TestAHandoverStartsTheTargetFromNothing(t *testing.T) {
	f := handoverFixture(t, failResponse("500 internal server error"))
	f.runOnce(t)
	f.s.verifyAttempts["C-1"] = 1
	f.s.timeoutScale = map[string]float64{"C-1": 2}
	f.later(t)
	f.wantHandover(t, causeFailed)
	_, tries := f.s.tries["C-1"]
	_, sent := f.s.verifyAttempts["C-1"]
	_, scaled := f.s.timeoutScale["C-1"]
	if tries || sent || scaled {
		t.Errorf("kept for the target: tries %v, send-backs %v, timeout scale %v", tries, sent, scaled)
	}
	if !f.s.retryQueue[0].Ask {
		t.Error("semi mode is not asked about the target")
	}
}

// Out of quota is the failover's, not a try of the small model.
func TestAFailoverIsNotATry(t *testing.T) {
	bad := failResponse("500 internal server error")
	bad.out = `{"type":"rate_limit_event","rate_limit_info":{"status":"rejected"}}` + "\n" + bad.out
	f := handoverFixture(t, bad)
	f.s.Opts.Cfg.Supervision.SmallAttempts = 1
	small := f.s.Routes["claude/opus"]
	small.Failover = []string{"codex/x"}
	f.s.Routes["claude/opus"] = small
	f.s.Routes["codex/x"] = route(model.BackendCodex, "x", false)
	f.runOnce(t)
	if got := f.handedOver(); len(got) != 0 {
		t.Errorf("escalate = %v, want a failover", got)
	}
	if q := f.s.RetryQueue(); len(q) != 1 || q[0].Route.Backend != model.BackendCodex {
		t.Errorf("queue = %+v", q)
	}
}

func TestATimeoutKeepsItsWorkWithNoHandover(t *testing.T) {
	f := leavesWork(t, "echo x > left.txt; sleep 30")
	f.s.Routes["claude/opus"] = route(model.BackendClaude, "claude-opus", false)
	short := f.s.Queue.AllTasks()[0]
	short.EstimateHours = 0.0004
	q, err := NewTaskQueue([]model.Task{short})
	if err != nil {
		t.Fatal(err)
	}
	f.s.Queue = q
	f.runOnce(t)
	f.wantKeptWork(t)
	if got := gitText(t, f.s.retryWorktree["C-1"], "log", "--oneline", "main..HEAD"); got == "" {
		t.Error("the work is not committed")
	}
}

// A server that goes down between two tries neither counts nor forgets one.
func TestAServerPauseBetweenTriesKeepsTheCount(t *testing.T) {
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{})
	small := served(pausedServer)
	small.TaskSize = strp(model.TaskSizeSmall)
	f.s.Routes["local/a"] = small
	f.s.Routes[sonnetKey] = route(model.BackendClaude, "claude-sonnet-5", false)
	bad := failResponse("the tests do not pass")
	bad.out += "\n"
	f.answer(t, "C-1", bad)
	f.attempt(t, 0)
	f.answer(t, "C-1", upstream(t, "connection refused"))
	f.attempt(t, serverRetryIn*10)
	f.probe.set(nil)
	if f.s.tries["C-1"] != 1 {
		t.Fatalf("tries = %d after the server failed, want 1", f.s.tries["C-1"])
	}
	f.answer(t, "C-1", bad)
	f.attempt(t, serverRetryIn*10)
	if got := f.eventsOf(EventEscalate); len(got) != 1 {
		t.Errorf("%d escalate events, want the hand-over at the second try", len(got))
	}
}

// Stopped between writing the hand-over and reopening the task, another run
// still runs it on the target.
func TestAHandoverOutlivesACrashAfterItsEvent(t *testing.T) {
	f := handoverFixture(t, failResponse("500 internal server error"))
	task := f.s.Queue.AllTasks()[0]
	if err := f.s.recordHandover(context.Background(), task, model.BackendClaude, sonnetKey, causeFailed, 1,
		map[string]any{}); err != nil {
		t.Fatal(err)
	}
	f.s.handovers = nil // another process: only the event is left
	f.answers(t, okResponse(), "true")
	if _, err := f.s.Refill(context.Background()); err != nil {
		t.Fatal(err)
	}
	var ran []string
	for _, e := range f.s.inFlight {
		ran = append(ran, e.Route.CLIModel)
	}
	if _, err := f.s.DrainWait(context.Background(), 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if len(ran) != 1 || ran[0] != "claude-sonnet-5" {
		t.Errorf("ran on %v", ran)
	}
}
