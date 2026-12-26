package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"math"
	"os"
	"slices"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// unverifiedWork is an attempt whose agent finished and whose orch died before
// the verify's verdict (#1006): this run verifies the work instead of paying
// for it again.
type unverifiedWork struct {
	row     state.Dispatch
	attempt state.Attempt
	// stillThere is false once another orch (--task-locks) finished it first.
	stillThere func(ctx context.Context) bool
	// decided is true once a person changed the task's status, which then
	// stands: the work is let go.
	decided func(ctx context.Context) bool
	// takeOver tells the dead run's log that this one has the task.
	takeOver func(ctx context.Context)
	// giveUp puts the task back in line for a new dispatch, saying why.
	giveUp func(ctx context.Context, reason string)
}

// statusSlack is how much later than its exit an agent's own status change may
// be dated: both are kept in whole seconds, by different processes.
const statusSlack = time.Second

// worktreeAdopter is the worktree manager's hold on a worktree another
// process made. managerAdapter has it; with a test double that does not, the
// task is dispatched again.
type worktreeAdopter interface {
	Define(ctx context.Context, taskID, definition string) error
	Adopt(ctx context.Context, taskID, definition string, setupEnv []string) (path string, takeovers int, err error)
	Disown(taskID string)
	Uncommitted(ctx context.Context, taskID string) (bool, error)
}

// maxTakeovers is how many runs may take the same work over. Each may pay for
// a review, and a verify that brings orch down would do it again every time.
const maxTakeovers = 3

// definitionOf hashes what a task asks of its agent: work done for another
// definition is not this one's. Status, comments, priority, model and estimate
// are left out, as they do not change the work. The order of files and
// dependencies says nothing.
func definitionOf(t model.Task) string {
	files, deps := slices.Sorted(slices.Values(t.Files)), slices.Sorted(slices.Values(t.Dependencies))
	h := sha256.New()
	for _, part := range [][]string{{t.Title, t.Description, t.SpecRef}, files, deps} {
		_, _ = fmt.Fprintf(h, "%d%q", len(part), part)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// keepForVerify decides whether an orphan row is finished work to verify, and
// if so leaves the row as it is and queues the task for resumeVerify. The row
// stays until the outcome is recorded, so dying again changes nothing.
func (r *Runner) keepForVerify(ctx context.Context, row state.Dispatch) bool {
	s := r.Scheduler
	if r.Attempts == nil {
		return false
	}
	if _, known := s.Queue.Status(row.TaskID); !known {
		return false
	}
	a, ok, err := exitOf(ctx, r.Attempts, row)
	if err != nil {
		s.logger().Warn("reading how an orphan's agent ended failed; the task starts over", "task", row.TaskID, "err", err)
		return false
	}
	if !ok || a.Result != "success" || a.Verify != "" {
		return false
	}
	if s.Opts.UseTaskLocks {
		// With several orchs on the project, one of them may be verifying it
		// right now: its agent is gone and its row is there all the same.
		lock, err := TryAcquireTaskLock(s.Opts.StateDir, row.TaskID)
		if err != nil || lock == nil {
			return err == nil
		}
		lock.Release()
	}
	t, decided, err := r.decidedSince(ctx, row, a)
	if err != nil {
		s.logger().Warn("reading an orphan task's status failed; the task starts over", "task", row.TaskID, "err", err)
		return false
	}
	if decided {
		return true
	}

	release := func(ctx context.Context, reason string) {
		s.logger().Warn("the work an earlier run left cannot be verified; the task starts over", "task", row.TaskID, "reason", reason)
		if t.Status == model.StatusDone {
			// The agent's own done, for work that is not published. Left
			// there, the next sweep would take it for the task's.
			if err := s.transition(ctx, row.TaskID, model.StatusTodo, "reported done, but "+reason); err != nil {
				s.logger().Error("reopening the task failed", "task", row.TaskID, "err", err)
			}
		}
		r.releaseOrphan(ctx, row, reason)
	}
	if !s.verifies() {
		release(ctx, "its orch died before verifying the work, and this run does not verify")
		return true
	}
	if err := s.Queue.MarkTodo(row.TaskID); err != nil {
		s.logger().Error("resetting an orphan task failed", "task", row.TaskID, "err", err)
	}
	if s.unverified == nil {
		s.unverified = map[string]unverifiedWork{}
	}
	s.unverified[row.TaskID] = unverifiedWork{
		row: row, attempt: a, giveUp: release,
		stillThere: func(ctx context.Context) bool {
			rows, err := r.Dispatches.InFlightDispatches(ctx)
			return err != nil || slices.Contains(rows, row)
		},
		decided: func(ctx context.Context) bool {
			_, decided, err := r.decidedSince(ctx, row, a)
			if err != nil {
				s.logger().Warn("reading the task's status failed; verifying the work an earlier run left", "task", row.TaskID, "err", err)
			}
			return decided
		},
		takeOver: func(ctx context.Context) {
			if err := r.recoverOutcome(ctx, row); err != nil {
				s.logger().Error("recording the outcome of an orphan dispatch failed", "task", row.TaskID, "err", err)
			}
			r.recordReconciled(ctx, row, "its orch died while the work was being verified; run "+s.Opts.RunID+" verifies it")
		},
	}
	return true
}

// decidedSince reports whether a person changed the task's status after its
// agent exited, and if so lets the work go. The agent leaves the task in
// progress, or done, and exits; any later change is a person's, and stands:
// done over, or not touched again.
func (r *Runner) decidedSince(ctx context.Context, row state.Dispatch, a state.Attempt) (state.TaskRuntime, bool, error) {
	t, err := r.Attempts.Task(ctx, row.TaskID)
	if err != nil {
		return t, false, err
	}
	finished, _ := state.ParseTS(a.FinishedAt) // exitOf parsed it
	at, ok := state.ParseTS(t.UpdatedAt)
	if ok && !at.After(finished.Add(statusSlack)) && (t.Status == model.StatusInProgress || t.Status == model.StatusDone) {
		return t, false, nil
	}
	r.releaseOrphan(ctx, row, "its orch died before verifying the work, and the task was set to "+string(t.Status)+" since")
	if t.Status != model.StatusInProgress {
		r.Scheduler.Queue.Hydrate(map[string]model.Status{row.TaskID: t.Status})
	}
	return t, true, nil
}

// tookOver reports whether this run already has row's work: waiting its turn,
// or being verified.
func (s *Scheduler) tookOver(row state.Dispatch) bool {
	if u, ok := s.unverified[row.TaskID]; ok && u.row.RunID == row.RunID {
		return true
	}
	for _, e := range s.inFlight {
		if e.RunID != "" && e.RunID == row.RunID && e.Task.ID == row.TaskID {
			return true
		}
	}
	return false
}

// resumeVerify verifies the work a dead run's agent left in its worktree, as
// if the agent had exited just now: the same slot, the same verdict, and the
// outcome recorded on the attempt that did the work. It takes over the lock,
// and reports whether the verify started.
func (s *Scheduler) resumeVerify(ctx context.Context, task model.Task, route model.RouteEntry, u unverifiedWork, lock *TaskLock) bool {
	if !u.stillThere(ctx) {
		lock.Release()
		delete(s.unverified, task.ID)
		if st, err := s.Backend.TaskStatus(ctx, task.ID); err == nil {
			s.Queue.Hydrate(map[string]model.Status{task.ID: st})
		}
		return false
	}
	backend := u.attempt.Backend
	if !s.Sems.TryAcquire(backend) {
		lock.Release()
		if !s.Sems.Knows(backend) {
			delete(s.unverified, task.ID)
			u.giveUp(ctx, "its provider "+backend+" has no concurrency cap in this run")
		}
		return false
	}
	delete(s.unverified, task.ID)
	s.slots.Acquire(task.ID)
	release := func() {
		s.Sems.Release(backend)
		s.slots.Release(task.ID)
		lock.Release()
	}
	// The wait for a slot can be long, and the task a person's meanwhile.
	if u.decided(ctx) {
		release()
		return false
	}
	cwd, takeovers, why := s.adoptWork(ctx, task)
	if why != "" {
		release()
		u.giveUp(ctx, why)
		if takeovers > maxTakeovers {
			s.blockAtDispatch(ctx, task, route, why)
		}
		return false
	}
	if takeovers > 1 {
		s.logger().Warn("taking over this work again: an earlier run that did also died while verifying it",
			"task", task.ID, "times", takeovers, "of", maxTakeovers)
	}

	route.TaskSize = s.sizeOfAttempt(task, u.attempt)
	d, out := exitedDispatch(u.row, u.attempt, route)
	d.Cwd, d.Req.Cwd, d.Req.ConfigPath = cwd, cwd, s.Opts.ConfigPath
	d.Env = withEnv(childEnv(os.Environ(), s.Opts.Cwd, s.Opts.ProjectID), s.taskEnv(task.ID))
	s.logger().Info("verifying the work an earlier run left, instead of running its agent again",
		"task", task.ID, "run", u.row.RunID, "attempt", u.row.Attempt)
	u.takeOver(ctx)
	if err := s.Queue.MarkInFlight(task.ID); err != nil {
		s.logger().Error("mark in-flight failed", "task", task.ID, "err", err)
	}

	// No process: a key no pid can take, and a Spawned that already exited.
	s.takenOver++
	key := -s.takenOver
	sp := &Spawned{PID: key, StartedAt: out.StartedAt}
	sp.exited.Store(true)
	s.inFlight[key] = &InFlight{
		Task: task, Route: d.Req.Route, Attempt: u.row.Attempt, Spawned: sp, Lock: lock,
		StartedAt: out.StartedAt, Dispatch: d, RunID: u.row.RunID,
	}
	go func() {
		s.recordVerifyStart(d, u.row.Attempt, out)
		s.failOpenOperation(d, &out)
		s.verifyOutcome(task, d, u.row.Attempt, &out, false)
		s.guardOutcome(d, &out)
		s.done <- completion{pid: key, outcome: out}
	}()
	return true
}

// adoptWork takes over the task's worktree when the agent's work is in it, all
// of it committed, and otherwise says why not and leaves the worktree be. It
// also returns how many runs have taken it over.
func (s *Scheduler) adoptWork(ctx context.Context, task model.Task) (cwd string, takeovers int, why string) {
	ad, ok := s.Worktree.(worktreeAdopter)
	if !ok {
		return "", 0, "its worktree cannot be taken over"
	}
	s.reviewBase(ctx, task.ID) // what its dispatch recorded, over the worktree's note
	cwd, takeovers, err := ad.Adopt(ctx, task.ID, definitionOf(task), s.taskEnv(task.ID))
	if err != nil {
		return "", 0, "its worktree cannot be taken over: " + err.Error()
	}
	if takeovers > maxTakeovers {
		why = fmt.Sprintf("%d runs died while verifying its work, so orch stops trying. The work is in %s: check what the verify does, then set the task to todo to start it over",
			maxTakeovers+1, cwd)
	} else {
		why = s.checkWork(ctx, ad, task.ID, cwd)
	}
	if why != "" {
		ad.Disown(task.ID)
	}
	return cwd, takeovers, why
}

// checkWork commits what is left in an adopted worktree, and says why the work
// cannot be verified, "" when it can. A file that is not committed would be
// verified, not pushed, and deleted with the worktree.
func (s *Scheduler) checkWork(ctx context.Context, ad worktreeAdopter, taskID, cwd string) string {
	if err := worktree.RemoveAgentFiles(cwd); err != nil {
		return "its work cannot be committed: " + err.Error()
	}
	if err := s.commitPending(ctx, taskID); err != nil {
		return "its work cannot be committed: " + err.Error()
	}
	if dirty, err := ad.Uncommitted(ctx, taskID); err != nil {
		return "its work cannot be read: " + err.Error()
	} else if dirty {
		return "its worktree holds changes that cannot be committed"
	}
	changed, err := s.Worktree.ChangedFiles(ctx, taskID)
	switch {
	case err != nil:
		return "its work cannot be read: " + err.Error()
	case len(changed) == 0:
		return "its worktree holds no work"
	}
	return ""
}

// sizeOfAttempt is the task_size of the route a ran on (F28). The attempt's row
// keeps what that route asked for and not its key or its size, so this looks
// for a route that asks for the same: the task's own, then the ones it names,
// then any other. Two routes can share a model and differ in the rest, so a
// match of everything goes first, and one on a route's own model before one on
// a fallback. The last pass is for a router edited since. With no route left
// that runs the model, the attempt is of normal size.
func (s *Scheduler) sizeOfAttempt(task model.Task, a state.Attempt) *string {
	// The ready set has just read the task's hand-over.
	key := task.Model
	if h := s.handovers[task.ID]; h != nil {
		key = h.To
	}
	own := s.Routes[key]
	keys := append([]string{key}, own.Failover...)
	if own.EscalationModel != nil {
		keys = append(keys, *own.EscalationModel)
	}
	keys = append(keys, slices.Sorted(maps.Keys(s.Routes))...)

	runs := func(r model.RouteEntry) bool { return r.CLIModel == a.Model }
	fallsBack := func(r model.RouteEntry) bool { return r.FallbackCLIModel != nil && *r.FallbackCLIModel == a.Model }
	// The row holds "" for what a route leaves unset.
	same := func(p *string, kept string) bool { return p == nil && kept == "" || p != nil && *p == kept }
	asks := func(r model.RouteEntry) bool {
		return string(r.Tier) == a.Tier && same(r.Effort, a.Effort) && same(r.ServiceTier, a.ServiceTier)
	}
	for _, match := range []func(model.RouteEntry) bool{
		func(r model.RouteEntry) bool { return runs(r) && asks(r) },
		func(r model.RouteEntry) bool { return fallsBack(r) && asks(r) },
		func(r model.RouteEntry) bool { return runs(r) || fallsBack(r) },
	} {
		for _, key := range keys {
			if r, ok := s.Routes[key]; ok && string(r.Backend) == a.Backend && match(r) {
				return r.TaskSize
			}
		}
	}
	return nil
}

// exitedDispatch rebuilds a finished attempt from its rows, on the route it
// ran on; route fills in what the attempt does not keep, its size included (see
// sizeOfAttempt). The spend row it leads to is the one already written, so the
// duration has to come back to the nanosecond: it is part of what tells a
// duplicate.
func exitedDispatch(row state.Dispatch, a state.Attempt, route model.RouteEntry) (Dispatch, Outcome) {
	route.Backend, route.CLIModel, route.Tier = model.Backend(a.Backend), a.Model, model.Tier(a.Tier)
	route.Effort, route.ServiceTier = nil, nil
	if a.Effort != "" {
		route.Effort = &a.Effort
	}
	if a.ServiceTier != "" {
		route.ServiceTier = &a.ServiceTier
	}
	finished, _ := state.ParseTS(a.FinishedAt)
	duration := time.Duration(math.Round(a.DurationS * float64(time.Second)))
	d := Dispatch{
		Req:        providers.Request{TaskID: a.TaskID, Route: route, SessionID: row.SessionID, OutputPath: row.OutputPath},
		PromptPath: row.PromptPath, LogPath: row.LogPath,
	}
	return d, Outcome{
		PID: row.PID, StartedAt: finished.Add(-duration), Duration: duration, LogPath: row.LogPath,
		TimedOut: a.Result == "timeout", Stopped: a.Result == "stopped", Failure: providers.Failure(a.FailureClass),
		Result: providers.Result{
			Success: a.Result == "success", ErrorMessage: a.Reason, CostUSD: a.CostUSD, TokensIn: a.TokensIn, TokensOut: a.TokensOut,
			EffectiveModel: a.EffectiveModel, EffectiveEffort: a.EffectiveEffort, EffectiveServiceTier: a.EffectiveServiceTier,
		},
	}
}
