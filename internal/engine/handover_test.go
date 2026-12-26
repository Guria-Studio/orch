package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/state"
)

const sonnetKey = "claude/sonnet"

// smallRoutes makes the fixture's one route small and gives the router a
// sonnet one to hand its task to.
func smallRoutes(f *reapFixture) {
	small := route(model.BackendClaude, "haiku", false)
	small.TaskSize = strp(model.TaskSizeSmall)
	f.s.Routes["claude/opus"] = small
	f.s.Routes[sonnetKey] = route(model.BackendClaude, "claude-sonnet-5", false)
}

func handoverFixture(t *testing.T, response fakeResponse) *reapFixture {
	t.Helper()
	response.out += "\n"
	f := newReapFixture(t, []model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": response}, SchedulerOptions{})
	smallRoutes(f)
	return f
}

// later dispatches and drains an hour on, past every backoff.
func (f *reapFixture) later(t *testing.T) {
	t.Helper()
	before := f.s.now
	f.s.now = func() time.Time { return before().Add(time.Hour) }
	f.runOnce(t)
}

// handedOver is the extra of every escalate event of C-1.
func (f *reapFixture) handedOver() []map[string]any {
	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	var out []map[string]any
	for _, e := range f.backend.events {
		if e.eventType == EventEscalate && e.taskID == "C-1" {
			out = append(out, e.extra)
		}
	}
	return out
}

// wantHandover checks the one hand-over and the attempt it left queued.
func (f *reapFixture) wantHandover(t *testing.T, cause string) {
	t.Helper()
	got := f.handedOver()
	if len(got) != 1 || got[0]["cause"] != cause || got[0]["to_route"] != sonnetKey || got[0]["from_route"] != "claude/opus" {
		t.Fatalf("escalate events = %v, want one of cause %s to %s", got, cause, sonnetKey)
	}
	q := f.s.RetryQueue()
	if len(q) != 1 || q[0].Route.CLIModel != "claude-sonnet-5" {
		t.Fatalf("retry queue = %d items, want one on the target", len(q))
	}
}

// wantSameRoute checks that the task waits for another attempt where it was.
func (f *reapFixture) wantSameRoute(t *testing.T) {
	t.Helper()
	if got := f.handedOver(); len(got) != 0 {
		t.Fatalf("escalate events = %v, want none yet", got)
	}
	q := f.s.RetryQueue()
	if len(q) != 1 || q[0].Route.CLIModel != "haiku" {
		t.Fatalf("retry queue = %d items, want one on the small route", len(q))
	}
}

func (f *reapFixture) wantBlockedWithoutHandover(t *testing.T) {
	t.Helper()
	if status, _ := f.s.Queue.Status("C-1"); status != model.StatusBlocked {
		t.Errorf("status = %s, want blocked", status)
	}
	if got := f.handedOver(); len(got) != 0 {
		t.Errorf("escalate events = %v, want none", got)
	}
}

func TestHandoverAfterTwoFailedAttempts(t *testing.T) {
	f := handoverFixture(t, failResponse("500 internal server error"))
	f.runOnce(t)
	f.wantSameRoute(t)
	f.later(t)
	f.wantHandover(t, causeFailed)

	// The target gets its own attempts, numbered on from the small route's,
	// and no second hand-over.
	f.later(t)
	if q := f.s.RetryQueue(); len(q) != 1 || q[0].Attempt != 4 {
		t.Fatalf("retry queue = %d items, want the target's second attempt, number 4", len(q))
	}
	f.later(t)
	if status, _ := f.s.Queue.Status("C-1"); status != model.StatusBlocked {
		t.Errorf("status = %s, want blocked after the target's two attempts", status)
	}
	if n := len(f.handedOver()); n != 1 {
		t.Errorf("%d hand-overs, want one", n)
	}
}

func TestHandoverAtOnceWithOneAttemptAllowed(t *testing.T) {
	f := handoverFixture(t, failResponse("500 internal server error"))
	one := 1
	f.s.Opts.Cfg.Retry.Transient.MaxAttempts = &one
	f.runOnce(t)
	f.wantHandover(t, causeFailed)
}

func TestConflictDispatchesDoNotUseATry(t *testing.T) {
	f := handoverFixture(t, failResponse("500 internal server error"))
	// The third dispatch of the task, the first that failed.
	f.s.retryQueue = append(f.s.retryQueue, RetryItem{
		Task: task("C-1", 1, "claude/opus"), Route: f.s.Routes["claude/opus"], Attempt: 3, EarliestAt: f.s.now(),
	})
	f.runOnce(t)
	f.wantSameRoute(t)
}

func TestHandoverAtOnceAfterATimeout(t *testing.T) {
	tk := task("C-1", 1, "claude/opus")
	tk.EstimateHours = 0.0004 // ≈ 2.2s at 1.5×
	f := newReapFixture(t, []model.Task{tk}, map[string]fakeResponse{"C-1": okResponse()}, SchedulerOptions{})
	smallRoutes(f)
	// Still writing when killed: elsewhere it would get twice the time.
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "while true; do echo tick; sleep 0.05; done")

	f.runOnce(t)

	f.wantHandover(t, causeTimeout)
}

func TestNoHandoverForARateLimit(t *testing.T) {
	f := handoverFixture(t, failResponse("429 rate limit"))
	f.runOnce(t)
	f.wantSameRoute(t)
	f.later(t)
	f.wantBlockedWithoutHandover(t)
}

func TestNoHandoverForAPermissionFailure(t *testing.T) {
	f := handoverFixture(t, failResponse("401 Unauthorized"))
	f.runOnce(t)
	f.wantBlockedWithoutHandover(t)
}

func TestWhichFailuresAreATry(t *testing.T) {
	plain := route(model.BackendClaude, "haiku", false)
	drift := plain
	drift.FallbackCLIModel = strp("haiku-old")
	fallen := drift
	fallen.CLIModel = "haiku-old"
	for _, f := range []providers.Failure{providers.FailureTransient, providers.FailureParser, providers.FailureOther, providers.FailureVersionDrift} {
		if !countsAsTry(plain, f) {
			t.Errorf("%s is not a try", f)
		}
	}
	for _, f := range []providers.Failure{providers.FailureRateLimit, providers.FailurePermission, providers.FailureBudget, providers.FailureIDSpoof, providers.FailureServerDown, providers.FailureTimeout, ""} {
		if countsAsTry(plain, f) {
			t.Errorf("%q is a try", f)
		}
	}
	if countsAsTry(drift, providers.FailureVersionDrift) {
		t.Error("a drift with a fallback model left is a try")
	}
	if !countsAsTry(fallen, providers.FailureVersionDrift) {
		t.Error("a drift on the fallback model itself is not a try")
	}
}

type offProviders string

func (o offProviders) ProviderStates(context.Context) ([]state.ProviderState, error) {
	return []state.ProviderState{{Backend: string(o), Disabled: true}}, nil
}

func TestTheOrderOfTheHandoverTarget(t *testing.T) {
	f := handoverFixture(t, okResponse())
	f.s.Routes["codex/big"] = route(model.BackendCodex, "gpt", false)
	f.s.Routes["opencode/x"] = route(model.BackendOpencode, "x", false)
	other := f.s.Routes["claude/opus"]
	f.s.Routes["a/small-sonnet"] = other

	target := func(want string) {
		t.Helper()
		key, got, ok := f.s.handoverTarget(context.Background(), f.s.Routes["claude/opus"], "claude/opus")
		if want == "" {
			if ok {
				t.Errorf("target = %s, want none", key)
			}
			return
		}
		if !ok || key != want || got.EscalationModel != nil {
			t.Errorf("target = %q, %v, want %s", key, ok, want)
		}
	}
	setSmall := func(escalation string, list ...string) {
		small := other
		if escalation != "" {
			small.EscalationModel = strp(escalation)
		}
		f.s.Routes["claude/opus"] = small
		f.s.Opts.Cfg.Supervision.HandoverTo = list
	}

	target(sonnetKey)
	setSmall("", "a/small-sonnet", "gone", "opencode/x")
	target("opencode/x")
	setSmall("codex/big", "opencode/x")
	target("codex/big")
	setSmall("a/small-sonnet", "opencode/x")
	target("opencode/x")

	// A provider turned off, or over budget, is passed over in its list.
	setSmall("", "opencode/x", "codex/big")
	f.s.Providers = offProviders("opencode")
	target("codex/big")
	f.s.Providers = nil
	f.s.Budget = cappedBudget{blocked: "claude", now: time.Now, reset: time.Now().Add(time.Hour)}
	setSmall("")
	target("codex/big")
	// All of them: the first one, which waits at the usual gates.
	f.s.Budget = &stubBudget{}
	target(sonnetKey)

	f.s.Budget = nil
	delete(f.s.Routes, sonnetKey)
	target("codex/big")
	delete(f.s.Routes, "codex/big")
	target("")
}

func TestNoRouteToHandItToBlocks(t *testing.T) {
	f := handoverFixture(t, failResponse("500 internal server error"))
	delete(f.s.Routes, sonnetKey)
	f.runOnce(t)
	f.later(t)

	f.wantBlockedWithoutHandover(t)
	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	for _, e := range f.backend.events {
		reason, _ := e.extra["reason"].(string)
		if e.eventType == EventFail && strings.Contains(reason, model.NoHandoverRoute+": set escalation_model on the route or supervision.handover_to") {
			return
		}
	}
	t.Error("no fail event says what to set")
}

func TestNoRouteReasonKeepsWhatToSet(t *testing.T) {
	got := noRoute(strings.Repeat("x", 2*reasonLimit))
	if len([]rune(got)) != reasonLimit || !strings.HasSuffix(got, "supervision.handover_to") {
		t.Errorf("reason of %d runes, want %d ending in what to set", len([]rune(got)), reasonLimit)
	}
}

type noEscalate struct{ *fakeBackend }

func (b noEscalate) AppendEngineEvent(ctx context.Context, run, kind, task, backend string, extra map[string]any) error {
	if kind == EventEscalate {
		return errors.New("disk full")
	}
	return b.fakeBackend.AppendEngineEvent(ctx, run, kind, task, backend, extra)
}

func TestAHandoverThatCannotBeRecordedBlocks(t *testing.T) {
	f := handoverFixture(t, failResponse("500 internal server error"))
	f.s.Backend = noEscalate{f.backend}
	f.runOnce(t)
	f.later(t)

	f.wantBlockedWithoutHandover(t)
	if n := len(f.s.RetryQueue()); n != 0 {
		t.Errorf("%d attempts queued", n)
	}
}

func TestATaskAcceptedWhileItWaitsForItsHandoverIsNotDispatched(t *testing.T) {
	f := handoverFixture(t, failResponse("500 internal server error"))
	f.runOnce(t)
	f.later(t)
	f.wantHandover(t, causeFailed)

	f.backend.mu.Lock()
	f.backend.status["C-1"] = model.StatusDone
	before := len(f.backend.events)
	f.backend.mu.Unlock()
	f.later(t)

	if status, _ := f.s.Queue.Status("C-1"); status != model.StatusDone {
		t.Errorf("status = %s, want done", status)
	}
	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	if len(f.backend.events) != before || len(f.s.RetryQueue()) != 0 {
		t.Error("an accepted task was dispatched again")
	}
}

func TestAGoneTargetIsChosenAgain(t *testing.T) {
	f := handoverFixture(t, okResponse())
	f.backend.events = append(f.backend.events, recordedEvent{eventType: EventEscalate, taskID: "C-1",
		extra: map[string]any{"from_route": "claude/opus", "to_route": "claude/gone", "cause": causeVerify}})

	f.runOnce(t)

	got := f.handedOver()
	if len(got) != 2 || got[1]["to_route"] != sonnetKey || got[1]["cause"] != causeVerify {
		t.Fatalf("escalate events = %v, want a second one to %s", got, sonnetKey)
	}
	if status, _ := f.s.Queue.Status("C-1"); status != model.StatusDone {
		t.Errorf("status = %s, want done on the new target", status)
	}
}

func TestAFailedVerifyHandsOverWithItsFeedback(t *testing.T) {
	v := &scriptedVerifier{answers: []string{"`go test ./...` failed:\nFAIL TestLogin"}}
	f, _ := verifyFixture(t, v, 2)
	smallRoutes(f)

	f.runOnce(t)
	f.wantSameRoute(t)
	f.later(t)
	f.wantHandover(t, causeVerify)

	feedback, err := os.ReadFile(filepath.Join(f.s.retryWorktree["C-1"], CIFeedbackFile)) // #nosec G304 -- a temp dir this test made
	if err != nil || !strings.Contains(string(feedback), "FAIL TestLogin") {
		t.Errorf("feedback = %q, %v, want the failure where the next agent works", feedback, err)
	}
}

// leavesWork is a small task whose agent runs script and then answers with a
// transient failure.
func leavesWork(t *testing.T, script string) *reapFixture {
	t.Helper()
	f, _ := verifyFixture(t, &scriptedVerifier{answers: []string{""}}, 2)
	smallRoutes(f)
	bad := failResponse("500 internal server error")
	write(t, filepath.Join(f.fakeDir, "C-1"+fakeOutExt), bad.out+"\n")
	write(t, filepath.Join(f.fakeDir, "C-1"+fakeExitExt), bad.exitCode)
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), script)
	return f
}

func (f *reapFixture) wantKeptWork(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(f.s.retryWorktree["C-1"], "left.txt")); err != nil {
		t.Errorf("the next agent does not find the work: %v", err)
	}
}

func TestTheNextAgentFindsTheWorkOfAFailedAttempt(t *testing.T) {
	f := leavesWork(t, "echo x > left.txt")
	f.runOnce(t)
	f.later(t)
	f.wantHandover(t, causeFailed)
	f.wantKeptWork(t)
}

func TestTheNextAgentFindsTheWorkOfATimedOutAttempt(t *testing.T) {
	f := leavesWork(t, "echo x > left.txt; sleep 30")
	tk := f.s.Queue.AllTasks()[0]
	tk.EstimateHours = 0.0004
	q, err := NewTaskQueue([]model.Task{tk})
	if err != nil {
		t.Fatal(err)
	}
	f.s.Queue = q

	f.runOnce(t)

	f.wantHandover(t, causeTimeout)
	f.wantKeptWork(t)
}

func TestAHandoverWhoseWorkCannotBeCommittedBlocks(t *testing.T) {
	f := leavesWork(t, "echo x > left.txt")
	hook := filepath.Join(f.s.Opts.Cwd, ".git", "hooks", "pre-commit")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil { // #nosec G306 -- a hook git must run
		t.Fatal(err)
	}
	one := 1
	f.s.Opts.Cfg.Retry.Transient.MaxAttempts = &one

	f.runOnce(t)

	f.wantBlockedWithoutHandover(t)
}
