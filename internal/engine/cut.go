package engine

// The cut of a small task's stuck agent (F29.6): the watch ends it and marks
// the attempt, and the reaper reads the mark.

import (
	"bytes"
	"context"
	"fmt"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/notify"
	"github.com/Guria-Studio/orch/internal/providers"
)

// The causes of the hand-over of a cut attempt.
const (
	causeStalled = "stalled"
	causeLooping = "looping"
)

// serverStalls is how many times stall_after_s the agent of a route with its
// own server is silent before it is cut: a slow model computes in the
// server's process, so its agent looks idle.
const serverStalls = 2

// cutMark is what the watch leaves on an attempt it ends: the hand-over's
// cause, the attempt's failure, and the agent's last call. It lives on the
// InFlight, so it is that attempt's and no later process's with the same pid.
type cutMark struct{ cause, reason, doing string }

// cuts says whether a stuck agent of e's route is cut at all.
func (s *Scheduler) cuts(e *InFlight) bool {
	return s.Opts.Cfg.Supervision.CutStuckSmall && e.Route.SmallTasks()
}

// cutsSilence says whether a silence reported as a stall is long and sure
// enough to cut for. Not with watch.liveness off, which leaves nothing to
// tell work by; not before the model's first output, which the timeout ends;
// and not on one look at the processes and files: it takes two, a watch
// interval apart.
func (s *Scheduler) cutsSilence(e *InFlight, w *agentWatch, now time.Time, stallAfter time.Duration) bool {
	if e.Server != "" {
		stallAfter *= serverStalls
	}
	return s.Opts.Cfg.Watch.Liveness && w.stalled && w.answered &&
		w.base != nil && now.Sub(w.base.at) >= watchInterval &&
		now.Sub(w.since) >= stallAfter && now.Sub(w.lastActive) >= stallAfter
}

// modelAnswered says whether the model wrote anything in this part of a log.
func modelAnswered(tail []byte) bool {
	for _, line := range bytes.Split(tail, []byte("\n")) {
		if providers.ModelOutput(line) {
			return true
		}
	}
	return false
}

// cutStuck ends the agent of a small task that the watch found stalled or
// looping, and reports whether that is so: the person is then told by the
// hand-over, not that the agent looks stuck. call is the last one it made, or
// the one it repeats; silent is for how long it has been so.
func (s *Scheduler) cutStuck(pid int, e *InFlight, cause, call string, silent time.Duration) bool {
	if !s.cuts(e) {
		return false
	}
	// Ended since the watch looked: there is nothing to cut or to say.
	if e.cut != nil || e.Spawned.Exited() {
		return true
	}
	// Cleaned whole, then cut: a cut token is one no pattern knows.
	doing := ""
	if call != "" {
		doing = providers.Bound(notify.CleanReason(call))
	}
	e.cut = &cutMark{cause: cause, doing: doing}
	if cause == causeLooping {
		e.cut.reason = "cut by orch: repeating " + doing
	} else {
		e.cut.reason = "cut by orch: silent for " + silent.Round(time.Second).String()
	}
	s.logger().Warn("cutting the stuck agent", "task", e.Task.ID, "pid", pid, "reason", e.cut.reason)
	s.listAtCut(e)
	e.Spawned.terminate()
	return true
}

// cutFailed makes the outcome of a cut attempt the failure it is, and reports
// whether its task is then handed over. The caller has ruled out an operator's
// stop. A task that reads done or blocked is the agent's own word, a server
// that is down is waited for, and an agent that ended by itself before the
// kill reached it did its attempt.
func (s *Scheduler) cutFailed(ctx context.Context, entry *InFlight, out *Outcome) bool {
	if entry.cut == nil || out.Failure == providers.FailureServerDown ||
		out.Result.Success && out.Result.ExitCode == 0 ||
		s.taskStatusIs(ctx, entry.Task.ID, model.StatusDone) ||
		s.taskStatusIs(ctx, entry.Task.ID, model.StatusBlocked) {
		return false
	}
	out.Result.Success = false
	out.Result.ErrorMessage = entry.cut.reason
	out.Failure = providers.FailureStuck
	return true
}

// withDoing adds to the extra of a cut attempt's hand-over what its agent was
// doing.
func withDoing(entry *InFlight, extra map[string]any) map[string]any {
	if entry.cut != nil && entry.cut.doing != "" {
		extra["doing"] = entry.cut.doing
	}
	return extra
}

// cutProcs is the agent's processes as they were when it was cut.
type cutProcs struct {
	at   []procInfo
	list func() ([]procInfo, error)
}

// listAtCut notes what the agent is running, before it is signalled: once the
// CLI is gone, what it started elsewhere can no longer be told from anyone's.
func (s *Scheduler) listAtCut(e *InFlight) {
	list := s.procList
	if list == nil {
		list = listProcs
	}
	all, err := list()
	if err != nil {
		s.logger().Warn("could not list the cut agent's processes; only its group can be ended", "task", e.Task.ID, "err", err)
	}
	e.Spawned.cut.Store(&cutProcs{at: agentProcs(all, e.Spawned.PID), list: list})
}

// endCut ends what a cut agent left running, and waits for it: its group,
// whose leader may be gone, and what it started in other groups. A process is
// signalled only when it is one of the list taken at the cut (pid and start
// time, so a pid used again is never touched), a child of one, or in the
// group. It returns the pids that outlived SIGKILL. Called after Wait.
func (s *Spawned) endCut() []int {
	cut := s.cut.Load()
	if cut == nil {
		return nil
	}
	known := map[int]string{}
	for _, p := range cut.at {
		known[p.PID] = p.Start
	}
	alive := func() []int {
		all, err := cut.list()
		if err != nil {
			return nil
		}
		// The leader was waited for: a process with its pid and another start
		// time is someone else's, and so is that group.
		group := true
		for _, p := range all {
			if p.PID == s.PID && known[p.PID] != p.Start {
				group = false
			}
		}
		in := map[int]bool{}
		var pids []int
		for more := true; more; {
			more = false
			for _, p := range all {
				start, listed := known[p.PID]
				ours := listed && start == p.Start || group && p.PGID == s.PID || !listed && in[p.PPID]
				if !in[p.PID] && !p.Zombie && ours {
					in[p.PID], more = true, true
					known[p.PID] = p.Start
					pids = append(pids, p.PID)
				}
			}
		}
		return pids
	}
	pids := alive()
	for _, step := range []struct {
		sig   syscall.Signal
		grace time.Duration
	}{{syscall.SIGTERM, TermToKillGrace}, {syscall.SIGKILL, reapGrace}} {
		for _, pid := range pids {
			_ = syscall.Kill(pid, step.sig) // gone since the listing is fine
		}
		for deadline := time.Now().Add(step.grace); len(pids) > 0 && time.Now().Before(deadline); {
			time.Sleep(50 * time.Millisecond)
			pids = alive()
		}
	}
	return pids
}

// dropIndexLock removes the index.lock a cut agent's git left in its task's
// worktree, which would block the hand-over's commit. Only called once no
// process of the attempt is alive, and only on a lock made during it.
func (s *Scheduler) dropIndexLock(ctx context.Context, e *InFlight) {
	removed, err := s.Worktree.RemoveIndexLock(ctx, e.Task.ID, e.StartedAt.Add(-time.Second))
	switch {
	case err != nil:
		s.logger().Warn("could not remove the cut agent's index.lock", "task", e.Task.ID, "err", err)
	case removed:
		s.logger().Warn("removed the index.lock the cut agent left in its worktree", "task", e.Task.ID, "dir", e.Dispatch.Cwd)
	}
}

// survived says why a cut task is not handed over while a process of its
// agent is still running.
func survived(reason string, pids []int) string {
	return fmt.Sprintf("%s; its processes %v survived SIGKILL, so the task is not handed over. End them, then set the task to todo", reason, pids)
}
