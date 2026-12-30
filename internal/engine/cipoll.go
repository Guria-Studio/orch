package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/prompt"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/vcs"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// CI status values, as written into `tasks_runtime.ci_status`. Python's
// strings, because the dashboard and `orch status` read the column.
const (
	CIStatusPending = "pending"
	CIStatusSuccess = "success"
	CIStatusFailure = "failure"
	// CIStatusSkipped is how a project with auto-PR but no CI configured
	// says there was never anything to wait for — a different answer from
	// success. The poller never sees it, because TasksWithPendingCI returns
	// only rows still `pending`; it is named here so the four values that
	// the column's CHECK constraint allows are all accounted for in one
	// place.
	CIStatusSkipped = "skipped"
)

// CI event types. Python's spellings, from the set orch.py emits.
const (
	EventCIRedispatch      = "ci_redispatch"
	EventCISuccess         = "ci_success"
	EventCIFailureRetry    = "ci_failure_retry"
	EventCIBlocked         = "ci_blocked"
	EventPRAutoMerged      = "pr_auto_merged"
	EventPRAutoMergeFailed = "pr_auto_merge_failed"
	// EventCINoChecks is Go only: a PR finished with no check ever reported.
	EventCINoChecks = "ci_no_checks"
	// EventPRMerged is Go only: the PR was merged outside orch while its CI
	// was still being watched (#255).
	EventPRMerged = "pr_merged"
	// EventCIConflictRetry is Go only: a PR that conflicted with its base was
	// brought up to date, by orch alone or through the agent (#438).
	EventCIConflictRetry = "ci_conflict_retry"
)

// ciNoChecksGrace is how long a PR may report no check at all before orch
// stops waiting for one. GitHub registers a workflow's checks within seconds
// of the push; a PR still bare after this has no CI to wait on (#233).
//
// ponytail: fixed and in memory, so a restarted run waits the grace again;
// a vcs.* config key if a repo's checks are ever slower to appear.
const ciNoChecksGrace = 10 * time.Minute

// defaultCIPollInterval matches Python's `vcs.ci_poll_interval_s` default.
const defaultCIPollInterval = 30 * time.Second

// defaultCIMaxRetries matches Python's `vcs.ci_max_retries` default: one
// re-dispatch with the CI logs, then the task is blocked.
const defaultCIMaxRetries = 1

// CIBackend is the slice of state.Backend the poller reads and writes. A
// narrow interface so the poller is testable without a database, and so
// every CI column this package touches is listed in one place.
type CIBackend interface {
	// TasksWithPendingCI returns tasks that have a PR open and whose CI has
	// not resolved — both conditions, because a task with no PR has no CI to
	// poll and one whose CI finished must not come back round.
	TasksWithPendingCI(ctx context.Context) ([]state.TaskRuntime, error)
	SetTaskCIStatus(ctx context.Context, taskID, status string) error
	// IncrementCIAttempts bumps the counter and returns its new value —
	// which is the number of the attempt just started. Python compares the
	// stored counter, increments it, and then emits `ci_attempts + 1`
	// separately; having the write hand back the number removes the chance
	// of the event and the column disagreeing, and the arithmetic only ever
	// showed its off-by-one with ci_max_retries > 1.
	IncrementCIAttempts(ctx context.Context, taskID string) (int, error)
	// SetCIAttempts puts the counter back: 0 for the target of a hand-over.
	SetCIAttempts(ctx context.Context, taskID string, n int) error
}

// CIWorktree is the slice of internal/worktree the poller needs: bringing a
// removed worktree back so the failing logs can be left in it, and bringing a
// conflicting branch up to date with its base (#438).
type CIWorktree interface {
	Recreate(ctx context.Context, taskID string) (string, error)
	MergeBase(ctx context.Context, taskID, baseBranch string) (worktree.MergeResult, error)
	// UndoMerge takes back a merge of the base nothing was added to.
	UndoMerge(ctx context.Context, taskID string) error
	Push(ctx context.Context, taskID string) error
	Remove(ctx context.Context, taskID string) error
}

// CIPoller watches the pull requests a run opened and acts on what CI says.
//
// Port of orch.py's `_check_ci_once`. It is only ever active when worktree
// mode AND auto-PR are both on — without a PR there is nothing to poll — so
// a nil Provider or a nil Backend disables it entirely rather than being an
// error.
type CIPoller struct {
	Provider vcs.Provider
	Backend  CIBackend
	// Worktree recreates a task's worktree so the CI logs have somewhere to
	// live. Nil means worktree mode is off, and a CI failure then blocks the
	// task rather than retrying blind.
	Worktree CIWorktree

	// PollInterval is how often CI is actually asked. Python reads
	// `vcs.ci_poll_interval_s`; zero means the default.
	PollInterval time.Duration
	// MaxRetries is how many times a failing CI re-dispatches the task with
	// its logs before the task is blocked. Python reads `vcs.ci_max_retries`.
	MaxRetries int
	// CIMaxAttempts is retry.ci_failed.max_attempts as written, 0 included;
	// nil leaves MaxRetries (ciLimit).
	CIMaxAttempts *int
	// CIBackoff is retry.ci_failed.backoff_seconds: how long a task waits
	// after a red CI before its agent is dispatched again.
	CIBackoff time.Duration
	// ConflictRetries is how many times a PR that conflicts with its base is
	// handed to the agent to resolve before the task is blocked (#438). The
	// value is taken as is: 0 turns conflict retries off, clean merges
	// included, and blocks as before. `orch run` reads
	// retry.conflict.max_attempts.
	ConflictRetries int
	// AutoMerge merges a PR whose CI went green. Python reads
	// `github.auto_merge`.
	AutoMerge bool
	// Squash and MergeWhenPassing are passed to MergePR. Python hardcodes
	// both on (`gh pr merge --squash --auto`); internal/vcs made them
	// parameters, so they are surfaced here and `orch run` sets both. Both
	// off is a `gh pr merge` with no method, which gh refuses outside a
	// terminal (#232).
	Squash           bool
	MergeWhenPassing bool
	// MergeQueue merges green PRs through orch's queue (#522,
	// merge_queue.enabled): one at a time, in order, each brought up to date
	// with the base and re-verified first. Needs AutoMerge and a Queue store.
	MergeQueue bool
	// Reverify is merge_queue.reverify: when_base_moved or never.
	Reverify string
	// Queue keeps the queue across runs; state.SQLite is one.
	Queue MergeQueueStore

	lastPoll time.Time
	// noChecksSince is when each task's PR was first seen with no checks.
	noChecksSince map[string]time.Time
	// prStateAt is when each task's PR state was last read (prStateDue).
	prStateAt map[string]time.Time
	// merges is each green PR's auto-merge retry state (#347).
	merges map[string]*mergeRetry
	// conflictAttempts counts each task's conflict retries sent to the agent.
	// ponytail: in memory, so a restarted run grants retry.conflict again;
	// a tasks_runtime column if that ever matters.
	conflictAttempts map[string]int
	// sendFails is, per task, the polls in a row that could not send it back
	// to its agent or publish its merge (unsent); staleConflicts, those on
	// which the forge still called a conflict what the branch already holds.
	// In memory: a restarted run counts afresh, and ends at the same place.
	sendFails, staleConflicts map[string]*failRun
	// polls numbers the sweeps, so that a failRun knows it is still going.
	polls int
	// semanticWarned is the tasks whose warn-mode semantic collisions were
	// recorded at the merge already, so a merge retry does not repeat them.
	semanticWarned map[string]bool
	// reverifying is the local verify running on each conflicting PR whose
	// base merged cleanly, before the push (#522).
	reverifying map[string]*pendingReverify
	// spawn runs a re-verify; nil starts a goroutine. Tests run it inline.
	spawn func(func())
	// queueDelegated caches whether the base branch has GitHub's merge
	// queue on (nil: not asked yet); orch then leaves the order to it.
	queueDelegated *bool
}

// Poll asks CI about every task waiting on it, if enough time has passed.
// Returns how many tasks it acted on.
//
// Never returns an error for a CI outcome — a red build is a result, not a
// failure of the poller. It returns one only when the whole sweep could not
// happen, and even then the loop carries on: a CI poller that can end a run
// would be worse than one that is briefly blind.
func (p *CIPoller) Poll(ctx context.Context, s *Scheduler) (int, error) {
	if p == nil || p.Provider == nil || p.Backend == nil {
		return 0, nil
	}
	now := s.now()
	if !p.lastPoll.IsZero() && now.Sub(p.lastPoll) < p.pollInterval() {
		return 0, nil
	}
	p.lastPoll = now
	p.polls++

	pending, err := p.Backend.TasksWithPendingCI(ctx)
	if err != nil {
		return 0, fmt.Errorf("listing tasks with pending CI: %w", err)
	}

	acted := 0
	green := map[string]state.TaskRuntime{}
	// calm are the PRs read as neither red nor conflicting.
	var calm []string
	for _, row := range pending {
		if s.commentsWaiting(ctx, row.ID) {
			continue // line comments came after this row was read
		}
		if row.PRURL == "" {
			// Defensive: a row with no PR has no CI to ask about, and
			// asking `gh` about an empty URL is an error per tick forever.
			continue
		}
		state, err := p.Provider.CIStatus(row.PRURL)
		// Ask whether the PR itself was merged or closed only when CI alone
		// cannot settle it: a red build (never re-dispatch against a merged
		// PR), a conflict, or a PR still pending or unreadable, and those at
		// most every prStateEvery. Asking on every poll doubled the gh calls.
		settledByCI := err == nil && state == vcs.CISuccess
		mustAsk := err == nil && (state == vcs.CIFailure || state == vcs.CIConflict || state == vcs.CINotStarted)
		if !settledByCI && (mustAsk || p.prStateDue(row.ID, now)) {
			if p.prSettled(ctx, s, row) {
				acted++
				continue
			}
		}
		if err != nil {
			s.logger().Warn("reading CI status failed; will retry next poll",
				"task", row.ID, "pr", row.PRURL, "err", err)
			continue
		}
		if state != vcs.CIFailure && state != vcs.CIConflict {
			calm = append(calm, row.ID)
		}
		if state != vcs.CINone {
			delete(p.noChecksSince, row.ID)
		}
		switch state {
		case vcs.CISuccess:
			green[row.ID] = row
			if p.ciSucceeded(ctx, s, row) {
				acted++
			}
		case vcs.CIFailure:
			p.ciFailed(ctx, s, row)
			acted++
		case vcs.CIConflict:
			if p.ciConflict(ctx, s, row) {
				acted++
			}
		case vcs.CINotStarted:
			// Nothing in the code made it red, so no agent retry: the
			// operator fixes GitHub, re-runs the job and unblocks (#501).
			// A retry outstanding decides it at its reap, as in ciFailed.
			if !s.inFlightIDs()[row.ID] && !s.retryQueueIDs()[row.ID] {
				p.block(ctx, s, row, ciNotStartedReason, false)
				acted++
			}
		case vcs.CINone:
			if p.noChecksFor(row.ID, now) >= ciNoChecksGrace {
				delete(p.noChecksSince, row.ID)
				p.ciNoChecks(ctx, s, row)
				acted++
			}
		case vcs.CIPending:
			// Nothing to do yet.
		}
	}
	if p.queueOn() {
		acted += p.processQueue(ctx, s, pending, green)
	}
	p.forget(calm)
	return acted, nil
}

// prSettled finishes the task of a PR merged outside orch, and blocks the task
// of one closed without merging. Reports whether it did. Either PR's CI is
// stale or unreadable, and polling it would go on forever (#255).
//
// A state it cannot read, or a provider that cannot tell, leaves the row to
// the CI verdict as before.
func (p *CIPoller) prSettled(ctx context.Context, s *Scheduler, row state.TaskRuntime) bool {
	// A CI retry running or queued for this task decides it at its reap, as
	// in ciFailed (#248): settling it here would dispatch a finished task.
	if s.inFlightIDs()[row.ID] || s.retryQueueIDs()[row.ID] {
		return false
	}
	prState, err := p.Provider.PRState(row.PRURL)
	if errors.Is(err, vcs.ErrPRStateUnsupported) {
		return false
	}
	if err != nil {
		s.logger().Warn("reading the PR state failed; asking CI instead",
			"task", row.ID, "pr", row.PRURL, "err", err)
		return false
	}
	switch prState {
	case vcs.PRMerged:
		delete(p.noChecksSince, row.ID)
		s.logger().Info("the PR was merged outside orch; finishing the task", "task", row.ID, "pr", row.PRURL)
		p.settleMerged(ctx, s, row)
		return true
	case vcs.PRClosed:
		delete(p.noChecksSince, row.ID)
		p.block(ctx, s, row, "PR closed without merging: "+row.PRURL, false)
		return true
	case vcs.PROpen:
	}
	return false
}

// settleMerged finishes the task of a PR merged outside the run, and records
// it, unless Accept got there since this sweep read the row.
func (p *CIPoller) settleMerged(ctx context.Context, s *Scheduler, row state.TaskRuntime) {
	// success: the column has no "merged", and a merge is the change
	// accepted. The event says it was a person, not CI.
	m, ok := p.Backend.(project.MergedMarker)
	if !ok { // a backend with no comments to check, as the tests' fake
		p.finishTask(ctx, s, row, CIStatusSuccess, "PR merged: "+row.PRURL)
		p.emit(ctx, s, EventPRMerged, row, map[string]any{"pr_url": row.PRURL})
		return
	}
	p.sent(row.ID)
	first, err := project.MarkMerged(ctx, m, row.ID, row.PRURL, "")
	if err != nil {
		s.logger().Error("recording done failed", "task", row.ID, "err", err)
	}
	if err := p.Backend.SetTaskCIStatus(ctx, row.ID, CIStatusSuccess); err != nil {
		s.logger().Error("recording the CI status failed", "task", row.ID, "status", CIStatusSuccess, "err", err)
	}
	if err := s.Queue.MarkDone(row.ID); err != nil {
		s.logger().Error("mark done failed", "task", row.ID, "err", err)
	}
	if first {
		p.emit(ctx, s, EventPRMerged, row, map[string]any{"pr_url": row.PRURL})
	}
}

// prStateEvery bounds how often a PR still waiting on CI is asked whether it
// was merged or closed by hand.
const prStateEvery = 5 * time.Minute

// prStateDue reports whether the task's PR state is due to be read again, and
// if so starts its clock.
func (p *CIPoller) prStateDue(taskID string, now time.Time) bool {
	if p.prStateAt == nil {
		p.prStateAt = map[string]time.Time{}
	}
	if last, ok := p.prStateAt[taskID]; ok && now.Sub(last) < prStateEvery {
		return false
	}
	p.prStateAt[taskID] = now
	return true
}

// noChecksFor is how long the task's PR has reported no checks, starting the
// clock the first time it is seen that way.
func (p *CIPoller) noChecksFor(taskID string, now time.Time) time.Duration {
	if p.noChecksSince == nil {
		p.noChecksSince = map[string]time.Time{}
	}
	since, ok := p.noChecksSince[taskID]
	if !ok {
		p.noChecksSince[taskID] = now
		return 0
	}
	return now.Sub(since)
}

func (p *CIPoller) pollInterval() time.Duration {
	if p.PollInterval <= 0 {
		return defaultCIPollInterval
	}
	return p.PollInterval
}

func (p *CIPoller) maxRetries() int {
	if p.MaxRetries <= 0 {
		return defaultCIMaxRetries
	}
	return p.MaxRetries
}

// ciLimit is how many times a task's route gets it back after a red CI. It is
// the one place that says it.
func (p *CIPoller) ciLimit() int {
	if p.CIMaxAttempts != nil {
		return max(*p.CIMaxAttempts, 0)
	}
	return p.maxRetries()
}

// ciTarget is where a red CI hands a task over to.
type ciTarget struct {
	key   string
	route model.RouteEntry
}

// ciSpentOn is what follows when row's red CI has no dispatch left on its
// route: the route to hand the task to, or nil with sendBack false once the
// task is blocked or has to wait for the next poll. A small task is handed
// over; any other is blocked, and so is one whose limit sends nothing back.
func (p *CIPoller) ciSpentOn(ctx context.Context, s *Scheduler, row state.TaskRuntime) (to *ciTarget, sendBack bool) {
	task, ok := s.Queue.Task(row.ID)
	if !ok {
		p.ciSpent(ctx, s, row)
		return nil, false
	}
	_, route, ok, err := s.currentRoute(ctx, task)
	switch {
	case err != nil:
		p.unsent(ctx, s, row, ciUnsent, "its route is not known: "+err.Error())
		return nil, false
	case p.ciLimit() == 0 || !ok || !route.SmallTasks():
		p.ciSpent(ctx, s, row)
		return nil, false
	}
	key, target, ok := s.handoverTarget(ctx, route, task.Model)
	switch {
	case !ok:
		p.block(ctx, s, row, noRoute("CI failed"), false)
	case s.atCap():
		s.recordCap(ctx, task, key, target.Backend, causeCI, 0)
		p.block(ctx, s, row, s.capDetail(), false)
	default:
		return &ciTarget{key, target}, true
	}
	return nil, false
}

// ciSpent is the one exit of a task whose red CI reached its limit.
func (p *CIPoller) ciSpent(ctx context.Context, s *Scheduler, row state.TaskRuntime) {
	// The count of a task a red CI handed over is its target's alone, so the
	// reason says whose each was.
	if task, ok := s.Queue.Task(row.ID); ok {
		if h, err := s.handoverOf(ctx, task); err == nil && h != nil && h.Cause == causeCI {
			p.block(ctx, s, row, fmt.Sprintf("CI failed: %d attempt(s) on %s, the route it was handed over to, after %d on %s",
				row.CIAttempts, h.To, h.CIAttempts, h.From), false)
			return
		}
	}
	// "Blocked after 0 CI attempts" says nothing: then the reason is sent.
	p.block(ctx, s, row, "CI failed", row.CIAttempts > 0)
}

// A PR that cannot be sent back or published, or that the forge keeps calling
// a conflict it no longer has, blocks its task only after this many polls in a
// row AND this long since the first: a locked key after sleep is not for good,
// and GitHub takes seconds to recompute a PR after a push.
const (
	sendBackPolls      = 5
	staleConflictPolls = 10
	failingFor         = 15 * time.Minute
)

// failRun is a run of polls that met the same problem.
type failRun struct {
	polls, last int // how many, and the sweep that met it last
	since       time.Time
}

// failing counts this sweep in the task's run of m, and reports whether it has
// had both the polls and the time.
func (p *CIPoller) failing(m *map[string]*failRun, taskID string, polls int, now time.Time) (*failRun, bool) {
	if *m == nil {
		*m = map[string]*failRun{}
	}
	r := (*m)[taskID]
	if r == nil {
		r = &failRun{since: now}
		(*m)[taskID] = r
	}
	r.polls, r.last = r.polls+1, p.polls
	return r, r.polls >= polls && now.Sub(r.since) >= failingFor
}

// forget ends the runs of the calm PRs: their problem is no longer there. One
// this sweep met anyway, or whose merge is being verified, goes on.
func (p *CIPoller) forget(calm []string) {
	for _, id := range calm {
		delete(p.staleConflicts, id)
		if _, verifying := p.reverifying[id]; verifying {
			continue
		}
		if r := p.sendFails[id]; r != nil && r.last != p.polls {
			delete(p.sendFails, id)
		}
	}
}

// unblockHint is how the person goes on from a task the poller gave up on.
func unblockHint(taskID string) string {
	return "; fix that, then run it again with `orch task set --id " + taskID + " --status todo`"
}

// unsent counts a poll that could not do what row's PR needs, and blocks the
// task once it has had its polls and its time: a red PR must not hold the run
// for ever. Reports whether it blocked.
func (p *CIPoller) unsent(ctx context.Context, s *Scheduler, row state.TaskRuntime, what, why string) bool {
	r, spent := p.failing(&p.sendFails, row.ID, sendBackPolls, s.now())
	s.logger().Warn(what, "task", row.ID, "why", why, "polls", r.polls)
	if !spent {
		return false
	}
	p.block(ctx, s, row, keepTail(what+": "+why, unblockHint(row.ID)), false)
	return true
}

// sent forgets row's failed polls: it went back, was pushed or is settled.
func (p *CIPoller) sent(taskID string) {
	delete(p.sendFails, taskID)
	delete(p.staleConflicts, taskID)
}

// ciSucceeded finishes a task whose CI went green, and merges its PR when
// the project asked for that. Reports whether it acted: a merge put off to a
// later poll is not progress.
//
// With auto-merge on, the merge comes BEFORE the task is finished (#347).
// Finishing releases the dependents, and a dependent dispatched while the
// merge is still being retried starts from a base without this task's code —
// which is how several green PRs left open became dependents built on
// nothing. A merge that will not go through after mergeMaxAttempts finishes
// the task anyway, as before, with the PR open and the reason recorded.
func (p *CIPoller) ciSucceeded(ctx context.Context, s *Scheduler, row state.TaskRuntime) bool {
	// A count of 0 reads as green at first try (the report's first pass).
	if task, ok := s.Queue.Task(row.ID); ok && row.CIAttempts == 0 {
		if h, err := s.handoverOf(ctx, task); err == nil && h != nil && h.Cause == causeCI {
			if err := p.Backend.SetCIAttempts(ctx, row.ID, 1); err != nil {
				s.logger().Error("recording the earlier red CI failed", "task", row.ID, "err", err)
			}
		}
	}
	if !p.AutoMerge {
		p.semanticBlocked(ctx, s, row) // records only: a person merges
		p.finishTask(ctx, s, row, CIStatusSuccess, "CI passed")
		p.emit(ctx, s, EventCISuccess, row, map[string]any{"pr_url": row.PRURL})
		return true
	}
	if p.queueing(ctx, s, row) {
		// The queue merges it in its turn (processQueue, after this sweep).
		p.enqueue(ctx, s, row)
		return false
	}
	acted, _ := p.mergeGreen(ctx, s, row)
	return acted
}

// mergeGreen merges a green PR now, retrying a merge the forge refused for
// a while, and finishes its task. Reports whether it acted and whether the
// PR merged.
func (p *CIPoller) mergeGreen(ctx context.Context, s *Scheduler, row state.TaskRuntime) (acted, merged bool) {
	now := s.now()
	m := p.mergeRetryFor(row.ID)
	if now.Before(m.nextAt) {
		return false, false
	}
	if p.semanticBlocked(ctx, s, row) {
		delete(p.merges, row.ID)
		return true, false
	}
	if s.commentsWaiting(ctx, row.ID) {
		delete(p.merges, row.ID)
		return true, false
	}
	err := p.Provider.MergePR(row.PRURL, p.Squash, p.MergeWhenPassing)
	if err == nil {
		delete(p.merges, row.ID)
		p.finishTask(ctx, s, row, CIStatusSuccess, "CI passed")
		p.emit(ctx, s, EventCISuccess, row, map[string]any{"pr_url": row.PRURL})
		p.emit(ctx, s, EventPRAutoMerged, row, map[string]any{"pr_url": row.PRURL})
		return true, true
	}

	var me *vcs.MergeError
	updated := errors.As(err, &me) && me.BranchUpdated
	if updated {
		m.updates++
	} else {
		m.attempts++
	}
	if mergeRetryable(err) && m.attempts < mergeMaxAttempts && m.updates <= mergeMaxBranchUpdates {
		wait := mergeBackoff(m.attempts)
		m.nextAt = now.Add(wait)
		msg := "auto-merge did not go through; retrying"
		if updated {
			msg = "the PR was behind its base and was updated; merging after CI passes again"
		}
		s.logger().Info(msg, "task", row.ID, "pr", row.PRURL,
			"attempt", m.attempts, "branch_updates", m.updates, "next_in", wait, "err", err)
		return false, false
	}

	// Out of attempts, or a failure no wait can fix: the existing outcome —
	// the task is done, the PR is green and open — but said where it is
	// seen. The event carries gh's own words, and the task's note says the
	// PR is still open, which is what a person has to act on.
	delete(p.merges, row.ID)
	tries := m.attempts + m.updates
	s.logger().Warn("auto-merge failed; the PR is green and still open",
		"task", row.ID, "pr", row.PRURL, "attempts", tries, "err", err)
	p.finishTask(ctx, s, row, CIStatusSuccess, fmt.Sprintf(
		"CI passed; auto-merge failed after %d attempt(s), the PR is still open: %s (%v)", tries, row.PRURL, err))
	p.emit(ctx, s, EventCISuccess, row, map[string]any{"pr_url": row.PRURL})
	p.emit(ctx, s, EventPRAutoMergeFailed, row, map[string]any{
		"pr_url": row.PRURL, "attempts": tries, "error": err.Error(),
	})
	return true, false
}

// Auto-merge retry policy (#347). Five attempts with the waits below span
// about two and a half minutes of polling — long enough for GitHub to
// recompute mergeability after a sibling PR merged, short enough that a PR
// that will not merge is reported while someone is still watching. A PR
// that was behind and got updated does not spend an attempt: its CI runs
// again, which is the wait; mergeMaxBranchUpdates bounds a base that keeps
// moving.
const (
	mergeMaxAttempts      = 5
	mergeMaxBranchUpdates = 3
)

// mergeBackoff is the wait after the given number of failed attempts.
func mergeBackoff(failed int) time.Duration {
	if failed < 1 {
		failed = 1
	}
	d := time.Duration(failed) * 15 * time.Second
	if d > time.Minute {
		d = time.Minute
	}
	return d
}

// mergeRetryable reports whether a failed merge is worth asking again. A
// provider that diagnosed the failure says so itself; any other merge
// failure is retried within the budget, since the merge itself is
// idempotent. A gh that is missing or logged out, or an error that is not a
// merge failure at all, is not going to change in two minutes.
func mergeRetryable(err error) bool {
	var me *vcs.MergeError
	if errors.As(err, &me) {
		return me.Retryable
	}
	var cliErr *vcs.CLIError
	if errors.As(err, &cliErr) {
		return false
	}
	return errors.Is(err, vcs.ErrMergeFailed)
}

// mergeRetry is one task's auto-merge retry state. In memory: a restarted
// run finds the row still pending CI and starts a fresh budget, which is the
// right side to err on.
type mergeRetry struct {
	attempts int
	updates  int
	nextAt   time.Time
}

func (p *CIPoller) mergeRetryFor(taskID string) *mergeRetry {
	if p.merges == nil {
		p.merges = map[string]*mergeRetry{}
	}
	m, ok := p.merges[taskID]
	if !ok {
		m = &mergeRetry{}
		p.merges[taskID] = m
	}
	return m
}

// ciNoChecks finishes a task whose PR never reported a check within the
// grace: the repo has no CI to wait on. `skipped` is the column's word for
// exactly that, and it takes the row out of the pending filter. No
// auto-merge — nothing vouched for the change.
func (p *CIPoller) ciNoChecks(ctx context.Context, s *Scheduler, row state.TaskRuntime) {
	s.logger().Warn("no CI check was reported; finishing the task without CI and without merging",
		"task", row.ID, "pr", row.PRURL, "grace", ciNoChecksGrace)
	p.finishTask(ctx, s, row, CIStatusSkipped, "no CI checks reported")
	p.emit(ctx, s, EventCINoChecks, row, map[string]any{"pr_url": row.PRURL})
}

// finishTask records a task done by the poller's verdict.
func (p *CIPoller) finishTask(ctx context.Context, s *Scheduler, row state.TaskRuntime, ciStatus, note string) {
	p.sent(row.ID)
	if err := p.Backend.SetTaskCIStatus(ctx, row.ID, ciStatus); err != nil {
		s.logger().Error("recording the CI status failed", "task", row.ID, "status", ciStatus, "err", err)
	}
	if err := s.Queue.MarkDone(row.ID); err != nil {
		s.logger().Error("mark done failed", "task", row.ID, "err", err)
	}
	// And in the database. The queue is this run's view; the row is what
	// `orch status` and the dashboard show afterwards, and a task whose CI
	// went green while the queue alone learned about it would read as
	// in-progress forever.
	if err := s.Backend.Transition(ctx, row.ID, model.StatusDone, note); err != nil {
		s.logger().Error("recording done failed", "task", row.ID, "err", err)
	}
}

// block is the CI verdict nothing more can change: a failure out of retries,
// or a PR whose CI will never run.
func (p *CIPoller) block(ctx context.Context, s *Scheduler, row state.TaskRuntime, reason string, retriesUsed bool) {
	p.sent(row.ID)
	if err := p.Backend.SetTaskCIStatus(ctx, row.ID, CIStatusFailure); err != nil {
		s.logger().Error("recording CI failure failed", "task", row.ID, "err", err)
	}
	if err := s.Queue.MarkBlocked(row.ID); err != nil {
		s.logger().Error("mark blocked failed", "task", row.ID, "err", err)
	}
	if err := transitionThroughTodo(ctx, s.Backend, row.ID, model.StatusBlocked, reason); err != nil {
		s.logger().Error("recording blocked failed", "task", row.ID, "err", err)
	}
	p.emit(ctx, s, EventCIBlocked, row, map[string]any{
		"pr_url": row.PRURL, "attempts": row.CIAttempts, "reason": reason,
	})
	// "Blocked after N CI attempts" only when that is what happened; a
	// conflict or a closed PR is announced with its own reason.
	switch {
	case s.Notify == nil:
	case retriesUsed:
		s.Notify.CIBlocked(ctx, row.ID, row.PRURL, row.CIAttempts)
	default:
		s.Notify.Blocked(ctx, row.ID, reason)
	}
}

// ciFailed re-dispatches the task with the failing logs, or blocks it once
// the attempts are used up.
func (p *CIPoller) ciFailed(ctx context.Context, s *Scheduler, row state.TaskRuntime) {
	// A re-dispatch does not push a new commit the instant it is queued: the
	// PR head this poll just read is still describing the failure that
	// caused the LAST re-dispatch until the agent it started finishes and
	// pushes a fix. Nothing here tells a stale failure apart from a fresh one
	// by itself (CIStatus reports only the current state, not which head it
	// is for), so instead this skips the row entirely while that re-dispatch
	// is still outstanding — either already running (s.inFlightIDs) or
	// queued and waiting for the scheduler to fork it
	// (s.retryQueueIDs) — rather than counting the same failure twice (#248).
	if s.inFlightIDs()[row.ID] || s.retryQueueIDs()[row.ID] {
		return
	}
	// While draining, Refill never runs, so a re-dispatch queued here could
	// never actually start: it would just sit until the process exits. Same
	// unresolved failure, so it is left pending CI for the next run rather
	// than spending a retry — or blocking the task — on nothing (#248).
	if s.closed() || s.setBack(row.ID) {
		return
	}
	var to *ciTarget
	if row.CIAttempts >= p.ciLimit() {
		var sendBack bool
		if to, sendBack = p.ciSpentOn(ctx, s, row); !sendBack {
			return
		}
	}

	if s.leftRed(ctx, row.ID, to) {
		return
	}

	// The logs are what makes the retry worth anything — without them the
	// agent re-runs the same work blind. A failure to fetch them is not a
	// reason to skip the retry, so it becomes the same placeholder Python
	// uses.
	logs, err := p.Provider.CILogs(row.PRURL)
	if err != nil {
		s.logger().Warn("fetching CI logs failed; retrying without them",
			"task", row.ID, "err", err)
		logs = "(log retrieval failed)"
	}

	if !p.redispatch(ctx, s, row, logs, to) {
		return
	}

	// The counter goes up when the agent starts (countStart), so a run that
	// ends first leaves the dispatch unspent.
	if err := p.Backend.SetTaskCIStatus(ctx, row.ID, CIStatusPending); err != nil {
		s.logger().Error("resetting CI status failed", "task", row.ID, "err", err)
	}
}

// countStart counts the dispatch a red CI asked for, now that it has started.
//
// The attempt number in the event is the one the write hands back, not
// arithmetic on the row: the row is a snapshot from the start of a sweep, and
// could disagree with the column.
func (p *CIPoller) countStart(ctx context.Context, s *Scheduler, row state.TaskRuntime) {
	attempt, err := p.Backend.IncrementCIAttempts(ctx, row.ID)
	if err != nil {
		s.logger().Error("incrementing CI attempts failed", "task", row.ID, "err", err)
		attempt = row.CIAttempts + 1
	}
	p.emit(ctx, s, EventCIFailureRetry, row, map[string]any{
		"pr_url": row.PRURL, "attempt": attempt,
	})
}

// ciUnsent begins the reason of a task a red CI could not send back.
const ciUnsent = "CI failed and the task could not be sent back"

// notRunnable is why a task with no route in this run cannot go back.
func notRunnable(inPlan bool, key string) string {
	if !inPlan {
		return "the task is no longer in tasks.json"
	}
	return "no route for its model " + key + "; add it to model_router.yaml"
}

// redispatch puts the task back in the retry queue, with the failing CI logs
// waiting for it in its worktree. Reports whether it did. When it cannot, the
// task is blocked: at once if no later poll could do better, else at the
// third try. With to, the task is handed over to it on the way.
//
// The worktree is recreated first, and a failure there skips the whole
// re-dispatch: the feedback file is the entire point of a CI retry, and
// sending the agent back in with no idea what broke is worse than leaving the
// task for a human.
func (p *CIPoller) redispatch(ctx context.Context, s *Scheduler, row state.TaskRuntime, ciLogs string, to *ciTarget) bool {
	never := func(reason string) bool {
		p.block(ctx, s, row, reason, false)
		return false
	}
	task, ok := s.Queue.Task(row.ID)
	if !ok {
		return never(ciUnsent + ": " + notRunnable(false, ""))
	}
	key, route, ok, err := s.currentRoute(ctx, task)
	if err != nil {
		p.unsent(ctx, s, row, ciUnsent, "its route is not known: "+err.Error())
		return false
	}
	if !ok && key != task.Model {
		return never(noRoute(ciUnsent + ": " + goneRoute(key)))
	}
	if !ok {
		return never(ciUnsent + ": " + notRunnable(true, key))
	}
	if p.Worktree == nil {
		return never(ciUnsent + ": worktree mode is off, so there is nowhere to leave the logs; set dispatch.worktree_mode")
	}
	wtPath, err := p.Worktree.Recreate(ctx, row.ID)
	if err != nil {
		p.unsent(ctx, s, row, ciUnsent, "rebuilding its worktree failed: "+err.Error())
		return false
	}
	if err := writeCIFeedback(wtPath, row.PRURL, ciLogs); err != nil {
		// The retry is still worth doing with a stale or missing file —
		// Python logs and carries on here too.
		s.logger().Warn("CI re-dispatch: writing the feedback file failed",
			"task", row.ID, "err", err)
	}

	if to != nil {
		// The target starts its own count. The count goes first: dying before
		// the hand-over is written leaves the task's route with tries again,
		// never the target without its own. And the hand-over comes before the
		// reopening: a run that dies between the two finds the task on the
		// target.
		unrecorded := func(err error) bool {
			p.dropWorktree(ctx, s, row.ID)
			p.unsent(ctx, s, row, ciUnsent, "the hand-over could not be recorded: "+err.Error())
			return false
		}
		if err := p.Backend.SetCIAttempts(ctx, row.ID, 0); err != nil {
			return unrecorded(err)
		}
		if err := s.recordHandover(ctx, task, to.route.Backend, to.key, causeCI, 0, map[string]any{
			"attempt":        1,
			"from_cli_model": route.CLIModel,
			"to_cli_model":   to.route.CLIModel,
			"reason":         "CI failed",
			"ci_attempts":    row.CIAttempts,
			"pr_url":         row.PRURL,
		}); err != nil {
			if back := p.Backend.SetCIAttempts(ctx, row.ID, row.CIAttempts); back != nil {
				s.logger().Error("putting the CI count back failed", "task", row.ID, "err", back)
			}
			return unrecorded(err)
		}
		s.startAfresh(task.ID)
		s.logger().Warn("handing the task over", "task", task.ID, "from", task.Model, "to", to.key, "cause", causeCI)
		if s.Notify != nil {
			s.Notify.HandedOver(ctx, task.ID, task.Model, to.key, causeCI, 0)
		}
		route = to.route
		row.CIAttempts = 0
	}

	// The backend has to be reopened to `todo` here, not just the in-memory
	// queue below: the agent already left the task `done` before its PR's CI
	// ran, and `done` only reopens to `todo`, never straight to
	// `in-progress`. Without this, the scheduler's own in-progress
	// transition moments from now is illegal, the write is rejected, and the
	// agent is spawned anyway on a task the database still calls done
	// (#251).
	if err := reopenOnPR(ctx, s, row, task, route, wtPath, "CI failed; re-dispatching with logs"); err != nil {
		// Just rebuilt: nothing in it that the next try does not write again.
		p.dropWorktree(ctx, s, row.ID)
		p.unsent(ctx, s, row, ciUnsent, err.Error())
		return false
	}
	p.sent(row.ID)
	item := &s.retryQueue[len(s.retryQueue)-1]
	item.EarliestAt = s.now().Add(p.CIBackoff)
	item.Started = func(ctx context.Context) { p.countStart(ctx, s, row) }
	p.emit(ctx, s, EventCIRedispatch, row, map[string]any{"pr_url": row.PRURL})
	return true
}

// requeueOnPR is reopenOnPR for a caller that needs no reason.
func requeueOnPR(ctx context.Context, s *Scheduler, row state.TaskRuntime, task model.Task, route model.RouteEntry, wtPath, note string) bool {
	return reopenOnPR(ctx, s, row, task, route, wtPath, note) == nil
}

// reopenOnPR queues the task's agent again in wtPath, to push to its open
// PR.
func reopenOnPR(ctx context.Context, s *Scheduler, row state.TaskRuntime, task model.Task, route model.RouteEntry, wtPath, note string) error {
	// One already todo was reopened by a run that ended before its agent
	// started.
	if err := s.Backend.Transition(ctx, row.ID, model.StatusTodo, note); err != nil &&
		(!errors.Is(err, state.ErrIllegalTransition) || !s.taskStatusIs(ctx, row.ID, model.StatusTodo)) {
		return fmt.Errorf("reopening the task failed: %w", err)
	}

	if err := s.Queue.MarkTodo(row.ID); err != nil {
		return fmt.Errorf("resetting the task to todo failed: %w", err)
	}
	// The question of a red CI's hand-over is asked until its target has
	// started once: the count is its own.
	h, err := s.handoverOf(ctx, task)
	ask := err == nil && h != nil && h.Cause == causeCI && row.CIAttempts == 0
	// The attempts are numbered from 1 again, so a hand-over counts from there.
	delete(s.attemptBase, row.ID)
	s.retryQueue = append(s.retryQueue, RetryItem{
		Task:    task,
		Route:   route,
		Attempt: 1,
		// No backoff unless one is written: CI already took its time, and the
		// point is to get the fix in front of the agent while the logs are
		// fresh.
		EarliestAt: s.now(),
		Ask:        ask,
	})
	s.ciRetryPR[row.ID] = row.PRURL
	s.retryWorktree[row.ID] = wtPath
	return nil
}

// conflictBlockReason is why a conflicting PR blocks its task.
const ciNotStartedReason = "GitHub did not start the CI job (check Actions billing and the spending limit), " +
	"so no agent retry was spent; re-run the job and unblock the task"

const conflictBlockReason = "the PR conflicts with its base branch, so CI will not run"

// ciConflict brings a PR that conflicts with its base up to date, in the
// task's kept work (#438): the base is merged into the worktree rebuilt from
// the PR's branch; a clean merge is pushed and CI polled again, with no
// agent; one that stops on conflicts goes to the agent to resolve, at most
// ConflictRetries times, after which the task is blocked naming the files.
// Reports whether it acted.
func (p *CIPoller) ciConflict(ctx context.Context, s *Scheduler, row state.TaskRuntime) bool {
	// The same guards as ciFailed: a retry outstanding has not pushed yet,
	// and one queued while draining would never start.
	if s.inFlightIDs()[row.ID] || s.retryQueueIDs()[row.ID] {
		return false
	}
	// A verify already running is work that finishes, also past --stop-after.
	if _, running := p.reverifying[row.ID]; running && !s.Draining() && !s.setBack(row.ID) {
		return p.collectReverify(ctx, s, row)
	}
	if s.closed() || s.setBack(row.ID) || s.leftRed(ctx, row.ID, nil) {
		return false
	}
	if p.Worktree == nil {
		p.block(ctx, s, row, conflictBlockReason+": worktree mode is off; set dispatch.worktree_mode", false)
		return true
	}
	base := s.baseBranch()
	wtPath, err := p.Worktree.Recreate(ctx, row.ID)
	var merge worktree.MergeResult
	if err == nil {
		merge, err = p.Worktree.MergeBase(ctx, row.ID, base)
	}
	if err != nil {
		delete(p.staleConflicts, row.ID)
		p.dropWorktree(ctx, s, row.ID)
		return p.unsent(ctx, s, row, conflictBlockReason, "merging the base into its worktree failed: "+err.Error())
	}

	if len(merge.Conflicts) == 0 {
		if p.ConflictRetries <= 0 {
			// retry.conflict off: nothing is pushed, as before #438.
			p.dropWorktree(ctx, s, row.ID)
			p.block(ctx, s, row, conflictBlockReason, false)
			return true
		}
		if !merge.Moved {
			// The branch already holds the base: the forge has not yet
			// recomputed the PR since the last push. Ask again next poll.
			p.dropWorktree(ctx, s, row.ID)
			delete(p.sendFails, row.ID) // the merge went through
			if _, spent := p.failing(&p.staleConflicts, row.ID, staleConflictPolls, s.now()); !spent {
				return false
			}
			p.block(ctx, s, row, keepTail(conflictBlockReason+": the forge still reports a conflict, though the branch holds "+base,
				unblockHint(row.ID)), false)
			return true
		}
		delete(p.staleConflicts, row.ID)
		if s.verifies() {
			// What git merged cleanly can still break the task's checks
			// (#522): verify the combination before publishing it.
			p.startReverify(ctx, s, row, wtPath, base, merge.Unlike)
			return p.collectReverify(ctx, s, row)
		}
		return p.pushMerged(ctx, s, row, base, false, false)
	}
	delete(p.staleConflicts, row.ID)

	files := strings.Join(merge.Conflicts, ", ")
	if p.conflictAttempts[row.ID] >= p.ConflictRetries {
		p.dropWorktree(ctx, s, row.ID)
		p.block(ctx, s, row, truncateReason(conflictBlockReason+" (conflicts in "+files+")"), false)
		return true
	}
	task, ok := s.Queue.Task(row.ID)
	key, route, routed, err := s.currentRoute(ctx, task)
	if err != nil {
		p.dropWorktree(ctx, s, row.ID)
		return p.unsent(ctx, s, row, conflictBlockReason, "its route is not known: "+err.Error())
	}
	if ok && !routed && key != task.Model {
		p.dropWorktree(ctx, s, row.ID)
		p.block(ctx, s, row, noRoute(conflictBlockReason+": "+goneRoute(key)), false)
		return true
	}
	if !ok || !routed {
		p.dropWorktree(ctx, s, row.ID)
		p.block(ctx, s, row, conflictBlockReason+": "+notRunnable(ok, key), false)
		return true
	}
	if err := reopenOnPR(ctx, s, row, task, route, wtPath, "the PR conflicts with its base; sent to the agent to resolve"); err != nil {
		p.dropWorktree(ctx, s, row.ID)
		return p.unsent(ctx, s, row, conflictBlockReason, err.Error())
	}
	p.sent(row.ID)
	s.conflictRetry[row.ID] = &prompt.Conflict{Base: base, Files: merge.Conflicts, Commits: merge.Commits}
	if p.conflictAttempts == nil {
		p.conflictAttempts = map[string]int{}
	}
	p.conflictAttempts[row.ID]++
	extra := map[string]any{
		"pr_url": row.PRURL, "agent": true, "attempt": p.conflictAttempts[row.ID],
		"files": merge.Conflicts, "reason": "conflicts in " + files + "; sent to the agent",
	}
	if by := s.conflictCausedBy(ctx, row.ID, merge.Commits); len(by) > 0 {
		extra["caused_by"] = by
	}
	p.emit(ctx, s, EventCIConflictRetry, row, extra)
	return true
}

// pendingReverify is a local verify running on a PR's branch with its base
// merged in, and where (#522).
type pendingReverify struct {
	result chan VerifyResult
	wtPath string
	base   string
	// queue: the merge queue started it, not a conflict.
	queue bool
}

// verifying reports a re-verify whose answer is still to be acted on: one of
// a PR that settled, or of a task a person took back, is not.
func (p *CIPoller) verifying(ctx context.Context, s *Scheduler) bool {
	if p == nil || len(p.reverifying) == 0 {
		return false
	}
	rows, err := p.Backend.TasksWithPendingCI(ctx)
	if err != nil {
		s.logger().Warn("could not list tasks waiting on CI; not waiting for a verify", "err", err)
		return false
	}
	return slices.ContainsFunc(rows, func(row state.TaskRuntime) bool {
		_, running := p.reverifying[row.ID]
		return running && !s.setBack(row.ID)
	})
}

// startReverify runs the local verify on the worktree the base was just
// merged into, off the run loop: checks and E2E take minutes. The LLM review
// is not repeated (#522 decision 5): it read the agent's diff already. unread
// is a merge that holds what it did not (worktree.MergeResult.Unlike), and is
// reviewed.
func (p *CIPoller) startReverify(ctx context.Context, s *Scheduler, row state.TaskRuntime, wtPath, base string, unread bool) {
	task, _ := s.Queue.Task(row.ID)
	attempt := p.conflictAttempts[row.ID] + 1
	req := VerifyRequest{
		TaskID: row.ID, Attempt: attempt, Writer: model.Backend(row.LastBackend), Dir: wtPath,
		Env:   withEnv(childEnv(os.Environ(), s.Opts.Cwd, s.Opts.ProjectID), s.taskEnv(row.ID)),
		Title: task.Title, Description: task.Description, SpecRef: task.SpecRef,
		ArtifactsDir: E2EArtifactsDir(s.Opts.StateDir, s.Opts.RunID, row.ID, attempt),
		SkipReview:   !unread,
		Withhold:     s.withholdSecrets(Dispatch{Req: providers.Request{TaskID: row.ID}, Cwd: wtPath}),
		BaseCommit:   s.reviewBase(ctx, row.ID),
		DepsCommit:   s.depsCommit(row.ID), // restored by reviewBase above
	}
	req.ClosesPackage, req.ClosesPhase = s.e2eMoment(row.ID)
	s.fillE2EMark(&req, row.ID)
	pending := &pendingReverify{result: make(chan VerifyResult, 1), wtPath: wtPath, base: base}
	if p.reverifying == nil {
		p.reverifying = map[string]*pendingReverify{}
	}
	p.reverifying[row.ID] = pending
	s.logger().Info("the PR's base merged cleanly; verifying the merge before the push", "task", row.ID, "pr", row.PRURL)
	verifier, vctx := s.Verifier, context.WithoutCancel(ctx)
	run := p.spawn
	if run == nil {
		run = func(f func()) { go f() }
	}
	run(func() { pending.result <- verifier.Verify(vctx, req) })
}

// collectReverify acts on a finished re-verify: a pass is pushed, a failure
// goes to the agent like a conflict, within retry.conflict, and blocks the
// task past it. One still running is asked again next poll.
func (p *CIPoller) collectReverify(ctx context.Context, s *Scheduler, row state.TaskRuntime) bool {
	pending := p.reverifying[row.ID]
	var res VerifyResult
	select {
	case res = <-pending.result:
		delete(p.reverifying, row.ID)
	default:
		return false
	}
	if res.Failure == "" {
		if res.E2ERan {
			p.emit(ctx, s, EventVerifyPassed, row, map[string]any{"attempt": p.conflictAttempts[row.ID] + 1, "commands": res.Commands, "e2e_ran": true})
		}
		return p.pushMerged(ctx, s, row, pending.base, true, pending.queue)
	}
	first, _, _ := strings.Cut(strings.TrimSpace(res.Failure), "\n")
	if p.reverifyE2E(ctx, s, row, res) {
		return true
	}
	if p.conflictAttempts[row.ID] >= p.ConflictRetries {
		p.dropWorktree(ctx, s, row.ID)
		p.block(ctx, s, row, truncateReason("merging "+pending.base+" into the PR broke the local verify: "+first), false)
		return true
	}
	task, ok := s.Queue.Task(row.ID)
	key, route, routed, err := s.currentRoute(ctx, task)
	if err != nil {
		if p.unsent(ctx, s, row, conflictBlockReason, "its route is not known: "+err.Error()) {
			p.dropWorktree(ctx, s, row.ID)
			return true
		}
		// The verify's answer is kept for the next poll.
		p.reverifying[row.ID] = pending
		pending.result <- res
		return false
	}
	if ok && !routed && key != task.Model {
		p.dropWorktree(ctx, s, row.ID)
		p.block(ctx, s, row, noRoute(conflictBlockReason+": "+goneRoute(key)), false)
		return true
	}
	if !ok || !routed {
		p.dropWorktree(ctx, s, row.ID)
		p.block(ctx, s, row, conflictBlockReason+": "+notRunnable(ok, key), false)
		return true
	}
	if err := writeFeedback(pending.wtPath, "Local verify failed after merging "+pending.base+" — please fix", res.Failure); err != nil {
		s.logger().Error("writing the verify feedback failed; the retry runs without it", "task", row.ID, "err", err)
	}
	if err := reopenOnPR(ctx, s, row, task, route, pending.wtPath, "merging the base broke the local verify; sent to the agent"); err != nil {
		p.dropWorktree(ctx, s, row.ID)
		return p.unsent(ctx, s, row, conflictBlockReason, err.Error())
	}
	p.sent(row.ID)
	if p.conflictAttempts == nil {
		p.conflictAttempts = map[string]int{}
	}
	p.conflictAttempts[row.ID]++
	p.emit(ctx, s, EventCIConflictRetry, row, map[string]any{
		"pr_url": row.PRURL, "agent": true, "attempt": p.conflictAttempts[row.ID], "verify_failed": true,
		"reason": truncateReason("merged " + pending.base + " cleanly but the local verify failed (" + first + "); sent to the agent"),
	})
	return true
}

// pushMerged publishes the base merged cleanly into the PR's branch, and
// polls CI again; verified says the local verify passed on it first.
func (p *CIPoller) pushMerged(ctx context.Context, s *Scheduler, row state.TaskRuntime, base string, verified, queue bool) bool {
	defer p.dropWorktree(ctx, s, row.ID)
	if err := s.push(ctx, p.Worktree, row.ID, row.LastBackend); err != nil {
		return p.unsent(ctx, s, row, conflictBlockReason, "pushing the merged base failed: "+err.Error())
	}
	p.sent(row.ID)
	reason := "merged " + base + " cleanly and pushed"
	if verified {
		reason = "merged " + base + " cleanly, verified and pushed"
	}
	extra := map[string]any{"pr_url": row.PRURL, "agent": false, "reason": reason}
	if queue {
		// Not a conflict: the merge queue brought its head up to date.
		s.logger().Info("merge queue: brought the PR up to date with its base and pushed", "task", row.ID, "pr", row.PRURL, "verified", verified)
		extra["queue"] = true
		p.emit(ctx, s, EventCIConflictRetry, row, extra)
		return true
	}
	s.logger().Info("the PR conflicted with its base; merged it cleanly and pushed", "task", row.ID, "pr", row.PRURL, "verified", verified)
	p.emit(ctx, s, EventCIConflictRetry, row, extra)
	return true
}

// dropWorktree removes a worktree the poller rebuilt and no agent will use.
func (p *CIPoller) dropWorktree(ctx context.Context, s *Scheduler, taskID string) {
	// Or the next Recreate keeps orch's own merge on a salvage branch.
	if err := p.Worktree.UndoMerge(ctx, taskID); err != nil {
		s.logger().Warn("undoing the merge of the base failed", "task", taskID, "err", err)
	}
	if err := p.Worktree.Remove(ctx, taskID); err != nil {
		s.logger().Warn("conflict retry: removing the worktree failed", "task", taskID, "err", err)
	}
}

// CIFeedbackFile is where the failing CI logs are left for the agent, inside
// its own worktree (project.CIFeedbackFile, which Accept also leaves out).
const CIFeedbackFile = project.CIFeedbackFile

// writeCIFeedback names the PR, then shows what the provider found. A
// provider that found nothing to show gets a sentence saying so, never an
// empty code block the agent can only guess at (#598).
func writeCIFeedback(worktreePath, prURL, ciLogs string) error {
	body := "PR: " + prURL + "\n\n"
	if strings.TrimSpace(ciLogs) == "" {
		body += "orch saw this PR's CI fail but could not read which check failed. " + vcs.NoCILogNote + "\n"
	} else {
		body += "```\n" + ciLogs + "\n```\n"
	}
	return writeFeedback(worktreePath, "CI Failure — Please fix", body)
}

// transitionThroughTodo moves a task to `to`, hopping through `todo` first
// when the direct move is illegal. An agent reports its own task `done`
// (task-finish.sh, orch_set_status) before orch ever opens the PR, so by the
// time CI hands down its own verdict the backend already has the task at
// `done` — which only reopens to `todo` (model.CanTransition), never
// straight to `in-progress` or `blocked`. Asking for the illegal move
// directly leaves the task `done` with a failing PR while its dependents
// are released as though the work had been accepted (#251).
func transitionThroughTodo(ctx context.Context, backend RecordBackend, taskID string, to model.Status, note string) error {
	err := backend.Transition(ctx, taskID, to, note)
	if err == nil || !errors.Is(err, state.ErrIllegalTransition) {
		return err
	}
	if reopenErr := backend.Transition(ctx, taskID, model.StatusTodo, note); reopenErr != nil {
		return fmt.Errorf("reopening %q to retry the move to %s failed: %w (original: %s)",
			taskID, to, reopenErr, err)
	}
	return backend.Transition(ctx, taskID, to, note)
}

func (p *CIPoller) emit(ctx context.Context, s *Scheduler, eventType string, row state.TaskRuntime, extra map[string]any) {
	if s.Backend == nil {
		return
	}
	if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, eventType, row.ID,
		row.LastBackend, extra); err != nil {
		s.logger().Error("recording a CI event failed",
			"task", row.ID, "event", eventType, "err", err)
	}
}
