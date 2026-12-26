package engine

import (
	"context"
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

	"github.com/Guria-Studio/orch/internal/collide"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/vcs"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// ---- Doubles -------------------------------------------------------------

type fakeVCS struct {
	mu sync.Mutex
	// status is what CIStatus answers per PR URL.
	status    map[string]vcs.CIState
	statusErr error
	// prState is what PRState answers per PR URL; a URL not in it is open.
	prState    map[string]vcs.PRState
	prStateErr error
	// prStateCalls counts PRState reads, for the cadence test.
	prStateCalls int
	logs         string
	logsErr      error
	mergeErr     error
	// mergeErrs, when set, answers MergePR in order, one per call; past its
	// end mergeErr answers. For the retry tests (#347).
	mergeErrs []error
	// merged records every MergePR call, so "did not merge" is assertable.
	merged []string

	// The CreatePR side, for the auto-PR tests.
	createdPR string
	createErr error
	created   int
	prHead    string
	prBase    string
	prTitle   string
	prBody    string
}

func (v *fakeVCS) CreatePR(head, base, title, body string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.created++
	v.prHead, v.prBase, v.prTitle, v.prBody = head, base, title, body
	if v.createErr != nil {
		return "", v.createErr
	}
	return v.createdPR, nil
}

func (v *fakeVCS) CIStatus(prURL string) (vcs.CIState, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.statusErr != nil {
		return "", v.statusErr
	}
	return v.status[prURL], nil
}

func (v *fakeVCS) PRState(prURL string) (vcs.PRState, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.prStateCalls++
	if v.prStateErr != nil {
		return "", v.prStateErr
	}
	if st, ok := v.prState[prURL]; ok {
		return st, nil
	}
	return vcs.PROpen, nil
}

func (v *fakeVCS) CILogs(string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.logsErr != nil {
		return "", v.logsErr
	}
	return v.logs, nil
}

func (v *fakeVCS) MergePR(prURL string, _, _ bool) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.merged = append(v.merged, prURL)
	if n := len(v.merged); n <= len(v.mergeErrs) {
		return v.mergeErrs[n-1]
	}
	return v.mergeErr
}

func (v *fakeVCS) mergedPRs() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]string(nil), v.merged...)
}

type fakeCIBackend struct {
	mu         sync.Mutex
	rows       []state.TaskRuntime
	listErr    error
	ciStatuses []string
	increments []string
	// counters is what IncrementCIAttempts hands back, per task.
	counters     map[string]int
	incrementErr error
}

func (b *fakeCIBackend) TasksWithPendingCI(context.Context) ([]state.TaskRuntime, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.listErr != nil {
		return nil, b.listErr
	}
	return append([]state.TaskRuntime(nil), b.rows...), nil
}

func (b *fakeCIBackend) SetTaskCIStatus(_ context.Context, taskID, status string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ciStatuses = append(b.ciStatuses, taskID+"="+status)
	// Like the real filter: a row whose CI resolved is no longer pending.
	if status != CIStatusPending {
		kept := b.rows[:0]
		for _, r := range b.rows {
			if r.ID != taskID {
				kept = append(kept, r)
			}
		}
		b.rows = kept
	}
	return nil
}

func (b *fakeCIBackend) IncrementCIAttempts(_ context.Context, taskID string) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.increments = append(b.increments, taskID)
	if b.incrementErr != nil {
		return 0, b.incrementErr
	}
	b.counters[taskID]++
	return b.counters[taskID], nil
}

func (b *fakeCIBackend) SetCIAttempts(_ context.Context, taskID string, n int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.counters[taskID] = n
	for i := range b.rows {
		if b.rows[i].ID == taskID {
			b.rows[i].CIAttempts = n
		}
	}
	return nil
}

func (b *fakeCIBackend) statuses() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.ciStatuses...)
}

func (b *fakeCIBackend) incremented() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.increments...)
}

// fakeCIWorktree hands back a real directory, so the feedback file is
// actually written and can be read back.
type fakeCIWorktree struct {
	dir         string
	recreateErr error
	recreated   []string
	removed     []string
	// merge is what MergeBase answers: a branch already up to date unless set.
	merge             worktree.MergeResult
	mergeErr, pushErr error
	pushes            int
}

func (w *fakeCIWorktree) MergeBase(context.Context, string, string) (worktree.MergeResult, error) {
	return w.merge, w.mergeErr
}

func (w *fakeCIWorktree) LandLocally(context.Context, string, string, string) (worktree.Landing, error) {
	return worktree.Landing{}, nil
}

func (w *fakeCIWorktree) Push(context.Context, string) error {
	w.pushes++
	return w.pushErr
}

func (w *fakeCIWorktree) Remove(_ context.Context, taskID string) error {
	w.removed = append(w.removed, taskID)
	return nil
}

func (w *fakeCIWorktree) UndoMerge(context.Context, string) error { return nil }

func (w *fakeCIWorktree) Recreate(_ context.Context, taskID string) (string, error) {
	w.recreated = append(w.recreated, taskID)
	if w.recreateErr != nil {
		return "", w.recreateErr
	}
	path := filepath.Join(w.dir, taskID)
	if err := os.MkdirAll(path, 0o750); err != nil {
		return "", err
	}
	return path, nil
}

// strictBackend enforces the same transition legality the real SQLite
// backend does (model.CanTransition), unlike fakeBackend which records
// every Transition call and never rejects one. Issue #251 was only
// reachable through a backend that actually refuses an illegal move — a
// fake that always "succeeds" hides it.
type strictBackend struct {
	mu     sync.Mutex
	status map[string]model.Status
	// failTransitionTo makes a Transition call to that status fail outright,
	// before legality is even checked — for exercising a write failure that
	// is not itself an illegal move (e.g. a locked database).
	failTransitionTo map[model.Status]error
}

func newStrictBackend(initial map[string]model.Status) *strictBackend {
	st := make(map[string]model.Status, len(initial))
	for k, v := range initial {
		st[k] = v
	}
	return &strictBackend{status: st}
}

func (b *strictBackend) RecordDispatchAndEvent(context.Context, string, Dispatch, *Spawned, int) error {
	return nil
}
func (b *strictBackend) RecordExit(context.Context, string, Dispatch, Outcome, int) error {
	return nil
}
func (b *strictBackend) RecordFinish(context.Context, string, Dispatch, Outcome, int) error {
	return nil
}
func (b *strictBackend) AppendEngineEvent(context.Context, string, string, string, string, map[string]any) error {
	return nil
}

func (b *strictBackend) TaskStatus(_ context.Context, taskID string) (model.Status, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	st, ok := b.status[taskID]
	if !ok {
		return model.StatusTodo, nil
	}
	return st, nil
}

func (b *strictBackend) Transition(_ context.Context, taskID string, to model.Status, _ string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.failTransitionTo[to]; err != nil {
		return err
	}
	from, ok := b.status[taskID]
	if !ok {
		from = model.StatusTodo
	}
	if !model.CanTransition(from, to) {
		return fmt.Errorf("%q: %w %s -> %s", taskID, state.ErrIllegalTransition, from, to)
	}
	b.status[taskID] = to
	return nil
}

// ---- Fixture -------------------------------------------------------------

type ciFixture struct {
	*reapFixture
	poller *CIPoller
	vcs    *fakeVCS
	ci     *fakeCIBackend
	wt     *fakeCIWorktree
}

func newCIFixture(t *testing.T, row state.TaskRuntime) *ciFixture {
	t.Helper()
	rf := newReapFixture(t,
		[]model.Task{task(row.ID, 1, "claude/opus")},
		map[string]fakeResponse{row.ID: okResponse()},
		SchedulerOptions{})

	v := &fakeVCS{status: map[string]vcs.CIState{}}
	b := &fakeCIBackend{rows: []state.TaskRuntime{row}, counters: map[string]int{row.ID: row.CIAttempts}}
	w := &fakeCIWorktree{dir: t.TempDir()}

	return &ciFixture{
		reapFixture: rf,
		vcs:         v,
		ci:          b,
		wt:          w,
		poller:      &CIPoller{Provider: v, Backend: b, Worktree: w},
	}
}

func pendingRow(id, prURL string, attempts int) state.TaskRuntime {
	return state.TaskRuntime{
		ID: id, Status: model.StatusInProgress, PRURL: prURL,
		CIStatus: CIStatusPending, CIAttempts: attempts, LastBackend: "claude",
	}
}

// ---- Green CI ------------------------------------------------------------

func TestCISuccessFinishesTheTask(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 0))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CISuccess

	acted, err := f.poller.Poll(context.Background(), f.s)
	if err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if acted != 1 {
		t.Errorf("acted on %d tasks, want 1", acted)
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusDone {
		t.Errorf("status = %q, want done", got)
	}
	if got := f.ci.statuses(); !equalStrings(got, []string{"C-1=success"}) {
		t.Errorf("ci status writes = %v", got)
	}
	if got := f.backend.eventTypes("C-1"); !equalStrings(got, []string{EventCISuccess}) {
		t.Errorf("events = %v, want just ci_success", got)
	}
	// auto_merge is off by default, so nothing was merged.
	if got := f.vcs.mergedPRs(); len(got) != 0 {
		t.Errorf("merged %v with auto-merge off", got)
	}
}

func TestCISuccessAutoMerge(t *testing.T) {
	tests := []struct {
		name      string
		mergeErr  error
		wantEvent string
	}{
		{name: "a merge that works", wantEvent: EventPRAutoMerged},
		{
			// The PR is green and open; a human merging it is a fine
			// outcome, so this is reported rather than retried.
			name:      "a merge that does not",
			mergeErr:  errors.New("branch is not up to date"),
			wantEvent: EventPRAutoMergeFailed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 0))
			f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CISuccess
			f.vcs.mergeErr = tt.mergeErr
			f.poller.AutoMerge = true

			if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
				t.Fatalf("Poll: %v", err)
			}
			if got := f.vcs.mergedPRs(); len(got) != 1 {
				t.Fatalf("merged %v, want one attempt", got)
			}
			events := f.backend.eventTypes("C-1")
			if len(events) != 2 || events[1] != tt.wantEvent {
				t.Errorf("events = %v, want ci_success then %s", events, tt.wantEvent)
			}
			// Either way the task is done: the merge is not what decides it.
			if got, _ := f.s.Queue.Status("C-1"); got != model.StatusDone {
				t.Errorf("status = %q, want done", got)
			}
		})
	}
}

// ---- Red CI --------------------------------------------------------------

// TestCIFailureRedispatchesWithTheLogs: the logs are the whole point of a CI
// retry, so they must reach the worktree the agent will open.
func TestCIFailureRedispatchesWithTheLogs(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 0))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CIFailure
	f.vcs.logs = "FAIL internal/foo: TestBar\n  expected 3, got 4"

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}

	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusTodo {
		t.Errorf("status = %q, want todo so the retry can pick it up", got)
	}
	queued := f.s.RetryQueue()
	if len(queued) != 1 {
		t.Fatalf("retry queue has %d items, want 1", len(queued))
	}
	// CI already took its time; the fix should go in while the logs are
	// fresh, so there is no extra backoff.
	if queued[0].EarliestAt.After(f.s.now()) {
		t.Errorf("the CI retry was given a backoff: %v", queued[0].EarliestAt)
	}
	// The retry pushes to this PR, so its reap must watch it, not open one (#276).
	if got := f.s.ciRetryPR["C-1"]; got != "https://github.com/o/r/pull/1" {
		t.Errorf("remembered retry PR = %q, want the failing PR", got)
	}

	body, err := os.ReadFile(filepath.Join(f.wt.dir, "C-1", CIFeedbackFile)) // #nosec G304 -- a temp dir this test made
	if err != nil {
		t.Fatalf("reading the feedback file: %v", err)
	}
	if !strings.Contains(string(body), "expected 3, got 4") {
		t.Errorf("the feedback file does not carry the logs:\n%s", body)
	}
	if !strings.Contains(string(body), "CI Failure") {
		t.Errorf("the feedback file lost its heading:\n%s", body)
	}
	if !strings.Contains(string(body), "https://github.com/o/r/pull/1") {
		t.Errorf("the feedback file does not name the PR:\n%s", body)
	}

	if got := f.ci.incremented(); len(got) != 0 {
		t.Errorf("incremented = %v before an agent started", got)
	}
	f.start()
	if got := f.ci.incremented(); !equalStrings(got, []string{"C-1"}) {
		t.Errorf("incremented = %v, want C-1", got)
	}
	if got := f.ci.statuses(); !equalStrings(got, []string{"C-1=pending"}) {
		t.Errorf("ci status writes = %v, want it back to pending", got)
	}
	if got := f.backend.eventTypes("C-1"); !equalStrings(got,
		[]string{EventCIRedispatch, EventCIFailureRetry}) {
		t.Errorf("events = %v", got)
	}
}

// TestCIFailureRetryEventCountsTheAttemptJustStarted. Python emits
// `ci_attempts + 1`, not the stored counter — an off-by-one here is only
// visible with ci_max_retries > 1, which is why it gets its own test.
func TestCIFailureRetryEventCountsTheAttemptJustStarted(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 1))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CIFailure
	f.poller.MaxRetries = 3

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}

	f.start()

	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	for _, e := range f.backend.events {
		if e.eventType != EventCIFailureRetry {
			continue
		}
		if got := e.extra["attempt"]; got != 2 {
			t.Errorf("attempt = %v, want 2 — the number the write handed back, not the stored 1", got)
		}
		return
	}
	t.Error("no ci_failure_retry event")
}

// TestCIFailureBlocksOnceTheAttemptsAreUsed.
func TestCIFailureBlocksOnceTheAttemptsAreUsed(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 1))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CIFailure
	f.poller.MaxRetries = 1 // already used

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}

	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusBlocked {
		t.Errorf("status = %q, want blocked", got)
	}
	if len(f.s.RetryQueue()) != 0 {
		t.Error("a task out of CI attempts was queued for retry")
	}
	if got := f.ci.statuses(); !equalStrings(got, []string{"C-1=failure"}) {
		t.Errorf("ci status writes = %v", got)
	}
	if got := f.backend.eventTypes("C-1"); !equalStrings(got, []string{EventCIBlocked}) {
		t.Errorf("events = %v, want just ci_blocked", got)
	}
	if got := f.wt.recreated; len(got) != 0 {
		t.Errorf("recreated %v — a blocked task needs no worktree", got)
	}
}

// #501: a CI job GitHub never started is blocked with that reason at once —
// no agent retry spent on a red the code did not cause.
func TestCINotStartedBlocksWithoutARetry(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 0))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CINotStarted

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}

	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusBlocked {
		t.Errorf("status = %q, want blocked", got)
	}
	if len(f.s.RetryQueue()) != 0 {
		t.Error("an agent retry was queued for a CI job that never ran")
	}
	if got := f.ci.incremented(); len(got) != 0 {
		t.Errorf("CI attempts incremented %v", got)
	}
	for _, e := range f.backend.events {
		if e.eventType == EventCIBlocked && e.extra["reason"] == ciNotStartedReason {
			return
		}
	}
	t.Errorf("no ci_blocked event naming the reason; events = %v", f.backend.eventTypes("C-1"))
}

// TestCIFailureWithNoLogsSaysSo: a provider that hands back no log at all
// must not leave the agent an empty code block (#598): the file names the PR
// and says that nothing was captured, and what to do about it.
func TestCIFailureWithNoLogsSaysSo(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 0))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CIFailure
	f.vcs.logs = "  \n"

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if len(f.s.RetryQueue()) != 1 {
		t.Fatal("want the retry queued")
	}
	body, err := os.ReadFile(filepath.Join(f.wt.dir, "C-1", CIFeedbackFile)) // #nosec G304 -- a temp dir this test made
	if err != nil {
		t.Fatalf("reading the feedback file: %v", err)
	}
	if strings.Contains(string(body), "```") {
		t.Errorf("the feedback file holds a code block with nothing to show:\n%s", body)
	}
	for _, want := range []string{"CI Failure", "https://github.com/o/r/pull/1", vcs.NoCILogNote} {
		if !strings.Contains(string(body), want) {
			t.Errorf("the feedback file lacks %q:\n%s", want, body)
		}
	}
}

// TestCIFailureWithUnreadableLogsStillRetries: a placeholder beats skipping
// the retry, which is Python's choice too.
func TestCIFailureWithUnreadableLogsStillRetries(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 0))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CIFailure
	f.vcs.logsErr = errors.New("gh: rate limited")

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if len(f.s.RetryQueue()) != 1 {
		t.Fatal("want the retry queued despite the missing logs")
	}
	body, err := os.ReadFile(filepath.Join(f.wt.dir, "C-1", CIFeedbackFile)) // #nosec G304 -- a temp dir this test made
	if err != nil {
		t.Fatalf("reading the feedback file: %v", err)
	}
	if !strings.Contains(string(body), "log retrieval failed") {
		t.Errorf("want the placeholder in the file:\n%s", body)
	}
}

// TestCIRedispatchReopensATaskTheAgentAlreadyMarkedDone: #251. The agent
// reports `done` itself (task-finish.sh / orch_set_status) before orch ever
// opens the PR, so by the time CI fails the backend already has the task at
// `done` — which only reopens to `todo` (model.CanTransition), never
// straight to `in-progress`. If the re-dispatch does not make that hop
// explicit, the scheduler's own in-progress transition moments later is
// illegal, the backend rejects it, and the task is left `done` while a new
// agent runs anyway.
func TestCIRedispatchReopensATaskTheAgentAlreadyMarkedDone(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 0))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CIFailure
	strict := newStrictBackend(map[string]model.Status{"C-1": model.StatusDone})
	f.s.Backend = strict

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}

	if len(f.s.RetryQueue()) != 1 {
		t.Fatalf("retry queue has %d items, want 1", len(f.s.RetryQueue()))
	}
	if got, err := strict.TaskStatus(context.Background(), "C-1"); err != nil || got != model.StatusTodo {
		t.Errorf("backend status = %q (err=%v), want todo — otherwise the scheduler's "+
			"next in-progress transition is an illegal move straight from done", got, err)
	}
}

// TestCIBlockReopensATaskTheAgentAlreadyMarkedDone: #251, the same illegal
// move on the other exit — a CI failure out of retries blocks a task the
// backend still has at `done`. `done` -> `blocked` is not in the transition
// table either; only `done` -> `todo` -> `blocked` is legal.
func TestCIBlockReopensATaskTheAgentAlreadyMarkedDone(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 1))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CIFailure
	f.poller.MaxRetries = 1 // already used
	strict := newStrictBackend(map[string]model.Status{"C-1": model.StatusDone})
	f.s.Backend = strict

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}

	if got, err := strict.TaskStatus(context.Background(), "C-1"); err != nil || got != model.StatusBlocked {
		t.Errorf("backend status = %q (err=%v), want blocked — a done task with failed "+
			"CI must not stay done, releasing dependents onto rejected work", got, err)
	}
}

// TestCIRedispatchSkippedWhenReopeningTheTaskFails: redispatch() must not
// queue the retry (or bump the CI-attempts counter) when its own reopen of
// the task to `todo` fails outright — spawning an agent while the backend
// still calls the task `done` is the exact bug #251 was about.
func TestCIRedispatchSkippedWhenReopeningTheTaskFails(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 0))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CIFailure
	strict := newStrictBackend(map[string]model.Status{"C-1": model.StatusDone})
	strict.failTransitionTo = map[model.Status]error{model.StatusTodo: errors.New("database is locked")}
	f.s.Backend = strict

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}

	if len(f.s.RetryQueue()) != 0 {
		t.Errorf("re-dispatched despite failing to reopen the task in the backend")
	}
	if got, err := strict.TaskStatus(context.Background(), "C-1"); err != nil || got != model.StatusDone {
		t.Errorf("backend status = %q (err=%v), want done — unchanged since the reopen failed", got, err)
	}
	if got := f.ci.incremented(); len(got) != 0 {
		t.Errorf("incremented %v for a re-dispatch that was skipped", got)
	}
}

// transitionErrBackend forces its Transition calls to fail in a fixed
// sequence, so transitionThroughTodo's error-wrapping path can be tested
// without wiring up a whole scheduler run.
type transitionErrBackend struct {
	errs []error // consumed in order, one per Transition call
}

func (b *transitionErrBackend) RecordDispatchAndEvent(context.Context, string, Dispatch, *Spawned, int) error {
	return nil
}
func (b *transitionErrBackend) RecordExit(context.Context, string, Dispatch, Outcome, int) error {
	return nil
}
func (b *transitionErrBackend) RecordFinish(context.Context, string, Dispatch, Outcome, int) error {
	return nil
}
func (b *transitionErrBackend) AppendEngineEvent(context.Context, string, string, string, string, map[string]any) error {
	return nil
}
func (b *transitionErrBackend) TaskStatus(context.Context, string) (model.Status, error) {
	return model.StatusDone, nil
}

func (b *transitionErrBackend) Transition(context.Context, string, model.Status, string) error {
	err := b.errs[0]
	b.errs = b.errs[1:]
	return err
}

// TestTransitionThroughTodoWrapsBothErrorsWhenTheReopenAlsoFails: rule 19 —
// an error on the reopen hop must not silently replace the original
// illegal-transition failure it was trying to recover from.
func TestTransitionThroughTodoWrapsBothErrorsWhenTheReopenAlsoFails(t *testing.T) {
	illegal := fmt.Errorf("%q: %w done -> blocked", "C-1", state.ErrIllegalTransition)
	reopenErr := errors.New("database is locked")
	b := &transitionErrBackend{errs: []error{illegal, reopenErr}}

	err := transitionThroughTodo(context.Background(), b, "C-1", model.StatusBlocked, "CI failed")
	if err == nil {
		t.Fatal("want an error")
	}
	if !errors.Is(err, reopenErr) {
		t.Errorf("error does not wrap the reopen failure: %v", err)
	}
	if !strings.Contains(err.Error(), illegal.Error()) {
		t.Errorf("error dropped the original illegal-transition failure: %v", err)
	}
}

// TestCIRedispatchSkippedWhenTheWorktreeCannotBeRecreated: sending the agent
// back with no idea what broke is worse than leaving the task alone.
func TestCIRedispatchSkippedWhenTheWorktreeCannotBeRecreated(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 0))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CIFailure
	f.wt.recreateErr = errors.New("worktree is locked")

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if len(f.s.RetryQueue()) != 0 {
		t.Error("re-dispatched with nowhere to leave the logs")
	}
	// And the counter did NOT move, so the attempt is still available once
	// whatever locked the worktree lets go.
	if got := f.ci.incremented(); len(got) != 0 {
		t.Errorf("incremented %v for a re-dispatch that did not happen", got)
	}
}

// TestCIFailureIgnoredWhileTheRedispatchIsStillRunning (#248). A re-dispatch
// does not push a new commit the instant it starts: the PR head CI reads is
// still describing the OLD failure until the new agent finishes. Without a
// guard, the very next poll sees that same stale failure and re-dispatches
// again — spawning a second live agent for the task and burning the retry
// budget on a failure that was never new.
func TestCIFailureIgnoredWhileTheRedispatchIsStillRunning(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 1))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CIFailure
	f.poller.MaxRetries = 2

	// Simulate a live agent already dispatched for C-1 — the re-dispatch this
	// same failure already caused, per the previous poll.
	task, _ := f.s.Queue.Task("C-1")
	f.s.inFlight[12345] = &InFlight{Task: task}

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}

	if got := f.ci.incremented(); len(got) != 0 {
		t.Errorf("incremented %v — the attempt already in flight must not be double-counted", got)
	}
	if len(f.s.RetryQueue()) != 0 {
		t.Error("queued a second retry while the first agent for this task is still running")
	}
	if got, _ := f.s.Queue.Status("C-1"); got == model.StatusBlocked {
		t.Error("blocked the task while its re-dispatched agent is still running")
	}
	if got := f.backend.eventTypes("C-1"); len(got) != 0 {
		t.Errorf("events = %v, want none — nothing changed since the last poll", got)
	}
}

// TestCIFailureIgnoredWhileAlreadyQueuedForRetry: the same race, one tick
// earlier — the re-dispatch has been queued but the scheduler has not yet
// forked the agent for it (still sitting in the retry queue, not s.inFlight).
func TestCIFailureIgnoredWhileAlreadyQueuedForRetry(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 1))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CIFailure
	f.poller.MaxRetries = 2

	task, _ := f.s.Queue.Task("C-1")
	f.s.retryQueue = append(f.s.retryQueue, RetryItem{Task: task, Attempt: 1, EarliestAt: f.s.now()})

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}

	if got := f.ci.incremented(); len(got) != 0 {
		t.Errorf("incremented %v — already queued for retry", got)
	}
	if len(f.s.RetryQueue()) != 1 {
		t.Errorf("retry queue has %d items, want the original 1", len(f.s.RetryQueue()))
	}
}

// TestCIFailureIgnoredWhileDraining: SIGINT drains an `orch run` — Refill
// stops, so a re-dispatch queued here can never actually start. Treating the
// unchanged failure as new anyway burns the whole retry budget in the couple
// of polls it takes to drain, blocking the task before a human ever sees it
// (#248 comment: "draining after SIGINT").
func TestCIFailureIgnoredWhileDraining(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 1))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CIFailure
	f.poller.MaxRetries = 1 // already used, so ciFailed would otherwise block immediately
	f.s.StartDraining()

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}

	if got, _ := f.s.Queue.Status("C-1"); got == model.StatusBlocked {
		t.Error("blocked the task while draining; nothing can dispatch a fix right now")
	}
	if got := f.ci.incremented(); len(got) != 0 {
		t.Errorf("incremented %v while draining", got)
	}
	if got := f.backend.eventTypes("C-1"); len(got) != 0 {
		t.Errorf("events = %v, want none while draining", got)
	}
}

// ---- No checks at all ----------------------------------------------------

// TestCINoChecksFinishesAfterTheGrace: #233. A repo with no workflow never
// reports a check, and waiting on one forever deadlocked the run — including
// the task meant to add CI. Past the grace the task is done, as it would be
// without auto_pr, and nothing is merged: no check vouched for it.
func TestCINoChecksFinishesAfterTheGrace(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 0))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CINone
	f.poller.AutoMerge = true
	f.poller.PollInterval = time.Second

	now := time.Date(2026, 9, 12, 12, 0, 0, 0, time.UTC)
	f.s.now = func() time.Time { return now }

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}
	now = now.Add(ciNoChecksGrace - time.Second)
	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if got, _ := f.s.Queue.Status("C-1"); got == model.StatusDone {
		t.Fatal("finished inside the grace: a PR opened a moment ago has no checks yet either")
	}

	now = now.Add(time.Second)
	acted, err := f.poller.Poll(context.Background(), f.s)
	if err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if acted != 1 {
		t.Errorf("acted on %d tasks, want 1", acted)
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusDone {
		t.Errorf("status = %q, want done once the grace passed", got)
	}
	if got := f.ci.statuses(); !equalStrings(got, []string{"C-1=" + CIStatusSkipped}) {
		t.Errorf("ci status writes = %v, want skipped", got)
	}
	if got := f.backend.eventTypes("C-1"); !equalStrings(got, []string{EventCINoChecks}) {
		t.Errorf("events = %v, want just ci_no_checks", got)
	}
	if got := f.vcs.mergedPRs(); len(got) != 0 {
		t.Errorf("merged %v with no check to vouch for it", got)
	}
}

// Checks that show up restart the clock: the grace is for a PR that has had
// none the whole time, not one whose CI is between runs.
func TestCINoChecksGraceRestartsWhenChecksAppear(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 0))
	url := "https://github.com/o/r/pull/1"
	now := time.Date(2026, 9, 12, 12, 0, 0, 0, time.UTC)
	f.s.now = func() time.Time { return now }

	poll := func(st vcs.CIState, advance time.Duration) {
		t.Helper()
		now = now.Add(advance)
		f.vcs.mu.Lock()
		f.vcs.status[url] = st
		f.vcs.mu.Unlock()
		if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
			t.Fatalf("Poll: %v", err)
		}
	}
	poll(vcs.CINone, 0)
	poll(vcs.CIPending, ciNoChecksGrace/2)
	poll(vcs.CINone, ciNoChecksGrace/2)
	poll(vcs.CINone, ciNoChecksGrace/2)

	if got, _ := f.s.Queue.Status("C-1"); got == model.StatusDone {
		t.Error("finished although checks were reported inside the grace")
	}
}

// TestCIConflictBlocksTheTask: #236. A conflicting PR gets no workflow run, so
// it must neither wait forever nor pass as a repo without CI. With no conflict
// retry left (#438) the task is blocked, naming the files.
func TestCIConflictBlocksTheTask(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 0))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CIConflict
	f.wt.merge = worktree.MergeResult{Moved: true, Conflicts: []string{"a.go"}}
	n := &recordingNotifier{}
	f.s.Notify = n

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusBlocked {
		t.Errorf("status = %q, want blocked", got)
	}
	if got := f.ci.statuses(); !equalStrings(got, []string{"C-1=" + CIStatusFailure}) {
		t.Errorf("ci status writes = %v, want failure", got)
	}
	if got := f.backend.eventTypes("C-1"); !equalStrings(got, []string{EventCIBlocked}) {
		t.Errorf("events = %v, want ci_blocked", got)
	}
	// Announced with its own reason, not as "blocked after N CI attempts".
	if got := n.ciBlockedList(); len(got) != 0 {
		t.Errorf("announced a conflict as a CI retry block: %v", got)
	}
	if got := n.blockedList(); len(got) != 1 || !strings.Contains(got[0], "conflicts in a.go") {
		t.Errorf("block announcements = %v, want one naming the conflict", got)
	}
}

// ---- A PR settled outside orch -------------------------------------------

// TestMergedPRFinishesTheTask: #255. A PR merged by hand is the change
// accepted, whatever its checks still say. The poller used to go on reading
// them, and a stale red one re-dispatched an agent against a merged PR.
func TestMergedPRFinishesTheTask(t *testing.T) {
	const url = "https://github.com/o/r/pull/1"
	f := newCIFixture(t, pendingRow("C-1", url, 0))
	f.vcs.status[url] = vcs.CIFailure // stale: the PR merged anyway
	f.vcs.prState = map[string]vcs.PRState{url: vcs.PRMerged}
	f.poller.AutoMerge = true
	strict := newStrictBackend(map[string]model.Status{"C-1": model.StatusInProgress})
	f.s.Backend = strict

	acted, err := f.poller.Poll(context.Background(), f.s)
	if err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if acted != 1 {
		t.Errorf("acted on %d tasks, want 1", acted)
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusDone {
		t.Errorf("queue status = %q, want done", got)
	}
	if got, _ := strict.TaskStatus(context.Background(), "C-1"); got != model.StatusDone {
		t.Errorf("backend status = %q, want done", got)
	}
	if got := f.ci.statuses(); !equalStrings(got, []string{"C-1=" + CIStatusSuccess}) {
		t.Errorf("ci status writes = %v, want success", got)
	}
	if len(f.s.RetryQueue()) != 0 {
		t.Error("re-dispatched an agent against a merged PR")
	}
	if got := f.vcs.mergedPRs(); len(got) != 0 {
		t.Errorf("tried to merge %v, which is already merged", got)
	}
}

// TestMergedPRIsRecorded: the event, on the recording backend (the strict one
// above keeps none).
func TestMergedPRIsRecorded(t *testing.T) {
	const url = "https://github.com/o/r/pull/1"
	f := newCIFixture(t, pendingRow("C-1", url, 0))
	f.vcs.prState = map[string]vcs.PRState{url: vcs.PRMerged}

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if got := f.backend.eventTypes("C-1"); !equalStrings(got, []string{EventPRMerged}) {
		t.Errorf("events = %v, want just pr_merged", got)
	}
}

// TestClosedPRBlocksTheTask: #255. A PR closed without merging has no CI to
// wait on (gh errors on one closed with no commits), so the task is blocked
// with a reason naming the PR, instead of being polled forever.
func TestClosedPRBlocksTheTask(t *testing.T) {
	const url = "https://github.com/o/r/pull/1"
	f := newCIFixture(t, pendingRow("C-1", url, 0))
	f.vcs.statusErr = errors.New("gh pr checks: no commits")
	f.vcs.prState = map[string]vcs.PRState{url: vcs.PRClosed}
	n := &recordingNotifier{}
	f.s.Notify = n

	acted, err := f.poller.Poll(context.Background(), f.s)
	if err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if acted != 1 {
		t.Errorf("acted on %d tasks, want 1", acted)
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusBlocked {
		t.Errorf("status = %q, want blocked", got)
	}
	if got := f.ci.statuses(); !equalStrings(got, []string{"C-1=" + CIStatusFailure}) {
		t.Errorf("ci status writes = %v, want failure", got)
	}
	f.backend.mu.Lock()
	events := append([]recordedEvent(nil), f.backend.events...)
	f.backend.mu.Unlock()
	if len(events) != 1 || events[0].eventType != EventCIBlocked ||
		events[0].extra["reason"] != "PR closed without merging: "+url {
		t.Errorf("events = %+v, want ci_blocked with the closed PR as its reason", events)
	}
	// The webhook says why: a closed PR, not "blocked after N CI attempts".
	if got := n.ciBlockedList(); len(got) != 0 {
		t.Errorf("announced a closed PR as a CI retry block: %v", got)
	}
	if got := n.blockedList(); len(got) != 1 || !strings.Contains(got[0], "PR closed without merging: "+url) {
		t.Errorf("block announcements = %v, want one naming the closed PR", got)
	}
}

// TestClosedPRBlocksATaskTheAgentMarkedDone: the agent reported the task done
// before the PR opened, and done -> blocked goes through todo (#251).
func TestClosedPRBlocksATaskTheAgentMarkedDone(t *testing.T) {
	const url = "https://github.com/o/r/pull/1"
	f := newCIFixture(t, pendingRow("C-1", url, 0))
	f.vcs.prState = map[string]vcs.PRState{url: vcs.PRClosed}
	strict := newStrictBackend(map[string]model.Status{"C-1": model.StatusDone})
	f.s.Backend = strict

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if got, _ := strict.TaskStatus(context.Background(), "C-1"); got != model.StatusBlocked {
		t.Errorf("backend status = %q, want blocked", got)
	}
}

// TestPRStateIsReadOnlyWhenCIcannotSettleIt: a green PR is finished by CI
// alone, a pending one is asked about at most every prStateEvery, and a red
// one is asked at once, before any re-dispatch against a PR that may be
// merged. Asking on every poll doubled the gh calls.
func TestPRStateIsReadOnlyWhenCIcannotSettleIt(t *testing.T) {
	const url = "https://github.com/o/r/pull/1"

	green := newCIFixture(t, pendingRow("C-1", url, 0))
	green.vcs.status[url] = vcs.CISuccess
	if _, err := green.poller.Poll(context.Background(), green.s); err != nil {
		t.Fatal(err)
	}
	if green.vcs.prStateCalls != 0 {
		t.Errorf("a green PR read its state %d times, want 0", green.vcs.prStateCalls)
	}

	f := newCIFixture(t, pendingRow("C-1", url, 0))
	f.vcs.status[url] = vcs.CIPending
	now := f.s.now()
	f.s.now = func() time.Time { return now }
	poll := func(after time.Duration) {
		t.Helper()
		now = now.Add(after)
		if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
			t.Fatal(err)
		}
	}
	poll(0)
	poll(time.Minute)
	poll(time.Minute)
	if f.vcs.prStateCalls != 1 {
		t.Errorf("a pending PR read its state %d times in 2 minutes, want 1", f.vcs.prStateCalls)
	}
	poll(prStateEvery)
	if f.vcs.prStateCalls != 2 {
		t.Errorf("after %s, state reads = %d, want 2", prStateEvery, f.vcs.prStateCalls)
	}

	f.vcs.status[url] = vcs.CIFailure
	f.vcs.prState = map[string]vcs.PRState{url: vcs.PRMerged}
	poll(time.Minute)
	if f.vcs.prStateCalls != 3 {
		t.Errorf("a red PR within the window read its state %d times in total, want 3", f.vcs.prStateCalls)
	}
	if len(f.s.RetryQueue()) != 0 {
		t.Error("re-dispatched against a PR that was merged")
	}
}

// TestUnknownPRStateLeavesTheTaskToCI: a provider that cannot tell (GitLab),
// or a read that fails, changes nothing. CI still decides, as before.
func TestUnknownPRStateLeavesTheTaskToCI(t *testing.T) {
	for name, stateErr := range map[string]error{
		"unsupported":  vcs.ErrPRStateUnsupported,
		"read failure": errors.New("gh: connection reset"),
	} {
		t.Run(name, func(t *testing.T) {
			const url = "https://github.com/o/r/pull/1"
			f := newCIFixture(t, pendingRow("C-1", url, 0))
			f.vcs.prStateErr = stateErr
			f.vcs.status[url] = vcs.CISuccess

			if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
				t.Fatalf("Poll: %v", err)
			}
			if got := f.backend.eventTypes("C-1"); !equalStrings(got, []string{EventCISuccess}) {
				t.Errorf("events = %v, want CI to decide: ci_success", got)
			}
		})
	}
}

// TestSettledPRIgnoredWhileARetryIsOutstanding: a CI retry running or queued
// for the task is settled at its reap (#248). Finishing the task here would
// leave a queued retry dispatching a done task.
func TestSettledPRIgnoredWhileARetryIsOutstanding(t *testing.T) {
	const url = "https://github.com/o/r/pull/1"
	for name, setup := range map[string]func(f *ciFixture, task model.Task){
		"running": func(f *ciFixture, task model.Task) { f.s.inFlight[12345] = &InFlight{Task: task} },
		"queued": func(f *ciFixture, task model.Task) {
			f.s.retryQueue = append(f.s.retryQueue, RetryItem{Task: task, Attempt: 1, EarliestAt: f.s.now()})
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newCIFixture(t, pendingRow("C-1", url, 1))
			f.vcs.status[url] = vcs.CIPending
			f.vcs.prState = map[string]vcs.PRState{url: vcs.PRMerged}
			task, _ := f.s.Queue.Task("C-1")
			setup(f, task)

			if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
				t.Fatalf("Poll: %v", err)
			}
			if got := f.backend.eventTypes("C-1"); len(got) != 0 {
				t.Errorf("events = %v, want none while the retry is outstanding", got)
			}
			if got, _ := f.s.Queue.Status("C-1"); got == model.StatusDone {
				t.Error("finished a task whose CI retry is still outstanding")
			}
		})
	}
}

// ---- Polling behaviour ---------------------------------------------------

func TestPollRespectsItsInterval(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 0))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CIPending
	f.poller.PollInterval = time.Minute

	now := time.Date(2026, 9, 12, 12, 0, 0, 0, time.UTC)
	f.s.now = func() time.Time { return now }

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("first Poll: %v", err)
	}
	first := len(f.ci.statuses())

	// Well inside the interval: nothing asked.
	now = now.Add(10 * time.Second)
	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("second Poll: %v", err)
	}

	f.vcs.mu.Lock()
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CISuccess
	f.vcs.mu.Unlock()
	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("third Poll: %v", err)
	}
	if got := len(f.ci.statuses()); got != first {
		t.Errorf("the poller acted inside its own interval (%d writes)", got)
	}

	// Past it: the green status is picked up.
	now = now.Add(time.Minute)
	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("fourth Poll: %v", err)
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusDone {
		t.Errorf("status = %q, want done once the interval passed", got)
	}
}

func TestPollIsInertWithoutAProviderOrBackend(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 0))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CISuccess

	for name, p := range map[string]*CIPoller{
		"nil poller":  nil,
		"no provider": {Backend: f.ci},
		"no backend":  {Provider: f.vcs},
	} {
		t.Run(name, func(t *testing.T) {
			acted, err := p.Poll(context.Background(), f.s)
			if err != nil {
				t.Fatalf("Poll: %v", err)
			}
			if acted != 0 {
				t.Errorf("acted on %d tasks while disabled", acted)
			}
		})
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusTodo {
		t.Errorf("status = %q — a disabled poller changed something", got)
	}
}

// TestPollSkipsRowsWithNoPR: asking `gh` about an empty URL is an error per
// tick, forever.
func TestPollSkipsRowsWithNoPR(t *testing.T) {
	f := newCIFixture(t, state.TaskRuntime{
		ID: "C-1", Status: model.StatusInProgress, CIStatus: CIStatusPending,
	})
	f.vcs.status[""] = vcs.CISuccess // would "succeed" if asked

	acted, err := f.poller.Poll(context.Background(), f.s)
	if err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if acted != 0 {
		t.Errorf("acted on a row with no PR")
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusTodo {
		t.Errorf("status = %q, want it untouched", got)
	}
}

// TestPollSurvivesAProviderError: one unreadable PR must not stop the sweep,
// and must not be mistaken for a verdict.
func TestPollSurvivesAProviderError(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 0))
	f.vcs.statusErr = errors.New("gh: connection reset")

	acted, err := f.poller.Poll(context.Background(), f.s)
	if err != nil {
		t.Fatalf("Poll: %v — a CLI hiccup is not a poller failure", err)
	}
	if acted != 0 {
		t.Errorf("acted on %d tasks despite not knowing their status", acted)
	}
	if got, _ := f.s.Queue.Status("C-1"); got != model.StatusTodo {
		t.Errorf("status = %q — an unreadable status became a verdict", got)
	}
}

func TestPollReportsAListingFailure(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 0))
	f.ci.listErr = errors.New("database is locked")

	if _, err := f.poller.Poll(context.Background(), f.s); err == nil {
		t.Fatal("want an error when the whole sweep cannot happen")
	}
}

// TestCIAttemptNumberComesFromTheWrite: the event carries the number the
// increment handed back, not arithmetic on the row read at the start of the
// sweep. The two can disagree — the row is a snapshot — and the column is
// what the next poll compares against.
func TestCIAttemptNumberComesFromTheWrite(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 0))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CIFailure
	f.poller.MaxRetries = 5
	// Something else already bumped the counter since the row was read.
	f.ci.counters["C-1"] = 3

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}

	f.start()

	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	for _, e := range f.backend.events {
		if e.eventType != EventCIFailureRetry {
			continue
		}
		if got := e.extra["attempt"]; got != 4 {
			t.Errorf("attempt = %v, want 4 from the write — not 1 from the stale row", got)
		}
		return
	}
	t.Error("no ci_failure_retry event")
}

// TestCIAttemptFallsBackWhenTheIncrementFails: the retry is already queued,
// so the event still has to say something, and the stale-row arithmetic is
// the best available answer.
func TestCIAttemptFallsBackWhenTheIncrementFails(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 1))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CIFailure
	f.poller.MaxRetries = 5
	f.ci.incrementErr = errors.New("database is locked")

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if len(f.s.RetryQueue()) != 1 {
		t.Error("the retry should still be queued")
	}

	f.start()

	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	for _, e := range f.backend.events {
		if e.eventType == EventCIFailureRetry {
			if got := e.extra["attempt"]; got != 2 {
				t.Errorf("attempt = %v, want the stale-row fallback of 2", got)
			}
			return
		}
	}
	t.Error("no ci_failure_retry event")
}

// TestCIBlockedIsAnnounced: a task blocked by CI is the other thing the
// operator wants pushed to them rather than discovered.
func TestCIBlockedIsAnnounced(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/9", 1))
	f.vcs.status["https://github.com/o/r/pull/9"] = vcs.CIFailure
	f.poller.MaxRetries = 1 // already used
	n := &recordingNotifier{}
	f.s.Notify = n

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}

	got := n.ciBlockedList()
	if len(got) != 1 {
		t.Fatalf("announced %d CI blocks, want 1: %v", len(got), got)
	}
	// The PR and the attempt count are what make the message actionable.
	for _, want := range []string{"C-1", "https://github.com/o/r/pull/9", "x1"} {
		if !strings.Contains(got[0], want) {
			t.Errorf("the announcement is missing %q: %q", want, got[0])
		}
	}
}

// TestCIRetryIsNotAnnounced: a CI failure that re-dispatches has not given up.
func TestCIRetryIsNotAnnounced(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/9", 0))
	f.vcs.status["https://github.com/o/r/pull/9"] = vcs.CIFailure
	n := &recordingNotifier{}
	f.s.Notify = n

	if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if got := n.ciBlockedList(); len(got) != 0 {
		t.Errorf("announced %v for a CI failure that will retry", got)
	}
}

// TestCIRetryAgentFindsItsWorkAndTheLogs runs a CI re-dispatch against real
// git: the retry must start the agent in the worktree Recreate rebuilt from
// the pushed branch, with the failing logs in it and the prompt naming them.
// Dispatch used to Create a fresh worktree over it, which deletes the branch
// and the feedback file, so the agent redid the task blind from the base and
// force-pushed over its own PR.
func TestCIRetryAgentFindsItsWorkAndTheLogs(t *testing.T) {
	f := newCIFixture(t, pendingRow("C-1", "https://github.com/o/r/pull/1", 0))
	f.vcs.status["https://github.com/o/r/pull/1"] = vcs.CIFailure
	f.vcs.logs = "FAIL TestBar: expected 3, got 4"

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

	wm := NewWorktreeManager(worktree.NewManager(root, true))
	f.s.Worktree = wm
	f.s.Opts.WorktreeMode = true
	f.s.Opts.BaseBranch = "main"
	f.poller.Worktree = wm

	// The first attempt: the agent's work, committed, pushed and tidied away,
	// as the reaper leaves it once the PR is open.
	ctx := context.Background()
	wt, _, err := wm.Create(ctx, "C-1", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(wt, "work.txt"), "first attempt\n")
	if err := wm.CommitPending(ctx, "C-1"); err != nil {
		t.Fatal(err)
	}
	if err := wm.Push(ctx, "C-1"); err != nil {
		t.Fatal(err)
	}
	if err := wm.Remove(ctx, "C-1"); err != nil {
		t.Fatal(err)
	}

	if _, err := f.poller.Poll(ctx, f.s); err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if _, err := f.s.Refill(ctx); err != nil {
		t.Fatalf("Refill: %v", err)
	}

	for _, name := range []string{"work.txt", CIFeedbackFile} {
		if _, err := os.Stat(filepath.Join(wt, name)); err != nil {
			t.Errorf("the retried agent's worktree has no %s: %v", name, err)
		}
	}
	body, err := os.ReadFile(filepath.Join(f.s.Opts.StateDir, "prompts", f.s.Opts.RunID, "C-1.txt")) // #nosec G304 -- a temp dir this test made
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "READ FIRST "+CIFeedbackFile) {
		t.Errorf("the retry prompt never names %s:\n%s", CIFeedbackFile, body)
	}

	// The logs were for the agent: what the retry pushes keeps the work and
	// leaves them out of the PR.
	if _, err := f.s.DrainWait(ctx, 30*time.Second); err != nil {
		t.Fatalf("DrainWait: %v", err)
	}
	// #nosec G204 -- fixed git subcommand on a temp repo this test made.
	out, err := exec.Command("git", "-C", remote, "ls-tree", "--name-only", "orch/C-1").CombinedOutput()
	if err != nil {
		t.Fatalf("git ls-tree: %v\n%s", err, out)
	}
	if files := string(out); !strings.Contains(files, "work.txt") || strings.Contains(files, CIFeedbackFile) {
		t.Errorf("the pushed branch holds %q, want work.txt and no %s", files, CIFeedbackFile)
	}
}

// ---- retry.ci_failed, and a red PR that cannot go back (F29.4.T2) --------

const redPR = "https://github.com/o/r/pull/1"

func redFixture(t *testing.T, attempts int) *ciFixture {
	t.Helper()
	f := newCIFixture(t, pendingRow("C-1", redPR, attempts))
	f.vcs.status[redPR] = vcs.CIFailure
	return f
}

// pollAfter runs one sweep, d later by the scheduler's clock.
func (f *ciFixture) pollAfter(t *testing.T, d time.Duration) {
	t.Helper()
	at := f.s.now().Add(d)
	f.s.now = func() time.Time { return at }
	f.poll(t)
}

// every is how far apart the polls of a test that waits for a block are: the
// fifth is past the 15 minutes.
const every = 4 * time.Minute

// start runs what an agent starting does for each queued CI retry.
func (f *ciFixture) start() {
	for _, item := range f.s.retryQueue {
		if item.Started != nil {
			item.Started(context.Background())
		}
	}
}

// blockedWith fails unless C-1 was blocked with a reason holding every part,
// and no PR is left for the run to wait on.
func blockedWith(t *testing.T, f *ciFixture, parts ...string) {
	t.Helper()
	// One no longer in tasks.json has no status in the queue.
	if got, ok := f.s.Queue.Status("C-1"); ok && got != model.StatusBlocked {
		t.Errorf("status = %q, want blocked", got)
	}
	reason, _ := f.backend.eventExtra("C-1", EventCIBlocked)["reason"].(string)
	for _, part := range parts {
		if !strings.Contains(reason, part) {
			t.Errorf("reason = %q, want it to hold %q", reason, part)
		}
	}
	if rows, _ := f.ci.TasksWithPendingCI(context.Background()); len(rows) != 0 || len(f.s.RetryQueue()) != 0 {
		t.Errorf("%d PRs pending and %d retries queued: the run does not end", len(rows), len(f.s.RetryQueue()))
	}
}

const unsentCI = "CI failed and the task could not be sent back: "

func TestARedPRThatCannotGoBackIsBlocked(t *testing.T) {
	for name, tt := range map[string]struct {
		arrange func(*ciFixture)
		// polls before the block: 1 at once, 3 after two tries again.
		polls int
		why   string
	}{
		"no route for the model": {func(f *ciFixture) { delete(f.s.Routes, "claude/opus") }, 1, "no route"},
		"worktree mode off":      {func(f *ciFixture) { f.poller.Worktree = nil }, 1, "worktree mode is off"},
		"not in the plan": {func(f *ciFixture) {
			if _, err := f.s.Queue.Reload([]model.Task{task("Z-1", 1, "claude/opus")}); err != nil {
				panic(err)
			}
		}, 1, "tasks.json"},
		"the worktree cannot be rebuilt": {func(f *ciFixture) { f.wt.recreateErr = errors.New("disk full") }, 5, "disk full"},
		"the task cannot be reopened": {func(f *ciFixture) {
			strict := newStrictBackend(map[string]model.Status{"C-1": model.StatusDone})
			strict.failTransitionTo = map[model.Status]error{model.StatusTodo: errors.New("database is locked")}
			f.s.Backend = eventsBackend{strict, f.backend}
		}, 5, "database is locked"},
	} {
		t.Run(name, func(t *testing.T) {
			f := redFixture(t, 0)
			tt.arrange(f)
			for i := 1; i < tt.polls; i++ {
				f.pollAfter(t, every)
				if rows, _ := f.ci.TasksWithPendingCI(context.Background()); len(rows) != 1 {
					t.Fatalf("poll %d gave up, want to try again", i)
				}
			}
			f.pollAfter(t, every)
			blockedWith(t, f, unsentCI, tt.why)
			if got := f.ci.incremented(); len(got) != 0 {
				t.Errorf("counted %v CI attempts, none was dispatched", got)
			}
		})
	}
}

// eventsBackend is a strict backend whose events land where the tests read.
type eventsBackend struct {
	*strictBackend
	events *fakeBackend
}

func (b eventsBackend) AppendEngineEvent(ctx context.Context, run, typ, id, backend string, extra map[string]any) error {
	return b.events.AppendEngineEvent(ctx, run, typ, id, backend, extra)
}

// Two failures then a success sends the task back, and the count starts over;
// a poll that reads CI running in between does not reset it.
func TestTheCountOfFailedSendBacks(t *testing.T) {
	f := redFixture(t, 0)
	f.poller.CIMaxAttempts = intp(5)
	broken := errors.New("disk full")
	f.wt.recreateErr = broken
	f.pollAfter(t, every)
	f.vcs.status[redPR] = vcs.CIPending
	f.pollAfter(t, every)
	f.vcs.status[redPR] = vcs.CIFailure
	f.pollAfter(t, every)
	f.wt.recreateErr = nil
	f.pollAfter(t, every)
	f.start()
	if len(f.s.RetryQueue()) != 1 || len(f.ci.incremented()) != 1 {
		t.Fatalf("queued %d, counted %v; want the task sent back", len(f.s.RetryQueue()), f.ci.incremented())
	}

	f.s.retryQueue = nil // the agent ran, and CI is red again
	f.wt.recreateErr = broken
	for range 4 {
		f.pollAfter(t, every)
	}
	if got, _ := f.s.Queue.Status("C-1"); got == model.StatusBlocked {
		t.Fatal("the earlier failures were still counted after a success")
	}
	f.pollAfter(t, every)
	blockedWith(t, f, unsentCI)
}

// A run restarted after the task was reopened and before its agent started
// still sends it back.
func TestARedPRWhoseTaskIsAlreadyTodoGoesBack(t *testing.T) {
	f := redFixture(t, 0)
	f.s.Backend = newStrictBackend(map[string]model.Status{"C-1": model.StatusTodo})
	f.poll(t)
	if len(f.s.RetryQueue()) != 1 {
		t.Errorf("queued %d, want the task sent back", len(f.s.RetryQueue()))
	}
}

func TestTheCILimit(t *testing.T) {
	for name, tt := range map[string]struct {
		written    *int
		maxRetries int
		attempts   int
		sentBack   bool
	}{
		"unwritten, first red":         {nil, 1, 0, true},
		"unwritten, past the limit":    {nil, 1, 1, false},
		"ci_max_retries 0 is one":      {nil, 0, 0, true},
		"ci_max_retries 0 is only one": {nil, 0, 1, false},
		"ci_failed 0 sends nothing":    {intp(0), 3, 0, false},
		"ci_failed 2, second red":      {intp(2), 1, 1, true},
		"ci_failed 2, third red":       {intp(2), 5, 2, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := redFixture(t, tt.attempts)
			f.poller.CIMaxAttempts, f.poller.MaxRetries = tt.written, tt.maxRetries
			n := &recordingNotifier{}
			f.s.Notify = n
			f.poll(t)
			if tt.sentBack {
				if len(f.s.RetryQueue()) != 1 {
					t.Errorf("not sent back")
				}
				return
			}
			blockedWith(t, f, "CI failed")
			// "Blocked after 0 CI attempts" says nothing: the reason does.
			if tt.attempts == 0 && (len(n.ciBlocks) != 0 || len(n.blockedList()) != 1) {
				t.Errorf("announced ci=%v blocked=%v", n.ciBlocks, n.blockedList())
			}
		})
	}
}

// retry.ci_failed.backoff_seconds holds the dispatch, not the poller.
func TestCIBackoffDelaysTheDispatch(t *testing.T) {
	f := redFixture(t, 0)
	now := time.Unix(1000, 0)
	f.s.now = func() time.Time { return now }
	f.poller.CIBackoff = time.Minute
	ctx := context.Background()

	f.poll(t)
	f.poll(t) // queued already: not counted again, not blocked
	refill := func() int {
		n, err := f.s.Refill(ctx)
		if err != nil {
			t.Fatalf("Refill: %v", err)
		}
		return n
	}
	now = now.Add(59 * time.Second)
	if n := refill(); n != 0 || len(f.ci.incremented()) != 0 {
		t.Fatalf("dispatched %d, counted %v before the backoff", n, f.ci.incremented())
	}
	now = now.Add(time.Second)
	if n := refill(); n != 1 {
		t.Fatalf("dispatched %d after the backoff", n)
	}
	if _, err := f.s.DrainWait(ctx, 30*time.Second); err != nil {
		t.Fatal(err)
	}
}

// A task waiting for its paused server was sent back: that is no failure.
func TestARedPRWhoseServerIsPausedIsNotBlocked(t *testing.T) {
	f := redFixture(t, 0)
	f.s.Routes["claude/opus"] = served(pausedServer)
	probe := &fakeProbe{}
	probe.set(errors.New("connection refused"))
	f.s.probe, f.s.spawnProbe = probe.probe, func(fn func()) { fn() }
	t.Cleanup(f.s.stopProbes)
	for range 5 {
		f.poll(t)
		if _, err := f.s.Refill(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := f.s.Queue.Status("C-1"); got == model.StatusBlocked {
		t.Error("blocked while its server is paused")
	}
	if len(f.s.InFlight()) != 0 || len(f.s.RetryQueue()) != 1 || len(f.ci.incremented()) != 0 {
		t.Errorf("in flight %d, queued %d, counted %v; want it waiting, sent back once",
			len(f.s.InFlight()), len(f.s.RetryQueue()), f.ci.incremented())
	}
}

// A conflicting PR that cannot go back, or whose merge cannot be published,
// ends too.
func TestAConflictThatCannotBeResolvedIsBlocked(t *testing.T) {
	for name, tt := range map[string]struct {
		arrange func(*ciFixture)
		polls   int
		why     string
	}{
		"the worktree cannot be rebuilt": {func(f *ciFixture) { f.wt.recreateErr = errors.New("disk full") }, 5, "disk full"},
		"the base cannot be merged":      {func(f *ciFixture) { f.wt.mergeErr = errors.New("bad object") }, 5, "bad object"},
		"the push is refused": {func(f *ciFixture) {
			f.wt.merge, f.wt.pushErr = worktree.MergeResult{Moved: true}, errors.New("protected branch")
		}, 5, "protected branch"},
		"the forge keeps saying conflict": {func(*ciFixture) {}, 10, "still reports a conflict"},
		"no route": {func(f *ciFixture) {
			f.wt.merge = worktree.MergeResult{Moved: true, Conflicts: []string{"a.go"}}
			delete(f.s.Routes, "claude/opus")
		}, 1, "no route"},
		"the task cannot be reopened": {func(f *ciFixture) {
			f.wt.merge = worktree.MergeResult{Moved: true, Conflicts: []string{"a.go"}}
			strict := newStrictBackend(map[string]model.Status{"C-1": model.StatusDone})
			strict.failTransitionTo = map[model.Status]error{model.StatusTodo: errors.New("database is locked")}
			f.s.Backend = eventsBackend{strict, f.backend}
		}, 5, "database is locked"},
	} {
		t.Run(name, func(t *testing.T) {
			f := redFixture(t, 0)
			f.vcs.status[redPR] = vcs.CIConflict
			f.poller.ConflictRetries = 1
			tt.arrange(f)
			for i := 1; i < tt.polls; i++ {
				f.pollAfter(t, every)
				if got, _ := f.s.Queue.Status("C-1"); got == model.StatusBlocked {
					t.Fatalf("blocked at poll %d, want %d", i, tt.polls)
				}
			}
			f.pollAfter(t, every)
			blockedWith(t, f, conflictBlockReason, tt.why)
		})
	}
}

// The head of the merge queue that cannot be brought up to date holds
// everything behind it, so it ends as well.
func TestAQueueHeadThatCannotBeUpdatedIsBlockedAndEjected(t *testing.T) {
	f, q := queueFixture(t, []model.Task{task("Q-1", 1, "claude/opus")}, "Q-1")
	f.wt.recreateErr = errors.New("disk full")
	for range 5 {
		f.pollAfter(t, every)
	}
	if got, _ := f.s.Queue.Status("Q-1"); got != model.StatusBlocked {
		t.Errorf("status = %q, want blocked", got)
	}
	reason, _ := f.backend.eventExtra("Q-1", EventCIBlocked)["reason"].(string)
	if !strings.Contains(reason, "disk full") || q.state("Q-1") != state.QueueEjected {
		t.Errorf("reason = %q, queue %q", reason, q.state("Q-1"))
	}
}

func TestASemanticCollisionThatCannotGoBackIsBlocked(t *testing.T) {
	f, _ := semanticCIFixture(t, collide.ModeBlock)
	strict := newStrictBackend(map[string]model.Status{"C-2": model.StatusDone})
	strict.failTransitionTo = map[model.Status]error{model.StatusTodo: errors.New("database is locked")}
	f.s.Backend = eventsBackend{strict, f.backend}
	for range 5 {
		f.pollAfter(t, every)
	}
	if merged := f.vcs.mergedPRs(); len(merged) != 0 {
		t.Errorf("merged %v over the collision", merged)
	}
	if got, _ := f.s.Queue.Status("C-2"); got != model.StatusBlocked {
		t.Errorf("status = %q, want blocked", got)
	}
	reason, _ := f.backend.eventExtra("C-2", EventCIBlocked)["reason"].(string)
	if !strings.Contains(reason, "orch task set --id C-2") {
		t.Errorf("reason = %q", reason)
	}
	// A try that failed leaves only orch's own merge: nothing to keep.
	// #nosec G204 -- fixed arguments.
	out, err := exec.Command("git", "-C", f.s.Opts.Cwd, "branch", "--list", "orch/C-2-salvage-*").Output()
	if err != nil || len(out) != 0 {
		t.Errorf("salvage branches: %s (%v)", out, err)
	}
}

// smallRed is redFixture with C-1 on a small route that has a stronger one.
func smallRed(t *testing.T, attempts, limit int) *ciFixture {
	t.Helper()
	f := redFixture(t, attempts)
	smallRoutes(f.reapFixture)
	f.poller.CIMaxAttempts = &limit
	return f
}

// redAgain polls a PR still red after the last dispatch, and returns what it
// queued, taking it off the queue.
func (f *ciFixture) redAgain(t *testing.T) []RetryItem {
	t.Helper()
	f.ci.mu.Lock()
	for i := range f.ci.rows {
		f.ci.rows[i].CIAttempts = f.ci.counters[f.ci.rows[i].ID]
	}
	f.ci.mu.Unlock()
	f.poll(t)
	f.start()
	queued := f.s.retryQueue
	f.s.retryQueue = nil
	return queued
}

// restart forgets what the run holds in memory about hand-overs.
func (f *ciFixture) restart() {
	f.s.handovers, f.s.handedOver, f.s.ciRetryPR = nil, nil, map[string]string{}
	f.s.retryQueue = nil
}

func TestASmallTasksLastRedCIIsHandedOver(t *testing.T) {
	f := smallRed(t, 2, 2)
	f.vcs.logs = "boom in TestX"
	n := &recordingNotifier{}
	f.s.Notify = n
	queued := f.redAgain(t)
	if len(queued) != 1 || queued[0].Route.CLIModel != "claude-sonnet-5" || !queued[0].Ask {
		t.Fatalf("queued = %d, want one on the target", len(queued))
	}
	logs, err := os.ReadFile(filepath.Join(f.wt.dir, "C-1", CIFeedbackFile))
	if err != nil || !strings.Contains(string(logs), "boom in TestX") {
		t.Errorf("feedback = %q (%v), want the CI logs", logs, err)
	}
	if f.s.ciRetryPR["C-1"] != redPR {
		t.Errorf("not sent to the same PR")
	}
	got := f.handedOver()
	if len(got) != 1 || got[0]["cause"] != "ci" || got[0]["to_route"] != sonnetKey ||
		got[0]["from_route"] != "claude/opus" || got[0]["ci_attempts"] != 2 || got[0]["pr_url"] != redPR {
		t.Errorf("escalate = %v", got)
	}
	if status, _ := f.s.Queue.Status("C-1"); status != model.StatusTodo {
		t.Errorf("status = %s, want todo", status)
	}
}

func TestTheHandOverTargetGetsExactlyTheCILimit(t *testing.T) {
	for name, restart := range map[string]bool{"one run": false, "a restart at each poll": true} {
		t.Run(name, func(t *testing.T) {
			f := smallRed(t, 0, 2)
			var models []string
			for range 6 {
				for _, item := range f.redAgain(t) {
					models = append(models, item.Route.CLIModel)
				}
				if restart {
					f.restart()
				}
			}
			want := []string{"haiku", "haiku", "claude-sonnet-5", "claude-sonnet-5"}
			if !slices.Equal(models, want) {
				t.Errorf("dispatched on %v, want %v", models, want)
			}
			blockedWith(t, f, "CI failed")
		})
	}
}

// A person's reset clears the PR and its count: the new PR's cap is the limit.
func TestAHandedTaskWithANewPRHasItsOwnCICount(t *testing.T) {
	f := smallRed(t, 2, 2)
	f.redAgain(t)
	const newPR = "https://github.com/o/r/pull/2"
	f.ci.mu.Lock()
	f.ci.rows = []state.TaskRuntime{pendingRow("C-1", newPR, 0)}
	f.ci.counters["C-1"] = 0
	f.ci.mu.Unlock()
	f.vcs.status[newPR] = vcs.CIFailure
	f.s.retryQueue = nil
	n := 0
	for range 5 {
		n += len(f.redAgain(t))
	}
	if n != 2 {
		t.Errorf("dispatched %d times on the new PR, want 2", n)
	}
}

// The route the task was handed to is gone: the one that replaces it has what
// is left of the same allowance.
func TestAReplacedCITargetKeepsTheAllowance(t *testing.T) {
	f := smallRed(t, 2, 2)
	f.redAgain(t)
	delete(f.s.Routes, sonnetKey)
	other := "claude/sonnet-2"
	f.s.Routes[other] = route(model.BackendClaude, "claude-sonnet-6", false)
	n := 0
	for range 5 {
		n += len(f.redAgain(t))
	}
	if n != 1 {
		t.Errorf("dispatched %d more times, want 1", n)
	}
}

func TestACIThatCannotBeHandedOverBlocks(t *testing.T) {
	for name, tt := range map[string]struct {
		limit, attempts int
		arrange         func(*ciFixture)
		why             string
	}{
		"limit 0":   {0, 0, func(*ciFixture) {}, "CI failed"},
		"no target": {1, 1, func(f *ciFixture) { delete(f.s.Routes, sonnetKey) }, model.NoHandoverRoute},
		"at the cap": {1, 1, func(f *ciFixture) {
			f.s.Opts.Cfg.Supervision.MaxHandovers = 1
			f.s.handedOver = []string{"Z-1"}
		}, model.HandoverCapReached},
		"a normal task": {1, 1, func(f *ciFixture) {
			f.s.Routes["claude/opus"] = route(model.BackendClaude, "opus", false)
		}, "CI failed"},
	} {
		t.Run(name, func(t *testing.T) {
			f := smallRed(t, tt.attempts, tt.limit)
			tt.arrange(f)
			f.poll(t)
			blockedWith(t, f, tt.why)
			if got := f.handedOver(); len(got) != 0 {
				t.Errorf("escalate = %v, want none", got)
			}
		})
	}
}

// Five failed polls are not enough before 15 minutes, nor 15 minutes before
// five polls; and only polls in a row count.
func TestASendBackIsGivenTimeAndPolls(t *testing.T) {
	status := func(f *ciFixture) model.Status { st, _ := f.s.Queue.Status("C-1"); return st }
	broken := errors.New("could not resolve host")

	f := redFixture(t, 0)
	f.wt.recreateErr = broken
	for range 30 {
		f.pollAfter(t, 10*time.Second)
	}
	if status(f) == model.StatusBlocked {
		t.Fatal("blocked after five minutes")
	}
	f.pollAfter(t, 15*time.Minute)
	blockedWith(t, f, unsentCI, "orch task set --id C-1 --status todo")

	f = redFixture(t, 0)
	f.wt.recreateErr = broken
	for range 4 {
		f.pollAfter(t, time.Hour)
	}
	if status(f) == model.StatusBlocked {
		t.Fatal("blocked by four polls")
	}
	// A poll that shows the PR pending starts the count over.
	f.vcs.status[redPR] = vcs.CIPending
	f.pollAfter(t, time.Hour)
	f.vcs.status[redPR] = vcs.CIFailure
	for range 4 {
		f.pollAfter(t, time.Hour)
	}
	if status(f) == model.StatusBlocked {
		t.Fatal("the failures before the healthy poll were still counted")
	}
	f.pollAfter(t, time.Hour)
	blockedWith(t, f, unsentCI)
}

func TestAStaleConflictIsGivenTimeAndPollsInARow(t *testing.T) {
	f := redFixture(t, 0)
	f.poller.ConflictRetries = 1
	for _, state := range []vcs.CIState{vcs.CIConflict, vcs.CIPending, vcs.CIConflict} {
		f.vcs.status[redPR] = state
		for range 6 {
			f.pollAfter(t, time.Hour)
		}
	}
	if got, _ := f.s.Queue.Status("C-1"); got == model.StatusBlocked {
		t.Fatal("two runs of six were added up")
	}
	f = redFixture(t, 0)
	f.vcs.status[redPR], f.poller.ConflictRetries = vcs.CIConflict, 1
	for range 20 {
		f.pollAfter(t, 30*time.Second)
	}
	if got, _ := f.s.Queue.Status("C-1"); got == model.StatusBlocked {
		t.Fatal("blocked within ten minutes")
	}
	f.pollAfter(t, 15*time.Minute)
	blockedWith(t, f, conflictBlockReason, "still reports a conflict", "orch task set --id C-1 --status todo")
}

// A green queue head whose merge of the base is being verified is still the
// one that could not be pushed: those polls do not start its count over.
func TestAQueueHeadWhosePushIsRefusedIsBlocked(t *testing.T) {
	f, _ := queueFixture(t, []model.Task{task("Q-1", 1, "claude/opus")}, "Q-1")
	var verifies []func()
	f.s.Verifier, f.s.Opts.WorktreeMode = &scriptedVerifier{answers: []string{""}}, true
	f.s.Worktree = NewWorktreeManager(worktree.NewManager(t.TempDir(), false))
	f.poller.spawn = func(run func()) { verifies = append(verifies, run) }
	f.wt.merge, f.wt.pushErr = worktree.MergeResult{Moved: true}, errors.New("protected branch")
	for range 12 {
		f.pollAfter(t, every)
		for _, run := range verifies {
			run()
		}
		verifies = nil
	}
	if got, _ := f.s.Queue.Status("Q-1"); got != model.StatusBlocked {
		t.Errorf("status = %q, want blocked", got)
	}
}

// The worktree a failed send-back rebuilt does not stay until the run ends.
func TestAFailedReopenDropsTheWorktree(t *testing.T) {
	f := redFixture(t, 0)
	strict := newStrictBackend(map[string]model.Status{"C-1": model.StatusDone})
	strict.failTransitionTo = map[model.Status]error{model.StatusTodo: errors.New("database is locked")}
	f.s.Backend = eventsBackend{strict, f.backend}
	f.poll(t)
	if !slices.Equal(f.wt.removed, []string{"C-1"}) {
		t.Errorf("removed = %v, want C-1", f.wt.removed)
	}
}

// The count is of agents started: queueing one spends nothing.
func TestACIRetryIsCountedWhenItsAgentStarts(t *testing.T) {
	f := redFixture(t, 0)
	f.poll(t)
	if got := f.ci.incremented(); len(got) != 0 {
		t.Fatalf("counted %v with nothing started", got)
	}
	f.runOnce(t)
	if got := f.ci.incremented(); !equalStrings(got, []string{"C-1"}) {
		t.Errorf("counted %v after the start, want C-1", got)
	}
}

// A run that ends between queueing the hand-over and starting the target
// leaves the target its whole allowance, and the question still to ask.
func TestAHandOverThatNeverStartedIsSentAgain(t *testing.T) {
	f := smallRed(t, 1, 1)
	f.poll(t)
	f.restart()
	queued := f.redAgain(t)
	if len(queued) != 1 || queued[0].Route.CLIModel != "claude-sonnet-5" || !queued[0].Ask {
		t.Fatalf("queued = %d, want the target's, to be asked", len(queued))
	}
}

func TestASendBackDoesNotDoubleTheTargetsAllowance(t *testing.T) {
	f := smallRed(t, 1, 1)
	f.redAgain(t)
	// A person's reset zeroes the count; gh hands back the same open PR.
	f.ci.mu.Lock()
	f.ci.rows = []state.TaskRuntime{pendingRow("C-1", redPR, 0)}
	f.ci.counters["C-1"] = 0
	f.ci.mu.Unlock()
	f.restart()
	n := 0
	for range 6 {
		n += len(f.redAgain(t))
	}
	if n != 1 {
		t.Errorf("the target got %d more dispatches, want 1", n)
	}
}

func TestTheBlockAfterAHandOverSaysWhoseAttempts(t *testing.T) {
	f := smallRed(t, 0, 2)
	for range 6 {
		f.redAgain(t)
	}
	blockedWith(t, f, "2 attempt(s) on "+sonnetKey, "after 2 on claude/opus")
}

// The question is asked until the target has started once.
func TestAHandOverReopenedLaterIsStillAsked(t *testing.T) {
	f := smallRed(t, 1, 1)
	strict := newStrictBackend(map[string]model.Status{"C-1": model.StatusDone})
	strict.failTransitionTo = map[model.Status]error{model.StatusTodo: errors.New("database is locked")}
	f.s.Backend = eventsBackend{strict, f.backend}
	f.poll(t)
	strict.failTransitionTo = nil
	queued := f.redAgain(t)
	if len(queued) != 1 || !queued[0].Ask {
		t.Fatalf("queued = %d, asked = %v; want the question", len(queued), len(queued) == 1 && queued[0].Ask)
	}
}

func TestAHandOverThatCannotBeRecordedIsTriedAgain(t *testing.T) {
	f := smallRed(t, 1, 1)
	f.backend.appendErr = errors.New("database is locked")
	f.poll(t)
	if got, _ := f.s.Queue.Status("C-1"); got == model.StatusBlocked {
		t.Fatal("blocked at the first failed write")
	}
	if got := f.ci.counters["C-1"]; got != 1 {
		t.Errorf("count = %d after a hand-over that was not made, want 1", got)
	}
	f.backend.appendErr = nil
	if queued := f.redAgain(t); len(queued) != 1 || queued[0].Route.CLIModel != "claude-sonnet-5" {
		t.Errorf("queued = %d, want the target", len(queued))
	}
}

// Deferred or skipped at the question, the PR is not sent again this run, and
// does not hold the run open.
func TestAPRSetBackByTheOperatorIsNotSentAgain(t *testing.T) {
	for name, decision := range map[string]Decision{"defer": DecisionDefer, "skip": DecisionSkip} {
		t.Run(name, func(t *testing.T) {
			f := smallRed(t, 1, 1)
			f.s.Opts.Mode = ModeSemi
			f.s.Gate = gateFunc(func(model.Task, string) Decision { return decision })
			task, _ := f.s.Queue.Task("C-1")
			f.s.askOperator(task)
			f.poll(t)
			if len(f.s.RetryQueue()) != 0 {
				t.Errorf("sent again")
			}
			r := NewRunner(f.s)
			r.CI = f.poller
			if r.waitingOnCI(context.Background()) {
				t.Errorf("the run waits on it")
			}
		})
	}
}
