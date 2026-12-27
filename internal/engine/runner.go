package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/budget"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/pyfmt"
	"github.com/Guria-Studio/orch/internal/state"
)

// ExitInterrupted is what `orch run` exits with after a signal drained it.
// 128 + SIGINT, the shell convention, and what the Python `orch run` returns.
const ExitInterrupted = 130

// Loop timings, ported from orch.py's main loop.
const (
	// tickInterval is how long the loop sleeps when there is nothing else to
	// do. Short, because it is what bounds how quickly a finished child is
	// noticed.
	tickInterval = 200 * time.Millisecond
	// reconcileInterval is the orphan-PID sweep's period. Coarse enough to
	// be near-free — one signal per in-flight row — and responsive enough
	// that a crashed CLI does not linger on the dashboard past a minute.
	reconcileInterval = 60 * time.Second
	// budgetSleepChunk caps a single sleep while every provider is capped,
	// so a signal still lands promptly.
	budgetSleepChunk = 30 * time.Second
	// drainTimeout bounds the final wait for children after a signal.
	drainTimeout = 5 * time.Minute
	// stallThreshold is how long a live run may go without progress (nothing
	// dispatched, reaped or decided by CI, and nothing running) before it
	// warns and notifies, once per stall (#255).
	//
	// A budget pause is not counted: the loop sleeps through it and logs it.
	//
	// ponytail: a constant; a config key if a project's CI routinely takes
	// longer than this.
	stallThreshold = 30 * time.Minute
)

// BudgetWindow is the part of budget.Gate the loop needs beyond the
// per-dispatch check.
type BudgetWindow interface {
	AllCapped(ctx context.Context) (bool, error)
	EarliestReset(ctx context.Context) (time.Time, error)
}

// DispatchReader lists the dispatch rows a project still has in flight, and
// clears the ones whose process is gone. A narrow interface so the loop is
// testable without a database; state.Backend satisfies it (#148).
type DispatchReader interface {
	InFlightDispatches(ctx context.Context) ([]state.Dispatch, error)
	ClearDispatch(ctx context.Context, runID, taskID string) error
}

// AttemptStore is where the orphan sweep reads how an attempt ended, and
// writes the outcome its orch did not live to record.
type AttemptStore interface {
	Attempts(ctx context.Context) ([]state.Attempt, error)
	Task(ctx context.Context, taskID string) (state.TaskRuntime, error)
	AppendEvent(ctx context.Context, runID string, e state.Event) error
}

// StatusReader reads one task's status from the source of truth.
type StatusReader interface {
	TaskStatus(ctx context.Context, taskID string) (model.Status, error)
}

// Runner drives one `orch run`: it alternates reaping and refilling until the
// work is done or a signal arrives.
type Runner struct {
	Scheduler *Scheduler
	// Budget supplies the all-capped check. Nil disables the sleep.
	Budget BudgetWindow
	// Dispatches backs the orphan sweep. Nil disables it.
	Dispatches DispatchReader
	// Attempts lets the sweep keep the outcome of an attempt whose agent had
	// finished when its orch died (#1006). Nil leaves it unrecorded.
	Attempts AttemptStore
	// CI watches the pull requests this run opened. Nil disables it, which
	// is every project not running worktree mode with auto-PR.
	CI *CIPoller
	// Alerts announces budget windows near or at their cap. Nil disables it.
	Alerts *BudgetAlerts
	// Progress sends the periodic progress report (#625). Nil disables it.
	Progress *ProgressReporter
	// Statuses is the database's view of each task, which this run adopts
	// where it changed behind the run's back. Nil disables it.
	Statuses StatusReader
	// Requests is where the operator's stop requests are read from (#356).
	// Nil disables them.
	Requests StopRequests
	// ReloadTasks returns tasks.json's tasks when the file changed since it
	// last looked, and whether it did (v0.22): a task added or edited while
	// the run is going joins it. Nil disables it.
	ReloadTasks func(ctx context.Context) ([]model.Task, bool, error)

	// Signals, when non-nil, is used instead of installing real handlers —
	// the tests drive it directly rather than signalling the test binary.
	Signals <-chan os.Signal

	// sprintDone guards the one-per-run rule for the sprint_done event.
	sprintDone bool
	// ciWaiting is how many of this run's PRs were last seen waiting on CI,
	// so the wait is logged when it changes rather than on every tick.
	ciWaiting int
	// lastProgress is when this run last moved anything, and stallWarned
	// whether the stall since then was already reported.
	lastProgress time.Time
	stallWarned  bool
	// requestCursor is the last event id takeStopRequests has seen.
	requestCursor int64
	// lastBudgetAlert is when the budget alerts last read the windows.
	lastBudgetAlert time.Time
	// waitBegan is when the wait for a provider's window this run is in
	// began, zero outside one, and waitReset the reset it last recorded.
	waitBegan, waitReset time.Time

	// tick, sleep and now are the loop's clock, injectable so the tests do
	// not spend a real minute proving a sixty-second sweep.
	sleep func(time.Duration)
	now   func() time.Time
}

// NewRunner wires a runner over a scheduler.
func NewRunner(s *Scheduler) *Runner {
	return &Runner{
		Scheduler: s,
		sleep:     func(d time.Duration) { time.Sleep(d) },
		now:       time.Now,
	}
}

// Why a run ended: the reason of its run_ended event.
const (
	endFinished = "finished" // the queue emptied
	endStopped  = "stopped"  // a signal, a cancelled context, or a quit at the gate
	endStuck    = "stuck"    // only tasks that can never be dispatched are left
	endFailed   = "failed"   // any other error
)

// runEnd is how a run ended, as run_ended records it.
type runEnd struct {
	reason string
	// detail is what stopped it or its error; a finished run has one only
	// when it started nothing and has to say why.
	detail string
}

// endedBy is walk's return for a run that err ended.
func endedBy(reason string, err error) (runEnd, int, error) {
	return runEnd{reason, err.Error()}, 1, err
}

// Run walks the loop until there is nothing left to do, records how the run
// ended, and returns the process exit code.
//
// Every way out of the loop comes back here, so there is exactly one
// run_ended per run, written after the drain and after the end of a budget
// wait the run was in. A run whose process is gone without one died.
//
// It is the last thing the loop writes, not always the last event under the
// run's id: a failed run does not wait for its agents, whose events can still
// land, and a later run that sweeps up after this one records it here. Read
// the end with the state backend's RunEnd, not off the newest event.
func (r *Runner) Run(ctx context.Context) (int, error) {
	end, code, err := r.walk(ctx)
	r.Scheduler.stopProbes()
	r.endBudgetWait(ctx)
	r.recordRunEnded(ctx, end)
	return code, err
}

// walk is the loop. It returns how the run ended with the exit code.
//
// Port of orch.py's `while True:` in main(). The order inside a tick matters:
// reap first so finished children free their slots before the refill that
// wants them, then refill, then whether the run is stuck or done, and only
// then the budget sleep. Python sleeps before it asks, so a run that had
// finished with every provider capped stayed open until a window reset (D1).
// Asking first is safe with a capped provider: a task held by the budget is
// still startable, which is neither done nor stuck.
//
// A signal drains rather than exits: children already running are given time
// to finish, because killing an agent mid-edit leaves a worktree in a state
// nobody asked for. A second signal escalates to SIGKILL on every process
// group. That is what makes Ctrl-C twice mean "I meant it".
func (r *Runner) walk(ctx context.Context) (runEnd, int, error) {
	s := r.Scheduler

	signals, stop := r.signalSource()
	defer stop()

	s.attempts = r.Attempts
	s.startDeadline()

	// Resume: adopt or clear whatever a previous run left behind before
	// dispatching anything new, or a crashed orch's rows would hold tasks
	// in-progress forever and their slots would never come back.
	if err := r.reconcile(ctx, "startup"); err != nil {
		s.logger().Warn("startup reconcile failed; continuing", "err", err)
	}
	r.reclaimStranded(ctx)
	r.holdOpenPRs()

	// However the run ends.
	defer r.releaseQueued(context.WithoutCancel(ctx))

	r.startStopRequests(ctx)

	lastReconcile := r.now()
	r.lastProgress = r.now()
	interrupted := false
	reoffered := false

	var end runEnd
	// stoppedBy is what told the run to stop. A drain that neither a signal
	// nor the context asked for is a quit at the semi-mode gate, which only
	// starts it.
	stoppedBy := "the operator quit"

	s.checkHandovers(ctx)
	for {
		select {
		case <-ctx.Done():
			if !s.Draining() {
				stoppedBy = context.Cause(ctx).Error()
			}
			code, err := r.drain(ctx, true)
			return runEnd{endStopped, stoppedBy}, code, err
		case sig := <-signals:
			if s.Draining() {
				// Second signal: stop being polite.
				s.logger().Warn("second signal; killing every child process group",
					"signal", sig)
				r.killAllGroups()
			} else {
				s.logger().Warn("draining in-flight work; signal again to kill it",
					"signal", sig)
				s.StartDraining()
				interrupted = true
				stoppedBy = "signal: " + sig.String()
			}
		default:
		}

		reaped, err := s.Reap(ctx)
		if err != nil {
			return endedBy(endFailed, fmt.Errorf("reap: %w", err))
		}
		// After the reap, so a child that finished on its own is finished
		// as what it was, not as stopped.
		r.takeStopRequests(ctx)
		s.WatchAgents(ctx, r.now())

		// CI runs on its own interval, after the reap that may have just
		// opened a PR. A sweep that cannot happen is logged and the loop
		// carries on: being briefly blind to CI is better than a poller
		// that can end a run.
		ciActed, err := r.CI.Poll(ctx, s)
		if err != nil {
			s.logger().Warn("CI poll failed; continuing", "err", err)
		}
		progressed := reaped+ciActed > 0

		if s.Draining() && len(s.InFlight()) == 0 {
			end = runEnd{endStopped, stoppedBy}
			break
		}
		// Before any wait: a capped run starts nothing a wait could end in.
		if s.capped && len(s.InFlight()) == 0 {
			s.CleanupWorktrees(ctx)
			detail := s.capDetail()
			return runEnd{endStuck, detail}, 1, fmt.Errorf("%s: handed over %s; a new `orch run` goes on",
				detail, strings.Join(s.handedOver, ", "))
		}

		// --stop-after: what ran is finished. A run with nothing else to do
		// finished, and says so below.
		if s.expired() && len(s.InFlight()) == 0 && !r.CI.verifying(ctx, s) && !r.workIsDone(ctx) {
			end = runEnd{endStopped, detailStopAfter}
			break
		}

		if !s.Draining() {
			if r.reloadTasks(ctx) {
				progressed = true
			}
			started, err := s.Refill(ctx)
			if err != nil {
				return endedBy(endFailed, fmt.Errorf("refill: %w", err))
			}
			progressed = progressed || started > 0
		}

		// Before the capped sleep below, which skips the rest of the tick:
		// the moment every provider is capped is the one worth announcing.
		if r.Alerts != nil && (r.lastBudgetAlert.IsZero() || r.now().Sub(r.lastBudgetAlert) >= budgetAlertInterval) {
			r.lastBudgetAlert = r.now()
			r.Alerts.Check(ctx, r.lastBudgetAlert, s.budgetWaiting())
		}
		// Here for the same reason: a capped sleep is when a heartbeat says
		// the run is still alive.
		r.Progress.Check(ctx, r.now())

		// A ready task that can never be dispatched would otherwise spin the
		// loop forever at one tick per pass, silently. Python does exactly
		// that: its terminate condition is "nothing in flight, nothing
		// ready, no retries", so a task whose model has no route — or whose
		// backend this binary cannot drive — keeps the ready set non-empty
		// and the loop never ends and never says why.
		if stuck := r.permanentlyStuck(ctx); len(stuck) > 0 {
			advice := " Check the model_router.yaml entries and the concurrency caps for these tasks"
			if !slices.ContainsFunc(stuck, func(t string) bool { return !strings.Contains(t, "(ACP agent ") }) {
				advice = ""
			}
			return endedBy(endStuck, fmt.Errorf(
				"nothing can be dispatched and nothing is running: %s.%s",
				strings.Join(stuck, ", "), advice))
		}

		if r.workIsDone(ctx) {
			// Before giving up, look again: a task may have moved in the
			// database behind this run's back and made more work ready.
			if r.adoptStatuses(ctx) > 0 {
				continue
			}
			// Semi mode offers deferred tasks one more round before giving
			// up on them, so "not now" does not silently become "never".
			//
			// Once, though. Python re-offers on every pass, which terminates
			// only because a human eventually stops pressing N; with Gate an
			// interface, a caller that always defers would spin forever. One
			// second chance is the intent, and it cannot hang.
			if s.Opts.Mode == ModeSemi && !reoffered && s.ClearDeferred() > 0 {
				reoffered = true
				continue
			}
			// With the context gone, the reads behind that answer fail and
			// say "nothing left" whatever is there: a PR still on CI, a task
			// a person moved. The run was stopped; the select above says so.
			if ctx.Err() != nil {
				continue
			}
			if left := s.leftForNormalRun(); len(left) > 0 {
				s.logger().Warn("--small: nothing more to start; these tasks are not small, and what depends on them waits",
					"tasks", strings.Join(left, ", "))
			}
			r.recordSprintDone(ctx)
			end = runEnd{reason: endFinished}
			if s.Opts.OnlySmall && s.dispatched == 0 && len(s.leftForNormalRun()) > 0 {
				end.detail = detailNothingSmall
			}
			break
		}

		// Every provider capped, nothing running, and work that waits for
		// one: sleep until the window resets rather than spinning. Only with
		// nothing in flight — a running child needs the short tick to be
		// noticed when it exits. And only for work a budget holds back: a
		// run left with a PR waiting on CI ticks on, so the stall check
		// below sees it.
		waiting := false
		switch {
		case s.Draining() || s.expired() || len(s.InFlight()) > 0:
		case s.probing():
			// A server's answer is on its way, and it is dated when asked:
			// after a long sleep it would be stale, and asked again for ever.
			// A wait for a budget is not over.
			waiting = true
		case r.waitsForProvider():
			slept, err := r.sleepWhileCapped(ctx)
			if slept {
				continue
			}
			if err != nil {
				s.logger().Warn("budget window check failed; continuing", "err", err)
				// Not an answer: a wait the run is in goes on until a read
				// says otherwise, or something is dispatched.
				waiting = true
			}
		}
		if !waiting {
			r.endBudgetWait(ctx)
		}

		if r.now().Sub(lastReconcile) >= reconcileInterval {
			lastReconcile = r.now()
			if err := r.reconcile(ctx, "tick"); err != nil {
				s.logger().Warn("tick reconcile failed; continuing", "err", err)
			}
			progressed = r.adoptStatuses(ctx) > 0 || progressed
		}

		r.checkStall(ctx, progressed)
		r.sleep(tickInterval)
	}

	code, err := r.drain(ctx, interrupted)
	return end, code, err
}

// drain waits out whatever is still running, cleans up the worktrees, and
// returns the exit code.
//
// RemoveAll runs here, after the wait — never from a signal handler, where it
// would race a task still writing into its worktree (internal/worktree's
// Caller contract).
func (r *Runner) drain(ctx context.Context, interrupted bool) (int, error) {
	s := r.Scheduler
	if len(s.InFlight()) > 0 {
		// A cancelled context still needs to wait, so the drain gets a
		// context of its own rather than the dead one.
		drainCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		defer cancel()
		if _, err := s.DrainWait(drainCtx, drainTimeout); err != nil {
			s.logger().Error("drain failed", "err", err)
		}
	}
	s.CleanupWorktrees(ctx)

	if interrupted {
		return ExitInterrupted, nil
	}
	return 0, nil
}

// busy is the tasks with a dispatch row: an agent, or work not recorded yet.
func (r *Runner) busy(ctx context.Context) (map[string]bool, error) {
	ids := map[string]bool{}
	if r.Dispatches == nil {
		return ids, nil
	}
	rows, err := r.Dispatches.InFlightDispatches(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing in-flight dispatches: %w", err)
	}
	for _, row := range rows {
		ids[row.TaskID] = true
	}
	return ids, nil
}

// releaseQueued puts the retries a run ends without starting back to todo. The
// database still has a failed attempt's task in progress, which no later run
// would dispatch; its branch, hand-over and pull request stay as they are.
func (r *Runner) releaseQueued(ctx context.Context) {
	s := r.Scheduler
	if s.Backend == nil || len(s.RetryQueue()) == 0 {
		return
	}
	busy, err := r.busy(ctx)
	if err != nil {
		s.logger().Error("releasing the queued retries failed; `orch reset` puts them back", "err", err)
		return
	}
	for _, item := range s.RetryQueue() {
		id := item.Task.ID
		if busy[id] || !s.taskStatusIs(ctx, id, model.StatusInProgress) {
			continue
		}
		if err := s.Backend.Transition(ctx, id, model.StatusTodo, "the run ended before this retry started"); err != nil {
			s.logger().Error("releasing a queued retry failed; `orch reset` puts it back", "task", id, "err", err)
		}
	}
}

// pollsCI reports whether this run reads pull requests' CI.
func (r *Runner) pollsCI() bool {
	return r.CI != nil && r.CI.Provider != nil && r.CI.Backend != nil
}

// holdOpenPRs keeps a todo task off a fresh dispatch while its pull request's
// CI is not settled: starting from the base would redo the work and push over
// it. The poller moves it on: a red PR goes back with its logs, a green one
// finishes. A person's return to todo drops the PR, so theirs is dispatched.
// What a person asked for on the PR itself is not held: it goes on over the
// branch, and the poller leaves it alone. An approval that nothing can check,
// with verify off, is held: its pull request waits for the approved work.
func (r *Runner) holdOpenPRs() {
	if !r.pollsCI() || r.Attempts == nil {
		return
	}
	s, told := r.Scheduler, map[string]bool{}
	s.holdsPR = func(ctx context.Context, id string) bool {
		if s.approvalOwed(ctx, id) {
			return false
		}
		row, err := r.Attempts.Task(ctx, id)
		switch {
		case errors.Is(err, state.ErrTaskNotFound):
			return false
		case err != nil:
			s.logger().Warn("reading the task's pull request failed; not dispatching it yet", "task", id, "err", err)
			return true
		case row.PRURL == "":
			return false
		}
		// Before the comments: the approval is the later word on the work.
		if _, approved := s.e2eApproval(ctx, id); approved {
			// approvalOwed said no: this run does not verify.
			if !told[id] {
				told[id] = true
				s.logger().Warn("not dispatching a task with an approved test change that nothing can check; "+
					"turn `verify` on, or `orch task set --id "+id+" --status todo` starts it again",
					"task", id, "pr", row.PRURL)
			}
			return true
		}
		if s.commentsOwed(ctx, id) {
			return false
		}
		if row.CIStatus == CIStatusFailure && !told[id] {
			// Not polled: only a person can say what happens to it.
			told[id] = true
			s.logger().Warn("not dispatching a task whose pull request is red; `orch task set --id "+id+
				" --status todo` starts it again, and `--status done` "+
				"marks it done if you merged the pull request by hand", "task", id, "pr", row.PRURL)
		}
		return row.CIStatus == CIStatusPending || row.CIStatus == CIStatusFailure
	}
}

// reclaimStranded puts back to todo what orch left in progress with nothing
// behind it: an orch killed while a retry waited, or a release before 0.39,
// wrote no more. Other waits have no dispatch row either, so a task stays when
// its pull request is open, when its last attempt finished its work (the push,
// the PR or the landing may be what was lost), or when a person moved it there:
// only the move says who made it. Those are named. An open pull request does
// not keep one whose line comments are not published yet, and nothing keeps
// one whose approved tests are not checked yet: its own check is what moved it.
func (r *Runner) reclaimStranded(ctx context.Context) {
	s := r.Scheduler
	if s.Backend == nil || r.Attempts == nil {
		return
	}
	// Read everything first: reclaim nothing on half an answer.
	stranded, last, err := r.stranded(ctx)
	if err != nil {
		s.logger().Warn("looking for tasks left in progress failed; none is taken back", "err", err)
		return
	}
	var left []string
	for _, row := range stranded {
		comments, approved := s.commentsOwed(ctx, row.ID), s.approvalOwed(ctx, row.ID)
		if row.PRURL != "" && row.CIStatus == CIStatusPending && r.pollsCI() && !comments && !approved {
			continue // the poller's
		}
		a := last[row.ID]
		// With --task-locks another orch may be waiting to retry it.
		if s.Opts.UseTaskLocks || !approved && (row.PRURL != "" && !comments || !dispatchedByOrch(row) ||
			(a.Result == "success" && a.Verify != "fail")) {
			left = append(left, row.ID)
			continue
		}
		if err := s.Backend.Transition(ctx, row.ID, model.StatusTodo, "left in progress by a run that ended; no agent is on it"); err != nil {
			s.logger().Error("putting a task back to todo failed", "task", row.ID, "err", err)
			continue
		}
		if err := s.Queue.MarkTodo(row.ID); err != nil {
			s.logger().Error("resetting a task to todo failed", "task", row.ID, "err", err)
		}
	}
	if len(left) > 0 {
		s.logger().Warn("in progress with no agent of orch's on them, and left alone; if nobody is working on them "+
			"or waiting on their pull request, `orch reset --requeue` puts them back to todo", "tasks", strings.Join(left, ", "))
	}
}

// stranded are the tasks in progress with no dispatch row, and each one's last
// attempt.
func (r *Runner) stranded(ctx context.Context) ([]state.TaskRuntime, map[string]state.Attempt, error) {
	s := r.Scheduler
	busy, err := r.busy(ctx)
	if err != nil {
		return nil, nil, err
	}
	var rows []state.TaskRuntime
	for _, t := range s.Queue.AllTasks() {
		if st, _ := s.Queue.Status(t.ID); st != model.StatusInProgress || busy[t.ID] {
			continue
		}
		row, err := r.Attempts.Task(ctx, t.ID)
		if err != nil {
			return nil, nil, fmt.Errorf("reading %s: %w", t.ID, err)
		}
		if row.Status == model.StatusInProgress {
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		return nil, nil, nil
	}
	attempts, err := r.Attempts.Attempts(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("listing attempts: %w", err)
	}
	last := map[string]state.Attempt{}
	for _, a := range attempts { // oldest first
		last[a.TaskID] = a
	}
	return rows, last, nil
}

// dispatchedByOrch reports whether the task's last move to in progress, which
// started_at dates, was orch's own dispatch.
func dispatchedByOrch(row state.TaskRuntime) bool {
	for _, raw := range row.Comments {
		var c struct{ Author, Body, At string }
		if json.Unmarshal(raw, &c) == nil && c.At == row.StartedAt &&
			c.Author == "orch" && strings.HasPrefix(c.Body, dispatchNote) {
			return true
		}
	}
	return false
}

// recordRunEnded writes how the run ended (D2). Run says what may follow it.
//
// With a context of its own, because the usual stop is a cancelled one. Best
// effort, like recordSprintDone: a row that cannot be written is logged and
// the exit code is unchanged.
func (r *Runner) recordRunEnded(ctx context.Context, end runEnd) {
	s := r.Scheduler
	if s.Backend == nil {
		return
	}
	// One line, whatever an error carried.
	detail := strings.Join(strings.Fields(end.detail), " ")
	if err := s.Backend.AppendEngineEvent(context.WithoutCancel(ctx), s.Opts.RunID, EventRunEnded, "", "",
		map[string]any{"reason": end.reason, "detail": detail}); err != nil {
		s.logger().Warn("could not record the run_ended event", "err", err)
	}
}

// recordSprintDone writes the event of a queue that emptied (F4.7).
//
// It marks the queue emptying — nothing running, nothing ready, no retry
// waiting — which is the only exit from this loop that means the run finished
// rather than stopped. A signal drains out through `case <-signals`, a
// permanently-stuck task returns an error, and neither is a sprint that
// ended; emitting there would tell a cron job the work was finished when a
// human had just pressed Ctrl-C.
//
// "The queue emptied" is not the same as "everything is done": a run whose
// remaining tasks are all blocked ends here too. Rather than pick one meaning
// and be wrong half the time, the counts ride along in `extra` and the reader
// decides. `blocked > 0` is what "finished with work left" looks like.
//
// Once per run, and the guard is belt to the loop's braces: the one call site
// is followed immediately by `break`, so today it cannot run twice. It is kept
// because the next person to add an exit path — and there have already been
// four — would otherwise have to notice that this is the kind of event that
// must not repeat. The dedup hash does not cover it either: two rows a second
// apart hash differently and would both land. Exercised directly by
// TestSprintDoneIsWrittenOnlyOnce rather than through the loop, because a
// guard no test can reach is not a guard.
//
// Best effort. A run that finished must not fail on the way out because a
// side-channel row could not be written, so a failure is logged and the exit
// code is unchanged — the same contract the notifier has.
func (r *Runner) recordSprintDone(ctx context.Context) {
	s := r.Scheduler
	if r.sprintDone || s.Backend == nil {
		return
	}
	r.sprintDone = true

	counts := map[string]int{}
	for _, t := range s.Queue.AllTasks() {
		st, ok := s.Queue.Status(t.ID)
		if !ok {
			st = t.Status
		}
		counts[string(st)]++
	}
	total := len(s.Queue.AllTasks())
	extra := map[string]any{
		"total":       total,
		"done":        counts[string(model.StatusDone)],
		"blocked":     counts[string(model.StatusBlocked)],
		"todo":        counts[string(model.StatusTodo)],
		"backlog":     counts[string(model.StatusBacklog)],
		"in_progress": counts[string(model.StatusInProgress)],
		"dispatched":  s.dispatched,
		"mode":        string(s.Opts.Mode),
	}
	if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, EventSprintDone, "", "", extra); err != nil {
		s.logger().Warn("could not record the sprint_done event", "err", err)
	}
}

// workIsDone reports the termination condition: nothing running, nothing
// ready that this run may start, no retry waiting out a backoff, and no PR of
// this run waiting on CI.
//
// "May start" is --max-tasks: once it is spent, the ready tasks it holds back
// are the next run's, and counting them as work left kept a capped run up
// forever (#346).
//
// The last one is Go's, not Python's. Without it a run whose remaining work
// was all under review exited, the CI poller with it, and nothing finished
// those tasks or dispatched their dependents until someone ran `orch run`
// again (#239).
func (r *Runner) workIsDone(ctx context.Context) bool {
	if len(r.Scheduler.InFlight()) > 0 || r.waitsForProvider() {
		return false
	}
	return !r.waitingOnCI(ctx)
}

// waitsForProvider reports whether this run holds work a provider would take:
// a retry in the queue, or a ready task it may start. A task the budget holds
// back is one, however long its provider stays capped.
func (r *Runner) waitsForProvider() bool {
	s := r.Scheduler
	return s.startableRetries() > 0 ||
		len(s.startableReady(ReadyOpts{Only: s.Opts.Only, Deferred: s.deferred})) > 0
}

// reloadTasks takes tasks.json again when it changed, before the refill
// that may dispatch what it added. A file the run cannot read or walk is
// logged and the run keeps the tasks it had: a half-finished edit by hand
// must not end a run. Reports whether the queue changed.
func (r *Runner) reloadTasks(ctx context.Context) bool {
	if r.ReloadTasks == nil {
		return false
	}
	s := r.Scheduler
	tasks, changed, err := r.ReloadTasks(ctx)
	if err != nil {
		s.logger().Warn("tasks.json changed but could not be read; keeping the tasks this run had", "err", err)
		return false
	}
	if !changed {
		return false
	}
	added, err := s.Queue.Reload(tasks)
	if err != nil {
		s.logger().Warn("tasks.json changed into a DAG this run cannot walk; keeping the tasks it had", "err", err)
		return false
	}
	s.logger().Info("tasks.json changed; this run takes it", "tasks", len(tasks), "new", added)
	r.adoptStatuses(ctx)
	s.checkHandovers(ctx)
	return true
}

// adoptStatuses takes the database's status for every task this run is not
// itself moving, and reports how many changed.
//
// The queue is this run's memory, and the database is where the truth lives:
// a person unblocks or fixes a task with `orch task-status`, or a bookkeeping
// write fails after the queue already moved. Left alone, the run idles or
// exits with ready work (#255, #276). Skipped: tasks running, waiting out a
// retry, or waiting on CI. Those are done in the database (the agent said so)
// but not accepted yet, and adopting that would release their dependents onto
// unreviewed work (#230).
//
// ponytail: one read per task per sweep, fine for hundreds of tasks; a bulk
// read if a DAG ever gets far bigger.
func (r *Runner) adoptStatuses(ctx context.Context) int {
	if r.Statuses == nil {
		return 0
	}
	s := r.Scheduler
	skip := s.inFlightIDs()
	for id := range s.retryQueueIDs() {
		skip[id] = true
	}
	// Done in the database means the agent said so; the work is not verified.
	for id := range s.unverified {
		skip[id] = true
	}
	if r.CI != nil && r.CI.Backend != nil {
		rows, err := r.CI.Backend.TasksWithPendingCI(ctx)
		if err != nil {
			s.logger().Warn("could not list tasks waiting on CI; not adopting statuses", "err", err)
			return 0
		}
		for _, row := range rows {
			skip[row.ID] = true
		}
	}

	changed := map[string]model.Status{}
	for _, t := range s.Queue.AllTasks() {
		if skip[t.ID] {
			continue
		}
		db, err := r.Statuses.TaskStatus(ctx, t.ID)
		if err != nil {
			continue // not in the database yet, or unreadable: keep the run's view
		}
		if cur, _ := s.Queue.Status(t.ID); cur != db {
			s.logger().Info("adopting a status changed outside this run",
				"task", t.ID, "run", cur, "database", db)
			changed[t.ID] = db
		}
	}
	s.Queue.Hydrate(changed)
	return len(changed)
}

// waitingOnCI reports whether a task of this run has a PR still waiting on
// CI. A read that fails answers no, so a broken database ends the run the way
// it did before rather than holding it open blind.
func (r *Runner) waitingOnCI(ctx context.Context) bool {
	if r.Scheduler.Draining() {
		return false
	}
	s := r.Scheduler
	rows, err := r.ciRows(ctx)
	if err != nil {
		s.logger().Warn("could not list tasks waiting on CI; not waiting for them", "err", err)
		return false
	}
	n := len(rows)
	if n != r.ciWaiting && n > 0 {
		s.logger().Info("waiting on CI", "tasks", n)
	}
	r.ciWaiting = n
	return n > 0
}

// ciRows lists this run's tasks with a PR waiting on CI. Tasks outside this
// run's DAG are left out: the poller would not re-dispatch them either.
func (r *Runner) ciRows(ctx context.Context) ([]state.TaskRuntime, error) {
	if r.CI == nil || r.CI.Provider == nil || r.CI.Backend == nil {
		return nil, nil
	}
	rows, err := r.CI.Backend.TasksWithPendingCI(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing tasks with pending CI: %w", err)
	}
	var out []state.TaskRuntime
	for _, row := range rows {
		if _, ok := r.Scheduler.Queue.Task(row.ID); ok && row.PRURL != "" && !r.Scheduler.setBack(row.ID) && !r.Scheduler.notSmall[row.ID] {
			out = append(out, row)
		}
	}
	return out, nil
}

// checkStall says so when the run has gone stallThreshold without progress,
// once per stall. progressed is whether this tick moved anything; a child
// still running counts as progress too, since its own timeout bounds it.
//
// Before this, a run waiting on CI that never resolved, or on ready tasks it
// would not dispatch, idled in silence (#255).
func (r *Runner) checkStall(ctx context.Context, progressed bool) {
	s := r.Scheduler
	now := r.now()
	if progressed || len(s.InFlight()) > 0 {
		r.lastProgress, r.stallWarned = now, false
		return
	}
	if r.stallWarned || now.Sub(r.lastProgress) < stallThreshold {
		return
	}
	r.stallWarned = true
	stalled := now.Sub(r.lastProgress).Round(time.Second)
	waiting := r.stallSummary(ctx)
	s.logger().Warn("orch run has made no progress",
		"since", r.lastProgress.UTC().Format(time.RFC3339), "for", stalled, "waiting_on", waiting)
	if s.Notify != nil {
		s.Notify.Stalled(ctx, stalled, waiting)
	}
}

// stallSummary names what a stalled run is waiting on.
func (r *Runner) stallSummary(ctx context.Context) string {
	s := r.Scheduler
	var parts []string
	rows, err := r.ciRows(ctx)
	if err != nil {
		parts = append(parts, "CI, unreadable: "+err.Error())
	}
	for _, row := range rows {
		parts = append(parts, "CI on "+row.ID+" ("+row.PRURL+")")
	}
	reasons := s.DeferReasons()
	for _, item := range s.RetryQueue() {
		part := "a retry of " + item.Task.ID + " due " + item.EarliestAt.UTC().Format(time.RFC3339)
		// A due retry that waits for its model server says which.
		if reason := reasons[item.Task.ID]; strings.HasPrefix(reason, deferServer) {
			part += " (" + reason + ")"
		}
		parts = append(parts, part)
	}
	for _, t := range s.Queue.Ready(ReadyOpts{Only: s.Opts.Only, Deferred: s.deferred, Waiting: s.retryQueueIDs()}) {
		reason := reasons[t.ID]
		switch {
		case reason != "":
		case !s.mayStart(t.ID):
			reason = "--max-tasks reached"
		default:
			reason = "no reason recorded"
		}
		parts = append(parts, t.ID+" ready but not dispatched: "+reason)
	}
	if len(parts) == 0 {
		return "nothing this run can name"
	}
	return strings.Join(parts, "; ")
}

// permanentlyStuck names the ready tasks that can never be dispatched, when
// that is the only thing left to do.
//
// "Never" is meant literally, and the distinction matters: a task waiting on
// capacity or on a budget window is not stuck, because a slot frees and a
// window resets. A task whose model has no route, whose backend this binary
// has no adapter for, or whose backend has no configured concurrency cap will
// be refused identically on every future pass. Waiting for that is waiting
// forever.
//
// Returns nothing while anything is in flight or queued for retry — that is
// progress, however slow.
func (r *Runner) permanentlyStuck(ctx context.Context) []string {
	s := r.Scheduler
	if len(s.InFlight()) > 0 || s.startableRetries() > 0 {
		return nil
	}
	ready := s.startableReady(ReadyOpts{Only: s.Opts.Only, Deferred: s.deferred})

	// A retry held for an ACP approval is not progress.
	var stuck []string
	for _, item := range s.retryQueue {
		why := s.acpWaiting[item.Task.ID]
		if why != "" && !slices.ContainsFunc(ready, func(t model.Task) bool { return t.ID == item.Task.ID }) {
			stuck = append(stuck, item.Task.ID+" ("+why+")")
		}
	}
	for _, task := range ready {
		reason := dispatchBlocker(ctx, task, s)
		if reason == "" {
			// At least one task can still go; the run is not stuck.
			return nil
		}
		stuck = append(stuck, task.ID+" ("+reason+")")
	}
	return stuck
}

// dispatchBlocker names why a task can never be dispatched, or "" when it
// can.
func dispatchBlocker(ctx context.Context, task model.Task, s *Scheduler) string {
	key, route, ok, err := s.currentRoute(ctx, task)
	if err != nil {
		// The next tick reads again.
		return ""
	}
	if !ok {
		return "no route for model " + pyfmt.Quote(key)
	}
	if a, ok := s.acpAgent(ctx, route); ok && a.Held() {
		return a.Why()
	}
	backend := string(route.Backend)
	if !s.Sems.Knows(backend) {
		return "no concurrency cap configured for backend " + pyfmt.Quote(backend)
	}
	if _, err := providers.Get(route.Backend); err != nil {
		return err.Error()
	}
	return ""
}

// sleepWhileCapped parks the loop until the soonest budget window resets,
// and reports whether it slept.
//
// AllCapped is checked FIRST, and that ordering is the point: EarliestReset
// answers with the soonest reset among the providers that are currently
// blocked, not with a promise that they all are. Sleeping on it without the
// AllCapped check would park a run that still had a free provider to
// dispatch to — its own doc comment in internal/budget says so.
//
// It sleeps one chunk at a time, but a wait is news when it begins (D7), and
// again only when the reset it gave has passed with a later one ahead: an
// estimate that moves while it is still ahead is the same wait.
func (r *Runner) sleepWhileCapped(ctx context.Context) (bool, error) {
	if r.Budget == nil {
		return false, nil
	}
	capped, err := r.Budget.AllCapped(ctx)
	if err != nil || !capped {
		return false, err
	}

	resetAt, err := r.Budget.EarliestReset(ctx)
	if err != nil {
		return false, err
	}
	if resetAt.IsZero() {
		// Capped but with no reset to wait for. Sleeping forever would be
		// worse than ticking.
		return false, nil
	}

	now := r.now()
	wait := resetAt.Sub(now)
	if wait < time.Second {
		wait = time.Second
	}
	chunk := min(wait, budgetSleepChunk)

	began := r.waitBegan.IsZero()
	if began {
		// Round(0) keeps the wall clock only: the monotonic one stops while
		// the machine is suspended, which a night's wait may well be.
		r.waitBegan = now.Round(0)
	}
	if began || !now.Before(r.waitReset) && resetAt.After(now) {
		r.waitReset = resetAt
		r.Scheduler.logger().Info("every provider is capped; waiting for the window to reset",
			"sleeping", chunk, "resets_at", resetAt.UTC().Format(time.RFC3339))
		r.recordBudgetPause(ctx, resetAt, wait)
	}
	r.sleep(r.Scheduler.untilDeadline(chunk))
	return true, nil
}

// endBudgetWait records that the wait the run was in is over and how long it
// took, once. Outside a wait it does nothing.
func (r *Runner) endBudgetWait(ctx context.Context) {
	if r.waitBegan.IsZero() {
		return
	}
	waited := r.now().Sub(r.waitBegan)
	r.waitBegan, r.waitReset = time.Time{}, time.Time{}
	s := r.Scheduler
	if s.Backend == nil {
		return
	}
	// Against "-", as the pause is, and past a cancelled context, which may
	// be what ended the wait.
	if err := s.Backend.AppendEngineEvent(context.WithoutCancel(ctx), s.Opts.RunID, EventBudgetResumed, "-", "all",
		map[string]any{"waited_s": int(waited.Seconds())}); err != nil {
		s.logger().Error("recording the end of the budget pause failed", "err", err)
	}
}

func (r *Runner) recordBudgetPause(ctx context.Context, resetAt time.Time, wait time.Duration) {
	s := r.Scheduler
	if s.Backend == nil {
		return
	}
	// Python emits this against the task id "-", because the pause is the
	// run's and not any one task's.
	if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, EventBudgetPause, "-", "all",
		map[string]any{
			"reset_at":     resetAt.UTC().Format("2006-01-02T15:04:05Z"),
			"wait_seconds": wait.Seconds(),
		}); err != nil {
		s.logger().Error("recording the budget pause failed", "err", err)
	}
}

// reconcile sweeps for dispatch rows whose process is gone.
//
// A crashed orch, a closed shell, an OS session tear-down: the rows stay
// `in_flight` and their tasks stay `in-progress`, so nothing ever becomes
// ready again. The sweep removes the row and puts the task back to todo.
//
// It never fails the run. A reconciliation that cannot be done is not a
// reason to stop dispatching — the same fail-open the budget gate takes, and
// the same reason: an observability sweep must not be able to end a run.
func (r *Runner) reconcile(ctx context.Context, phase string) error {
	if r.Dispatches == nil {
		return nil
	}
	rows, err := r.Dispatches.InFlightDispatches(ctx)
	if err != nil {
		return fmt.Errorf("listing in-flight dispatches: %w", err)
	}

	s := r.Scheduler
	orphans := 0
	for _, row := range rows {
		// A row this process owns is not an orphan — it is a child we are
		// supervising right now.
		if _, ours := s.InFlight()[row.PID]; ours || s.tookOver(row) {
			continue
		}
		alive, known := pidAlive(row.PID)
		reason := "process is gone"
		if alive && project.PIDReused(row) {
			alive, reason = false, "the PID belongs to another process now"
		}
		if !known || alive {
			continue
		}

		orphans++
		if r.keepForVerify(ctx, row) {
			continue
		}
		r.releaseOrphan(ctx, row, reason)
	}

	if orphans > 0 {
		s.logger().Info("reconciled orphaned dispatches",
			"phase", phase, "orphans", orphans, "checked", len(rows))
	}
	return nil
}

// releaseOrphan clears an orphan's row and puts its task back in line.
func (r *Runner) releaseOrphan(ctx context.Context, row state.Dispatch, reason string) {
	s := r.Scheduler
	if err := r.recoverOutcome(ctx, row); err != nil {
		s.logger().Error("recording the outcome of an orphan dispatch failed", "task", row.TaskID, "err", err)
	}
	if err := r.Dispatches.ClearDispatch(ctx, row.RunID, row.TaskID); err != nil {
		s.logger().Error("clearing an orphan dispatch failed",
			"task", row.TaskID, "pid", row.PID, "err", err)
		return
	}
	// Back to todo so the next tick can pick it up. A task stuck
	// in-progress behind a dead process is the symptom this exists for.
	if _, known := s.Queue.Status(row.TaskID); known {
		if err := s.Queue.MarkTodo(row.TaskID); err != nil {
			s.logger().Error("resetting an orphan task failed",
				"task", row.TaskID, "err", err)
		}
	}
	r.recordReconciled(ctx, row, reason)
}

func (r *Runner) recordReconciled(ctx context.Context, row state.Dispatch, reason string) {
	s := r.Scheduler
	if s.Backend == nil {
		return
	}
	if err := s.Backend.AppendEngineEvent(ctx, row.RunID, EventReconciled,
		row.TaskID, row.Backend, map[string]any{
			"pid":    row.PID,
			"reason": reason,
		}); err != nil {
		s.logger().Error("recording the reconciliation failed",
			"task", row.TaskID, "err", err)
	}
}

// recoverOutcome writes the outcome event of an orphan dispatch whose agent
// had finished: its orch recorded the exit (RecordExit) and died before the
// outcome, mostly while the work was being verified (#1006). Without it the
// attempt's spend has no success to go with it, and the route suggestions
// count it as failed. Writing it twice is one event, by its dedup hash.
func (r *Runner) recoverOutcome(ctx context.Context, row state.Dispatch) error {
	if r.Attempts == nil {
		return nil
	}
	a, ok, err := exitOf(ctx, r.Attempts, row)
	if err != nil || !ok {
		return err
	}
	d, o := exitedDispatch(row, a, model.RouteEntry{})
	ts := utcSecond(o.StartedAt.Add(o.Duration))
	ev := outcomeEvent(row.RunID, d, o, ts, a.Attempt)
	delete(ev.Extra, "exit_code") // not kept on the attempt
	ev.Extra["recovered"] = true
	if err := r.Attempts.AppendEvent(ctx, row.RunID, ev); err != nil {
		return err
	}
	if m := mismatchEvent(row.RunID, d, o, ts, a.Attempt); m != nil {
		return r.Attempts.AppendEvent(ctx, row.RunID, *m)
	}
	return nil
}

// exitOf finds the attempt an in-flight row's agent finished, if it did: the
// newest with the row's run, task and number that ended after it started. The
// number starts again at 1 on a CI retry, so it does not settle it alone.
func exitOf(ctx context.Context, st AttemptStore, row state.Dispatch) (state.Attempt, bool, error) {
	started, ok := state.ParseTS(row.StartedAt)
	if !ok {
		return state.Attempt{}, false, nil
	}
	attempts, err := st.Attempts(ctx)
	if err != nil {
		return state.Attempt{}, false, err
	}
	for _, a := range slices.Backward(attempts) {
		if a.RunID != row.RunID || a.TaskID != row.TaskID || a.Attempt != row.Attempt {
			continue
		}
		finished, ok := state.ParseTS(a.FinishedAt)
		return a, ok && !finished.Before(started), nil
	}
	return state.Attempt{}, false, nil
}

// pidAlive reports whether a process exists, and whether the answer is known.
//
// Signal 0 checks for existence without delivering anything. The three
// outcomes are not two: ESRCH means gone, EPERM means the process exists and
// belongs to someone else — so it is ALIVE — and anything else means the
// question could not be answered, where the safe reading is to leave the row
// alone rather than reap a running dispatch.
func pidAlive(pid int) (alive, known bool) {
	if pid <= 0 {
		return false, false
	}
	err := syscall.Kill(pid, 0)
	switch {
	case err == nil:
		return true, true
	case errors.Is(err, syscall.ESRCH):
		return false, true
	case errors.Is(err, syscall.EPERM):
		return true, true
	default:
		return false, false
	}
}

// killAllGroups SIGKILLs every in-flight child's process group. The second
// signal's escalation.
func (r *Runner) killAllGroups() {
	for _, entry := range r.Scheduler.InFlight() {
		entry.Spawned.signalGroup(syscall.SIGKILL)
	}
}

// signalSource returns the channel the loop watches, and a function to stop
// watching. A test supplies its own channel rather than signalling the test
// binary, which would take the whole suite down with it.
func (r *Runner) signalSource() (<-chan os.Signal, func()) {
	if r.Signals != nil {
		return r.Signals, func() {}
	}
	// SIGTERM is handled identically to SIGINT, so `kill <pid>` behaves like
	// Ctrl-C rather than stranding children.
	ch := make(chan os.Signal, 2)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	return ch, func() { signal.Stop(ch) }
}

// StartDraining stops new dispatches while letting what is running finish.
func (s *Scheduler) StartDraining() { s.draining = true }

// ClearDeferred forgets the operator's deferrals and returns how many there
// were, so semi mode can offer them again before the run ends.
func (s *Scheduler) ClearDeferred() int {
	n := len(s.deferred)
	s.deferred = make(map[string]bool)
	return n
}

// compile-time check that budget.Gate satisfies the window interface.
var _ BudgetWindow = (*budget.Gate)(nil)

// compile-time reminder that the loop only names statuses through model.
var _ model.Status = model.StatusTodo
