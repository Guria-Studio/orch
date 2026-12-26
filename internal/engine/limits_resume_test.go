package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/vcs"
)

// What a queued retry owes outlives the run that queued it, and what a limited
// run leaves unfinished is not a finished run (F31.2).

// handedByASmallRun runs C-1 on a small route with --small: its agent writes
// work, fails, and the task is handed over, which that run does not start. The
// fake agent is then set to succeed, and writes down what it finds.
func handedByASmallRun(t *testing.T, script string, g config.Guard) (*crashFixture, *fakeVCS, string) {
	t.Helper()
	f := newCrashFixture(t, nil)
	smallRoutes(f.reapFixture)
	v := &fakeVCS{createdPR: commentedPR, status: map[string]vcs.CIState{commentedPR: vcs.CISuccess}}
	f.s.Opts.Cfg.Supervision.SmallAttempts = 1
	seen := filepath.Join(f.fakeDir, "seen")
	bad := failResponse("boom")
	write(t, filepath.Join(f.fakeDir, "C-1"+fakeOutExt), bad.out+"\n")
	write(t, filepath.Join(f.fakeDir, "C-1"+fakeExitExt), bad.exitCode)
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "ls > '"+seen+"'; "+script+"\n")
	runPR(t, f, v, g, func(s *Scheduler) { s.Opts.OnlySmall = true })
	ok := okResponse()
	write(t, filepath.Join(f.fakeDir, "C-1"+fakeOutExt), ok.out+"\n")
	write(t, filepath.Join(f.fakeDir, "C-1"+fakeExitExt), ok.exitCode)
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "ls > '"+seen+"'; echo done > done.txt\n")
	f.runID = "run-plain"
	return f, v, seen
}

func readSeen(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) // #nosec G304 -- the test's own file
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTheNextRunGoesOnOverAHandedOverTasksWork(t *testing.T) {
	f, v, seen := handedByASmallRun(t, "echo x > left.txt", config.Guard{})
	runPR(t, f, v, config.Guard{})
	if got := readSeen(t, seen); !strings.Contains(got, "left.txt") {
		t.Errorf("the next agent saw:\n%s\nwant left.txt, which the last one left", got)
	}
}

func TestAPersonsResetStartsAHandedOverTaskClean(t *testing.T) {
	f, v, seen := handedByASmallRun(t, "echo x > left.txt", config.Guard{})
	ctx := context.Background()
	for _, to := range []model.Status{model.StatusBlocked, model.StatusTodo} {
		if err := f.db.Transition(ctx, "C-1", to, state.Note{Author: "operator", Body: "again"}); err != nil {
			t.Fatal(err)
		}
	}
	runPR(t, f, v, config.Guard{})
	if got := readSeen(t, seen); strings.Contains(got, "left.txt") {
		t.Errorf("the next agent saw:\n%s\nwant a clean start after the reset", got)
	}
}

func TestTheNextRunDoesNotBringBackWorkSetAside(t *testing.T) {
	g := config.Guard{Secrets: "block"}
	f, v, seen := handedByASmallRun(t, "echo 'const t = \""+guardFakeToken+"\"' > secret.ts", g)
	runPR(t, f, v, g)
	if got := readSeen(t, seen); strings.Contains(got, "secret.ts") {
		t.Errorf("the next agent saw the work set aside:\n%s", got)
	}
}

func TestADeadlineWithAPRStillOnCIIsNotAFinishedRun(t *testing.T) {
	f := newCrashFixture(t, nil)
	v := &fakeVCS{createdPR: commentedPR, status: map[string]vcs.CIState{commentedPR: vcs.CIPending}}
	f.pollsCI = true
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "printf 'new\\n' > feature.txt; sleep 2\n")
	runPR(t, f, v, config.Guard{}, func(s *Scheduler) { s.Opts.StopAfter = time.Second })

	events, err := f.db.AllEvents(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	ends := 0
	for _, e := range events {
		switch e.EventType {
		case EventSprintDone:
			t.Error("sprint_done written with a task still on CI")
		case EventRunEnded:
			ends++
			if e.Extra["reason"] != endStopped || e.Extra["detail"] != detailStopAfter {
				t.Errorf("run_ended = %v, want stopped, stop-after", e.Extra)
			}
		}
	}
	if ends != 1 {
		t.Errorf("run_ended written %d times", ends)
	}
}

// A re-verify running at the deadline is waited for, and its result acted on.
func TestAReverifyRunningAtTheDeadlineIsCollected(t *testing.T) {
	f, _, _ := conflictFixture(t, false)
	f.s.Verifier = &resultVerifier{results: []VerifyResult{{}}}
	var held func()
	f.poller.spawn = func(run func()) { held = run }
	poll := func() {
		t.Helper()
		f.poller.lastPoll = time.Time{}
		if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
			t.Fatalf("Poll: %v", err)
		}
	}
	poll()
	if held == nil {
		t.Fatal("no re-verify was started")
	}
	f.s.deadline = f.s.now().Add(-time.Second)
	if !f.poller.verifying(t.Context(), f.s) {
		t.Error("the run does not wait for the re-verify")
	}
	held()
	poll()
	if f.poller.verifying(t.Context(), f.s) || len(f.poller.reverifying) != 0 {
		t.Errorf("the re-verify was not collected: %v", f.poller.reverifying)
	}
}

func TestOnlySmallWithNothingSmallSaysSo(t *testing.T) {
	f := smallOnly(t, []model.Task{task("N-1", 1, "claude/opus")}, map[string]fakeResponse{"N-1": okResponse()})
	if _, err := f.run(t, nil); err != nil {
		t.Fatal(err)
	}
	f.endedOnce(t)
	var detail any
	for _, e := range f.backend.events {
		if e.eventType == EventRunEnded {
			detail = e.extra["detail"]
		}
	}
	if detail != detailNothingSmall {
		t.Errorf("run_ended detail = %v, want %q", detail, detailNothingSmall)
	}
}

// Work committed before any guard read it, as a verify send-back leaves at the
// end of a run, is read before it is carried on.
func TestTheNextRunReadsTheWorkBeforeCarryingItOn(t *testing.T) {
	f, v, seen := handedByASmallRun(t, "echo 'const t = \""+guardFakeToken+"\"' > secret.ts", config.Guard{})
	runPR(t, f, v, config.Guard{Secrets: "block"})
	if got := readSeen(t, seen); strings.Contains(got, "secret.ts") {
		t.Errorf("the next agent saw work the guard blocks:\n%s", got)
	}
}

// Nobody is there at night to merge two branches: the work is kept aside and
// the task starts from the base, as a fresh worktree does.
func TestABranchThatDivergedDoesNotBlockTheOwedRetry(t *testing.T) {
	f, v, seen := handedByASmallRun(t, "echo x > left.txt", config.Guard{})
	root := f.s.Opts.Cwd
	theirs := strings.TrimSpace(gitText(t, root, "-c", "user.name=a", "-c", "user.email=a@b.test", "commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "theirs"))
	gitRun(t, root, "push", "-q", "origin", theirs+":refs/heads/orch/C-1")
	runPR(t, f, v, config.Guard{})
	if got := readSeen(t, seen); strings.Contains(got, "left.txt") {
		t.Errorf("the agent did not start from the base:\n%s", got)
	}
	row, err := f.db.Task(context.Background(), "C-1")
	if err != nil {
		t.Fatal(err)
	}
	if row.Status == model.StatusBlocked {
		t.Errorf("the task is blocked: %s", row.Comments)
	}
	if got := gitText(t, root, "log", "--format=", "--name-only", "--branches=orch/C-1-salvage*"); !strings.Contains(got, "left.txt") {
		t.Errorf("the earlier work is not kept on a salvage branch: %q", got)
	}
}

// The next run does what the same run would have done: the third attempt's
// escalation starts from the base, a hand-over goes on over the work.
func TestAnEscalationOfTheAttemptOwesNoContinuation(t *testing.T) {
	for cause, want := range map[string]bool{causeAttempt: false, causeFailed: true} {
		t.Run(cause, func(t *testing.T) {
			f := newCrashFixture(t, nil)
			rec := StateRecorder{Backend: f.db}
			for _, e := range []struct {
				event string
				extra map[string]any
			}{
				{EventDispatch, map[string]any{}},
				{EventFail, map[string]any{"reason": "boom"}},
				{EventEscalate, map[string]any{"cause": cause}},
				{EventRetry, map[string]any{"reason": "boom"}},
			} {
				if err := rec.AppendEngineEvent(context.Background(), f.runID, e.event, "C-1", "claude", e.extra); err != nil {
					t.Fatal(err)
				}
			}
			_, owed, err := f.s.owedRetry(context.Background(), "C-1")
			if err != nil || owed != want {
				t.Errorf("owed = %v, %v; want %v", owed, err, want)
			}
		})
	}
}

// The next run's agent reads what the local verify said, not only the
// hand-over's one line of it.
func TestTheNextRunsAgentReadsWhatTheVerifySaid(t *testing.T) {
	const output = "--- FAIL: TestPort (0.00s)"
	failure := "orch's local verify ran `sh verify.sh` in your working dir and it failed (exit status 1):\n\n```\n" + output + "\n```\n"
	f := newCrashFixture(t, nil)
	smallRoutes(f.reapFixture)
	v := &fakeVCS{createdPR: commentedPR, status: map[string]vcs.CIState{commentedPR: vcs.CISuccess}}
	verifier := &scriptedVerifier{
		answers:  []string{failure, failure, failure},
		findings: []VerifyFinding{{Severity: "blocking", File: "port.go", Line: 3, Title: "the port is never closed"}},
	}
	ok := okResponse()
	write(t, filepath.Join(f.fakeDir, "C-1"+fakeOutExt), ok.out+"\n")
	write(t, filepath.Join(f.fakeDir, "C-1"+fakeExitExt), ok.exitCode)
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "echo x >> left.txt\n")
	runPR(t, f, v, config.Guard{}, func(s *Scheduler) { s.Opts.OnlySmall, s.Verifier = true, verifier })
	f.runID = "run-plain"
	runPR(t, f, v, config.Guard{})

	got := readSeen(t, filepath.Join(f.s.Opts.StateDir, "prompts", "run-plain", "C-1.txt"))
	for _, want := range []string{"still failing after the agent's retries", output, "port.go:3 the port is never closed"} {
		if !strings.Contains(got, want) {
			t.Errorf("the next run's prompt lacks %q:\n%s", want, got)
		}
	}
}
