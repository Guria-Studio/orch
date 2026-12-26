package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
)

// TaskEvents is the fake's side of the mark.
func (b *fakeBackend) TaskEvents(_ context.Context, taskID string) ([]state.Event, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []state.Event
	for _, e := range b.events {
		if e.taskID == taskID {
			out = append(out, state.Event{EventType: e.eventType, TaskID: e.taskID, Extra: e.extra})
		}
	}
	return out, nil
}

// resultVerifier answers each call with the next result, then the last one.
type resultVerifier struct {
	mu      sync.Mutex
	results []VerifyResult
	reqs    []VerifyRequest
}

func (v *resultVerifier) Verify(_ context.Context, req VerifyRequest) VerifyResult {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.reqs = append(v.reqs, req)
	return v.results[min(len(v.reqs), len(v.results))-1]
}

const failedLogin = "orch's local verify ran the E2E tests. 1 of 3 E2E tests failed:\n\n- login works (tests/e2e/login.spec.ts:3)\n  Error: nope\n"

func e2eFailure() VerifyResult {
	return VerifyResult{Failure: failedLogin, E2EFailed: true, HeadSHA: "aaa"}
}

func editedTest() VerifyResult {
	return VerifyResult{Failure: "E2E test files were changed after a test failed: tests/e2e/login.spec.ts",
		NeedsPerson: []string{"tests/e2e/login.spec.ts"}, HeadSHA: "bbb"}
}

// TestAnEditedE2ETestBlocksWithoutARetry: the send-backs left are not used,
// and the reason says which test failed, which file changed and what to do.
func TestAnEditedE2ETestBlocksWithoutARetry(t *testing.T) {
	v := &resultVerifier{results: []VerifyResult{e2eFailure(), editedTest()}}
	f, _ := verifyFixture(t, v, 5)
	f.s.Opts.Cfg.Verify.E2ESmoke = []string{"smoke"}

	f.runOnce(t)
	f.runOnce(t)

	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusBlocked {
		t.Fatalf("status = %q, want blocked", got)
	}
	if len(v.reqs) != 2 || v.reqs[0].E2EMarked || !v.reqs[1].E2EMarked || v.reqs[1].E2EFailedHead != "aaa" {
		t.Errorf("requests = %+v, want the second one marked at the failed commit", v.reqs)
	}
	events, _ := f.backend.TaskEvents(context.Background(), "C-1")
	var extra map[string]any
	for _, e := range events {
		if e.EventType == EventVerifyFailed {
			extra = e.Extra
		}
	}
	if extra["sent_back"] != false || !slices.Equal(extra["needs_person"].([]string), []string{"tests/e2e/login.spec.ts"}) {
		t.Errorf("verify_failed = %v", extra)
	}
	reason := f.backend.transitionNote("C-1")
	for _, want := range []string{"tests/e2e/login.spec.ts", "login works", "git diff main...orch/C-1",
		"orch task set --id C-1 --status todo"} {
		if !strings.Contains(reason, want) {
			t.Errorf("reason = %q, want %q in it", reason, want)
		}
	}
	if strings.Contains(reason, "ccept") || len([]rune(reason)) > reasonLimit {
		t.Errorf("reason = %q, want no promise of Accept, within the limit", reason)
	}
}

// The mark is set by an E2E failure and ended only by a passed verify in which
// the E2E really ran.
func TestTheE2EMarkEndsOnlyWhenTheE2ERanAndPassed(t *testing.T) {
	v := &resultVerifier{}
	f, _ := verifyFixture(t, v, 5)
	f.s.Opts.Cfg.Verify.E2ESmoke = []string{"smoke"}
	entry := &InFlight{Task: model.Task{ID: "C-1"}}
	record := func(res VerifyResult, sentBack bool) {
		f.s.recordVerify(context.Background(), entry, &res, false, sentBack)
	}
	marked := func(after string, want bool, head string) {
		t.Helper()
		got, gotHead, _ := f.s.e2eMark("C-1")
		if got != want || gotHead != head {
			t.Errorf("after %s: mark = %v at %q, want %v at %q", after, got, gotHead, want, head)
		}
	}

	record(VerifyResult{Failure: "lint"}, true)
	marked("a lint failure", false, "")
	record(e2eFailure(), true)
	marked("an E2E failure", true, "aaa")
	record(VerifyResult{Failure: "lint", HeadSHA: "ccc"}, true)
	marked("a lint failure", true, "aaa")
	record(editedTest(), false)
	marked("a block for an edited test", true, "aaa")
	record(VerifyResult{HeadSHA: "ddd"}, false)
	marked("a pass whose E2E did not run", true, "aaa")
	record(VerifyResult{HeadSHA: "eee", E2ERan: true}, false)
	marked("a pass where the E2E ran", false, "")

	f.s.Opts.Cfg.Verify.E2ESmoke = nil
	record(e2eFailure(), true)
	marked("without e2e_smoke", false, "")
}

// TestAReverifyThatFailsTheE2ERecordsIt: the re-verify of a PR's merge records
// its E2E failure, and an edited test blocks without asking the agent.
func TestAReverifyThatFailsTheE2ERecordsIt(t *testing.T) {
	for _, c := range []struct {
		name    string
		res     VerifyResult
		blocked bool
	}{
		{"an E2E failure", e2eFailure(), false},
		{"an edited test", editedTest(), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, _, _ := conflictFixture(t, false)
			f.s.Opts.Cfg.Verify.E2ESmoke = []string{"smoke"}
			f.s.Verifier = &resultVerifier{results: []VerifyResult{c.res}}
			f.poller.spawn = func(run func()) { run() }

			if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
				t.Fatalf("Poll: %v", err)
			}

			extra := f.backend.eventExtra("C-2", EventVerifyFailed)
			if extra == nil {
				t.Fatalf("events = %v, want a verify_failed", f.backend.eventTypes("C-2"))
			}
			if c.res.E2EFailed && (extra["e2e_failed"] != true || extra["head_sha"] != "aaa" || extra["sent_back"] != true) {
				t.Errorf("verify_failed = %v", extra)
			}
			status, _ := f.s.Queue.Status("C-2")
			if (status == model.StatusBlocked) != c.blocked {
				t.Errorf("status = %q, blocked want %v", status, c.blocked)
			}
			if c.blocked && len(f.s.retryQueueIDs()) != 0 {
				t.Error("the agent was asked again")
			}
		})
	}
}

// transitionNote is the note of a task's last move.
func (b *fakeBackend) transitionNote(taskID string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	note := ""
	for _, n := range b.notes {
		if strings.HasPrefix(n, taskID+"=") {
			note = n
		}
	}
	return note
}

// A PR's re-verify that passes with the E2E run ends the mark, as any pass
// does: an honest later change of that test is not blocked for an old failure.
func TestAReverifyThatRunsTheE2EAndPassesEndsTheMark(t *testing.T) {
	f, _, _ := conflictFixture(t, false)
	f.s.Opts.Cfg.Verify.E2ESmoke = []string{"smoke"}
	f.s.Verifier = &resultVerifier{results: []VerifyResult{{E2ERan: true}}}
	f.poller.spawn = func(run func()) { run() }
	f.s.recordVerify(context.Background(), &InFlight{Task: model.Task{ID: "C-2"}}, new(e2eFailure()), false, true)

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}

	if marked, _, _ := f.s.e2eMark("C-2"); marked {
		t.Errorf("events = %v, want the mark ended", f.backend.eventTypes("C-2"))
	}
}

// The tests that failed are kept since the last good pass, by the suite they
// failed in, and no more than the cap of them.
func TestTheFailedTestsAreKeptUntilAGoodPass(t *testing.T) {
	f, _ := verifyFixture(t, &resultVerifier{}, 5)
	f.s.Opts.Cfg.Verify.E2ESmoke = []string{"smoke"}
	record := func(res VerifyResult) {
		f.s.recordVerify(context.Background(), &InFlight{Task: model.Task{ID: "C-1"}}, &res, false, true)
	}
	failed := func(suite string, tests ...string) VerifyResult {
		res := e2eFailure()
		res.E2EFailedTests, res.E2E = tests, &E2ESummary{Suite: suite}
		return res
	}
	want := func(smoke, full []string) {
		t.Helper()
		var req VerifyRequest
		f.s.fillE2EMark(&req, "C-1")
		if !slices.Equal(req.E2EFailedSmoke, smoke) || !slices.Equal(req.E2EFailedFull, full) {
			t.Errorf("smoke = %q, full = %q; want %q, %q", req.E2EFailedSmoke, req.E2EFailedFull, smoke, full)
		}
	}

	record(failed("smoke", "a"))
	record(failed("full", "b"))
	record(failed("smoke", "a", "c"))
	want([]string{"a", "c"}, []string{"b"})
	record(VerifyResult{E2ERan: true})
	want(nil, nil)

	many := make([]string, 80)
	for i := range many {
		many[i] = fmt.Sprintf("t%02d", i)
	}
	record(failed("smoke", many...))
	want(many[:maxFailedTests], nil)

	// As the database gives the event back.
	record(VerifyResult{E2ERan: true})
	record(e2eFailure())
	if err := f.backend.AppendEngineEvent(context.Background(), "", EventVerifyFailed, "C-1", "claude",
		map[string]any{"e2e_failed": true, "suite": "full", "e2e_failed_tests": []any{"d"}}); err != nil {
		t.Fatal(err)
	}
	want(nil, []string{"d"})
}

// A test that did not run is told as such, with the names.
func TestAFailedTestThatDidNotRunBlocksSayingSo(t *testing.T) {
	v := &resultVerifier{results: []VerifyResult{{Failure: "did not run", HeadSHA: "bbb",
		NeedsPerson: []string{"tests/shop.spec.ts"}, NotRun: []string{"tests/shop.spec.ts › pays"}}}}
	f, _ := verifyFixture(t, v, 5)
	f.s.Opts.Cfg.Verify.E2ESmoke = []string{"smoke"}

	f.runOnce(t)

	reason := f.backend.transitionNote("C-1")
	for _, want := range []string{"did not run", "tests/shop.spec.ts › pays", "orch task set --id C-1 --status todo"} {
		if !strings.Contains(reason, want) {
			t.Errorf("reason = %q, want %q in it", reason, want)
		}
	}
	if strings.Contains(reason, "changed after it failed") {
		t.Errorf("reason = %q, says a file changed", reason)
	}
}
