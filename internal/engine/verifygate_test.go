package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/contract"
	bundle "github.com/Guria-Studio/orch/internal/evidence"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// scriptedVerifier answers each call with the next failure in its script,
// "" for a pass, and repeats the last answer once the script runs out. It
// records the worktree of every call.
type scriptedVerifier struct {
	mu      sync.Mutex
	answers []string
	dirs    []string
	envs    [][]string
	// e2e is returned with every answer; artifacts records each call's
	// ArtifactsDir.
	e2e       *E2ESummary
	artifacts []string
	// findings come back with every failing answer.
	findings []VerifyFinding
	// attempts records each call's Attempt.
	attempts []int
	// reqs records every request; unavailable comes back as every answer's
	// ReviewUnavailable.
	reqs        []VerifyRequest
	unavailable string
	// reviewS comes back as every answer's ReviewDurationS.
	reviewS float64
	// opinion comes back with every answer whose review was not skipped.
	opinion *contract.JudgeOpinion
}

func (v *scriptedVerifier) Verify(_ context.Context, req VerifyRequest) VerifyResult {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.dirs = append(v.dirs, req.Dir)
	v.envs = append(v.envs, req.Env)
	v.artifacts = append(v.artifacts, req.ArtifactsDir)
	v.attempts = append(v.attempts, req.Attempt)
	v.reqs = append(v.reqs, req)
	i := min(len(v.dirs), len(v.answers)) - 1
	res := VerifyResult{Failure: v.answers[i], E2E: v.e2e, Commands: []VerifyCommand{{Command: "go test ./...", DurationS: 1.5}}, Reviewer: "gemini", ReviewDurationS: v.reviewS}
	if v.unavailable != "" {
		res.Reviewer, res.ReviewUnavailable = "", v.unavailable
	}
	if res.Failure != "" {
		res.Findings = v.findings
	}
	if !req.SkipReview {
		res.Opinion = v.opinion
	}
	return res
}

// blockingVerifier passes everything, once release is closed: a verify that
// is still going while the test looks. started gets one value per call.
type blockingVerifier struct {
	started, release chan struct{}
}

func newBlockingVerifier() *blockingVerifier {
	return &blockingVerifier{started: make(chan struct{}, 8), release: make(chan struct{})}
}

func (v *blockingVerifier) Verify(context.Context, VerifyRequest) VerifyResult {
	v.started <- struct{}{}
	<-v.release
	return VerifyResult{}
}

func (v *blockingVerifier) waitStarted(t *testing.T) {
	t.Helper()
	select {
	case <-v.started:
	case <-time.After(30 * time.Second):
		t.Fatal("the verify never started")
	}
}

// verifyFixture is a reap fixture over a real repository with a bare
// origin, in worktree mode, with v as the verifier.
func verifyFixture(t *testing.T, v Verifier, maxAttempts int) (*reapFixture, string) {
	t.Helper()
	// A newline after the output, as a real CLI prints: every attempt of a
	// run appends to the same log, and the retry's line must parse.
	ok := okResponse()
	ok.out += "\n"
	f := newReapFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": ok},
		SchedulerOptions{WorktreeMode: true, BaseBranch: "main"})
	root := f.s.Opts.Cwd
	remote := filepath.Join(t.TempDir(), "remote.git")
	gitRun(t, "", "init", "-q", "--bare", remote)
	gitRun(t, root, "init", "-q")
	gitRun(t, root, "symbolic-ref", "HEAD", "refs/heads/main")
	write(t, filepath.Join(root, "README.md"), "initial\n")
	gitRun(t, root, "add", "-A")
	gitRun(t, root, "commit", "-q", "-m", "initial")
	gitRun(t, root, "remote", "add", "origin", remote)
	gitRun(t, root, "push", "-q", "origin", "main")
	f.s.Worktree = NewWorktreeManager(worktree.NewManager(root, true))
	f.s.Verifier = v
	f.s.Opts.Cfg.Verify.MaxAttempts = maxAttempts
	return f, remote
}

func remoteBranchFiles(t *testing.T, remote, branch string) (string, bool) {
	t.Helper()
	// #nosec G204 -- fixed git subcommand on a temp repo this test made.
	out, err := exec.Command("git", "-C", remote, "ls-tree", "--name-only", branch).CombinedOutput()
	if err != nil {
		return "", false
	}
	return string(out), true
}

// TestVerifyFailureSendsTheTaskBackToItsWorktree: work the local verify
// fails is not pushed; the task goes back to its agent in the same worktree
// with the failure to read, and the work is pushed once it passes.
func TestVerifyFailureSendsTheTaskBackToItsWorktree(t *testing.T) {
	v := &scriptedVerifier{answers: []string{"`go test ./...` failed:\nFAIL TestLogin", ""}}
	f, remote := verifyFixture(t, v, 2)
	ctx := context.Background()

	f.runOnce(t)

	if _, pushed := remoteBranchFiles(t, remote, "orch/C-1"); pushed {
		t.Error("work that failed the verify was pushed")
	}
	if got := f.backend.eventTypes("C-1"); !contains(got, EventVerifyFailed) {
		t.Errorf("events = %v, want a verify_failed", got)
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusTodo {
		t.Errorf("status = %q, want todo for the send-back", got)
	}
	wt := v.dirs[0]
	feedback, err := os.ReadFile(filepath.Join(wt, CIFeedbackFile)) // #nosec G304 -- a temp dir this test made
	if err != nil {
		t.Fatalf("the kept worktree has no feedback file: %v", err)
	}
	if !strings.Contains(string(feedback), "FAIL TestLogin") {
		t.Errorf("feedback = %q, want the failure", feedback)
	}

	if _, err := f.s.Refill(ctx); err != nil {
		t.Fatalf("Refill: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(f.s.Opts.StateDir, "prompts", f.s.Opts.RunID, "C-1.txt")) // #nosec G304 -- a temp dir this test made
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "Working dir: "+wt+"\n") || !strings.Contains(string(body), "READ FIRST "+CIFeedbackFile) {
		t.Errorf("the retry prompt does not send the agent back to %s with the feedback:\n%s", wt, body)
	}
	if _, err := f.s.DrainWait(ctx, 30*time.Second); err != nil {
		t.Fatalf("DrainWait: %v", err)
	}

	if len(v.dirs) != 2 || v.dirs[1] != wt {
		t.Errorf("verified in %v, want the same worktree twice", v.dirs)
	}
	// The checks run as the task: its slot is what keeps two tasks' apps
	// off the same port.
	for i, env := range v.envs {
		if !slices.Contains(env, "ORCH_TASK_ID=C-1") || !slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "ORCH_TASK_SLOT=") }) {
			t.Errorf("verify %d ran without the task's environment: %v", i+1, env)
		}
	}
	files, pushed := remoteBranchFiles(t, remote, "orch/C-1")
	if !pushed {
		t.Fatal("work that passed the verify was not pushed")
	}
	if strings.Contains(files, CIFeedbackFile) {
		t.Errorf("the pushed branch carries the feedback file: %q", files)
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusDone {
		t.Errorf("status = %q, want done", got)
	}
}

// TestVerifyIsToldTheAttempt: the verifier is told which attempt it checks,
// 1 then 2 after a send-back, so the review's spend row is named after it
// (#470).
func TestVerifyIsToldTheAttempt(t *testing.T) {
	v := &scriptedVerifier{answers: []string{"`go test ./...` failed", ""}}
	f, _ := verifyFixture(t, v, 2)
	ctx := context.Background()

	f.runOnce(t)
	if _, err := f.s.Refill(ctx); err != nil {
		t.Fatalf("Refill: %v", err)
	}
	if _, err := f.s.DrainWait(ctx, 30*time.Second); err != nil {
		t.Fatalf("DrainWait: %v", err)
	}
	if !slices.Equal(v.attempts, []int{1, 2}) {
		t.Errorf("attempts = %v, want [1 2]", v.attempts)
	}
}

// TestVerifyBlocksOnceTheSendBacksAreUsedUp: an agent that cannot pass is
// blocked with the failure, and nothing is pushed.
func TestVerifyBlocksOnceTheSendBacksAreUsedUp(t *testing.T) {
	v := &scriptedVerifier{answers: []string{"`make test` failed:\nboom"}}
	f, remote := verifyFixture(t, v, 1)

	f.runOnce(t)
	f.runOnce(t)

	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusBlocked {
		t.Fatalf("status = %q, want blocked", got)
	}
	if len(v.dirs) != 2 {
		t.Errorf("verified %d times, want the attempt and its one send-back", len(v.dirs))
	}
	if _, pushed := remoteBranchFiles(t, remote, "orch/C-1"); pushed {
		t.Error("work that never passed the verify was pushed")
	}
	reason, _ := f.backend.eventExtra("C-1", EventFail)["reason"].(string)
	if !strings.Contains(reason, "local verify still failing") || !strings.Contains(reason, "`make test` failed") {
		t.Errorf("block reason = %q, want the verify failure", reason)
	}
}

// TestVerifyStartIsRecordedBeforeTheVerdict is #992: the attempt's outcome is
// written only after the verify, so while it ran nothing said the agent had
// finished, and an orch that died there left no trace of it. The event is in
// the database while the verify is still going.
func TestVerifyStartIsRecordedBeforeTheVerdict(t *testing.T) {
	v := newBlockingVerifier()
	f, _ := verifyFixture(t, v, 2)
	ctx := context.Background()

	if _, err := f.s.Refill(ctx); err != nil {
		t.Fatalf("Refill: %v", err)
	}
	v.waitStarted(t)
	if got, want := f.backend.eventTypes("C-1"), []string{EventDispatch, EventVerifyStarted}; !slices.Equal(got, want) {
		t.Errorf("events during the verify = %v, want %v", got, want)
	}
	extra := f.backend.eventExtra("C-1", EventVerifyStarted)
	close(v.release)
	if _, err := f.s.DrainWait(ctx, 30*time.Second); err != nil {
		t.Fatalf("DrainWait: %v", err)
	}

	out := f.backend.finishes[0]
	if extra["attempt"] != 1 || extra["agent_duration_s"] != out.Duration.Seconds() ||
		extra["agent_exited_at"] != utcSecond(out.StartedAt.Add(out.Duration)) {
		t.Errorf("verify_started = %v, want attempt 1 and the exit the outcome records (%v after %v)", extra, out.Duration, out.StartedAt)
	}
}

// slowDispatchBackend holds the dispatch record until proceed is closed, then
// fails it when err is set: a locked database.
type slowDispatchBackend struct {
	*fakeBackend
	entered, proceed chan struct{}
	err              error
}

func (b *slowDispatchBackend) RecordDispatchAndEvent(ctx context.Context, runID string, d Dispatch, sp *Spawned, attempt int) error {
	close(b.entered)
	<-b.proceed
	if b.err != nil {
		return b.err
	}
	return b.fakeBackend.RecordDispatchAndEvent(ctx, runID, d, sp, attempt)
}

// waitExited waits for the supervisor to have waited for the child; the test
// must not call Wait itself, which would do the supervisor's job.
func waitExited(t *testing.T, sp *Spawned) {
	t.Helper()
	tick, deadline := time.NewTicker(5*time.Millisecond), time.After(30*time.Second)
	defer tick.Stop()
	for !sp.Exited() {
		select {
		case <-tick.C:
		case <-deadline:
			t.Fatal("nobody waited for the child")
		}
	}
}

// TestASlowOrFailedDispatchRecordStillSupervises (#992): the child is waited
// for while its dispatch is still being written, so a locked database does
// not stretch the task's timeout; verify_started waits for that record, and a
// record that fails costs the row, not the task.
func TestASlowOrFailedDispatchRecordStillSupervises(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		events []string
	}{
		{"slow", nil, []string{EventDispatch, EventVerifyStarted}},
		{"failed", errors.New("database is locked"), []string{EventVerifyStarted}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := newBlockingVerifier()
			f, _ := verifyFixture(t, v, 2)
			b := &slowDispatchBackend{fakeBackend: f.backend, entered: make(chan struct{}), proceed: make(chan struct{}), err: tc.err}
			f.s.Backend = b
			ctx := context.Background()

			refilled := make(chan error, 1)
			go func() {
				_, err := f.s.Refill(ctx)
				refilled <- err
			}()
			<-b.entered
			var sp *Spawned
			for _, e := range f.s.inFlight { // Refill is parked in the record
				sp = e.Spawned
			}
			waitExited(t, sp)
			if got := f.backend.eventTypes("C-1"); len(got) != 0 {
				t.Errorf("events before the dispatch was recorded = %v, want none", got)
			}

			close(b.proceed)
			if err := <-refilled; err != nil {
				t.Fatalf("Refill: %v", err)
			}
			v.waitStarted(t)
			if got := f.backend.eventTypes("C-1"); !slices.Equal(got, tc.events) {
				t.Errorf("events = %v, want %v", got, tc.events)
			}
			close(v.release)
			if n, err := f.s.DrainWait(ctx, 30*time.Second); err != nil || n != 1 {
				t.Fatalf("DrainWait = %d, %v; want the task reaped", n, err)
			}
			if got := f.backend.eventTypes("C-1"); !contains(got, EventSuccess) {
				t.Errorf("events = %v, want the outcome", got)
			}
		})
	}
}

// There is no verify to announce when it is off, nor when the agent failed or
// ran out of time: only a clean exit's work is verified.
func TestNoVerifyStartWithoutAVerify(t *testing.T) {
	for _, tc := range []struct {
		name    string
		setup   func(f *reapFixture)
		outcome string
	}{
		{"verify off", func(f *reapFixture) { f.s.Verifier = nil }, EventSuccess},
		{"agent failed", func(f *reapFixture) {
			r := failResponse("api_error")
			write(t, filepath.Join(f.fakeDir, "C-1.out"), r.out)
			write(t, filepath.Join(f.fakeDir, "C-1.exit"), r.exitCode)
		}, EventFail},
		{"agent timed out", func(f *reapFixture) {
			write(t, filepath.Join(f.fakeDir, "C-1.sleep"), "120")
			f.s.Opts.TimeoutMultiplier = 0.3 / 3600 // of the task's one hour: 300 ms
		}, EventTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := &scriptedVerifier{answers: []string{""}}
			f, _ := verifyFixture(t, v, 2)
			tc.setup(f)
			f.runOnce(t)
			got := f.backend.eventTypes("C-1")
			if contains(got, EventVerifyStarted) || len(v.reqs) != 0 {
				t.Errorf("events = %v after %d verifies, want neither a verify nor its start", got, len(v.reqs))
			}
			if !contains(got, tc.outcome) {
				t.Errorf("events = %v, want %s", got, tc.outcome)
			}
		})
	}
}

// TestVerifyStartIsAnEventTheDatabaseTakes: the event types are a closed list
// and an unknown one is refused at the write.
func TestVerifyStartIsAnEventTheDatabaseTakes(t *testing.T) {
	rec := StateRecorder{Backend: openBackend(t)}
	if err := rec.AppendEngineEvent(context.Background(), "run-1", EventVerifyStarted, "B-020", "claude", map[string]any{"attempt": 1}); err != nil {
		t.Error(err)
	}
}

// TestVerifyRecordsHowLongTheReviewTook (#992): on the verdict's event and in
// the attempt's evidence, whether the review completed or not; absent when no
// review was asked for.
func TestVerifyRecordsHowLongTheReviewTook(t *testing.T) {
	for _, tc := range []struct {
		name, failure, unavailable, event string
		seconds                           float64
	}{
		{"passed", "", "", EventVerifyPassed, 42.5},
		{"unavailable", "", "codex's review timed out: no answer in 10m0s", EventVerifyPassed, 600},
		{"failed", "the review asks for changes", "", EventVerifyFailed, 42.5},
		{"no review", "", "", EventVerifyPassed, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _ := verifyFixture(t, &scriptedVerifier{answers: []string{tc.failure}, unavailable: tc.unavailable, reviewS: tc.seconds}, 1)
			f.runOnce(t)

			extra := f.backend.eventExtra("C-1", tc.event)
			got, ok := extra["review_duration_s"]
			if ok != (tc.seconds > 0) || (ok && got != tc.seconds) {
				t.Errorf("%s review_duration_s = %v (present %v), want %v", tc.event, got, ok, tc.seconds)
			}
			path, _ := extra["evidence"].(string)
			raw, err := os.ReadFile(filepath.Join(f.s.Opts.StateDir, filepath.FromSlash(path))) // #nosec G304 -- a temp dir this test made
			if err != nil {
				t.Fatalf("evidence: %v", err)
			}
			var m bundle.Manifest
			if err := json.Unmarshal(raw, &m); err != nil {
				t.Fatal(err)
			}
			if m.Review == nil || m.Review.DurationS != tc.seconds {
				t.Errorf("evidence review = %+v, want %v seconds", m.Review, tc.seconds)
			}
		})
	}
}

// TestVerifyRecordsItsVerdicts is #463: a failing verify records the
// review's findings uncut next to the reason it cut, sent back or blocking;
// a passing one records verify_passed with what ran and who reviewed.
func TestVerifyRecordsItsVerdicts(t *testing.T) {
	var findings []VerifyFinding
	for i := 1; i <= 12; i++ {
		findings = append(findings, VerifyFinding{Severity: "blocking", File: "app.go", Line: i, Title: fmt.Sprintf("finding %d", i), Detail: strings.Repeat("x", 100)})
	}
	v := &scriptedVerifier{answers: []string{"the review asks for changes", ""}, findings: findings}
	f, _ := verifyFixture(t, v, 2)

	f.runOnce(t)
	f.runOnce(t)

	failed := f.backend.eventExtra("C-1", EventVerifyFailed)
	if got, _ := failed["findings"].([]VerifyFinding); len(got) != 12 || got[11] != findings[11] {
		t.Errorf("verify_failed findings = %v, want all 12", failed["findings"])
	}
	if failed["reason"] != "the review asks for changes" || failed["attempt"] != 1 || failed["sent_back"] != true {
		t.Errorf("verify_failed = %v", failed)
	}
	passed := f.backend.eventExtra("C-1", EventVerifyPassed)
	if passed == nil {
		t.Fatalf("events = %v, want a verify_passed", f.backend.eventTypes("C-1"))
	}
	if cmds, _ := passed["commands"].([]VerifyCommand); passed["attempt"] != 2 || passed["reviewer"] != "gemini" || len(cmds) != 1 || cmds[0].DurationS != 1.5 {
		t.Errorf("verify_passed = %v", passed)
	}

	// The attempt that runs out of send-backs records its findings too.
	blocked := &scriptedVerifier{answers: []string{"still wrong"}, findings: findings[:1]}
	f, _ = verifyFixture(t, blocked, 0)
	f.s.Opts.Cfg.Verify.MaxAttempts = 1
	f.runOnce(t)
	f.runOnce(t)
	var last map[string]any
	f.backend.mu.Lock()
	for _, e := range f.backend.events {
		if e.eventType == EventVerifyFailed {
			last = e.extra
		}
	}
	f.backend.mu.Unlock()
	if last["sent_back"] != false || last["attempt"] != 2 || last["findings"] == nil {
		t.Errorf("the blocking verify_failed = %v, want attempt 2, not sent back, with its findings", last)
	}
}

// TestNoVerifierPushesAsBefore: without verify.enabled a clean exit is
// pushed straight away, as it always was.
func TestNoVerifierPushesAsBefore(t *testing.T) {
	f, remote := verifyFixture(t, nil, 0)
	f.s.Verifier = nil

	f.runOnce(t)

	if _, pushed := remoteBranchFiles(t, remote, "orch/C-1"); !pushed {
		t.Error("a clean exit was not pushed")
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusDone {
		t.Errorf("status = %q, want done", got)
	}
}

// TestE2EResultsAreRecordedPerAttempt: each verified attempt's E2E run is an
// e2e_report event with its counts and report, the one the dashboard lists,
// and every attempt keeps its files in a directory of its own.
func TestE2EResultsAreRecordedPerAttempt(t *testing.T) {
	v := &scriptedVerifier{answers: []string{"1 of 3 E2E tests failed", ""}, e2e: &E2ESummary{Passed: 2, Failed: 1, Report: "/state/report.json"}}
	f, _ := verifyFixture(t, v, 2)

	f.runOnce(t)
	f.runOnce(t)

	var reports []map[string]any
	f.backend.mu.Lock()
	for _, e := range f.backend.events {
		if e.taskID == "C-1" && e.eventType == EventE2EReport {
			reports = append(reports, e.extra)
		}
	}
	f.backend.mu.Unlock()
	if len(reports) != 2 {
		t.Fatalf("e2e_report events = %v, want one per attempt", reports)
	}
	for i, r := range reports {
		if r["attempt"] != i+1 || r["passed"] != 2 || r["failed"] != 1 || r["report"] != "/state/report.json" {
			t.Errorf("e2e_report %d = %v", i+1, r)
		}
	}
	want := []string{
		E2EArtifactsDir(f.s.Opts.StateDir, f.s.Opts.RunID, "C-1", 1),
		E2EArtifactsDir(f.s.Opts.StateDir, f.s.Opts.RunID, "C-1", 2),
	}
	if !slices.Equal(v.artifacts, want) {
		t.Errorf("artifacts dirs = %v, want %v", v.artifacts, want)
	}
}

// TestDispatchGrantsTheDatabaseDir is #387's engine half: every dispatch asks
// its provider to let the agent write the directory that holds orch.db, which
// is outside a worktree and, with state.sqlite_path, may be outside the state
// dir too. Without DBDir it is the state dir, where the database lives by
// default.
func TestDispatchGrantsTheDatabaseDir(t *testing.T) {
	for _, tc := range []struct {
		name, dbDir string
		want        func(stateDir string) string
	}{
		{"database elsewhere", "/srv/orch-db", func(string) string { return "/srv/orch-db" }},
		{"default layout", "", func(stateDir string) string { return stateDir }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newReapFixture(t,
				[]model.Task{task("C-1", 1, "claude/opus")},
				map[string]fakeResponse{"C-1": okResponse()},
				SchedulerOptions{DBDir: tc.dbDir})
			if _, err := f.s.Refill(context.Background()); err != nil {
				t.Fatalf("Refill: %v", err)
			}
			t.Cleanup(func() { _, _ = f.s.DrainWait(context.Background(), 30*time.Second) })
			var got []string
			for _, e := range f.s.inFlight {
				got = e.Dispatch.Req.WritableDirs
			}
			if want := []string{tc.want(f.s.Opts.StateDir)}; !slices.Equal(got, want) {
				t.Errorf("WritableDirs = %v, want %v", got, want)
			}
		})
	}
}

// A provider whose child is orch itself (acp's bridge) reads the run's
// config.yaml, which `orch run --config` may have put anywhere (#642).
func TestDispatchNamesTheRunsConfig(t *testing.T) {
	f := newReapFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()},
		SchedulerOptions{ConfigPath: "/p/alt.yaml"})
	if _, err := f.s.Refill(context.Background()); err != nil {
		t.Fatalf("Refill: %v", err)
	}
	t.Cleanup(func() { _, _ = f.s.DrainWait(context.Background(), 30*time.Second) })
	for _, e := range f.s.inFlight {
		if got := e.Dispatch.Req.ConfigPath; got != "/p/alt.yaml" {
			t.Errorf("Req.ConfigPath = %q, want /p/alt.yaml", got)
		}
	}
	if len(f.s.inFlight) != 1 {
		t.Fatalf("in flight = %d, want 1", len(f.s.inFlight))
	}
}

// TestVerifyIsToldWhatTheTaskAsked (#539): the verifier gets the task's title,
// description and specRef, for the reviewer to check the change against.
func TestVerifyIsToldWhatTheTaskAsked(t *testing.T) {
	f, _, _, _ := prFixture(t)
	v := &scriptedVerifier{answers: []string{""}}
	f.s.Verifier = v

	f.runOnce(t)

	if len(v.reqs) != 1 {
		t.Fatalf("verified %d times, want 1", len(v.reqs))
	}
	if r := v.reqs[0]; r.Title != "Wire the webhook" || r.SpecRef != "specs/f1.md#T1" {
		t.Errorf("request title %q, specRef %q; want the task's", r.Title, r.SpecRef)
	}
}

// TestUnavailableReviewIsSaidInThePR (#539): work whose review could not run
// is published, and its PR and verify event say it was not reviewed.
func TestUnavailableReviewIsSaidInThePR(t *testing.T) {
	f, _, v, _ := prFixture(t)
	f.s.Verifier = &scriptedVerifier{answers: []string{""}, unavailable: "gemini's review failed twice: boom"}

	f.runOnce(t)

	if v.prHead != "orch/C-1" {
		t.Fatalf("no PR was opened (head %q)", v.prHead)
	}
	if !strings.Contains(v.prBody, "Not reviewed") || !strings.Contains(v.prBody, "gemini's review failed twice: boom") {
		t.Errorf("PR body does not say the review was unavailable:\n%s", v.prBody)
	}
	if !strings.Contains(f.backend.extraOf("C-1", EventVerifyPassed), "gemini's review failed twice: boom") {
		t.Errorf("the verify_passed event does not carry review_unavailable")
	}
}

// TestVerifiedWorkLeavesItsEvidence is #520's phase 1: every verified
// attempt leaves a manifest in the task's history, its verify event points
// at it, and the attempt that is pushed becomes the task's evidence.json, at
// a path that does not name the run.
func TestVerifiedWorkLeavesItsEvidence(t *testing.T) {
	v := &scriptedVerifier{answers: []string{"`make test` failed", ""}, e2e: &E2ESummary{Passed: 3}}
	f, remote := verifyFixture(t, v, 2)

	f.runOnce(t)
	if m, err := bundle.Read(f.s.Opts.StateDir, "C-1"); err != nil || m != nil {
		t.Fatalf("evidence after a failed verify = %+v, %v; want none yet (nothing was pushed)", m, err)
	}
	f.runOnce(t)

	if _, pushed := remoteBranchFiles(t, remote, "orch/C-1"); !pushed {
		t.Fatal("the passing attempt was not pushed")
	}
	m, err := bundle.Read(f.s.Opts.StateDir, "C-1")
	if err != nil || m == nil {
		t.Fatalf("evidence = %v, %v; want the pushed attempt's", m, err)
	}
	if m.Verdict != bundle.VerdictPassed || m.Attempt != 2 || m.RunID != f.s.Opts.RunID || m.Title == "" ||
		len(m.Checks) != 1 || m.Checks[0].Command != "go test ./..." || m.Review == nil || m.Review.Reviewer != "gemini" ||
		m.E2E == nil || m.E2E.Passed != 3 || m.E2E.Dir != filepath.ToSlash(filepath.Join("e2e", f.s.Opts.RunID, "C-1", "attempt-2")) {
		t.Errorf("evidence = %+v", m)
	}
	history, err := os.ReadDir(filepath.Join(f.s.Opts.StateDir, "evidence", "C-1", "history"))
	if err != nil || len(history) != 2 {
		t.Fatalf("history = %v, %v; want both verified attempts", history, err)
	}
	failed, _ := f.backend.eventExtra("C-1", EventVerifyFailed)["evidence"].(string)
	passed, _ := f.backend.eventExtra("C-1", EventVerifyPassed)["evidence"].(string)
	if failed != "evidence/C-1/history/"+bundle.HistoryName(f.s.Opts.RunID, 1) ||
		passed != "evidence/C-1/history/"+bundle.HistoryName(f.s.Opts.RunID, 2) {
		t.Errorf("verify events point at %q and %q, want each attempt's manifest", failed, passed)
	}
}

// commentingVCS is a fakeVCS that also takes PR comments, as
// *vcs.GitHubProvider does.
type commentingVCS struct {
	*fakeVCS
	comments []string // prURL + "\n" + marker + "\n" + body
}

func (v *commentingVCS) UpsertPRComment(prURL, marker, body string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.comments = append(v.comments, prURL+"\n"+marker+"\n"+body)
	return nil
}

// TestPushedWorkCommentsItsEvidenceOnThePR is #520's phase 3: the PR a
// verified task opens gets the evidence comment, under its marker, with
// evidence.pr_comment on (orch init writes it); none without the key or
// without a verify to show.
func TestPushedWorkCommentsItsEvidenceOnThePR(t *testing.T) {
	on, off := true, false
	for _, tc := range []struct {
		name     string
		verifier Verifier
		setting  *bool
		want     int
	}{
		{"verified", &scriptedVerifier{answers: []string{""}}, &on, 1},
		{"turned off", &scriptedVerifier{answers: []string{""}}, &off, 0},
		// A config from before #520 has no key: an upgrade does not start
		// writing to its PRs (checklist rule 2).
		{"key absent", &scriptedVerifier{answers: []string{""}}, nil, 0},
		{"no verify", nil, &on, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _, v, _ := prFixture(t)
			cv := &commentingVCS{fakeVCS: v}
			f.s.VCS = cv
			f.s.Verifier = tc.verifier
			f.s.Opts.Cfg.Evidence.PRComment = tc.setting

			f.runOnce(t)

			if len(cv.comments) != tc.want {
				t.Fatalf("comments = %q, want %d", cv.comments, tc.want)
			}
			if tc.want == 0 {
				return
			}
			got := cv.comments[0]
			if !strings.HasPrefix(got, "https://github.com/o/r/pull/7\n"+bundle.CommentMarker+"\n"+bundle.CommentMarker) ||
				!strings.Contains(got, "### Evidence — C-1 (attempt 1)") || !strings.Contains(got, "| checks (1 command, 2 s) | ✅ |") {
				t.Errorf("comment = %q", got)
			}
		})
	}
}

// TestWorkThatCannotBeCommittedIsNotPublished (#1026): a commit that fails used
// to be only logged, the branch pushed without the work, and the worktree
// removed with it. Now nothing is verified, pushed or removed, and the block
// says where the work is and why.
func TestWorkThatCannotBeCommittedIsNotPublished(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(f *reapFixture, v *scriptedVerifier)
	}{
		{"verified", func(f *reapFixture, v *scriptedVerifier) { f.s.Verifier = v }},
		{"guarded only", func(f *reapFixture, _ *scriptedVerifier) { f.s.Opts.Cfg.Guard.Secrets = "block" }},
		{"neither", func(*reapFixture, *scriptedVerifier) {}},
		{"landed locally", func(f *reapFixture, _ *scriptedVerifier) { f.s.Opts.LocalMerge = true }},
		{"the agent did not report", func(f *reapFixture, _ *scriptedVerifier) { f.backend.status["C-1"] = model.StatusInProgress }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, remote := verifyFixture(t, nil, 1)
			f.s.Verifier = nil
			write(t, filepath.Join(f.fakeDir, "C-1.sh"), "printf 'new\\n' > feature.txt\n")
			hook := filepath.Join(f.s.Opts.Cwd, ".git", "hooks", "pre-commit")
			// Twice, as one commit is tried: a later one that went through would
			// publish work nobody verified.
			write(t, hook, "#!/bin/sh\ntest -e \"$0.2\" && exit 0\ntest -e \"$0.1\" && touch \"$0.2\"\ntouch \"$0.1\"\necho lint says no >&2\nexit 1\n")
			if err := os.Chmod(hook, 0o700); err != nil { // #nosec G302 -- a hook has to be executable
				t.Fatal(err)
			}
			v := &scriptedVerifier{answers: []string{""}}
			tc.setup(f, v)
			f.runOnce(t)

			if st, _ := f.s.Queue.Status("C-1"); st != model.StatusBlocked || len(v.reqs) != 0 {
				t.Errorf("status = %q after %d verifies, want blocked and none", st, len(v.reqs))
			}
			wt := filepath.Join(f.s.Opts.Cwd+".worktrees", "C-1")
			if _, err := os.Stat(filepath.Join(wt, "feature.txt")); err != nil {
				t.Errorf("the work is gone: %v", err)
			}
			if files, ok := remoteBranchFiles(t, remote, "orch/C-1"); ok {
				t.Errorf("pushed %q, want nothing", files)
			}
			reason, _ := f.backend.eventExtra("C-1", EventFail)["reason"].(string)
			if !strings.Contains(reason, wt) || !strings.Contains(reason, "lint says no") {
				t.Errorf("reason = %q, want one naming %s and what the hook said", reason, wt)
			}
		})
	}
}

// TestAFailedAttemptKeepsWorkThatCannotBeCommitted (#1026): the agent failed,
// so nothing is published; its half-done work is not deleted either.
func TestAFailedAttemptKeepsWorkThatCannotBeCommitted(t *testing.T) {
	f, _ := verifyFixture(t, nil, 1)
	f.s.Verifier = nil
	write(t, filepath.Join(f.fakeDir, "C-1.out"), failResponse("503 service unavailable").out)
	write(t, filepath.Join(f.fakeDir, "C-1.exit"), "1")
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "printf 'half\\n' > feature.txt\n")
	hook := filepath.Join(f.s.Opts.Cwd, ".git", "hooks", "pre-commit")
	write(t, hook, "#!/bin/sh\nexit 1\n")
	if err := os.Chmod(hook, 0o700); err != nil { // #nosec G302 -- a hook has to be executable
		t.Fatal(err)
	}
	f.runOnce(t)
	if _, err := os.Stat(filepath.Join(f.s.Opts.Cwd+".worktrees", "C-1", "feature.txt")); err != nil {
		t.Errorf("the work is gone: %v", err)
	}
}

// TestTheVerifyIsToldWhatTheTaskCloses: on a first run, and on the re-verify
// after the base moved, a task with an id of another form takes the full
// suite; without verify.e2e_smoke the flags stay off.
func TestTheVerifyIsToldWhatTheTaskCloses(t *testing.T) {
	for _, smoke := range [][]string{nil, {"smoke"}} {
		v := &cmdVerifier{cmd: "sh check.sh"}
		var moveBase func()
		v.before = func(call int) {
			if call == 1 {
				moveBase()
			}
		}
		f, _, mb := landFixture(t, v, false)
		moveBase = mb
		f.s.Opts.Cfg.Verify.E2ESmoke = smoke

		f.runOnce(t)

		reqs := v.requests()
		if len(reqs) != 2 {
			t.Fatalf("e2e_smoke %v: verified %d times, want the verify and the re-verify", smoke, len(reqs))
		}
		for i, r := range reqs {
			if r.ClosesPackage || r.ClosesPhase != (smoke != nil) {
				t.Errorf("e2e_smoke %v, verify %d: flags = %v, %v", smoke, i+1, r.ClosesPackage, r.ClosesPhase)
			}
		}
	}
}

// The model that wrote the task reaches the verify, and what it says of Open
// Code Review reaches the event (F30).
func TestVerifyEventKeepsWhatOCRDidNotDo(t *testing.T) {
	f, _, _, _ := prFixture(t)
	v := &resultVerifier{results: []VerifyResult{{
		ScopeUnchecked: "the file list was not checked: why",
		Reviewer:       "ocr", ReviewFallback: "ocr is not installed", SecondReviewer: "codex",
		NotRead:      []contract.UnreadFile{{File: "big.go", Reason: "too_large"}},
		BriefLeftOut: []contract.UnreadFile{{File: "../notes.md", Reason: "outside the repository"}},
	}}}
	f.s.Verifier = v

	f.runOnce(t)

	if len(v.reqs) != 1 || v.reqs[0].WriterModel != "opus" {
		t.Errorf("requests %+v, want the writer's model", v.reqs)
	}
	event := f.backend.extraOf("C-1", EventVerifyPassed)
	for _, want := range []string{"review_fallback", "ocr is not installed", "second_reviewer", "codex", "not_read", "big.go", "brief_left_out", "../notes.md", "scope_unchecked", "was not checked: why"} {
		if !strings.Contains(event, want) {
			t.Errorf("the verify_passed event lacks %q: %s", want, event)
		}
	}
}

// F31.3: only an attempt on a small route is held to the task's file list.
func TestVerifyIsGivenTheFileListOfASmallRoute(t *testing.T) {
	v := &scriptedVerifier{answers: []string{""}}
	f, _ := verifyFixture(t, v, 2)
	dir, _, err := f.s.Worktree.Create(context.Background(), "C-1", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	tk := task("C-1", 1, "claude/opus")
	tk.Files = []string{"app.go"}
	small := model.TaskSizeSmall
	for _, size := range []*string{&small, nil} {
		out := Outcome{Result: providers.Result{Success: true}}
		d := Dispatch{Cwd: dir}
		d.Req.TaskID, d.Req.Route = "C-1", model.RouteEntry{Backend: model.BackendClaude, TaskSize: size}
		f.s.verifyOutcome(tk, d, 1, &out, false)
	}
	if len(v.reqs) != 2 || !slices.Equal(v.reqs[0].ScopeFiles, tk.Files) || v.reqs[1].ScopeFiles != nil || v.reqs[0].StartCommit == "" {
		for _, r := range v.reqs {
			t.Errorf("ScopeFiles = %v, StartCommit = %q", r.ScopeFiles, r.StartCommit)
		}
	}
}
