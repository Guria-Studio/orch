package engine

import (
	"context"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/guard"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/prompt"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/state"
)

// completion is one finished child, posted by its supervising goroutine.
type completion struct {
	pid     int
	outcome Outcome
	// held is why orch must run no git over the work (confinedEnd).
	held error
}

// The worktree ordering the reaper honours is the Caller contract in
// internal/worktree's package comment, which that package cannot enforce
// itself because it has no notion of a dispatch's outcome:
//
//  1. on a finished task, CommitPending then Push then Remove, and Push only
//     when the task succeeded — a Push failure must not skip Remove and must
//     not downgrade an otherwise-successful task;
//  2. RemoveAll after the drain wait completes, never from inside a signal
//     handler, because cleanup racing a still-draining task would delete a
//     worktree a backend process is still writing into.
//
// The interface itself is WorktreeManager, in worktreeadapter.go.

// supervise waits for one child and posts its outcome. Started by spawnOne
// for every successful spawn.
//
// One goroutine per dispatch rather than a poll loop: Go's os/exec reaps its
// own children, so a `wait4(-1)` sweep like Python's would race it. The
// channel is buffered to the concurrency ceiling so a supervisor never blocks
// on a reaper that is busy.
//
// recorded is closed once the dispatch's own record was written, or failed.
func (s *Scheduler) supervise(pid int, task model.Task, d Dispatch, sp *Spawned, attempt int, server string, downs int, logFrom int64, recorded <-chan struct{}) {
	exitCode, reason, timedOut := sp.Wait(d.Timeout)
	duration := time.Since(sp.StartedAt)
	// What a cut agent left running is ended before anything reads its work,
	// and so is what a sandboxed one left in its group.
	if s.Opts.Cfg.Dispatch.Sandbox {
		sp.cut.CompareAndSwap(nil, &cutProcs{list: listProcs})
	}
	sp.survivors = sp.endCut()

	out := Outcome{
		PID:       pid,
		StartedAt: sp.StartedAt,
		Duration:  duration,
		TimedOut:  timedOut,
		LogPath:   d.LogPath,
	}
	log := ReadLog(d.LogPath)
	// The log keeps every attempt. On a route with a server only this one's
	// part is read: an earlier attempt's error must not be taken for this
	// one's, again and again.
	if server != "" && logFrom > 0 && logFrom <= int64(len(log)) {
		log = log[logFrom:]
	}
	out.Result = d.Provider.Parse(exitCode, []byte(log))
	if err := readSessionFacts(d, &out.Result); err != nil {
		s.logger().Warn("could not read the CLI's session record", "task", d.Req.TaskID, "err", err)
	}
	if timedOut {
		out.Result.Success = false
		out.Result.ErrorMessage = reason
		out.ActiveAtTimeout = logActiveAt(d.LogPath, sp.StartedAt.Add(d.Timeout), d.Timeout)
	}
	if !out.Result.Success {
		if timedOut {
			out.Failure = providers.FailureTimeout
		} else {
			out.Failure = providers.Classify(out.Result)
		}
	}
	if held := s.confinedEnd(d); held != nil {
		<-recorded
		s.recordExit(d, attempt, out)
		s.done <- completion{pid: pid, outcome: out, held: held}
		return
	}
	failed := !out.Result.Success
	s.reportedDoneOutcome(d, &out)
	s.silentExitOutcome(d, &out)
	// Only an attempt whose CLI failed: one that exited well is never the
	// server's failure.
	if failed && !out.Result.Success {
		s.classifyServer(server, downs, &out)
	}
	<-recorded
	s.recordExit(d, attempt, out)
	s.recordVerifyStart(d, attempt, out)
	s.failOpenOperation(d, &out)
	s.verifyOutcome(task, d, attempt, &out, false)
	s.guardOutcome(d, &out)

	s.done <- completion{pid: pid, outcome: out}
}

// reportedDoneOutcome turns a failed exit into a clean one when the agent
// reported done anyway. The agent may have finished the work and called
// task-finish.sh while the CLI wrapper reported a failure — a
// skills-shortening warning, a step_finish buffering race. The state backend
// is asked rather than believed: if it says done, the sub-agent wins, and its
// work takes the road a clean exit takes — verify, guard, then push and PR or
// a local land. Finishing it on the spot released dependents onto a base that
// did not have the work (#527, the #230 class).
func (s *Scheduler) reportedDoneOutcome(d Dispatch, out *Outcome) {
	if out.Result.Success || !s.taskStatusIs(context.Background(), d.Req.TaskID, model.StatusDone) {
		return
	}
	s.logger().Info("the sub-agent finished despite the wrapper's failure; treating it as a clean exit",
		"task", d.Req.TaskID, "detector_reason", truncateReason(out.Result.ErrorMessage))
	out.Result.Success = true
	out.Result.ErrorMessage = ""
	out.Failure = ""
}

// silentExitOutcome turns a clean exit into a failure when the agent neither
// reported anything nor changed anything (#528). A clean exit is the done
// channel of last resort — the prompt offers it to an agent allowed neither
// the MCP tools nor the scripts — so it counts only when there is work to
// publish. The task still reading in-progress is "no report": done and
// blocked are the agent's own words, and a backend that cannot answer is
// trusted as before. Only worktree mode can tell: it has the task's diff.
func (s *Scheduler) silentExitOutcome(d Dispatch, out *Outcome) {
	if !out.Result.Success || s.Worktree == nil || !s.Opts.WorktreeMode {
		return
	}
	ctx := context.Background()
	if !s.taskStatusIs(ctx, d.Req.TaskID, model.StatusInProgress) {
		return
	}
	// One with a git operation open is failOpenOperation's: nothing commits it.
	if wt, ok := s.Worktree.(operationWorktree); ok {
		if op, err := wt.OpenOperation(ctx, d.Req.TaskID); err == nil && op != "" {
			return
		}
	}
	if out.NotCommitted = s.commitWork(ctx, d.Req.TaskID, d.Cwd); out.NotCommitted != "" {
		return
	}
	changed, err := s.Worktree.ChangedFiles(ctx, d.Req.TaskID)
	if err != nil || len(changed) > 0 {
		return
	}
	s.logger().Warn("the agent exited cleanly without reporting done and without changing a file; not done",
		"task", d.Req.TaskID)
	out.Result.Success = false
	out.Result.ErrorMessage = "the agent exited cleanly without reporting done and without changing any file"
	out.Failure = providers.FailureOther
}

// Reap handles every child that has finished since the last call, and returns
// how many it handled. It never blocks: a tick with nothing finished does
// nothing, which is what lets the caller alternate Reap and Refill.
func (s *Scheduler) Reap(ctx context.Context) (int, error) {
	reaped := 0
	for {
		select {
		case c := <-s.done:
			if err := s.finish(ctx, c); err != nil {
				return reaped, err
			}
			reaped++
		default:
			return reaped, nil
		}
	}
}

// finish applies one completed dispatch: record it, tidy its worktree, then
// either queue a retry or reach a terminal verdict. Slots and the task lock
// are always given back, on every path.
func (s *Scheduler) finish(ctx context.Context, c completion) error {
	entry, ok := s.inFlight[c.pid]
	if !ok {
		// Not one of ours. Python skips a stray pid the same way.
		return nil
	}
	if c.held != nil {
		return s.finishHeld(ctx, c, entry)
	}
	if s.reverifyBeforeLand(ctx, c, entry) {
		return nil
	}
	delete(s.inFlight, c.pid)

	out := c.outcome
	hold, stopped := s.stopping[c.pid]
	delete(s.stopping, c.pid)
	if stopped && s.taskStatusIs(ctx, entry.Task.ID, model.StatusDone) {
		// The agent reported done before the stop reached it: its work
		// stands.
		s.logger().Info("the stopped task had already reported done; keeping it", "task", entry.Task.ID)
		stopped = false
	}
	if stopped {
		out.Stopped, out.Held = true, hold
		out.Result.Success = false
		out.Result.ErrorMessage = "stopped by the operator"
		out.Failure = ""
	}
	// A cut agent's process that would not die may still be writing: nothing
	// is set aside, committed or handed over under it. With none left, its
	// lock goes first: git does nothing in the worktree with it.
	var stillRunning string
	if !stopped && entry.cut != nil {
		if len(entry.Spawned.survivors) > 0 {
			stillRunning = survived(entry.cut.reason, entry.Spawned.survivors)
		} else if s.Worktree != nil && s.Opts.WorktreeMode {
			s.dropIndexLock(ctx, entry)
		}
	}
	// Before anything reads or keeps the work.
	setAside := stillRunning == "" && s.setOpenAside(ctx, entry, &out)
	// After the open operation: the hand-over and its words are the cut's.
	cut := !stopped && s.cutFailed(ctx, entry, &out)
	// A CLI's message can quote a token it met, and it becomes the reason in
	// events, notes and the next prompt.
	if what := guard.Secret(out.Result.ErrorMessage); what != "" {
		out.Result.ErrorMessage = "the error message is withheld: it holds " + what
	}
	s.spentUSD[entry.Task.ID] += out.Result.CostUSD

	d := entry.Dispatch
	if s.Backend != nil {
		runID := s.Opts.RunID
		if entry.RunID != "" {
			runID = entry.RunID
		}
		if err := s.Backend.RecordFinish(ctx, runID, d, out, entry.Attempt); err != nil {
			// The child is already done and its cost already spent. Losing
			// the row costs observability, not correctness.
			s.logger().Error("recording the outcome failed",
				"task", entry.Task.ID, "err", err)
		}
	}

	// The operator's stop wins over what the server did.
	if !stopped {
		s.countServer(ctx, entry, out)
	}
	serverDown := !stopped && out.Failure == providers.FailureServerDown

	s.recordE2E(ctx, entry, out.E2E)

	// The agent may have blocked the task itself (orch_block, task-block.sh)
	// and then exited cleanly, which the wrapper reports as a success. The
	// state backend is asked rather than the wrapper believed — the same rule
	// handleFailure applies to a done — and a blocked task's branch is not
	// published: tidied as a failure, it is committed locally and no further.
	agentBlocked := !stopped && (out.Result.Success || serverDown || entry.cut != nil) && s.taskStatusIs(ctx, entry.Task.ID, model.StatusBlocked)
	// Work the local verify failed is not published either. While the agent
	// has send-backs left its worktree is kept as it is, for the retry.
	verifyFailed := !stopped && !agentBlocked && out.Result.Success && out.VerifyFailure != ""
	// An E2E test changed after it failed is a person's to judge.
	var needsPerson, notRun []string
	var e2eFailed bool
	if out.Verify != nil {
		needsPerson, e2eFailed, notRun = out.Verify.NeedsPerson, out.Verify.E2EFailed, out.Verify.NotRun
	}
	// Work the pre-PR guard refused is blocked, not sent back: a secret the
	// agent already committed stays in the branch's history.
	guardBlocked := !stopped && !agentBlocked && !verifyFailed && out.Result.Success && out.GuardBlock != ""
	entry.GuardWarnings = out.GuardWarnings
	if out.Verify != nil {
		entry.ReviewUnavailable = out.Verify.ReviewUnavailable
	}
	entry.VerifyNote = verifyNote(out.Verify)
	tidyOut := out
	if agentBlocked || verifyFailed || guardBlocked {
		tidyOut.Result.Success = false
	}
	if denied := out.Result.PermissionDenials; len(denied) > 0 {
		s.logger().Warn("the CLI denied tool calls; `orch doctor` says how to allow them if the task needs them",
			"task", entry.Task.ID, "denied", strings.Join(denied, ", "))
	}
	s.noteExhausted(entry.Route.Backend, out)
	failover, failingOver := s.failoverFor(ctx, entry, out)
	var handover string
	if !stopped && !agentBlocked && !failingOver && !serverDown && len(needsPerson) == 0 {
		handover = s.handoverCause(ctx, entry, out, verifyFailed)
	}
	// A cut attempt is handed over at once, whatever else its log says.
	if cut {
		handover, failingOver = entry.cut.cause, false
	}
	sendBack := verifyFailed && handover == "" && len(needsPerson) == 0 && s.verifyAttempts[entry.Task.ID] < s.verifyMax()
	// An E2E failure is recorded also when the agent blocked itself: it is
	// what marks the task.
	if !stopped && (!agentBlocked || e2eFailed) && out.Result.Success {
		sentOn := sendBack
		if verifyFailed && handover != "" {
			_, _, sentOn = s.handoverTarget(ctx, entry.Route, entry.Task.Model)
			sentOn = sentOn && !s.atCap()
		}
		s.recordVerify(ctx, entry, out.Verify, out.VerifyBaseMoved, sentOn)
	}
	// The next agent of a task handed over, or out of time, finds the work
	// where this one left it (F29).
	keepWork := !setAside && !stopped && !agentBlocked && s.Worktree != nil && s.Opts.WorktreeMode &&
		(handover != "" || !out.Result.Success && out.Failure == providers.FailureTimeout)
	// A conflict attempt that ended unresolved, however it did, is left
	// mid-merge: committing it would publish its markers. The next agent is
	// given the merge to solve.
	midMerge := !setAside && out.NotCommitted == "" && entry.Conflict != nil && !agentBlocked && !out.Result.Success &&
		s.Worktree != nil && s.Opts.WorktreeMode
	if midMerge {
		s.retryWorktree[entry.Task.ID] = entry.Dispatch.Cwd
		s.conflictRetry[entry.Task.ID] = entry.Conflict
	}
	var uncommitted string
	var prOpened bool
	var noPR string
	if !stopped && !agentBlocked && !verifyFailed && !guardBlocked && !failingOver && out.NotCommitted == "" && out.Result.Success {
		s.captureLessons(ctx, entry)
	}
	var land localLand
	// Work that could not be set aside or committed blocks the task with that,
	// whatever else the attempt did.
	if out.NotCommitted != "" && (cut || !out.Result.Success) {
		uncommitted = out.NotCommitted
		if cut {
			uncommitted = entry.cut.reason + "; " + uncommitted
		}
	}
	switch {
	case stillRunning != "":
	case setAside || midMerge || sendBack || failingOver || out.NotCommitted != "" || serverDown && !agentBlocked:
	case keepWork:
		if uncommitted = s.commitWork(ctx, entry.Task.ID, entry.Dispatch.Cwd); uncommitted != "" {
			if cut {
				uncommitted = entry.cut.reason + "; " + uncommitted
			}
			break
		}
		if !s.workToSetAside(ctx, entry.Task.ID, entry.Dispatch.Cwd) {
			s.retryWorktree[entry.Task.ID] = entry.Dispatch.Cwd
			break
		}
		// The next worktree starts clean, from what was pushed, and the work
		// stays on a salvage branch.
		s.setWorkAside(ctx, entry.Task.ID)
		s.setAside[entry.Task.ID] = true
		out.Result.ErrorMessage = withSetAside(out.Result.ErrorMessage)
		if out.VerifyFailure != "" {
			out.VerifyFailure = setAsideNote
		}
	case s.Opts.LocalMerge && s.Worktree != nil && tidyOut.Result.Success:
		land = s.landLocally(ctx, entry)
	default:
		prOpened, noPR = s.tidyWorktree(ctx, entry, tidyOut)
	}

	// Capacity comes back before the verdict, so a retry queued below can be
	// picked up by the very next refill rather than waiting a tick.
	s.Sems.Release(string(entry.Route.Backend))
	s.slots.Release(entry.Task.ID)
	entry.Lock.Release()

	if land.landed {
		s.notePublished(ctx, entry.Task.ID)
	}

	// Before the verdict: a block of the engine's own is written over an
	// agent's question.
	if w, ok := s.Notify.(attemptWatcher); ok {
		w.AttemptEnded(ctx, entry.Task.ID, !stopped && !agentBlocked && !out.Result.Success)
	}

	switch {
	case stopped:
		return s.finishStopped(ctx, entry, hold)
	case agentBlocked:
		return s.keepAgentBlock(ctx, entry)
	case stillRunning != "":
		return s.blockTask(ctx, entry, truncateReason(stillRunning), out)
	case serverDown:
		return s.waitForServer(ctx, entry, out)
	case uncommitted != "":
		return s.blockTask(ctx, entry, truncateReason(uncommitted), out)
	case handover != "":
		return s.handOver(ctx, entry, out, handover)
	case sendBack:
		return s.sendBack(ctx, entry, out)
	case verifyFailed && len(needsPerson) > 0:
		return s.blockTask(ctx, entry, s.needsPersonReason(entry.Task.ID, needsPerson, notRun), out)
	case verifyFailed:
		return s.blockTask(ctx, entry, s.verifyBlocked(entry.Task.ID, out), out)
	case guardBlocked:
		return s.blockTask(ctx, entry, truncateReason(out.GuardBlock), out)
	case failingOver:
		return s.failOver(ctx, entry, out, failover)
	case !out.Result.Success:
		return s.handleFailure(ctx, entry, out)
	case out.NotCommitted != "":
		return s.blockTask(ctx, entry, truncateReason(out.NotCommitted), out)
	case land.conflict != nil:
		return s.resolveLandConflict(ctx, entry, land.conflict)
	case land.block != "":
		return s.blockTask(ctx, entry, truncateReason(land.block), out)
	case land.landed:
		return s.markLanded(ctx, entry, land.commit)
	case prOpened:
		// The work is pushed and under review. The CI poller decides
		// whether it is done; marking it now would finish a task whose
		// tests have not run.
		s.logger().Info("waiting on CI", "task", entry.Task.ID)
		return nil
	case noPR != "":
		// A PR was expected and none exists. In worktree mode that is the
		// only road from the task's branch to the base, so finishing it
		// would release dependents onto work that is not there (#230).
		// Waiting is no better: nothing records a URL to poll.
		return s.blockTask(ctx, entry, truncateReason(noPR), out)
	}
	return s.markDone(ctx, entry)
}

// finishHeld blocks a task whose work orch will not run git over: nothing is
// committed, verified or removed.
func (s *Scheduler) finishHeld(ctx context.Context, c completion, entry *InFlight) error {
	delete(s.inFlight, c.pid)
	delete(s.stopping, c.pid)
	s.spentUSD[entry.Task.ID] += c.outcome.Result.CostUSD
	if s.Backend != nil {
		runID := s.Opts.RunID
		if entry.RunID != "" {
			runID = entry.RunID
		}
		if err := s.Backend.RecordFinish(ctx, runID, entry.Dispatch, c.outcome, entry.Attempt); err != nil {
			s.logger().Error("recording the outcome failed", "task", entry.Task.ID, "err", err)
		}
	}
	s.Sems.Release(string(entry.Route.Backend))
	s.slots.Release(entry.Task.ID)
	entry.Lock.Release()
	return s.blockTask(ctx, entry, truncateReason(c.held.Error()), c.outcome)
}

// attemptWatcher is a Notifier that also looks at a task as its attempt ends
// (hooks.Notifier).
type attemptWatcher interface {
	AttemptEnded(ctx context.Context, taskID string, failed bool)
}

// keepAgentBlock honours a block the sub-agent recorded before exiting
// cleanly. The database already says blocked, with the agent's own note, so
// only the queue and the operator are told.
func (s *Scheduler) keepAgentBlock(ctx context.Context, entry *InFlight) error {
	why := "blocked by the agent"
	if entry.cut != nil {
		// Who blocked it is not known: a person can, while the agent runs.
		why = "blocked while its agent was running; " + entry.cut.reason
		s.logger().Info("the task was blocked while its agent was running, and the agent was cut; keeping it blocked",
			"task", entry.Task.ID)
	} else {
		s.logger().Info("the sub-agent blocked the task and exited cleanly; keeping it blocked",
			"task", entry.Task.ID)
	}
	if err := s.Queue.MarkBlocked(entry.Task.ID); err != nil {
		s.logger().Error("mark blocked failed", "task", entry.Task.ID, "err", err)
	}
	if s.Notify != nil {
		s.Notify.Blocked(ctx, entry.Task.ID, why)
	}
	return nil
}

// tidyWorktree runs the Caller contract from internal/worktree.
// tidyWorktree returns whether it opened a PR — a task waiting on CI is not
// finished, so the caller must not mark it done yet — and, when a PR was
// expected (auto_pr on) but none was opened, why not.
func (s *Scheduler) tidyWorktree(ctx context.Context, entry *InFlight, out Outcome) (prOpened bool, noPR string) {
	id := entry.Task.ID
	if s.Worktree == nil {
		if out.Result.Success {
			s.notePublished(ctx, id) // the work is where the person reads it
		}
		return false, ""
	}

	// Commit first: without it the branch is empty and Remove then discards
	// whatever the agent wrote (Sprint F-6, issue #60). When it fails, nothing
	// is pushed or removed; a retry's Create salvages the worktree, or refuses.
	if why := s.commitWork(ctx, id, entry.Dispatch.Cwd); why != "" {
		return false, why
	}

	// Push only on success — incomplete work does not get published. The
	// work is committed locally either way. Without auto_pr a push failure
	// does not downgrade the task; with it, no PR can follow, and the caller
	// blocks the task rather than finish work that never reached the base.
	//
	// The PR is opened only after the push actually succeeded. Opening one
	// from a branch that never reached the remote would produce a PR that
	// cannot be reviewed and a task waiting on CI that will never run.
	if out.Result.Success {
		if why := s.unresolvedMarkers(ctx, id); why != "" {
			return false, why
		}
		// A CI retry's PR is kept until a push reaches it, so a retry whose
		// agent failed first still finds it on the next attempt.
		existing := s.ciRetryPR[id]
		if existing == "" {
			existing = s.commentsPR(ctx, id)
		}
		w, asks := s.Worktree.(interface{ Pushes() bool })
		pushes := !asks || w.Pushes()
		if err := s.push(ctx, s.Worktree, id, string(entry.Route.Backend)); err != nil {
			s.logger().Error("worktree: push failed", "task", id, "err", err)
			if s.prExpected() {
				lost := "no PR was opened"
				if existing != "" {
					lost = "its PR does not have it"
				}
				noPR = "the agent exited cleanly but its work was not pushed, so " + lost + ": " + err.Error()
			}
		} else {
			s.promoteEvidence(entry)
			// --no-push: what the line comments asked for has not left this
			// machine, so their PR must not be polled or merged without it.
			if !pushes && existing != "" && s.commentsWaiting(ctx, id) {
				if s.prExpected() {
					noPR = "the work over the line comments is committed on the task's branch here and was not pushed " +
						"(--no-push), so its PR does not have it"
				}
			} else if s.prExpected() {
				noPR = s.openPR(ctx, entry, existing)
				delete(s.ciRetryPR, id)
				prOpened = noPR == ""
			}
			if noPR == "" && pushes {
				s.notePublished(ctx, id)
			}
		}
		// Where nothing is published, work that ended well is all there is.
		if s.publishesNothing() {
			s.notePublished(ctx, id)
		}
	}

	// Remove always, including after a failed push.
	if err := s.Worktree.Remove(ctx, id); err != nil {
		s.logger().Error("worktree: remove failed", "task", id, "err", err)
	}
	return prOpened, noPR
}

// prExpected reports whether a successful worktree task should end in a PR.
func (s *Scheduler) prExpected() bool {
	return s.VCS != nil && s.Opts.AutoPR
}

// openPR opens a pull request for a task whose work is pushed, and records
// the URL so the CI poller starts watching it. A CI retry passes the PR it
// pushed to as existing: that PR is watched again instead of opening another,
// which the forge refuses for a branch that already has one (#276).
//
// Returns "" when a PR is now open and being watched, otherwise why not.
// Every failure counts: without a recorded PR URL nothing would ever poll
// it, so a task that thinks it is waiting on CI would wait forever.
func (s *Scheduler) openPR(ctx context.Context, entry *InFlight, existing string) string {
	task := entry.Task
	title, body := s.prText(ctx, task)
	body += guardSection(entry.GuardWarnings) + reviewUnavailableSection(entry.ReviewUnavailable)

	prURL, created := existing, existing == ""
	var err error
	if created {
		prURL, err = s.VCS.CreatePR(s.Worktree.BranchName(task.ID), s.Opts.BaseBranch, title, body)
	}
	if err != nil {
		s.logger().Error("opening the PR failed", "task", task.ID, "err", err)
		return "the agent exited cleanly but opening the PR failed: " + err.Error()
	}
	if prURL == "" {
		// The CLI ran and produced no PR — Python's None, typically a branch
		// with no commits: the agent changed nothing.
		s.logger().Warn("no PR was opened", "task", task.ID)
		return "the agent exited cleanly but no PR was opened (no changes to propose?)"
	}

	if s.CIRecorder == nil {
		s.logger().Error("a PR was opened with nowhere to record it; CI will not be polled",
			"task", task.ID, "pr", prURL)
		return "a PR was opened with nowhere to record it: " + prURL
	}
	// SetTaskPR also moves ci_status to pending, which is what puts the task
	// into the poller's filter. Without it the PR is open and nobody watches.
	if err := s.CIRecorder.SetTaskPR(ctx, task.ID, prURL); err != nil {
		s.logger().Error("recording the PR failed; CI will not be polled",
			"task", task.ID, "pr", prURL, "err", err)
		return "a PR was opened but recording it failed (" + prURL + "): " + err.Error()
	}
	s.commentEvidence(entry, prURL)
	if !created {
		s.logger().Info("the CI retry pushed to its PR; waiting on CI again", "task", task.ID, "pr", prURL)
		return ""
	}
	if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, EventPRCreated, task.ID,
		string(entry.Route.Backend), map[string]any{"pr_url": prURL}); err != nil {
		s.logger().Error("recording the pr_created event failed", "task", task.ID, "err", err)
	}
	s.radarPRs(ctx, entry)
	s.semanticPRs(ctx, entry)
	return ""
}

// localLand is what landLocally decided.
type localLand struct {
	landed   bool
	commit   string // "" when the task changed nothing
	conflict *prompt.Conflict
	block    string
}

// landLocally squash-merges a finished task into the base here
// (vcs.provider: local, #455), in place of push and PR: the reaper finishes
// one task at a time, so tasks land one at a time and a dependent is only
// dispatched once its dependencies are on the base. A conflict with the base
// is merged into the kept worktree for the agent to resolve (#438), up to
// ConflictRetries times.
func (s *Scheduler) landLocally(ctx context.Context, entry *InFlight) localLand {
	id, base := entry.Task.ID, s.baseBranch()
	if why := s.commitWork(ctx, id, entry.Dispatch.Cwd); why != "" {
		return localLand{block: why}
	}
	if why := s.unresolvedMarkers(ctx, id); why != "" {
		return localLand{block: why}
	}
	if reason := s.landCollisions(ctx, entry); reason != "" {
		s.removeWorktree(ctx, id)
		return localLand{block: reason}
	}
	title, body := s.prText(ctx, entry.Task)
	res, err := s.Worktree.LandLocally(ctx, id, base, title+"\n\n"+body)
	if err != nil {
		s.logger().Error("merging the task into the base failed", "task", id, "err", err)
		s.removeWorktree(ctx, id)
		return localLand{block: "the agent exited cleanly but merging its work into " + base + " failed (its work is kept on " +
			s.Worktree.BranchName(id) + "): " + err.Error()}
	}
	if len(res.Conflicts) == 0 {
		s.promoteEvidence(entry)
		return localLand{landed: true, commit: res.Commit}
	}
	files := strings.Join(res.Conflicts, ", ")
	if s.landConflicts[id] >= s.Opts.ConflictRetries {
		s.removeWorktree(ctx, id)
		return localLand{block: landConflictPrefix + base + " in " + files + " (kept on " + s.Worktree.BranchName(id) + ")"}
	}
	merge, err := s.Worktree.MergeBase(ctx, id, base)
	if err != nil || len(merge.Conflicts) == 0 {
		// The merge-tree said conflict and the real merge disagrees, or
		// could not run: nothing for the agent to resolve.
		s.removeWorktree(ctx, id)
		return localLand{block: fmt.Sprintf(landConflictPrefix+"%s in %s, and merging %s into its worktree failed: %v", base, files, base, err)}
	}
	return localLand{conflict: &prompt.Conflict{Base: base, Files: merge.Conflicts, Commits: merge.Commits}}
}

// landConflictPrefix starts the block reason of a local land that conflicts
// with the base; `orch radar report` counts those as collisions (#522).
const landConflictPrefix = "the work conflicts with "

func (s *Scheduler) removeWorktree(ctx context.Context, id string) {
	if err := s.Worktree.Remove(ctx, id); err != nil {
		s.logger().Error("worktree: remove failed", "task", id, "err", err)
	}
}

// resolveLandConflict sends a task whose local merge conflicts back to its
// agent, in its worktree with the base merged in and the markers left there.
func (s *Scheduler) resolveLandConflict(ctx context.Context, entry *InFlight, c *prompt.Conflict) error {
	id := entry.Task.ID
	s.landConflicts[id]++
	s.retryWorktree[id] = entry.Dispatch.Cwd
	s.conflictRetry[id] = c
	s.logger().Warn("the task's work conflicts with the base; sending it back to its agent",
		"task", id, "files", strings.Join(c.Files, ", "), "attempt", s.landConflicts[id])
	if s.Backend != nil {
		extra := map[string]any{
			"agent": true, "local": true, "attempt": s.landConflicts[id], "files": c.Files,
			"reason": "conflicts with " + c.Base + " in " + strings.Join(c.Files, ", ") + "; sent to the agent",
		}
		if by := s.conflictCausedBy(ctx, id, c.Commits); len(by) > 0 {
			extra["caused_by"] = by
		}
		if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, EventCIConflictRetry, id,
			string(entry.Route.Backend), extra); err != nil {
			s.logger().Error("recording the conflict retry failed", "task", id, "err", err)
		}
		if err := transitionThroughTodo(ctx, s.Backend, id, model.StatusTodo, "the work conflicts with "+c.Base+"; sent back to its agent"); err != nil {
			s.logger().Error("reopening the task failed", "task", id, "err", err)
		}
	}
	if err := s.Queue.MarkTodo(id); err != nil {
		s.logger().Error("resetting to todo failed", "task", id, "err", err)
	}
	s.retryQueue = append(s.retryQueue, RetryItem{Task: entry.Task, Route: entry.Route, Attempt: entry.Attempt + 1, EarliestAt: s.now()})
	return nil
}

// markLanded finishes a task merged into the base here, and says so where
// status and the dashboard read it: the task's last event.
func (s *Scheduler) markLanded(ctx context.Context, entry *InFlight, commit string) error {
	if err := s.markDone(ctx, entry); err != nil {
		return err
	}
	s.logger().Info("merged locally", "task", entry.Task.ID, "base", s.baseBranch(), "commit", commit)
	if s.Backend != nil {
		if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, EventMergedLocally, entry.Task.ID,
			string(entry.Route.Backend), map[string]any{"base": s.baseBranch(), "commit": commit}); err != nil {
			s.logger().Error("recording the local merge failed", "task", entry.Task.ID, "err", err)
		}
	}
	s.closeSourceIssue(ctx, entry, commit)
	return nil
}

// markDone finishes a successful task.
func (s *Scheduler) markDone(ctx context.Context, entry *InFlight) error {
	if err := s.Queue.MarkDone(entry.Task.ID); err != nil {
		s.logger().Error("mark done failed", "task", entry.Task.ID, "err", err)
	}
	if err := s.transition(ctx, entry.Task.ID, model.StatusDone, "dispatch succeeded"); err != nil {
		s.logger().Error("recording done failed", "task", entry.Task.ID, "err", err)
	}
	return nil
}

// handleFailure either queues a retry or blocks the task.
func (s *Scheduler) handleFailure(ctx context.Context, entry *InFlight, out Outcome) error {
	reason := truncateReason(out.Result.ErrorMessage)

	// supervise already turned a done the sub-agent reported into a clean
	// exit. Reaching here with done means the backend answered only now (it
	// failed or lagged then), and the work was tidied as a failure: in
	// worktree mode it is on its branch only, so it blocks for the operator
	// rather than releasing dependents onto a base without it (#527).
	//
	// Python reads tasks.json for this, which no longer works: since v0.11
	// made SQLite the default, task-finish.sh writes the database and leaves
	// tasks.json alone. Reading the backend is the port of the intent; see
	// docs/history/brainstorm/go-migration-notes.md.
	if s.taskStatusIs(ctx, entry.Task.ID, model.StatusDone) {
		if s.Worktree != nil && s.Opts.WorktreeMode {
			return s.blockTask(ctx, entry, "the agent reported done, but its work was not verified or published; "+
				"`orch task salvage "+entry.Task.ID+"` reviews its branch and accepts it", out)
		}
		s.logger().Info("the sub-agent finished despite the wrapper's failure; respecting it",
			"task", entry.Task.ID, "detector_reason", reason)
		if err := s.Queue.MarkDone(entry.Task.ID); err != nil {
			s.logger().Error("mark done failed", "task", entry.Task.ID, "err", err)
		}
		return nil
	}

	// A timeout is not retried: a hung agent would only hang again. One whose
	// log was still growing when it was killed was working, not hung, and
	// gets one more attempt with twice the time — once per task and run.
	if out.Failure == providers.FailureTimeout && out.ActiveAtTimeout && s.timeoutScale[entry.Task.ID] == 0 {
		if s.timeoutScale == nil {
			s.timeoutScale = map[string]float64{}
		}
		s.timeoutScale[entry.Task.ID] = 2
		return s.queueRetry(ctx, entry, RetryDecision{
			Retry: true, Route: entry.Route, Attempt: entry.Attempt + 1,
			Reason: reason + "; the agent was still working, so it gets one more attempt with twice the time",
		}, out)
	}

	// The attempts of the route the task is on: from its hand-over, and on a
	// small route the tries, which other dispatches do not use (F29).
	attempt := entry.Attempt - s.attemptBase[entry.Task.ID]
	if entry.Route.SmallTasks() && countsAsTry(entry.Route, out.Failure) {
		attempt = s.tries[entry.Task.ID]
	}
	decision := DecideRetry(RetryInput{
		Task:     entry.Task,
		Route:    entry.Route,
		Attempt:  attempt,
		Failure:  out.Failure,
		Reason:   reason,
		SpentUSD: s.spentUSD[entry.Task.ID],
		Routes:   s.Routes,
		Cfg:      s.Opts.Cfg,
	})

	if !decision.Retry {
		return s.blockTask(ctx, entry, reason, out)
	}
	decision.Attempt = entry.Attempt + 1
	return s.queueRetry(ctx, entry, decision, out)
}

// queueRetry puts a task back in line with its backoff.
func (s *Scheduler) queueRetry(ctx context.Context, entry *InFlight, d RetryDecision, out Outcome) error {
	// The escalate event goes BEFORE the retry event, so a timeline reader
	// sees the promotion that explains the new route.
	if d.Escalated {
		d.Route = s.handed(d.Route)
	}
	if d.Escalated && s.Backend != nil {
		if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, EventEscalate, entry.Task.ID,
			string(d.Route.Backend), map[string]any{
				"attempt":        d.Attempt,
				"from_route":     entry.Task.Model,
				"to_route":       d.ToRouteKey,
				"from_cli_model": entry.Route.CLIModel,
				"to_cli_model":   d.Route.CLIModel,
				"failure_class":  string(out.Failure),
				"reason":         truncateReason(out.Result.ErrorMessage),
				// The cause is what makes it remembered.
				"cause":   causeAttempt,
				"after_s": int(out.Duration.Seconds()),
			}); err != nil {
			s.logger().Error("recording the escalation failed", "task", entry.Task.ID, "err", err)
		} else {
			s.rememberHandover(entry.Task.ID, &project.Handover{
				From: entry.Task.Model, To: d.ToRouteKey, Cause: causeAttempt,
				At: state.FormatTS(s.now()), AfterS: int(out.Duration.Seconds()),
			})
		}
	}

	if s.Backend != nil {
		if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, EventRetry, entry.Task.ID,
			string(d.Route.Backend), map[string]any{
				"attempt":       d.Attempt,
				"reason":        truncateReason(d.Reason),
				"cli_model":     d.Route.CLIModel,
				"failure_class": string(out.Failure),
			}); err != nil {
			s.logger().Error("recording the retry failed", "task", entry.Task.ID, "err", err)
		}
	}

	s.lastFailure[entry.Task.ID] = s.failureNote(entry, out)

	// Back to todo so the ready set picks it up again. The retry queue is
	// what actually re-dispatches it, but the status has to move or Ready
	// would never consider it.
	if err := s.Queue.MarkTodo(entry.Task.ID); err != nil {
		s.logger().Error("resetting to todo failed", "task", entry.Task.ID, "err", err)
	}

	s.retryQueue = append(s.retryQueue, RetryItem{
		Task:       entry.Task,
		Route:      d.Route,
		Attempt:    d.Attempt,
		EarliestAt: s.now().Add(d.Backoff),
		Ask:        d.Escalated,
	})
	return nil
}

// blockTask reaches the terminal verdict.
func (s *Scheduler) blockTask(ctx context.Context, entry *InFlight, reason string, out Outcome) error {
	eventType := EventFail
	if out.TimedOut {
		eventType = EventTimeout
	}

	if out.Failure == providers.FailureIDSpoof && s.Backend != nil {
		// Emitted alongside the failure event, not instead of it, as in
		// Python: the timeline needs both "this failed" and "this is why we
		// do not trust the result".
		if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, EventIDSpoof, entry.Task.ID,
			string(entry.Route.Backend), map[string]any{"reason": reason}); err != nil {
			s.logger().Error("recording the id spoof failed", "task", entry.Task.ID, "err", err)
		}
	}

	if s.Backend != nil {
		if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, eventType, entry.Task.ID,
			string(entry.Route.Backend), map[string]any{
				"reason":        reason,
				"exit_code":     out.Result.ExitCode,
				"attempt":       entry.Attempt,
				"failure_class": string(out.Failure),
				// Not an attempt of its own: its cost is on the outcome.
				"verdict": true,
			}); err != nil {
			s.logger().Error("recording the failure failed", "task", entry.Task.ID, "err", err)
		}
	}

	if err := s.Queue.MarkBlocked(entry.Task.ID); err != nil {
		s.logger().Error("mark blocked failed", "task", entry.Task.ID, "err", err)
	}
	// Through todo when needed: the agent may already have reported the task
	// done, and a PR that could not be opened still blocks it (#276).
	if s.Backend != nil {
		if err := transitionThroughTodo(ctx, s.Backend, entry.Task.ID, model.StatusBlocked, reason); err != nil {
			s.logger().Error("recording blocked failed", "task", entry.Task.ID, "err", err)
		}
	}
	// Last, and after the state is already written: the webhook is a nudge,
	// and a slow one must not sit between a task being blocked and the
	// database knowing it.
	if s.Notify != nil {
		s.Notify.Blocked(ctx, entry.Task.ID, reason)
	}
	return nil
}

// taskStatusIs asks the state backend whether the sub-agent left the task in
// the given status itself (done via task-finish.sh, blocked via orch_block).
// A backend that cannot answer reads as "no": the wrapper's verdict stands,
// which is the conservative side.
func (s *Scheduler) taskStatusIs(ctx context.Context, taskID string, want model.Status) bool {
	if s.Backend == nil {
		return false
	}
	status, err := s.Backend.TaskStatus(ctx, taskID)
	if err != nil {
		s.logger().Warn("could not read the task's status; trusting the wrapper",
			"task", taskID, "err", err)
		return false
	}
	return status == want
}

func (s *Scheduler) transition(ctx context.Context, taskID string, to model.Status, note string) error {
	if s.Backend == nil {
		return nil
	}
	return s.Backend.Transition(ctx, taskID, to, note)
}

// DrainWait blocks until every in-flight child has been reaped, or until the
// deadline passes. Returns how many it reaped.
//
// Called when the run is winding down — the queue is empty, the operator quit
// at the gate, or a signal arrived. The worktree's RemoveAll belongs AFTER
// this returns, never inside a signal handler, because cleanup racing a
// still-draining task would delete a worktree a backend process is still
// writing into.
func (s *Scheduler) DrainWait(ctx context.Context, timeout time.Duration) (int, error) {
	reaped := 0
	deadline := s.now().Add(timeout)

	for len(s.inFlight) > 0 {
		remaining := deadline.Sub(s.now())
		if remaining <= 0 {
			s.logger().Warn("drain timed out with children still running",
				"in_flight", len(s.inFlight))
			return reaped, nil
		}

		timer := time.NewTimer(remaining)
		select {
		case c := <-s.done:
			timer.Stop()
			if err := s.finish(ctx, c); err != nil {
				return reaped, err
			}
			reaped++
		case <-timer.C:
			s.logger().Warn("drain timed out with children still running",
				"in_flight", len(s.inFlight))
			return reaped, nil
		case <-ctx.Done():
			timer.Stop()
			return reaped, ctx.Err()
		}
	}
	return reaped, nil
}

// CleanupWorktrees runs RemoveAll. Call it after DrainWait, never from a
// signal handler. What the drain did not wait out keeps its worktree: its agent
// is still writing there, or its verify is running, and the next run takes the
// work over or salvages it.
func (s *Scheduler) CleanupWorktrees(ctx context.Context) {
	if s.Worktree == nil {
		return
	}
	for _, e := range s.inFlight {
		s.logger().Warn("worktree: left in place, its task is still running", "task", e.Task.ID, "worktree", e.Dispatch.Cwd)
		s.disown(e.Task.ID)
	}
	s.abortQueuedMerges(ctx)
	if err := s.Worktree.RemoveAll(ctx); err != nil {
		s.logger().Error("worktree: cleanup failed", "err", err)
	}
}

// operationWorktree is a worktree manager that knows a git operation left open
// in a task's worktree, and sets such work aside.
type operationWorktree interface {
	OpenOperation(ctx context.Context, taskID string) (string, error)
	SetAsideOpen(ctx context.Context, taskID, base string) (string, []string, error)
}

func openOperationFailure(op string) string {
	return "the agent left a " + op + " open in its worktree"
}

// failOpenOperation fails an attempt that ended with a git operation open,
// whatever its exit code, before anything verifies or commits its work.
func (s *Scheduler) failOpenOperation(d Dispatch, out *Outcome) {
	wt, ok := s.Worktree.(operationWorktree)
	if !ok || !s.Opts.WorktreeMode {
		return
	}
	op, err := wt.OpenOperation(context.Background(), d.Req.TaskID)
	if err != nil {
		s.logger().Warn("worktree: looking for an open git operation failed", "task", d.Req.TaskID, "err", err)
		return
	}
	if op != "" && out.Result.Success {
		out.Result.Success = false
		out.Result.ErrorMessage = openOperationFailure(op)
	}
}

// setOpenAside sets aside the work of an attempt that ended with a git
// operation open, and reports whether there was one: the worktree is gone, and
// the next attempt starts a new worktree, from the PR's branch when the task
// has one, else from the base. When it cannot be kept, the
// worktree stays and out says why.
func (s *Scheduler) setOpenAside(ctx context.Context, entry *InFlight, out *Outcome) bool {
	wt, ok := s.Worktree.(operationWorktree)
	if !ok || !s.Opts.WorktreeMode {
		return false
	}
	id := entry.Task.ID
	op, kept, err := wt.SetAsideOpen(ctx, id, s.baseBranch())
	if err != nil {
		out.Result.Success = false
		out.NotCommitted = err.Error()
		// Nothing to wait for a server with: the task blocks.
		if out.Failure == providers.FailureServerDown {
			out.Failure = providers.FailureOther
		}
		s.disown(id)
		return false
	}
	if op == "" {
		return false
	}
	out.Result.Success = false
	out.Result.ErrorMessage = openOperationFailure(op)
	// The rules of any failed attempt apply. A server that is down has
	// nothing to wait with: the worktree is gone.
	if out.Failure == "" || out.Failure == providers.FailureServerDown {
		out.Failure = providers.FailureOther
	}
	s.setAside[id] = true
	delete(s.retryWorktree, id)
	delete(s.conflictRetry, id)
	if len(kept) > 0 {
		on := "its work was set aside on " + strings.Join(kept, ", ")
		out.Result.ErrorMessage += "; " + on
		if n, ok := s.Backend.(noteAdder); ok {
			body := openOperationFailure(op) + "; " + on + " (`orch task salvage --id " + id + "`)"
			if err := n.AddNote(ctx, id, state.Note{Author: "orch", Body: body}); err != nil {
				s.logger().Error("recording the note failed", "task", id, "err", err)
			}
		}
	}
	return true
}

// mergingWorktree is a worktree manager that can undo the merge of the base a
// task's agent was to resolve.
type mergingWorktree interface {
	AbortMerge(ctx context.Context, taskID, base string) (bool, error)
}

// abortQueuedMerges undoes the merges left for an attempt this run will not
// start: a worktree mid-merge blocks its task. The task's note says what the
// next run does: it goes on over the branch when that is owed (owed.go), and
// else starts again, keeping the finished work on a salvage branch.
// What a failed attempt had resolved, uncommitted, goes with the merge.
func (s *Scheduler) abortQueuedMerges(ctx context.Context) {
	wt, ok := s.Worktree.(mergingWorktree)
	if !ok {
		return
	}
	for id, conflict := range s.conflictRetry {
		if s.inFlightIDs()[id] {
			continue
		}
		aborted, err := wt.AbortMerge(ctx, id, s.baseBranch())
		if err != nil {
			s.logger().Warn("worktree: aborting the queued merge failed", "task", id, "err", err)
		}
		if n, ok := s.Backend.(noteAdder); ok && aborted {
			body := "the run ended before this task's conflict with " + conflict.Base + " was resolved. Its next run starts " +
				"again from the PR's branch if the task has an open PR, else from " + conflict.Base + "; the finished work is kept: `orch task salvage --id " + id + "` lists it, and " +
				"`--accept <branch>` takes it without paying for another attempt, leaving the conflict to resolve when you merge it."
			if _, owed, err := s.owedRetry(ctx, id); err == nil && owed {
				body = "the run ended before this task's conflict with " + conflict.Base + " was resolved. Its next run goes on " +
					"over the task's branch, with the finished work; the conflict comes back when that work is merged."
			}
			if err := n.AddNote(ctx, id, state.Note{Author: "orch", Body: body}); err != nil {
				s.logger().Error("recording the note failed", "task", id, "err", err)
			}
		}
	}
}

// RetryQueue is what is waiting to be re-dispatched, for tests and for the
// status surface.
func (s *Scheduler) RetryQueue() []RetryItem { return s.retryQueue }

// SpentUSD is what a task has cost across every attempt.
func (s *Scheduler) SpentUSD(taskID string) float64 { return s.spentUSD[taskID] }

// prText is a task's PR title and body, and its local squash commit's message.
func (s *Scheduler) prText(ctx context.Context, task model.Task) (title, body string) {
	title, body = project.PRText(task)
	return title, body + s.scopeSection(ctx, task) + s.issueSection(task)
}

// scopeSection names, for the PR body, the files the agent changed outside
// the task's file list (#318, #319, #320). The prompt lets an agent make the
// edits a task cannot work without — wiring the code in, the package manifest
// and lockfile — and this is where a reviewer sees them. Empty when the list
// is empty (nothing to be outside of) or the work stayed inside it.
func (s *Scheduler) scopeSection(ctx context.Context, task model.Task) string {
	if len(task.Files) == 0 {
		return ""
	}
	changed, err := s.Worktree.ChangedFiles(ctx, task.ID)
	if err != nil {
		s.logger().Warn("listing the task's changed files failed; the PR will not name out-of-scope edits",
			"task", task.ID, "err", err)
		return ""
	}
	var b strings.Builder
	for _, f := range changed {
		if !inFileList(task.Files, f) {
			fmt.Fprintf(&b, "\n- `%s`", f)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "\n\n**Outside the task's file list** (the agent's note should say why):" + b.String()
}

// inFileList reports whether a task's file list covers file: an exact path,
// a directory entry ending in "/", or a glob.
func inFileList(list []string, file string) bool {
	for _, entry := range list {
		if entry == file || (strings.HasSuffix(entry, "/") && strings.HasPrefix(file, entry)) {
			return true
		}
		if ok, _ := path.Match(entry, file); ok {
			return true
		}
	}
	return false
}
